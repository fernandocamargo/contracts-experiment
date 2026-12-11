package factory

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
)

func runtimeOf(world *memory.World) *Runtime { return New(world.Dependencies()) }

func TestOnceRunsTheWorkOnceUnderConcurrency(test *testing.T) {
	world := memory.NewWorld()
	runtime := runtimeOf(world)
	var effects atomic.Int32
	var group sync.WaitGroup
	statuses := make([]int, 20)
	for index := range statuses {
		group.Add(1)
		go func() {
			defer group.Done()
			status, _, err := runtime.Once(context.Background(), "acme", "capture", "key-1", "same", func(platform.Tx) (int, any, error) {
				effects.Add(1)
				return http.StatusCreated, map[string]string{"id": "p1"}, nil
			})
			if err != nil {
				test.Error(err)
			}
			statuses[index] = status
		}()
	}
	group.Wait()
	if effects.Load() != 1 {
		test.Fatalf("the work ran %d times", effects.Load())
	}
	for _, status := range statuses {
		if status != http.StatusCreated {
			test.Fatalf("a repeat answered %d", status)
		}
	}
}

func TestOnceRefusesTheSameKeyForADifferentRequestAndIsolatesTenants(test *testing.T) {
	world := memory.NewWorld()
	runtime := runtimeOf(world)
	work := func(platform.Tx) (int, any, error) { return http.StatusCreated, "ok", nil }
	if _, _, err := runtime.Once(context.Background(), "acme", "capture", "k", "a", work); err != nil {
		test.Fatal(err)
	}
	if _, _, err := runtime.Once(context.Background(), "acme", "capture", "k", "b", work); !errors.Is(err, ErrDifferentRequest) {
		test.Fatalf("want 422, got %v", err)
	}
	if _, _, err := runtime.Once(context.Background(), "globex", "capture", "k", "b", work); err != nil {
		test.Fatalf("another tenant's same key must be free: %v", err)
	}
}

func TestCallRetriesTransientFailuresWithGrowingWaitsThenOpensTheBreaker(test *testing.T) {
	world := memory.NewWorld()
	runtime := runtimeOf(world)
	policy := Policy{Dependency: "carrier", Attempts: 4, Base: 100 * time.Millisecond, Max: time.Second, Failures: 4, Cooldown: 30 * time.Second}
	calls := 0
	_, err := Call(context.Background(), runtime, policy, nil, func(context.Context) (string, error) { calls++; return "", platform.ErrUnavailable })
	if !errors.Is(err, platform.ErrUnavailable) || calls != 4 {
		test.Fatalf("calls %d, err %v", calls, err)
	}
	sleeps := world.Clock.Sleeps
	if len(sleeps) != 3 {
		test.Fatalf("want 3 waits, got %v", sleeps)
	}
	for index := 1; index < len(sleeps); index++ {
		if sleeps[index] <= sleeps[index-1]/2 || sleeps[index] < policy.Base<<uint(index) {
			test.Fatalf("waits do not grow: %v", sleeps)
		}
	}
	if !runtime.Breaker("carrier", 4, policy.Cooldown).Open() {
		test.Fatal("the breaker should be open after 4 failures")
	}
	calls = 0
	if _, err := Call(context.Background(), runtime, policy, nil, func(context.Context) (string, error) { calls++; return "ok", nil }); !errors.Is(err, ErrBreakerOpen) || calls != 0 {
		test.Fatalf("an open breaker must fail at once: calls %d, err %v", calls, err)
	}
	world.Clock.Advance(31 * time.Second)
	if result, err := Call(context.Background(), runtime, policy, nil, func(context.Context) (string, error) { return "ok", nil }); err != nil || result != "ok" {
		test.Fatalf("the trial after the cooldown must pass: %v", err)
	}
	if runtime.Breaker("carrier", 4, policy.Cooldown).Open() {
		test.Fatal("a good trial must close the breaker")
	}
}

func TestCallNeverRetriesARejection(test *testing.T) {
	runtime := runtimeOf(memory.NewWorld())
	calls := 0
	_, err := Call(context.Background(), runtime, Policy{Dependency: "provider", Attempts: 5, Base: time.Millisecond, Failures: 3}, nil,
		func(context.Context) (int, error) { calls++; return 0, platform.ErrRejected })
	if !errors.Is(err, platform.ErrRejected) || calls != 1 {
		test.Fatalf("calls %d, err %v", calls, err)
	}
	if status, _ := Answer(err); status != http.StatusUnprocessableEntity {
		test.Fatalf("a rejection answers %d", status)
	}
}

func TestLimiterIsPerCallerAndRefills(test *testing.T) {
	world := memory.NewWorld()
	runtime := runtimeOf(world)
	limiter := runtime.Limiter("quotes", 1, 2)
	one, two := world.Tokens["key-partner-1"], world.Tokens["key-partner-2"]
	for index := 0; index < 2; index++ {
		if err := limiter.Allow(one); err != nil {
			test.Fatal(err)
		}
	}
	var retry RetryAfter
	if err := limiter.Allow(one); !errors.As(err, &retry) || retry.Seconds < 1 {
		test.Fatalf("want a 429 with Retry-After, got %v", err)
	}
	if err := limiter.Allow(two); err != nil {
		test.Fatalf("another key has its own allowance: %v", err)
	}
	world.Clock.Advance(time.Second)
	if err := limiter.Allow(one); err != nil {
		test.Fatalf("the bucket must refill: %v", err)
	}
}

func TestWorkersRefuseWhenFullAndLoseNothingAccepted(test *testing.T) {
	release := make(chan struct{})
	var done atomic.Int32
	workers := NewWorkers(3, 1, func(context.Context, int) error { <-release; done.Add(1); return nil })
	accepted, refused := 0, 0
	for index := 0; index < 20; index++ {
		if err := workers.Submit(index); err == nil {
			accepted++
		} else if errors.Is(err, ErrFull) {
			refused++
		}
	}
	close(release)
	workers.Stop()
	if refused == 0 || int(done.Load()) != accepted {
		test.Fatalf("accepted %d, done %d, refused %d", accepted, done.Load(), refused)
	}
}
