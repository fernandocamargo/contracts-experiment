# Request for a contract

## The need

- “The same Idempotency-Key with the same body returns the first answer, with its status, and calls the provider once.” This includes a first answer that is a provider refusal.
- “Every failed attempt counts toward the breaker, so it can open before the last attempt.” Retry eligibility is a separate rule: “Retry only `platform.ErrUnavailable` and `platform.ErrTimeout`.”
- The task requires all team rules, including “An update to an existing resource checks its version (`If-Match`). A stale version gets 412, and no update is lost.”

## Why no contract fits

`Same` defines the fingerprint, but `Once` rolls back and discards the answer when `Steps` returns an error. Returning success instead would prevent the ordinary error mapping and rollback. `Transient` controls both retries and breaker accounting; making refusals count there would also retry them. The configured `Steps` contract receives neither the request's `If-Match` nor the loaded version. `Apply` supports version checks, but choosing it requires a team-owned configuration change.

## The decision the contract asks for

The feature decides which failed outcomes are final and replayable, and which dependency outcomes count toward the breaker independently of retries. Its versioned resource update can use the existing `Apply` decision.

## The proposed signature

```go
func ReplayFailure(err error) bool
func CountsTowardBreaker(err error) bool
```

## What the build must guarantee around it

- Roll back unsuccessful work and its outbox entries. For a replayable failure, retain only the tenant-scoped fingerprint, safe response body and status; keep concurrent requests for that key from reentering the operation while the failure is recorded. Do not mask a store failure as a successful refund.
- Count failed provider attempts separately from retry eligibility. Stop without another backoff when the breaker opens, and allow only one trial after cooldown.
- With idempotent `Apply`, replay completed requests without rechecking the now-changed resource version. For new requests, check `If-Match` before contacting the provider and prevent concurrent changes from invalidating the checked version during the refund.
- If “nothing changes” includes the external refund itself, the store transaction cannot provide that guarantee: `Provider.Refund` has neither a transactional form nor an undo. The platform needs a reversible or transactional provider operation for a store failure after the provider accepts the refund.
