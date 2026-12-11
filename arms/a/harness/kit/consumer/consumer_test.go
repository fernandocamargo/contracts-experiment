package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
)

func TestProcessOnceDedupAndDeadLetter(t *testing.T) {
	world := memory.NewWorld()
	deps := world.Dependencies()

	// 1. Redelivery of the same message AND the same event resent in a new message execute once (Rule 10).
	calls := 0
	msg1 := platform.Message{ID: "msg-1", Tenant: "acme", TraceID: "tr-9", Attempt: 1}
	msg1Redelivered := platform.Message{ID: "msg-1", Tenant: "acme", TraceID: "tr-9", Attempt: 2}
	msg2Resent := platform.Message{ID: "msg-2", Tenant: "acme", TraceID: "tr-10", Attempt: 1}
	for i, msg := range []platform.Message{msg1, msg1Redelivered, msg2Resent} {
		err := ProcessOnce(t.Context(), deps, "orders", msg, "evt-1", 3, nil, func(_ context.Context, _ platform.Tx) error {
			calls++
			return nil
		})
		if err != nil {
			t.Fatalf("delivery %d failed: %v", i, err)
		}
	}
	if calls != 1 {
		t.Fatalf("expected 1 effect across redelivery and resent new message, got %d", calls)
	}

	// Same event ID for a different tenant is isolated and executes once (Rule 3).
	otherTenantCalls := 0
	otherMsg := platform.Message{ID: "msg-3", Tenant: "globex", TraceID: "tr-11", Attempt: 1}
	if err := ProcessOnce(t.Context(), deps, "orders", otherMsg, "evt-1", 3, nil, func(_ context.Context, _ platform.Tx) error {
		otherTenantCalls++
		return nil
	}); err != nil {
		t.Fatalf("other tenant delivery failed: %v", err)
	}
	if otherTenantCalls != 1 {
		t.Fatalf("expected 1 effect for other tenant, got %d", otherTenantCalls)
	}

	// Concurrent deliveries of the same event ID in distinct messages execute once.
	var concurrentCalls atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			m := platform.Message{
				ID:      fmt.Sprintf("msg-conc-%d", idx),
				Tenant:  "acme",
				TraceID: fmt.Sprintf("tr-conc-%d", idx),
				Attempt: 1,
			}
			if err := ProcessOnce(t.Context(), deps, "orders", m, "evt-conc", 3, nil, func(_ context.Context, _ platform.Tx) error {
				concurrentCalls.Add(1)
				return nil
			}); err != nil {
				t.Errorf("concurrent delivery %d failed: %v", idx, err)
			}
		}(i)
	}
	wg.Wait()
	if concurrentCalls.Load() != 1 {
		t.Fatalf("expected 1 effect across concurrent new-message deliveries, got %d", concurrentCalls.Load())
	}

	// Poison error dead-letters immediately with generated TraceID when incoming TraceID is empty.
	errPoison := errors.New("malformed json")
	bad := platform.Message{ID: "msg-bad", Tenant: "acme", Attempt: 1}
	err := ProcessOnce(t.Context(), deps, "orders", bad, "evt-bad", 3, func(e error) bool { return errors.Is(e, errPoison) }, func(context.Context, platform.Tx) error {
		return errPoison
	})
	if err != nil || len(world.Queue.Dead) != 1 {
		t.Fatalf("expected immediate DLQ, got err=%v dead=%d", err, len(world.Queue.Dead))
	}
	if world.Queue.Dead[0].Message.TraceID == "" {
		t.Fatal("expected dead-lettered message to carry non-empty TraceID (Rule 21)")
	}

	// Missing eventID dead-letters cleanly with TraceID and returns nil.
	missingID := platform.Message{ID: "msg-no-evt", Tenant: "acme", Attempt: 1}
	if err := ProcessOnce(t.Context(), deps, "orders", missingID, "", 3, nil, func(context.Context, platform.Tx) error {
		t.Fatal("work must not run when eventID is empty")
		return nil
	}); err != nil {
		t.Fatalf("expected nil after DLQ for missing eventID, got %v", err)
	}
	if len(world.Queue.Dead) != 2 || world.Queue.Dead[1].Message.TraceID == "" {
		t.Fatalf("expected missing-eventID message in DLQ with TraceID, got %+v", world.Queue.Dead)
	}

	// Direct DeadLetter helper preserves/generates TraceID and returns nil (e.g. malformed JSON before ProcessOnce).
	malformed := platform.Message{ID: "msg-malformed", Tenant: "acme", Body: []byte(`{bad`)}
	if err := DeadLetter(t.Context(), deps, "orders", malformed, "malformed json"); err != nil {
		t.Fatalf("DeadLetter returned error: %v", err)
	}
	if len(world.Queue.Dead) != 3 || world.Queue.Dead[2].Message.TraceID == "" {
		t.Fatalf("expected malformed message in DLQ with TraceID, got %+v", world.Queue.Dead)
	}

	// Even if a test harness forgets to increment msg.Attempt (stays 0) or leaves msg.ID empty, 3rd failure dead-letters cleanly.
	stuck := platform.Message{Tenant: "acme", TraceID: "tr-stuck"}
	for i := 1; i <= 3; i++ {
		err = ProcessOnce(t.Context(), deps, "orders", stuck, "evt-stuck", 3, nil, func(context.Context, platform.Tx) error {
			return platform.ErrUnavailable
		})
		if i < 3 && err == nil {
			t.Fatalf("attempt %d should return error for redelivery", i)
		}
		if i == 3 && err != nil {
			t.Fatalf("attempt 3 should dead-letter and return nil, got %v", err)
		}
	}
	if len(world.Queue.Dead) != 4 || world.Queue.Dead[3].Reason != "max attempts exceeded" {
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
