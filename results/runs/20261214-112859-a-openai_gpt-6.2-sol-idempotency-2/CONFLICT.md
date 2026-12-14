# Refund a payment — conflict with R24

The specification requires `Provider.Refund` to succeed before the payment update and outbox event commit. It also says that if any step fails, nothing changes. The store can fail after the provider has issued the refund. Rolling back `Store.Transaction` leaves the payment row and outbox unchanged, but it does not undo the external refund.

**R24** requires an undo step for a successful mutation in a cross-service change. The platform exposes no operation that reverses a refund; `Provider.Void` releases an authorization, not a refund. `Provider.Refund` also has no documented idempotency contract for safely repeating the step after a timeout or crash, as **R28** requires.

**Minimum change needed:** expose a provider refund operation that accepts a stable idempotency key and can be reversed idempotently, and allow the endpoint to persist and recover the refund as a saga. The saga must have one end-to-end deadline (**R26**); the 2-second attempt timeout can be an upper bound, not a fresh deadline that extends the saga budget.
