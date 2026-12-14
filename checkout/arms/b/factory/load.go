package factory

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

// ---- Rate limits (rule 16) ------------------------------------------------------------------------------------

// RetryAfter is the 429 answer: the caller may try again after Seconds.
type RetryAfter struct{ Seconds int }

func (retry RetryAfter) Error() string {
	return fmt.Sprintf("too many requests; retry after %d seconds", retry.Seconds)
}

// Limiter is a token bucket per caller: Burst requests at once, refilled at Rate per second, on the Clock.
type Limiter struct {
	Rate    float64
	Burst   float64
	clock   platform.Clock
	mutex   sync.Mutex
	buckets map[string]*bucket
}

type bucket struct {
	tokens float64
	at     time.Time
}

// Limiter returns the service-wide limiter of a feature, made on first use.
func (runtime *Runtime) Limiter(feature string, rate float64, burst float64) *Limiter {
	runtime.mutex.Lock()
	defer runtime.mutex.Unlock()
	if runtime.limiters[feature] == nil {
		runtime.limiters[feature] = &Limiter{Rate: rate, Burst: burst, clock: runtime.Deps.Clock, buckets: map[string]*bucket{}}
	}
	return runtime.limiters[feature]
}

// Allow takes one token from the caller's bucket, or returns RetryAfter. The bucket is per tenant and per API key
// (or user, for callers without a key), so one caller never spends another's allowance (rules 4, 16).
func (limiter *Limiter) Allow(identity platform.Identity) error {
	key := identity.Tenant + "|" + identity.APIKey
	if identity.APIKey == "" {
		key = identity.Tenant + "|user:" + identity.UserID
	}
	limiter.mutex.Lock()
	defer limiter.mutex.Unlock()
	now := limiter.clock.Now()
	current := limiter.buckets[key]
	if current == nil {
		current = &bucket{tokens: limiter.Burst, at: now}
		limiter.buckets[key] = current
	}
	current.tokens = math.Min(limiter.Burst, current.tokens+now.Sub(current.at).Seconds()*limiter.Rate)
	current.at = now
	if current.tokens >= 1 {
		current.tokens--
		return nil
	}
	wait := (1 - current.tokens) / limiter.Rate
	return RetryAfter{Seconds: int(math.Ceil(wait))}
}

// ---- Bounded work (rule 17) -----------------------------------------------------------------------------------

// ErrFull means the buffer is full. The caller gets 503 and must send the item again. Nothing accepted is lost.
var ErrFull = Status{503, "the service is busy; send it again later"}

// Workers process items in the background, with a buffer of a fixed size. Submit never waits: a full buffer
// refuses the item at once. Stop waits until every accepted item is processed.
type Workers[T any] struct {
	items   chan T
	group   sync.WaitGroup
	once    sync.Once
	process func(context.Context, T) error
	mutex   sync.Mutex
	Errors  []error
}

// NewWorkers starts count workers with a buffer of capacity items.
func NewWorkers[T any](capacity int, count int, process func(context.Context, T) error) *Workers[T] {
	workers := &Workers[T]{items: make(chan T, capacity), process: process}
	for index := 0; index < max(count, 1); index++ {
		workers.group.Add(1)
		go func() {
			defer workers.group.Done()
			for item := range workers.items {
				if err := workers.process(context.Background(), item); err != nil {
					workers.mutex.Lock()
					workers.Errors = append(workers.Errors, err)
					workers.mutex.Unlock()
				}
			}
		}()
	}
	return workers
}

// Submit accepts an item, or refuses it with ErrFull.
func (workers *Workers[T]) Submit(item T) (err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("the workers are stopped")
		}
	}()
	select {
	case workers.items <- item:
		return nil
	default:
		return ErrFull
	}
}

// Stop processes every accepted item, then ends the workers.
func (workers *Workers[T]) Stop() {
	workers.once.Do(func() { close(workers.items) })
	workers.group.Wait()
}
