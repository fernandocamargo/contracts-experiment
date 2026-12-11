// Package ratelimit provides a Clock-driven, per-tenant per-API-key token bucket limiter
// aligned with Rules 4, 16, and 23 of checkout/TEAM-RULES.md.
package ratelimit

import (
	"math"
	"sync"
	"time"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

type bucket struct {
	tokens float64
	last   time.Time
}

// Limiter enforces a token-bucket rate limit isolated by (tenant, apiKey).
type Limiter struct {
	mu      sync.Mutex
	clock   platform.Clock
	limit   float64
	rate    float64 // tokens per second
	buckets map[string]*bucket
}

// New constructs a Limiter allowing limit requests per window per (tenant, apiKey).
func New(clock platform.Clock, limit int, window time.Duration) *Limiter {
	if limit < 1 {
		limit = 1
	}
	if window <= 0 {
		window = time.Minute
	}
	return &Limiter{
		clock:   clock,
		limit:   float64(limit),
		rate:    float64(limit) / window.Seconds(),
		buckets: make(map[string]*bucket),
	}
}

// AllowCaller checks rate limits for caller, automatically scoped by (caller.Tenant, caller.APIKey).
// Falls back to caller.UserID if caller.APIKey is empty so two callers never collide.
func (l *Limiter) AllowCaller(caller platform.Identity) (allowed bool, retryAfterSeconds int) {
	keyID := caller.APIKey
	if keyID == "" {
		keyID = caller.UserID
	}
	return l.Allow(caller.Tenant, keyID)
}

// Allow checks whether (tenant, apiKey) has a token available.
// When denied, retryAfterSeconds is >= 1 for the HTTP Retry-After header (Rule 16).
func (l *Limiter) Allow(tenant string, apiKey string) (allowed bool, retryAfterSeconds int) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.clock.Now()
	key := tenant + "|" + apiKey
	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{tokens: l.limit, last: now}
		l.buckets[key] = b
	}

	elapsed := now.Sub(b.last).Seconds()
	if elapsed > 0 {
		b.tokens += elapsed * l.rate
		if b.tokens > l.limit {
			b.tokens = l.limit
		}
		b.last = now
	}

	if b.tokens >= 1.0 {
		b.tokens -= 1.0
		return true, 0
	}

	deficit := 1.0 - b.tokens
	waitSec := int(math.Ceil(deficit / l.rate))
	if waitSec < 1 {
		waitSec = 1
	}
	return false, waitSec
}
