package saga

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/idempotency"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
)

func TestSagaParallelRootsAndReverseOrderCompensation(t *testing.T) {
	world := memory.NewWorld()
	deps := world.Dependencies()

	// Synchronize 3 parallel root steps with a barrier channel to prove they execute concurrently (Rule 25).
	var rootsStarted atomic.Int32
	allRootsRunning := make(chan struct{})
	enterRoot := func() {
		if rootsStarted.Add(1) == 3 {
			close(allRootsRunning)
		}
		select {
		case <-allRootsRunning:
		case <-time.After(2 * time.Second):
			t.Error("independent root steps did not run in parallel")
		}
	}

	var undoMu sync.Mutex
	var undoOrder []string
	recordUndo := func(name string) {
		undoMu.Lock()
		undoOrder = append(undoOrder, name)
		undoMu.Unlock()
	}

	steps := []Step{
		{Name: "price", Do: func(ctx context.Context, st *State) error {
			enterRoot()
			return st.Set("price", 1000)
		}},
		{Name: "tax", Do: func(ctx context.Context, st *State) error {
			enterRoot()
			return st.Set("tax", 200)
		}},
		{Name: "fraud", Do: func(ctx context.Context, st *State) error {
			enterRoot()
			return st.Set("fraud", 10)
		}},
		{
			Name:  "reserve",
			After: []string{"price", "tax", "fraud"},
			Do: func(ctx context.Context, st *State) error {
				res, err := deps.Inventory.Reserve(ctx, st.SagaID(), "sku-1", 1)
				if err != nil {
					return err
				}
				return st.Set("resId", res.ID)
			},
			Undo: func(ctx context.Context, st *State) error {
				recordUndo("release")
				var id string
				_ = st.Get("resId", &id)
				return deps.Inventory.Release(ctx, id)
			},
		},
		{
			Name:  "authorize",
			After: []string{"reserve"},
			Do: func(ctx context.Context, st *State) error {
				rcpt, err := deps.Provider.Authorize(ctx, st.SagaID(), platform.Money{Amount: 1200, Currency: "EUR"})
				if err != nil {
					return err
				}
				return st.Set("authId", rcpt.ID)
			},
			Undo: func(ctx context.Context, st *State) error {
				recordUndo("void")
				var id string
				_ = st.Get("authId", &id)
				return deps.Provider.Void(ctx, id)
			},
		},
		{
			Name:  "shipment",
			After: []string{"authorize"},
			Do: func(ctx context.Context, st *State) error {
				return platform.ErrUnavailable // fail at shipment!
			},
			Undo: func(ctx context.Context, st *State) error {
				recordUndo("cancel")
				return nil
			},
		},
	}

	runner, err := NewRunner(deps, Config{Name: "place_order", Budget: 5 * time.Second}, steps)
	if err != nil {
		t.Fatal(err)
	}

	ctx := platform.WithTrace(t.Context(), "tr-saga-rev")
	_, _, _, err = runner.Execute(ctx, "acme", "ord-1", "idem-1", "hash-1", nil)
	if !errors.Is(err, platform.ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable, got %v", err)
	}
	wantUndo := []string{"void", "release"}
	if !slices.Equal(undoOrder, wantUndo) {
		t.Fatalf("expected reverse undo order %v, got %v", wantUndo, undoOrder)
	}
	if world.Provider.Count("void", "") != 1 || world.Inventory.Count("release", "") != 1 {
		t.Fatalf("expected each undo once: void=%d release=%d", world.Provider.Count("void", ""), world.Inventory.Count("release", ""))
	}
	// TraceID must reach every undo call (Rule 21).
	for _, c := range world.Provider.Calls {
		if c.TraceID != "tr-saga-rev" {
			t.Fatalf("provider call %s missing trace: %+v", c.Operation, c)
		}
	}
	for _, c := range world.Inventory.Calls {
		if c.TraceID != "tr-saga-rev" {
			t.Fatalf("inventory call %s missing trace: %+v", c.Operation, c)
		}
	}
}

