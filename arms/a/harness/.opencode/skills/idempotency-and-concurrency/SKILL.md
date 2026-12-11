---
name: idempotency-and-concurrency
description: Recipes for Idempotency-Key (replay, 422 payload mismatch, concurrent single execution), atomic transactions + outbox, optimistic concurrency (If-Match -> 412), and pessimistic locking (tx.Lock).
---

# Idempotency, Atomicity, and Locking (Rules 3–9)

References: `arms/a/harness/KIT-API.md`, `arms/a/harness/examples/capture/capture.go`, `arms/a/harness/examples/patterns/patterns.go`

## Atomic writes + Outbox (Rules 5, 6)
- Put every multi-write mutation in ONE `deps.Store.Transaction(ctx, func(rawTx platform.Tx) error { ... })`.
- Wrap `tx := platform.Scoped(rawTx, caller.Tenant)` (or `tx = platform.Scoped(tx, caller.Tenant)`).
- Publish events ONLY via `tx.Publish(topic, platform.Message{ID: ..., Body: ..., TraceID: platform.TraceID(ctx)})` — never `deps.Queue.Publish` inside an HTTP handler. On rollback, zero messages are sent.

## Idempotency-Key (Rule 9)
- Read `key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))`. Only reject empty key with 400 if the feature spec explicitly requires it; otherwise pass `key` straight to `idempotency.Run` (empty key runs `work` once without touching the idempotency table).
- Hash canonical body with `bodyHash := idempotency.HashBody(raw)` (preserves exact JSON numbers and ignores key order/whitespace).
- Wrap the business transaction + external charge inside `idempotency.Run(ctx, deps.Store, caller.Tenant, scope, key, bodyHash, func(tx platform.Tx) (int, any, error) { ... })`:
  - `tx` is ALREADY tenant-scoped via `platform.Scoped(rawTx, caller.Tenant)`.
  - Same key + same body -> replays exact first status and body via `httpkit.WriteRawJSON(w, status, body)` (effect runs once, even under simultaneous requests).
  - Same key + different body -> returns `idempotency.ErrPayloadMismatch` -> `httpkit.WriteError` writes **422**.
  - Different tenants -> isolated automatically.

## Optimistic Concurrency (Rule 7)
- Parse `expected, err := httpkit.ParseIfMatch(r)` (400 if missing/invalid).
- Write with `nextVer, err := tx.Put(table, id, updated, expected)`.
- `platform.ErrConflict` maps via `httpkit.WriteError` to **412 Precondition Failed**. Return new `ETag` header on 200.

## Pessimistic Locking (Rule 8)
- For limited shared inventory (stock, seats), ALWAYS call `tx.Lock(table, id)` **before** `tx.Get(table, id, &row)`.
- When locking multiple rows in one transaction (e.g., several SKUs in an order), sort the keys ascending with `sort.Strings` before calling `tx.Lock` so concurrent transactions never AB-BA deadlock.
- Re-check quantity after acquiring the lock, decrement, and `tx.Put(table, id, row, version)`.
