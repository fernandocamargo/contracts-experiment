# Request for a contract

## The need

> Register a job with Scheduler.Every, to run every 1 minute(s). The platform runs it for each tenant.

The job must expire eligible rows in `seat-holds` and publish `hold.expired`
in the same transaction, once per hold.

## Why no contract fits

HTTP (including `Process`) needs a request. A saga also starts with a
request and coordinates service calls. Consumers and projections need
incoming messages. None starts a tenant run on a schedule.

## The decision the contract asks for

For each hold, return a change only if `status` is `held` and its RFC 3339
`createdAt` is at or before `now.Add(-10 * time.Minute)`. Set only `status`
to `expired` and return the event body `{"holdId": hold.ID, "eventId": hold.EventID}`.
Return `changed=false` for every other hold.

## The proposed signature

```go
func Expire(now time.Time, hold Resource) (updated Resource, event Event, changed bool)
```

## What the build must guarantee around it

- Generate `NewService(deps platform.Dependencies) platform.Service` and
  register `Scheduler.Every("expire-seat-holds", time.Minute, job)` there.
- Take one `Clock.Now()` per tenant run. In one `Store.Transaction`, use
  `platform.Scoped(tx, tenant)` for all access. Scan `seat-holds` for keys,
  lock each row and read its current value and version before calling `Expire`.
- Skip unchanged rows. For each change, write with the version read and
  use `tx.Publish` to enqueue `hold.expired` with a message ID, tenant and
  run trace ID. Roll back all writes and events on failure and return the
  error for the scheduler to retry at the next interval.
- Write one outcome line through the shared `Logger` with the tenant and
  trace ID on every run, including failures and runs with no changes.
