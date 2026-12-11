package idempotency

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
)

func TestIdempotencyConcurrentReplayAndPayloadMismatch(t *testing.T) {
	world := memory.NewWorld()
	var effects atomic.Int32
	hash1 := HashBody([]byte(`{"amount":9007199254740993,"currency":"EUR"}`))
	hash1Reordered := HashBody([]byte(`{"currency":"EUR","amount":9007199254740993}`))
	hash1DiffInt := HashBody([]byte(`{"amount":9007199254740992,"currency":"EUR"}`))
	if hash1 != hash1Reordered {
		t.Fatal("expected canonical JSON hashes to match")
	}
	if hash1 == hash1DiffInt {
		t.Fatal("expected UseNumber to distinguish int64 values > 2^53")
	}

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			status, body, _, err := Run(t.Context(), world.Store, "acme", "capture:p1", "k1", hash1, func(tx platform.Tx) (int, any, error) {
				n := effects.Add(1)
				return 201, map[string]int32{"seq": n}, nil
			})
			if err != nil || status != 201 || string(body) != `{"seq":1}` {
				t.Errorf("unexpected result: status=%d body=%s err=%v", status, body, err)
			}
		}()
	}
	wg.Wait()
	if effects.Load() != 1 {
		t.Fatalf("expected 1 effect, got %d", effects.Load())
	}

	// Same key, different payload -> 422 ErrPayloadMismatch
	hash2 := HashBody([]byte(`{"amount":200,"currency":"EUR"}`))
	_, _, _, err := Run(t.Context(), world.Store, "acme", "capture:p1", "k1", hash2, func(tx platform.Tx) (int, any, error) {
		return 201, map[string]int{"seq": 2}, nil
	})
	if !errors.Is(err, ErrPayloadMismatch) {
		t.Fatalf("expected ErrPayloadMismatch, got %v", err)
	}

	// Different tenant with same scope and key -> isolated!
	status, _, replayed, err := Run(t.Context(), world.Store, "globex", "capture:p1", "k1", hash2, func(tx platform.Tx) (int, any, error) {
		return 201, map[string]string{"tenant": "globex"}, nil
	})
	if err != nil || status != 201 || replayed {
		t.Fatalf("expected isolated tenant execution, got status=%d replayed=%v err=%v", status, replayed, err)
	}
}

func TestEmptyKeyRunsNormallyWithoutCollision(t *testing.T) {
	world := memory.NewWorld()
	var calls atomic.Int32
	for i := 0; i < 2; i++ {
		h := HashBody([]byte(`{"n":` + string(rune('1'+i)) + `}`))
		status, _, replayed, err := Run(t.Context(), world.Store, "acme", "orders.create", "", h, func(tx platform.Tx) (int, any, error) {
			return 201, map[string]int32{"n": calls.Add(1)}, nil
		})
		if err != nil || status != 201 || replayed {
			t.Fatalf("call %d without Idempotency-Key should execute independently: status=%d replayed=%v err=%v", i, status, replayed, err)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("expected 2 independent executions without key, got %d", calls.Load())
	}
}
