# Request for a contract

## The need

> This work runs on time, not on a request.
>
> Register a job with Scheduler.Every, to run every 1 minute(s). The platform runs it for each tenant.

Each run must expire every `seat-holds` row that is still `held` and at least ten minutes old, using the platform Clock. It must preserve every other field and publish `hold.expired` with the row's `id` as `holdId` and its `eventId` in the same transaction. Another run must not change that hold or publish its event again.

## Why no contract fits

- HTTP work requires a request. Even `process`, as in `import-catalogue`, does work only after a request submits it.
- A saga starts from a request and coordinates work across services. Its deadline limits that work; it does not schedule recurring runs.
- A consumer starts from a delivered message, not a Clock or a tenant schedule.
- A projection also starts from a message and applies it to a view. It cannot scan and update the tenant's source rows on a timer.

There is no independently triggered part of this feature that an existing contract can implement.

## The decision the contract asks for

Given a row's current status, its parsed creation time, and the time sampled for this run, decide whether to expire it. Return true only if the status is `held` and `createdAt` is at or before `now - 10 minutes`, including equality.

## The proposed signature

```go
func ShouldExpire(status string, createdAt, now time.Time) bool
```

## What the build must guarantee around it

- Generate `NewService(deps platform.Dependencies) platform.Service` to register the job through `Scheduler.Every` at a one-minute interval. Use the tenant supplied by the platform; no HTTP route or input message is needed.
- Sample `Clock.Now()` once per run and parse the stored `createdAt` as RFC 3339. Scan `seat-holds` through `platform.Scoped`, and use the same tenant scope for every subsequent read and write.
- In one `Store.Transaction` per tenant run, lock each candidate before reading its current row, recheck eligibility against that row, then write only the status change to `expired` using the version read. Preserve all other fields. This prevents repeated or overlapping runs from recording the same transition twice.
- For each changed row, use the transaction outbox (`tx.Publish` through the scoped transaction) to publish `hold.expired` with exactly `{"holdId": "<id>", "eventId": "<eventId>"}` as its body. The changes and outbox entries commit together or roll back together. Return failures to the scheduler so it can run again at the next interval.
- Emit exactly one line through the shared Logger per tenant run, including no-op and failed runs. Include the tenant, trace ID, and outcome, and propagate that same trace ID to the transaction and its messages without logging internal details.
