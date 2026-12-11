---
name: consumers
description: Queue consumers (kind consumer): deduplication, dead letters, and Identify, Handle and Poison with their mistakes to avoid.
---

*Part 4 of checkout/arms/b/REFERENCE.md, for loading on demand. Read Part 1 of the reference first.*

## Part 4. Consumers (`"kind": "consumer"`)

A consumer handles the messages of one topic. The queue delivers each message **at least once**: the same message can arrive again.

### 4.1 `feature.json`

```json
{"kind": "consumer", "topic": "provider.events", "attempts": 3, "calls": {}}
```

| Field | Meaning |
|---|---|
| `topic` | the topic. One consumer for each topic. |
| `attempts` | the deliveries before a message that keeps failing goes to the dead letter queue |
| `calls` | the policy of each service, as in Part 2 |

### 4.2 What the build guarantees

For each delivery, in this order:

1. It takes the trace id from the message, or makes one.
2. A message without a tenant goes to the dead letter queue at once.
3. It decodes the body into `Event`. A body that does not decode goes to the dead letter queue at once.
4. It calls **`Identify`**. It acknowledges and skips a message with an id that it already handled.
5. It calls **`Handle`** in one transaction, scoped to the message's tenant. It marks the message as handled in the same transaction. A crash cannot mark it without the change.
6. On success, it acknowledges the message.
7. On an error that **`Poison`** names, it moves the message to the dead letter queue at once, with a safe reason. On another error, it asks for a redelivery, until `attempts`. Then the message goes to the dead letter queue. A dead letter never blocks the next messages.
8. It writes one log line.

### 4.3 The functions

```go
func Identify(event Event) string
func Handle(ctx context.Context, env factory.Env, event Event) error
func Poison(err error) bool      // optional
func Transient(err error) bool   // optional
```

**`Identify`.** Decide the id that recognises a message that arrives again. Use the id that the sender gives the event, not a value that changes between deliveries.

**`Handle`.** Decide what one message changes. `env.Caller` holds only the tenant.

```go
func Handle(ctx context.Context, env factory.Env, event Event) error {
	status := map[string]string{"payment.captured": "captured", "payment.refunded": "refunded"}[event.Type]
	if status == "" {
		return platform.FieldError{Field: "type", Message: "is not an event this service knows"}
	}
	var stored payment
	if _, err := env.Tx.Get("payments", event.PaymentID, &stored); err != nil {
		return err
	}
	stored.Status = status
	_, err := env.Tx.Put("payments", event.PaymentID, stored, platform.Any)
	return err
}
```

**`Poison`.** Decide which failures will never succeed. Without `Poison`, these go to the dead letter queue at once: a `platform.FieldError`, `platform.ErrRejected`, and a `factory` error with a 4xx status (`factory.NotFound` included).

**Mistakes to avoid:**
- Return every error. Do not acknowledge a message that failed.
- Do not deduplicate yourself. `Identify` is enough.
- A row that is missing now can arrive later. Return `platform.ErrNotFound` as it is: the build retries it. Return `factory.NotFound` only when the row can never arrive.
