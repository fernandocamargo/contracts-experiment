// Package resilience provides a Clock-driven circuit breaker and exponential-backoff retry policy
// aligned with Rules 11, 12, 13, 14, and 23 of checkout/TEAM-RULES.md.
package resilience

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/httpkit"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

// ErrCircuitOpen aliases httpkit.ErrCircuitOpen so httpkit.WriteError maps it to 503.
var ErrCircuitOpen = httpkit.ErrCircuitOpen

// IsTransient reports whether err may succeed on retry (Rule 12).
// platform.ErrRejected and context.Canceled are never transient.
func IsTransient(err error) bool {
	return errors.Is(err, platform.ErrUnavailable) ||
		errors.Is(err, platform.ErrTimeout) ||
		errors.Is(err, context.DeadlineExceeded)
}

type state int

const (
	stateClosed state = iota
	stateOpen
	stateHalfOpen
)

// Breaker is a thread-safe three-state circuit breaker driven by platform.Clock (Rules 14, 23).
type Breaker struct {
	mu            sync.Mutex
	clock         platform.Clock
	threshold     int
	cooldown      time.Duration
	state         state
	failures      int
	openedAt      time.Time
	probeInFlight bool
}

// NewBreaker constructs a Breaker that opens after threshold consecutive transient failures
// and allows a single half-open probe after cooldown.
func NewBreaker(clock platform.Clock, threshold int, cooldown time.Duration) *Breaker {
	if threshold < 1 {
		threshold = 3
	}
	if cooldown <= 0 {
		cooldown = 30 * time.Second
	}
	return &Breaker{
		clock:     clock,
		threshold: threshold,
		cooldown:  cooldown,
		state:     stateClosed,
	}
}

// Execute runs fn if the circuit permits it, updating breaker state on completion.
// A panic inside fn safely releases any half-open probe lock before re-panicking.
func (b *Breaker) Execute(ctx context.Context, fn func(context.Context) error) error {
	if err := b.before(); err != nil {
		return err
	}
	completed := false
	defer func() {
		if !completed {
			b.after(platform.ErrUnavailable)
		}
	}()
	err := fn(ctx)
	completed = true
	b.after(err)
	return err
}

func (b *Breaker) before() error {
	b.mu.Lock()
	defer b.mu.Unlock()

	switch b.state {
	case stateClosed:
		return nil
	case stateOpen:
		if b.clock != nil && b.clock.Now().Sub(b.openedAt) < b.cooldown {
			return ErrCircuitOpen
		}
		b.state = stateHalfOpen
		b.probeInFlight = true
		return nil
	case stateHalfOpen:
		if b.probeInFlight {
			return ErrCircuitOpen
		}
		b.probeInFlight = true
		return nil
	default:
		return nil
	}
}

func (b *Breaker) after(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if err == nil {
		b.state = stateClosed
		b.failures = 0
		b.probeInFlight = false
		return
	}
	if !IsTransient(err) {
		// Business rejection (e.g. ErrRejected) or caller cancellation means the downstream
		// did not fail transiently; release half-open probe without reopening on rejection.
		if b.state == stateHalfOpen {
			if errors.Is(err, context.Canceled) {
				b.probeInFlight = false
			} else {
				b.state = stateClosed
				b.failures = 0
				b.probeInFlight = false
			}
		}
		return
	}
	b.failures++
	if b.state == stateHalfOpen || b.failures >= b.threshold {
		b.state = stateOpen
		if b.clock != nil {
			b.openedAt = b.clock.Now()
		}
		b.probeInFlight = false
	}
}

// RetryPolicy configures bounded retries with per-attempt timeout and exponential backoff with jitter.
type RetryPolicy struct {
	Attempts       int
	BaseDelay      time.Duration
	MaxDelay       time.Duration
	AttemptTimeout time.Duration
	Clock          platform.Clock
	Breaker        *Breaker
}

// NewRetry constructs a RetryPolicy with required Clock and sensible defaults (50ms base, 1s max, 2s timeout).
// Prefer this constructor over a raw struct literal so Clock and Breaker are never omitted.
func NewRetry(clock platform.Clock, breaker *Breaker, attempts int) RetryPolicy {
	if attempts < 1 {
		attempts = 3
	}
	return RetryPolicy{
		Attempts:       attempts,
		BaseDelay:      50 * time.Millisecond,
		MaxDelay:       time.Second,
		AttemptTimeout: 2 * time.Second,
		Clock:          clock,
		Breaker:        breaker,
	}
}

var jitterSeq atomic.Uint64

// Do invokes fn up to p.Attempts times, retrying only transient errors via p.Clock.Sleep (Rules 11–14, 23).
func (p RetryPolicy) Do(ctx context.Context, fn func(context.Context) error) error {
	attempts := p.Attempts
	if attempts < 1 {
		attempts = 1
	}
	base := p.BaseDelay
	if base <= 0 {
		base = 50 * time.Millisecond
	}
	maxDelay := p.MaxDelay
	if maxDelay <= 0 {
		maxDelay = 2 * time.Second
	}
	timeout := p.AttemptTimeout
	if timeout <= 0 {
		timeout = 2 * time.Second
	}

	var lastErr error
	var prevDelay time.Duration
	for attempt := 1; attempt <= attempts; attempt++ {
		attemptCtx, cancel := context.WithTimeout(ctx, timeout)
		var err error
		if p.Breaker != nil {
			err = p.Breaker.Execute(attemptCtx, func(c context.Context) error {
				callErr := fn(c)
				if callErr != nil && ctx.Err() == nil && errors.Is(callErr, context.DeadlineExceeded) {
					return platform.ErrTimeout
				}
				return callErr
			})
		} else {
			err = fn(attemptCtx)
			if err != nil && ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
				err = platform.ErrTimeout
			}
		}
		cancel()

		if err == nil {
			return nil
		}
		lastErr = err
		if !IsTransient(err) || attempt == attempts || p.Clock == nil {
			return err
		}

		delay := backoffDelay(base, maxDelay, attempt, prevDelay)
		prevDelay = delay
		if sleepErr := p.Clock.Sleep(ctx, delay); sleepErr != nil {
			return sleepErr
		}
	}
	return lastErr
}

// backoffDelay returns base * 2^(attempt-1) + bounded positive jitter (1%..25%), strictly
// non-decreasing across attempts while introducing jitter across calls and retries.
func backoffDelay(base, maxDelay time.Duration, attempt int, prevDelay time.Duration) time.Duration {
	shift := attempt - 1
	if shift > 10 {
		shift = 10
	}
	delay := base << shift
	if delay > maxDelay {
		delay = maxDelay
	}
	pct := time.Duration(1 + (jitterSeq.Add(1)*7)%25)
	jitter := (delay * pct) / 100
	if jitter == 0 {
		jitter = time.Millisecond
	}
	total := delay + jitter
	if prevDelay > 0 && total <= prevDelay {
		// Keep waits strictly increasing even after hitting maxDelay.
		step := time.Duration(1+(jitterSeq.Add(1)%5)) * time.Millisecond
		total = prevDelay + step
	}
	return total
}
