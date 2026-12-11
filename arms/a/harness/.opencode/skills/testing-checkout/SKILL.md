---
name: testing-checkout
description: How to write fast, deterministic, race-safe Go behavioral tests using checkout/platform/memory.NewWorld().
---

# Testing Checkout Features (`go test -race`)

References: `arms/a/harness/examples/{capture,webhook,patterns,ordersaga}/*_test.go`

Always test every rule that applies to the feature using `world := memory.NewWorld()` and `svc := NewService(world.Dependencies())`:

1. **AuthN & AuthZ:** missing/bad token -> `401`; wrong role -> `403`.
2. **Validation:** invalid fields and invalid field combinations -> `400` with response body naming the field.
3. **Cross-tenant isolation:** seed a row in `acme` (`token-ana`), call as `globex` (`token-carla`) -> must get `404` (never `403`, never leak data).
4. **Atomicity & Outbox:** call `world.Store.FailWrites("ledger", true)` -> verify earlier table writes rolled back (`world.Store.Count(...)`) and `len(world.Queue.Published) == 0`.
5. **Concurrency (`-race`):** launch goroutines with `sync.WaitGroup` for:
   - Duplicate `Idempotency-Key` at the same instant -> exactly 1 downstream call / effect + identical responses; different body -> `422`.
   - Limited inventory (e.g. 50 seats, 200 concurrent buyers) -> exactly 50 holds, never 51.
   - Optimistic concurrency (`If-Match`) -> stale version returns `412`.
6. **Time & Resilience:** script `world.Provider.Errors = []error{platform.ErrUnavailable}` (verify retries + `world.Clock.Sleeps` growth), `platform.ErrRejected` (verify 1 attempt, no retry), circuit open -> 503 with 0 calls, `world.Clock.Advance(cooldown)` -> probe succeeds.
7. **Queue & DLQ:** deliver same `platform.Message` 3 times -> 1 effect; malformed message -> `len(world.Queue.Dead) == 1` and handler returns `nil`.
8. **Trace & Logs:** pass `X-Trace-Id: tr-test` -> verify downstream `world.<Client>.Calls[i].TraceID`, outbox `Message.TraceID`, and `world.Logger.Lines[i].TraceID` all equal `"tr-test"`, and zero secrets in log fields.
9. **Sagas (Rules 24–28):** test failure at every mutating node (reverse `Cancel` -> `Void` -> `Release` once each), single deadline expiry via `world.Clock.Advance`, and crash recovery by constructing a fresh `NewService(world.Dependencies())` and calling `svc2.Recover(ctx)` (verify 0 double charge and idempotent second `Recover`).