func TestSagaSingleDeadlineEnforcedAndCompensatesOnExpiry(t *testing.T) {
	world := memory.NewWorld()
	deps := world.Dependencies()

	var step1DL, step2DL time.Time
	step3Called := false
	voided := false

	steps := []Step{
		{
			Name: "step1",
			Do: func(ctx context.Context, st *State) error {
				dl, ok := ctx.Deadline()
				if !ok {
					t.Error("step1 missing deadline")
				}
				step1DL = dl
				// Simulate step1 consuming 3s of the 5s saga budget on Clock.
				world.Clock.Advance(3 * time.Second)
				return st.Set("s1", "ok")
			},
			Undo: func(ctx context.Context, st *State) error {
				// Compensation MUST run with a live context even after forward deadline expired!
				if ctx.Err() != nil {
					t.Errorf("undo received canceled context: %v", ctx.Err())
				}
				voided = true
				return nil
			},
		},
		{
			Name:  "step2",
			After: []string{"step1"},
			Do: func(ctx context.Context, st *State) error {
				dl, ok := ctx.Deadline()
				if !ok {
					t.Error("step2 missing deadline")
				}
				step2DL = dl
				// Step2 consumes the remaining 2s -> budget now exhausted!
				world.Clock.Advance(2 * time.Second)
				return nil
			},
		},
		{
			Name:  "step3",
			After: []string{"step2"},
			Do: func(ctx context.Context, st *State) error {
				step3Called = true
				return nil
			},
		},
	}

	runner, err := NewRunner(deps, Config{Name: "budget_test", Budget: 5 * time.Second}, steps)
	if err != nil {
		t.Fatal(err)
	}

	_, _, _, err = runner.Execute(platform.WithTrace(t.Context(), "tr-dl"), "acme", "s-dl", "", "", nil)
	if !errors.Is(err, platform.ErrTimeout) {
		t.Fatalf("expected ErrTimeout when saga deadline exhausted, got %v", err)
	}
	if step3Called {
		t.Fatal("step3 must NOT execute after saga deadline expired")
	}
	if !voided {
		t.Fatal("step1 must be compensated after saga deadline expired")
	}
	if !step2DL.Before(step1DL) {
		t.Fatalf("expected step2 deadline (%v) to shrink below step1 deadline (%v) after Clock advanced 3s", step2DL, step1DL)
	}
}

func TestSagaCrashRecoveryFinishesWithoutDoubleChargeAndMidUndoResume(t *testing.T) {
	world := memory.NewWorld()
	deps := world.Dependencies()

	var crashOnShipment atomic.Bool
	crashOnShipment.Store(true)

	makeRunner := func() *Runner {
		steps := []Step{
			{
				Name: "reserve",
				Do: func(ctx context.Context, st *State) error {
					res, err := deps.Inventory.Reserve(ctx, st.SagaID(), "sku-1", 2)
					if err != nil {
						return err
					}
					return st.Set("resId", res.ID)
				},
				Undo: func(ctx context.Context, st *State) error {
					var id string
					_ = st.Get("resId", &id)
					return deps.Inventory.Release(ctx, id)
				},
			},
			{
				Name:  "authorize",
				After: []string{"reserve"},
				Do: func(ctx context.Context, st *State) error {
					rcpt, err := deps.Provider.Authorize(ctx, st.SagaID(), platform.Money{Amount: 2500, Currency: "EUR"})
					if err != nil {
						return err
					}
					return st.Set("authId", rcpt.ID)
				},
				Undo: func(ctx context.Context, st *State) error {
					var id string
					_ = st.Get("authId", &id)
					return deps.Provider.Void(ctx, id)
				},
			},
			{
				Name:  "shipment",
				After: []string{"authorize"},
				Do: func(ctx context.Context, st *State) error {
					if crashOnShipment.Load() {
						panic("simulated process crash before shipment")
					}
					lbl, err := deps.Carrier.Label(ctx, st.SagaID(), platform.Address{Line1: "1 Main", Country: "DE"})
					if err != nil {
						return err
					}
					return st.Set("labelId", lbl.ID)
				},
				Undo: func(ctx context.Context, st *State) error {
					var id string
					_ = st.Get("labelId", &id)
					return deps.Carrier.Cancel(ctx, id)
				},
			},
		}
		r, err := NewRunner(deps, Config{
			Name:   "order",
			Budget: 10 * time.Second,
			BuildResult: func(tx platform.Tx, st *State) (int, any, error) {
				var lbl string
				_ = st.Get("labelId", &lbl)
				if _, err := tx.Put("orders", st.SagaID(), map[string]string{"label": lbl}, platform.Any); err != nil {
					return 0, nil, err
				}
				tx.Publish("orders.confirmed", platform.Message{ID: "conf-" + st.SagaID(), TraceID: st.TraceID()})
				return 201, map[string]string{"id": st.SagaID(), "label": lbl}, nil
			},
		}, steps)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}

	// 1. Crash mid-saga after reserve & authorize committed!
	r1 := makeRunner()
	func() {
		defer func() { _ = recover() }()
		_, _, _, _ = r1.Execute(platform.WithTrace(t.Context(), "tr-crash-1"), "acme", "ord-crash", "idem-crash", "h1", nil)
	}()
	if world.Inventory.Count("reserve", "ord-crash") != 1 || world.Provider.Count("authorize", "ord-crash") != 1 {
		t.Fatalf("expected reserve=1 authorize=1 before crash")
	}

	// 2. Restart with a brand-new Runner on the SAME Store and call Recover -> finishes shipment & confirm WITHOUT double charge!
	crashOnShipment.Store(false)
	r2 := makeRunner()
	if err := r2.Recover(t.Context()); err != nil {
		t.Fatalf("Recover failed: %v", err)
	}
	if world.Inventory.Count("reserve", "ord-crash") != 1 {
		t.Fatalf("double reserve on recovery: %d", world.Inventory.Count("reserve", "ord-crash"))
	}
	if world.Provider.Count("authorize", "ord-crash") != 1 {
		t.Fatalf("double authorize on recovery: %d", world.Provider.Count("authorize", "ord-crash"))
	}
	if world.Carrier.Count("label", "ord-crash") != 1 {
		t.Fatalf("expected shipment to finish on recovery, got %d", world.Carrier.Count("label", "ord-crash"))
	}
	if len(world.Queue.On("orders.confirmed")) != 1 || world.Queue.On("orders.confirmed")[0].Tenant != "acme" || world.Queue.On("orders.confirmed")[0].TraceID != "tr-crash-1" {
		t.Fatalf("unexpected outbox after recovery: %+v", world.Queue.On("orders.confirmed"))
	}

	// 3. Calling Recover a second time AND replaying the Idempotency-Key do ZERO extra work!
	if err := r2.Recover(t.Context()); err != nil {
		t.Fatalf("2nd Recover failed: %v", err)
	}
	status, body, replayed, err := r2.Execute(platform.WithTrace(t.Context(), "tr-replay"), "acme", "ord-new-id", "idem-crash", "h1", nil)
	if err != nil || status != 201 || !replayed || len(body) == 0 {
		t.Fatalf("expected post-recovery idempotency replay 201, got status=%d replayed=%v err=%v", status, replayed, err)
	}
	if world.Provider.Count("authorize", "") != 1 {
		t.Fatalf("replay triggered second authorize: %d", world.Provider.Count("authorize", ""))
	}

	// 4. Seed a saga that crashed MID-COMPENSATION (shipment already canceled, authorize & reserve still pending undo) for tenant globex!
	midComp := Record{
		ID:               "ord-mid-undo",
		RunnerName:       "order",
		Tenant:           "globex",
		TraceID:          "tr-mid-undo",
		Status:           StatusCompensating,
		Deadline:         world.Clock.Now().Add(time.Second),
		CompletedOrder:   []string{"reserve", "authorize", "shipment"},
		CompletedSteps:   map[string]bool{"reserve": true, "authorize": true, "shipment": true},
		CompensatedSteps: map[string]bool{"shipment": true},
		Data: map[string]json.RawMessage{
			"resId":   json.RawMessage(`"res-mid"`),
			"authId":  json.RawMessage(`"auth-mid"`),
			"labelId": json.RawMessage(`"lbl-mid"`),
		},
		FailureKind: "unavailable",
	}
	_ = world.Store.Transaction(t.Context(), func(rawTx platform.Tx) error {
		_, err := platform.Scoped(rawTx, "globex").Put(defaultSagaTable, midComp.ID, midComp, platform.Absent)
		return err
	})
	if err := r2.Recover(t.Context()); err != nil {
		t.Fatalf("mid-compensation Recover failed: %v", err)
	}
	if world.Carrier.Count("cancel", "lbl-mid") != 0 {
		t.Fatalf("already-compensated shipment must NOT cancel twice, got %d", world.Carrier.Count("cancel", "lbl-mid"))
	}
	if world.Provider.Count("void", "auth-mid") != 1 || world.Inventory.Count("release", "res-mid") != 1 {
		t.Fatalf("expected void=1 release=1 on mid-undo recovery, got void=%d release=%d",
			world.Provider.Count("void", "auth-mid"), world.Inventory.Count("release", "res-mid"))
	}
}

