package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
)

func TestProcessOnceDedupAndDeadLetter(t *testing.T) {
	world := memory.NewWorld()
	deps := world.Dependencies()

	calls := 0
	msg := platform.Message{ID: "evt-1", Tenant: "acme", TraceID: "tr-9", Attempt: 1}
	for i := 0; i < 3; i++ {
		err := ProcessOnce(t.Context(), deps, "orders", msg, 3, nil, func(_ context.Context, _ platform.Tx) error {
			calls++
			return nil
		})
		if err != nil {
			t.Fatalf("delivery %d failed: %v", i, err)
		}
	}
	if calls != 1 {
		t.Fatalf("expected 1 effect across 3 deliveries, got %d", calls)
	}

	// Poison error dead-letters immediately with generated TraceID when incoming TraceID is empty.
	errPoison := errors.New("malformed json")
	bad := platform.Message{ID: "evt-bad", Tenant: "acme", Attempt: 1}
	err := ProcessOnce(t.Context(), deps, "orders", bad, 3, func(e error) bool { return errors.Is(e, errPoison) }, func(context.Context, platform.Tx) error {
		return errPoison
	})
	if err != nil || len(world.Queue.Dead) != 1 {
		t.Fatalf("expected immediate DLQ, got err=%v dead=%d", err, len(world.Queue.Dead))
	}
	if world.Queue.Dead[0].Message.TraceID == "" {
		t.Fatal("expected dead-lettered message to carry non-empty TraceID (Rule 21)")
	}

	// Even if a test harness forgets to increment msg.Attempt (stays 0), 3rd failure dead-letters cleanly.
	stuck := platform.Message{ID: "evt-stuck", Tenant: "acme", TraceID: "tr-stuck"}
	for i := 1; i <= 3; i++ {
		err = ProcessOnce(t.Context(), deps, "orders", stuck, 3, nil, func(context.Context, platform.Tx) error {
			return platform.ErrUnavailable
		})
		if i < 3 && err == nil {
			t.Fatalf("attempt %d should return error for redelivery", i)
		}
		if i == 3 && err != nil {
			t.Fatalf("attempt 3 should dead-letter and return nil, got %v", err)
		}
	}
	if len(world.Queue.Dead) != 2 || world.Queue.Dead[1].Message.ID != "evt-stuck" {
		t.Fatalf("expected evt-stuck in DLQ, got %+v", world.Queue.Dead)
	}
}

func TestApplyOrderedAndScanOrdered(t *testing.T) {
	world := memory.NewWorld()
	type view struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	apply := func(id string, seq int64, status string) bool {
		var applied bool
		err := world.Store.Transaction(t.Context(), func(raw platform.Tx) error {
			tx := platform.Scoped(raw, "acme")
			var err error
			applied, err = ApplyOrdered(tx, "order_views", "c1/"+id, seq, func(_ json.RawMessage) (any, error) {
				return view{ID: id, Status: status}, nil
			})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return applied
	}

	if !apply("o1", 1, "created") || !apply("o1", 2, "paid") || !apply("o2", 1, "shipped") {
		t.Fatal("expected fresh events to apply")
	}
	if apply("o1", 1, "created") || apply("o1", 2, "paid") {
		t.Fatal("expected stale/duplicate seqs to be ignored")
	}

	var got view
	var scanned []view
	err := world.Store.Transaction(t.Context(), func(raw platform.Tx) error {
		tx := platform.Scoped(raw, "acme")
		if _, err := ReadOrdered(tx, "order_views", "c1/o1", &got); err != nil {
			return err
		}
		var err error
		scanned, err = ScanOrdered[view](tx, "order_views", "c1/")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "paid" {
		t.Fatalf("expected paid, got %q", got.Status)
	}
	if len(scanned) != 2 || scanned[0].Status != "paid" || scanned[1].Status != "shipped" {
		t.Fatalf("unexpected ScanOrdered result: %+v", scanned)
	}
}
