---
name: resilience-and-degradation
description: Recipes for downstream timeouts, exponential backoff with jitter via Clock.Sleep, circuit breakers (503 fast-fail + half-open probe), and graceful degradation (optional vs required services).
---

# Downstream Resilience & Graceful Degradation (Rules 11–15, 23)

References: `arms/a/harness/KIT-API.md`, `arms/a/harness/examples/capture/capture.go`, `arms/a/harness/examples/patterns/patterns.go`

## Timeout + Retry + Circuit Breaker (Rules 11–14, 23)
- Construct `breaker := resilience.NewBreaker(deps.Clock, threshold, cooldown)` and `retry := resilience.NewRetry(deps.Clock, breaker, attempts)` **ONCE in `NewService(deps)`**, NEVER inside `HandleFunc` (enforced by `rulecheck [R14]`).
- Wrap downstream calls with `retry.Do(ctx, func(callCtx context.Context) error { ... })`:
  - Each attempt gets `context.WithTimeout(ctx, AttemptTimeout)` (Rule 11).
  - Retries **only** `platform.ErrUnavailable`, `platform.ErrTimeout`, and per-attempt `context.DeadlineExceeded`; **never** retries `platform.ErrRejected` or `context.Canceled` (Rule 12).
  - Backoff strictly increases each attempt with jitter via `deps.Clock.Sleep` — never `time.Sleep` (Rules 13, 23).
  - When open, `breaker` returns `resilience.ErrCircuitOpen` with 0 downstream calls -> `httpkit.WriteError` writes **503** (Rule 14). After `cooldown` on `deps.Clock`, one half-open probe tests recovery.

## Graceful Degradation (Rule 15)
- **Required downstream** (e.g. `Catalogue.Price`, `Catalogue.Tax`): wrap with timeout/retry; on error, fail with `httpkit.WriteError(w, err)` (**503** on unavailable/timeout/deadline).
- **Optional downstream** (e.g. `Catalogue.Recommendations`): wrap with a short `context.WithTimeout`; on any error, do NOT fail the request — return **200** with empty slice and `"degraded": true` (and record `"degraded": true` in the log line).