func TestSagaConcurrentIdempotencyAndMismatch(t *testing.T) {
	world := memory.NewWorld()
	deps := world.Dependencies()

	var authCalls atomic.Int32
	runner, err := NewRunner(deps, Config{Name: "idem_saga", Budget: 5 * time.Second}, []Step{
		{
			Name: "auth",
			Do: func(ctx context.Context, st *State) error {
				n := authCalls.Add(1)
				return st.Set("n", n)
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st, _, _, err := runner.Execute(platform.WithTrace(t.Context(), "tr-c"), "acme", "s-1", "k-same", "hash-A", nil)
			if err != nil || st != 201 {
				t.Errorf("expected 201, got st=%d err=%v", st, err)
			}
		}()
	}
	wg.Wait()
	if authCalls.Load() != 1 {
		t.Fatalf("expected 1 execution across 8 concurrent requests, got %d", authCalls.Load())
	}

	// Same key + different body hash -> 422 ErrPayloadMismatch
	_, _, _, err = runner.Execute(platform.WithTrace(t.Context(), "tr-d"), "acme", "s-2", "k-same", "hash-B", nil)
	if !errors.Is(err, idempotency.ErrPayloadMismatch) {
		t.Fatalf("expected ErrPayloadMismatch, got %v", err)
	}

	// Different tenant with same key -> isolated!
	st, _, replayed, err := runner.Execute(platform.WithTrace(t.Context(), "tr-g"), "globex", "s-1", "k-same", "hash-B", nil)
	if err != nil || st != 201 || replayed {
		t.Fatalf("expected isolated globex execution, got st=%d replayed=%v err=%v", st, replayed, err)
	}
}
