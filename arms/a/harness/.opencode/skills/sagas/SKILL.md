---
name: sagas
description: Recipes for cross-service DAG sagas: parallel independent steps, reverse-order once-only compensation, single end-to-end deadline, per-step persistence, and startup crash recovery via Service.Recover.
---

# Cross-Service Sagas (Rules 24–28)

References: `arms/a/harness/KIT-API.md`, `arms/a/harness/examples/ordersaga/ordersaga.go`

## Wiring a Saga DAG (`kit/saga`)
1. Construct circuit breakers and `runner, err := saga.NewRunner(deps, cfg, steps)` **ONCE in `NewService(deps)`** — NEVER inside `HandleFunc` (enforced by `rulecheck [R27]`).
2. Wire **`Recover: runner.Recover`** on the returned `platform.Service` so startup crash recovery finishes or compensates every unfinished saga across tenants (enforced by `rulecheck [R27]`).
3. Express parallelism via `After` dependencies (Rule 25):
   - Independent steps (`After: nil`, e.g., `price`, `tax`, `fraud`) run concurrently automatically.
   - Dependent steps list prerequisites in `After: []string{"price", "tax", "fraud"}`.
4. Every mutating step (`Reserve`, `Authorize`, `Capture`, `Label`) MUST define **`Undo`** (`Release`, `Void`, `Refund`, `Cancel`) (enforced by `rulecheck [R24]`):
   - Save every resource ID needed for compensation on `st.Set("reservation", res)` inside `Do` (automatically persisted to `Store` after the step commits).
   - Read it back in `Undo` via `st.Get("reservation", &res)` — `Undo` runs in exact reverse completion order, at most once per step, on a detached trace-carrying context so forward deadline expiry never aborts compensation.
5. **One deadline for the whole saga (Rule 26):**
   - Set `Budget` once on `saga.Config`.
   - NEVER call `context.WithTimeout` inside `Step.Do` (enforced by `rulecheck [R26]`).
   - Pass step `ctx` directly to downstream calls, or wrap transient retries with `saga.Retry(ctx, deps.Clock, breaker, 3, fn)` which shares the single remaining deadline without creating a fresh timeout.
6. **Final confirmation & idempotency (Rules 5, 6, 9, 28):**
   - Put final order persistence and `tx.Publish(...)` outbox events inside `Config.BuildResult(tx, st)` (already tenant-scoped and atomic with marking the saga `completed` + saving the `Idempotency-Key` response).
   - Call `runner.Execute(ctx, caller.Tenant, orderID, idemKey, bodyHash, initialData)` directly from the HTTP handler — do NOT nest `runner.Execute` inside `idempotency.Run`.
   - Write the response via `httpkit.WriteRawJSON(w, status, body)`.

## Testing Sagas (`go test -race`)
- Test failure at EVERY mutating step -> assert exact reverse `Undo` order (`Cancel` -> `Void` -> `Release`), each called once, 0 confirmed orders, 0 outbox events.
- Test deadline exhaustion (`world.Clock.Advance` during an early step) -> later steps do not run, earlier steps compensate cleanly, returns `503`.
- Test crash recovery -> seed or panic mid-saga -> construct a new `NewService(world.Dependencies())`, call `svc2.Recover(ctx)` -> finishes remaining steps with **0 double charge**, or compensates if expired; calling `Recover` twice does 0 extra calls.
- Test concurrent identical `Idempotency-Key` -> 1 authorize; different payload -> `422`.
