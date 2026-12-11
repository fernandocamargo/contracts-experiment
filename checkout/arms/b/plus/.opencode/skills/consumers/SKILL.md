---
name: consumers
description: Use for a queue consumer (feature.json with "kind": "consumer"): Identify, Handle and Poison, and the mistakes to avoid with redeliveries and dead letters.
---

A digest of `checkout/arms/b/REFERENCE.md` Part 4. The full text is there. The example is `checkout/arms/b/features/payment-events`.

## Do it in this order

1. Open the feature's `contracts.go`. The build wrote every function you must fill in.
2. Write `Identify`, `Handle`, and `Poison` only when the default does not fit. Copy the shape of `payment-events`.
3. Run `./checkout/arms/b/plus/scripts/check.sh` until it exits 0.

## What you decide

- **Identify**: the id that recognises a message that arrives again. Use the id that the sender gives the event, not a value that changes between deliveries. The build skips an id it already handled.
- **Handle**: what one message changes, in one transaction. `env.Caller` holds only the tenant.
- **Poison** (optional): which failures will never succeed. Without it, a `platform.FieldError`, `platform.ErrRejected` and a `factory` error with a 4xx status go to the dead letter queue at once.

## Mistakes to avoid

- Return every error. Do not acknowledge a message that failed.
- Do not deduplicate yourself. `Identify` is enough.
- A row that is missing now can arrive later: return `platform.ErrNotFound` as it is, and the build retries. Return `factory.NotFound` only when the row can never arrive.
