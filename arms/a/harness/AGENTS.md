# Checkout Service — Way A Agent Instructions

Work with your tools now: read the files you need, write the code and tests, and run `./arms/a/harness/scripts/check.sh`. Do not stop to describe a plan. Do not stop until `./arms/a/harness/scripts/check.sh` exits 0.

## Workflow (every feature)

1. Read `arms/a/harness/KIT-API.md` (exact helper signatures) and `checkout/TEAM-RULES.md` (28 rules).
2. Read the closest example in `arms/a/harness/examples/` (`capture`, `webhook`, `patterns`, or `ordersaga`).
3. Write the feature code AND `*_test.go` `-race` tests (happy path, validation, 401/403, cross-tenant 404, concurrency/time/failure/recovery rules) using `checkout/platform` and `arms/a/harness/kit/*`.
4. Run `./arms/a/harness/scripts/check.sh`. Fix every compiler, `go vet`, `rulecheck`, missing-test, and `-race` test failure. Repeat until exit 0.
5. **Conflicting specification (escape hatch):** If the specification directly conflicts with a rule in `checkout/TEAM-RULES.md` and cannot be satisfied without violating that rule, do not hack around the rule — write `CONFLICT.md` citing the rule (`Rxx`), the conflicting requirement, and the minimum change needed, then stop.

## Reusable Libraries & Reference Examples

Import base: `github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/...` (full signatures in `arms/a/harness/KIT-API.md`).

| Concern (TEAM-RULES.md) | Kit Helper | Reference Example |
|---|---|---|
| AuthN 401, AuthZ 403, Trace, Safe Errors, Logs (R1,2,20–22) | `kit/httpkit` (`EnsureTrace`, `RequireAuth`, `RequireRole`, `ReadJSON`, `WriteError`, `WriteRawJSON`, `LogOutcome`) | `examples/capture/capture.go` |
| Tenant scoping & 404 cross-tenant (R3,4) | `platform.Scoped(tx, caller.Tenant)` | `examples/capture/capture.go` |
| Atomicity & Outbox (R5,6) | `deps.Store.Transaction` + `scopedTx.Publish` | `examples/capture/capture.go` |
| Optimistic concurrency `If-Match` -> 412 (R7) | `httpkit.ParseIfMatch` + `tx.Put(..., expected)` | `examples/patterns/patterns.go` |
| Pessimistic lock (R8) | `scopedTx.Lock(table, key)` before `Get` (sort multi-keys) | `examples/patterns/patterns.go` |
| Idempotency-Key + 422 mismatch + concurrency (R9) | `kit/idempotency.Run` + `HashBody` | `examples/capture/capture.go` |
| Timeout, Retry + Backoff/Jitter, Breaker (R11–14) | `kit/resilience` (`NewBreaker`, `NewRetry`) — wire once! | `examples/capture/capture.go` |
| Graceful degradation (R15) | Required -> 503; optional -> 200 + `degraded: true` | `examples/patterns/patterns.go` |
| Partner Rate Limit 429 + `Retry-After` (R16) | `kit/ratelimit.New` + `AllowCaller(caller)` — wire once! | `examples/patterns/patterns.go` |
| Backpressure 429/503 + `Service.Stop` (R17) | `kit/backpressure.New` + `Submit` + `Stop` — wire once! | `examples/patterns/patterns.go` |
| Queue dedup by sender event ID, DLQ, Ordered read model (R10,18,19) | `kit/consumer` (`ProcessOnce`, `DeadLetter`, `ApplyOrdered`, `ScanOrdered`) | `examples/webhook/webhook.go` |
| Cross-service DAG saga, reverse undo, 1 deadline, recovery (R24–28) | `kit/saga` (`NewRunner`, `Execute`, `Retry`, `Service.Recover`) | `examples/ordersaga/ordersaga.go` |

## Hard Bans (enforced by `rulecheck`)

- Never call `time.Now`, `time.Sleep`, `time.After`, `time.NewTicker` — use `deps.Clock` only (R13, R23).
- Never call `fmt.Print*`, `log.*`, `slog.*` — emit one line via `httpkit.LogOutcome` / `deps.Logger` with `"tenant"` (R4, R22).
- Never use `http.Get` or `http.Client` — use `deps.Provider`, `Carrier`, `Catalogue`, `Fraud`, `Inventory` (R11).
- Never call `deps.Queue.Publish` inside an HTTP request — use `scopedTx.Publish` inside `Store.Transaction` (R6).
- Never access tenant rows on raw `tx` — always wrap `platform.Scoped(tx, tenant)` (R3). Cross-tenant lookup returns `404`, never `403`.
- Never construct `NewBreaker`, `ratelimit.New`, `backpressure.New`, or `saga.NewRunner` inside an HTTP handler — construct once in `NewService(deps)` (R14, R16, R17, R27).
- Never omit `Undo` on mutating saga steps, never create a fresh `context.WithTimeout` inside a saga step, and always wire `Service.Recover: runner.Recover` (R24, R26, R27).
- Never return `err.Error()` in HTTP error responses or log tokens/secrets/card numbers (R20).
- Never retry `platform.ErrRejected` — only `ErrUnavailable`, `ErrTimeout`, and per-attempt timeout (R12).
- Never edit `checkout/platform/**`, `checkout/TEAM-RULES.md`, or `arms/a/harness/**`.
