---
name: rate-limit-and-backpressure
description: Recipes for per-(tenant, apiKey) rate limiting (429 + Retry-After) and bounded background worker pools (429/503 when full, clean Service.Stop draining).
---

# Rate Limiting & Backpressure (Rules 4, 16, 17, 23)

References: `arms/a/harness/KIT-API.md`, `arms/a/harness/examples/patterns/patterns.go`

## Per-Partner Rate Limiting (Rules 4, 16, 23)
- Construct `limiter := ratelimit.New(deps.Clock, limit, window)` **ONCE in `NewService(deps)`**, NEVER inside `HandleFunc` (enforced by `rulecheck [R16]`).
- After `RequireAuth` / `RequireRole`, check with `AllowCaller(caller)` (automatically scoped by `(caller.Tenant, caller.APIKey)` with `UserID` fallback):
  ```go
  if allowed, retryAfter := limiter.AllowCaller(caller); !allowed {
      w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
      platform.WriteError(w, http.StatusTooManyRequests, "rate limit exceeded")
      httpkit.LogOutcome(ctx, deps.Logger, eventName, caller.Tenant, http.StatusTooManyRequests, nil)
      return
  }
  ```
- Keys are isolated by `(tenant, apiKey)` — never global. Refills strictly via `deps.Clock.Now()`.

## Bounded Backpressure Pool (Rule 17)
- Never spawn unbounded `go func()` per HTTP request.
- Construct `pool := backpressure.New[Job](capacity, workers, handle)` **ONCE in `NewService(deps)`** and wire `Stop: pool.Stop` on `platform.Service` (enforced by `rulecheck [R17]`).
- Enqueue with `if err := pool.Submit(job); err != nil` -> `httpkit.WriteError(w, err)` returns **503** (or write `429`) immediately when full.
- Propagate trace into background job context: `jobCtx := platform.WithTrace(context.Background(), platform.TraceID(ctx))`.
- `pool.Stop()` stops accepting new jobs and blocks until every accepted job finishes — zero accepted work lost.
