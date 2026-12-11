---
name: queues-and-read-models
description: Recipes for at-least-once queue consumers, deduplication by sender event ID, poison/max-attempts DeadLetter routing, and ordered replay-safe read models.
---

# Queue Consumers & Eventual-Consistency Read Models (Rules 3, 4, 10, 18, 19, 21–23)

References: `arms/a/harness/KIT-API.md`, `arms/a/harness/examples/webhook/webhook.go`

## Idempotent Consumer + Dead Letter Queue (Rules 10, 18, 21, 22)
- Decode `msg.Body` first to extract the sender's event ID (never deduplicate by `msg.ID`, because the sender may resend the same event in a new message).
  - If JSON decoding fails or required fields / the event ID are missing, return `consumer.DeadLetter(ctx, deps, consumerName, msg, reason)` — it attaches/generates `TraceID` on `ctx` and `msg`, dead-letters `msg`, logs `"dead_lettered"` with `"tenant"`, and returns `nil`.
- Wrap event handling in `consumer.ProcessOnce(ctx, deps, consumerName, msg, evt.EventID, maxAttempts, isPoison, work)`:
  - Attaches `msg.TraceID` (or generates one via `deps.Clock`) to BOTH `ctx` AND `msg.TraceID` so `DeadLetter` and outbox messages always carry a trace ID (Rule 21).
  - Runs `work(ctx, scopedTx)` inside one `deps.Store.Transaction` with `platform.Scoped(rawTx, msg.Tenant)`.
  - Deduplicates by `(tenant, consumerName, eventID)` under `tx.Lock` so both queue redeliveries and the same event resent in a new message have one effect and return `nil`.
  - Pass `isPoison` returning `true` for immediate dead-lettering of malformed/impossible events (or `nil` if the spec asks for `maxAttempts` retries first). Tracks attempts even if `msg.Attempt` is 0; once `maxAttempts` is reached, calls `deps.Queue.DeadLetter` with a reason and returns `nil` so later messages are never blocked.
  - Emits one structured log line with `tenant`, `traceId`, and `outcome`.

## Ordered, Replay-Safe Read Model (Rule 19)
- Inside the consumer transaction, update projections with `consumer.ApplyOrdered(tx, table, key, event.Seq, applyFn)`.
- Events with `seq <= stored.Seq` are safely skipped; replaying events in any order yields the same view, and each transaction commits atomically so queries never see a half-state.
- Query endpoints (`GET`) read via `platform.Scoped(rawTx, caller.Tenant)` using `consumer.ReadOrdered(tx, table, key, &dst)` or `consumer.ScanOrdered[MyView](tx, table, prefix)` — never unmarshal raw `tx.Scan` bytes directly into your domain struct because `ApplyOrdered` wraps rows in a sequence envelope.
