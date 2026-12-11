package resilience

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
)

func TestRetryBackoffAndNeverRetriesRejected(t *testing.T) {
	clock := memory.NewClock()
	policy := RetryPolicy{
		Attempts:       5,
		BaseDelay:      50 * time.Millisecond,
		MaxDelay:       100 * time.Millisecond,
		AttemptTimeout: time.Second,
		Clock:          clock,
	}

	calls := 0
	err := policy.Do(t.Context(), func(ctx context.Context) error {
		calls++
		if _, ok := ctx.Deadline(); !ok {
			t.Error("expected attempt context to carry a deadline")
		}
		if calls < 5 {
			return platform.ErrUnavailable
		}
		return nil
	})
	if err != nil || calls != 5 || len(clock.Sleeps) != 4 {
		t.Fatalf("err=%v calls=%d sleeps=%v", err, calls, clock.Sleeps)
	}
	for i := 1; i < len(clock.Sleeps); i++ {
		if clock.Sleeps[i] <= clock.Sleeps[i-1] {
			t.Fatalf("expected strictly increasing waits even at maxDelay cap, got sleeps=%v", clock.Sleeps)
		}
	}

	rejectedCalls := 0
	err = policy.Do(t.Context(), func(_ context.Context) error {
		rejectedCalls++
		return platform.ErrRejected
	})
	if !errors.Is(err, platform.ErrRejected) || rejectedCalls != 1 {
		t.Fatalf("ErrRejected must not retry: err=%v calls=%d", err, rejectedCalls)
	}
}

func TestDeadlineExceededRetriesAndTripsBreaker(t *testing.T) {
	clock := memory.NewClock()
	breaker := NewBreaker(clock, 2, 10*time.Second)
	policy := NewRetry(clock, breaker, 3)

	calls := 0
	err := policy.Do(t.Context(), func(context.Context) error {
		calls++
		return context.DeadlineExceeded
	})
	// Attempts 1 and 2 hit DeadlineExceeded (converted to ErrTimeout -> trips breaker at threshold 2);
	// Attempt 3 hits open circuit fast-fail without calling downstream!
	if !errors.Is(err, ErrCircuitOpen) || calls != 2 {
		t.Fatalf("expected ErrCircuitOpen after 2 timeout calls, got err=%v calls=%d", err, calls)
	}
}

func TestBreakerOpensFailsFastAndHalfOpenRecovers(t *testing.T) {
	clock := memory.NewClock()
	breaker := NewBreaker(clock, 2, 10*time.Second)

	for i := 0; i < 2; i++ {
		if err := breaker.Execute(t.Context(), func(context.Context) error { return platform.ErrUnavailable }); !errors.Is(err, platform.ErrUnavailable) {
			t.Fatalf("call %d: got %v", i, err)
		}
	}

	downstreamCalls := 0
	err := breaker.Execute(t.Context(), func(context.Context) error {
		downstreamCalls++
		return nil
	})
	if !errors.Is(err, ErrCircuitOpen) || downstreamCalls != 0 {
		t.Fatalf("expected fast-fail ErrCircuitOpen, got err=%v calls=%d", err, downstreamCalls)
	}

	// Half-open panic must not wedge probeInFlight forever.
	clock.Advance(10 * time.Second)
	func() {
		defer func() { _ = recover() }()
		_ = breaker.Execute(t.Context(), func(context.Context) error {
			panic("boom")
		})
	}()

	// After another cooldown, a healthy probe succeeds and closes the breaker.
	clock.Advance(10 * time.Second)
	err = breaker.Execute(t.Context(), func(context.Context) error {
		downstreamCalls++
		return nil
	})
	if err != nil || downstreamCalls != 1 {
		t.Fatalf("expected half-open probe to succeed and close breaker: err=%v calls=%d", err, downstreamCalls)
	}
}

func TestRetryPolicyNilClockDoesNotPanic(t *testing.T) {
	policy := RetryPolicy{Attempts: 3}
	err := policy.Do(t.Context(), func(context.Context) error {
		return platform.ErrUnavailable
	})
	if !errors.Is(err, platform.ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable without panic, got %v", err)
	}
}
