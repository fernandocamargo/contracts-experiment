# Way A Kit API Quick Reference (Exact Imports & Signatures)

Import prefix: `github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/...`
Platform import: `github.com/fernandocamargo/contracts-experiment/checkout/platform`

## `kit/httpkit` (AuthN 401, AuthZ 403, Trace, JSON, If-Match, Safe Errors, Logs)
```go
ctx := httpkit.EnsureTrace(w, r, deps.Clock)
caller, ok := httpkit.RequireAuth(ctx, w, r, deps.Tokens, deps.Logger, eventName) // 401 + log
if !httpkit.RequireRole(ctx, w, caller, deps.Logger, eventName, "customer", "support") { return } // 403 + log
raw, err := httpkit.ReadJSON(r, &req)               // 400 FieldError on invalid/empty/oversized JSON
expected, err := httpkit.ParseIfMatch(r)            // int64 version from If-Match (supports W/"N", "N")
status := httpkit.WriteError(w, err)                // FieldError->400, NotFound->404, Conflict->412, Mismatch/Rejected->422, Unavailable/Timeout/Deadline/CircuitOpen/Overloaded->503, else->500
httpkit.WriteRawJSON(w, status, rawBytes)           // writes raw JSON response (after idempotency.Run)
httpkit.LogOutcome(ctx, deps.Logger, eventName, caller.Tenant, status, extraMap) // strips tokens/cards/secrets
```

## `kit/idempotency` (Rule 9: Concurrency-Safe Replay + 422 Mismatch + Tenant Isolation)
```go
bodyHash := idempotency.HashBody(raw)
key := strings.TrimSpace(r.Header.Get("Idempotency-Key")) // empty key runs work once without storing a key
status, body, replayed, err := idempotency.Run(ctx, deps.Store, caller.Tenant, scope, key, bodyHash,
    func(tx platform.Tx) (int, any, error) {
        // tx is ALREADY wrapped in platform.Scoped(rawTx, caller.Tenant).
        // Return (http.StatusCreated, respStruct, nil) or (0, nil, err).
    },
)
```

## `kit/resilience` (Rules 11–14, 23: Timeout, Retry+Jitter, Circuit Breaker)
```go
// Construct ONCE in NewService(deps), NEVER inside HandleFunc!
breaker := resilience.NewBreaker(deps.Clock, 3, 30*time.Second)
retry := resilience.NewRetry(deps.Clock, breaker, 3) // 50ms base, 1s max, 2s attempt timeout
err := retry.Do(ctx, func(callCtx context.Context) error {
    var callErr error
    receipt, callErr = deps.Provider.Capture(callCtx, id, amount)
    return callErr
})
// Retries ONLY ErrUnavailable, ErrTimeout, and per-attempt DeadlineExceeded; NEVER ErrRejected.
```

## `kit/ratelimit` (Rules 4, 16, 23: Per-Tenant Per-Key Token Bucket)
```go
// Construct ONCE in NewService(deps), NEVER inside HandleFunc!
limiter := ratelimit.New(deps.Clock, limit, time.Minute)
if allowed, retryAfter := limiter.AllowCaller(caller); !allowed {
    w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
    platform.WriteError(w, http.StatusTooManyRequests, "rate limit exceeded")
    httpkit.LogOutcome(ctx, deps.Logger, eventName, caller.Tenant, http.StatusTooManyRequests, nil)
    return
}
```

## `kit/backpressure` (Rule 17: Bounded Worker Pool + Clean Drain)
```go
// Construct ONCE in NewService(deps), NEVER inside HandleFunc! Wire Service.Stop: pool.Stop.
pool := backpressure.New[Job](capacity, workers, func(job Job) { /* handle */ })
if err := pool.Submit(job); err != nil { /* httpkit.WriteError(w, err) -> 503 */ }
```

## `kit/consumer` (Rules 10, 18, 19, 21, 22: Dedup by Sender Event ID, DLQ, Ordered Read Models)
```go
var evt MyEvent
if err := json.Unmarshal(msg.Body, &evt); err != nil {
    return consumer.DeadLetter(ctx, deps, "consumer_name", msg, "malformed json")
}
// Pass the sender's event ID from the decoded payload (NEVER msg.ID) so resent new messages deduplicate (Rule 10).
err := consumer.ProcessOnce(ctx, deps, "consumer_name", msg, evt.EventID, 3,
    func(err error) bool { return errors.Is(err, errPoison) }, // nil if only maxAttempts DLQ
    func(ctx context.Context, tx platform.Tx) error {         // tx is ALREADY tenant-scoped
        _, err := consumer.ApplyOrdered(tx, "view_table", key, evt.Seq, func(cur json.RawMessage) (any, error) {
            return nextView, nil
        })
        return err
    },
)
// Querying ordered views inside a tenant-scoped tx:
version, err := consumer.ReadOrdered(tx, "view_table", key, &dst)
items, err := consumer.ScanOrdered[MyView](tx, "view_table", prefix)
```

## `kit/saga` (Rules 24–28: Parallel DAG, Reverse Undo, Single Deadline, Crash Recovery)
```go
// Construct ONCE in NewService(deps), NEVER inside HandleFunc! Wire Service.Recover: runner.Recover.
steps := []saga.Step{
    {Name: "price", Do: func(ctx context.Context, st *saga.State) error { /* parallel root (After: nil) */ }},
    {Name: "reserve", After: []string{"price", "tax", "fraud"},
        Do: func(ctx context.Context, st *saga.State) error {
            // Use ctx directly or saga.Retry (NEVER context.WithTimeout inside a saga step!)
            err := saga.Retry(ctx, deps.Clock, invBreaker, 3, func(c context.Context) error { ... })
            _ = st.Set("reservation", res) // durably persisted after step commits
            return err
        },
        Undo: func(ctx context.Context, st *saga.State) error {
            var res platform.Reservation
            if err := st.Get("reservation", &res); err != nil { return nil }
            return deps.Inventory.Release(ctx, res.ID)
        },
    },
}
runner, err := saga.NewRunner(deps, saga.Config{
    Name: "place_order", Budget: 10 * time.Second, ResultStatus: http.StatusCreated,
    BuildResult: func(tx platform.Tx, st *saga.State) (int, any, error) {
        // tx is already tenant-scoped; save order + tx.Publish outbox here!
        return http.StatusCreated, order, nil
    },
}, steps)
// Inside handler (handles Idempotency-Key + 422 mismatch + concurrency; do NOT nest inside idempotency.Run):
status, body, _, err := runner.Execute(ctx, caller.Tenant, orderID, idemKey, bodyHash, map[string]any{"input": req})
httpkit.WriteRawJSON(w, status, body)
// On platform.Service: return platform.Service{HTTP: mux, Recover: runner.Recover}
```

## Extra Concerns (HMAC Webhooks & Scheduled Expiry)
- **Signed partner webhooks:** sign payload bytes with `crypto/hmac` + `crypto/sha256`, retry via `resilience.NewRetry`, log delivery inside `Store.Transaction`.
- **Scheduled expiry:** compare timestamps against `deps.Clock.Now()` (never `time.Now()` or `time.NewTicker`); lock rows before expiring inside `Store.Transaction`.
