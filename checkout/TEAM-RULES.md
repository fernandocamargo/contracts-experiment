# The checkout team's rules

Every feature of the checkout service follows these rules. Both ways of working (A and B) get the same rules. The hidden tests check the behaviour that each rule describes.

The platform (`checkout/platform`) gives the primitives. It does not apply the rules for you.

## 1. Identity and tenants

1. A request without a valid token gets 401.
2. A caller without the needed role gets 403.
3. Every read and write of tenant data goes through `platform.Scoped(tx, caller.Tenant)`. Another tenant's resource is never visible: it gets 404, not 403.
4. Idempotency keys, rate limits, read models, queue messages, logs and traces carry the tenant. Two tenants never share any of them.

## 2. Data integrity

5. A change with more than one write happens in one `Store.Transaction`. A failure leaves no partial change, and publishes no message.
6. Messages that a change causes are published with `tx.Publish` (the outbox), never with `Queue.Publish` inside a request.
7. An update to an existing resource checks its version (`If-Match`). A stale version gets 412, and no update is lost.
8. A change to a shared, limited resource (stock, seats) locks the row with `tx.Lock` before it reads it.

## 3. Requests that repeat

9. A request that charges money or creates a resource accepts an `Idempotency-Key`. The same key with the same body returns the first answer and has the effect once. The same key with a different body gets 422. Two requests with the same key at the same moment have the effect once.
10. A queue consumer handles each event once, by the id that the sender gives the event: also when the queue delivers the message again, and when the sender sends the event again in a new message.

## 4. Other services

11. A call to another service has a timeout through the context.
12. Only failures that can pass are retried (`platform.ErrUnavailable`, `platform.ErrTimeout`). `platform.ErrRejected` is never retried.
13. Retries wait longer each time (exponential backoff with jitter), through `Clock.Sleep`. Never `time.Sleep`.
14. After repeated failures, a circuit breaker opens: calls fail at once with 503, until a test call after a wait succeeds.
15. A feature that can work without an optional service (recommendations) answers without it and says so. A required service (prices) that fails gives 503.

## 5. Load

16. Each partner API key has a rate limit. Over the limit, the answer is 429 with `Retry-After`.
17. Background work has a limit on what may wait. When it is full, the answer is 429 or 503, and nothing accepted is lost.

## 6. Queues

18. A message that can never succeed goes to `Queue.DeadLetter` after a fixed number of attempts, with a reason, and does not block the messages after it.
19. A read model applies each event once and in order. A replay of the events gives the same view.

## 7. Errors, logs and traces

20. An error answer never holds an internal message, a stack, a token or a card number.
21. Every request and every message has a trace id: from the `X-Trace-Id` header when present, else a new one. It goes to every call, every message and every log line.
22. Each request and each message gives one log line through the shared `Logger`, with the outcome. Never `fmt.Print`, `log` or `slog`.
23. Time comes from `Clock` only. Never `time.Now`.

## 8. Work across services (sagas)

24. A change across services (reserve stock, authorise the payment, create the shipment) is a saga. Every step that succeeded has an undo step. When a later step fails, the undo steps run in reverse order, and each undo runs once.
25. Steps that do not depend on each other run in parallel.
26. The whole saga has one deadline. Each call gets the time that is left, not a new timeout.
27. The saga's state is stored after each step. After a crash, the service finishes or undoes every saga that it did not complete, when it starts again.
28. Every step and every undo can run again without a second effect (for example, no second charge).

