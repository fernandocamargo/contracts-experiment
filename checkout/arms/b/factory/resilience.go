package factory

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"sync"
	"time"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

// ---- Circuit breaker (rule 14) --------------------------------------------------------------------------------

// ErrBreakerOpen means the breaker is open, so the call fails at once.
var ErrBreakerOpen = errors.New("circuit breaker open")

// Breaker opens after Failures failures in a row, fails at once while open, and lets one trial call through after
// Cooldown. A trial that succeeds closes it; a trial that fails opens it again.
type Breaker struct {
	Failures int
	Cooldown time.Duration
	clock    platform.Clock
	mutex    sync.Mutex
	failed   int
	openedAt time.Time
	open     bool
	trial    bool
}

// Breaker returns the service-wide breaker of a dependency, made on first use.
func (runtime *Runtime) Breaker(dependency string, failures int, cooldown time.Duration) *Breaker {
	runtime.mutex.Lock()
	defer runtime.mutex.Unlock()
	if runtime.breakers[dependency] == nil {
		runtime.breakers[dependency] = &Breaker{Failures: failures, Cooldown: cooldown, clock: runtime.Deps.Clock}
	}
	return runtime.breakers[dependency]
}

func (breaker *Breaker) enter() error {
	breaker.mutex.Lock()
	defer breaker.mutex.Unlock()
	if !breaker.open {
		return nil
	}
	if breaker.trial || breaker.clock.Now().Sub(breaker.openedAt) < breaker.Cooldown {
		return ErrBreakerOpen
	}
	breaker.trial = true
	return nil
}

func (breaker *Breaker) leave(err error, counts bool) {
	breaker.mutex.Lock()
	defer breaker.mutex.Unlock()
	wasTrial := breaker.trial
	breaker.trial = false
	if err == nil || !counts {
		// The service answered (a success, or a refusal that is not its fault): it is up, so the breaker closes.
		breaker.failed, breaker.open = 0, false
		return
	}
	breaker.failed++
	if wasTrial || breaker.failed >= breaker.Failures {
		breaker.open, breaker.openedAt = true, breaker.clock.Now()
	}
}

// Open reports whether the breaker is open now.
func (breaker *Breaker) Open() bool {
	breaker.mutex.Lock()
	defer breaker.mutex.Unlock()
	return breaker.open
}

// ---- Calls to other services (rules 11 to 14) -----------------------------------------------------------------

// Policy says how one dependency is called.
type Policy struct {
	Dependency string        // the breaker's name: one breaker per dependency, for the whole service
	Attempts   int           // attempts in total, 1 or more
	Base       time.Duration // the first wait; each later wait doubles, with jitter
	Max        time.Duration // the longest wait
	Timeout    time.Duration // each attempt's own limit, inside the caller's deadline
	Failures   int           // failures in a row that open the breaker
	Cooldown   time.Duration // how long the breaker stays open before a trial
}

// Transient decides which failures may be retried. The default retries ErrUnavailable and ErrTimeout only.
type Transient func(err error) bool

// DefaultTransient retries only failures that can pass (rule 12).
func DefaultTransient(err error) bool {
	return errors.Is(err, platform.ErrUnavailable) || errors.Is(err, platform.ErrTimeout)
}

// Call runs one call to another service with the policy: a timeout per attempt, retries with growing waits and
// jitter through the Clock, and the dependency's breaker. A failure that transient rejects is returned at once.
func Call[T any](ctx context.Context, runtime *Runtime, policy Policy, transient Transient, call func(context.Context) (T, error)) (T, error) {
	var zero T
	if transient == nil {
		transient = DefaultTransient
	}
	attempts := max(policy.Attempts, 1)
	breaker := runtime.Breaker(policy.Dependency, max(policy.Failures, 1), policy.Cooldown)
	deadline, bounded := sagaDeadline(ctx)
	var last error
	wait := policy.Base
	for attempt := 1; attempt <= attempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return zero, fmt.Errorf("%w: %w", platform.ErrTimeout, err)
		}
		// Inside a saga, each attempt gets the time that is left, never a new timeout (rule 26).
		limit := policy.Timeout
		if bounded {
			left := deadline.Sub(runtime.Deps.Clock.Now())
			if left <= 0 {
				return zero, errDeadline
			}
			if limit <= 0 || left < limit {
				limit = left
			}
		}
		if err := breaker.enter(); err != nil {
			return zero, err
		}
		attemptCtx := ctx
		cancel := func() {}
		if limit > 0 {
			attemptCtx, cancel = context.WithTimeout(ctx, limit)
		}
		result, err := call(attemptCtx)
		if err != nil && errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			err = fmt.Errorf("%w: %w", platform.ErrTimeout, err)
		}
		cancel()
		retryable := err != nil && transient(err)
		breaker.leave(err, retryable)
		if err == nil {
			return result, nil
		}
		last = err
		if !retryable || attempt == attempts {
			break
		}
		delay := wait
		if policy.Max > 0 && delay > policy.Max {
			delay = policy.Max
		}
		// Jitter: a random part of up to half the wait, so many callers do not retry in step.
		if delay > 0 {
			jitter, randomError := rand.Int(rand.Reader, big.NewInt(int64(delay)/2+1))
			// A random reader failure leaves the base wait in place.
			if randomError == nil {
				delay += time.Duration(jitter.Int64())
			}
		}
		if bounded && runtime.Deps.Clock.Now().Add(delay).After(deadline) {
			return zero, errDeadline
		}
		if err := runtime.Deps.Clock.Sleep(ctx, delay); err != nil {
			return zero, fmt.Errorf("%w: %w", platform.ErrTimeout, err)
		}
		wait *= 2
	}
	return zero, last
}

// Degrade runs an optional call: when it fails, the feature goes on without it (rule 15).
func Degrade[T any](ctx context.Context, runtime *Runtime, policy Policy, call func(context.Context) (T, error)) (T, bool) {
	result, err := Call(ctx, runtime, policy, nil, call)
	return result, err == nil
}
