# Request for a contract

## The need

- “The same Idempotency-Key with the same body returns the first answer, with its status, and calls the provider once.” This includes a first answer that is a provider refusal.
- “Every failed attempt counts toward the breaker, so it can open before the last attempt.” After cooldown, “one trial call decides.”
- “Follow every rule in checkout/TEAM-RULES.md.” Rule 7 requires an `If-Match` version check for updates. Rule 24 requires an undo for an external step if a later step fails.
- “A failure of the store gets an answer of 500 or more, and changes nothing.”

## Why no contract fits

- `Same` supplies a fingerprint, but `Once` rolls back and discards error answers. A repeat of a refused refund calls the provider again.
- `Transient` controls both retries and which errors count toward the breaker. It cannot count a refusal without also retrying it. The runtime can also sleep for another retry after opening the breaker.
- The generated endpoint uses `Steps`, which has no `If-Match` precondition or resource lock. `Apply` checks the version but does not lock the row before the external call. `Claim` locks the row but does not check `If-Match`. Neither is selected by this feature's configuration.
- `Steps` rolls back the payment and outbox writes, not a successful provider refund. The saga contract supports undo functions, but the provider API does not expose a refund reversal or a separate idempotency key for `Refund`.
- `Steps` can classify its own write errors, but cannot classify errors from the generated resource load, idempotency writes, or transaction commit. The generic error mapper can report some store errors (such as `ErrConflict`) as 4xx.

## The decision the contract asks for

Use the existing `Same` decision to identify a refund, and allow the build to replay its final error answer as well as its success. Count a failed provider attempt independently of whether it can be retried. Let the feature decide whether a locked, version-checked payment can be refunded and supply compensation if the provider supports it. The build, not the feature, should distinguish storage failures from domain outcomes.

## The proposed signature

```go
func Same(input Input) any
func CountsTowardBreaker(err error) bool
func Refund(ctx context.Context, services factory.Services, key string, resource Resource, input Input) (platform.Receipt, error)
func UndoRefund(ctx context.Context, services factory.Services, key string, receipt platform.Receipt) error
```

## What the build must guarantee around it

- Serialize requests by tenant and key through final answer recording. Keep the existing atomic success path. For a failed operation, roll back its writes and outbox, then persist its safe JSON error and status separately, without releasing the key between rollback and recording. A different fingerprint must still return 422. A broken store must not be reported as a successful commit or as a domain refusal.
- Count failed attempts separately from retry eligibility. Stop as soon as the breaker opens, without waiting to retry; admit only one trial attempt after cooldown.
- Check a supplied `If-Match` under a payment lock before calling the provider, return 412 on a stale version, and protect the payment from concurrent updates through the conditional write. The team should specify the missing-header behavior for this route, whose request contract lists only `Idempotency-Key` as required.
- Make the provider operation idempotent and compensatable with a stable key. If the provider succeeds but the local transaction fails, run the compensation and keep it recoverable. Only publish the event if the local transaction commits.
