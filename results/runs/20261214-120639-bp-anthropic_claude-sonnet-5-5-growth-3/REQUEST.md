# Request for a contract

## The need

The feature runs on time, not on a request. The task says: "Register a job with Scheduler.Every, to run every 1 minute(s). The platform runs it for each tenant." In each run, for the tenant it gets, every `seat-holds` row with status "held" and a `createdAt` 10 minutes or more before `Clock.Now()` gets the status "expired" (all other fields kept). In the same transaction the job publishes `hold.expired` with `{"holdId": "<id>", "eventId": "<eventId>"}`. A row changes once, with one event, also when the job runs again. Each run for a tenant gives one log line.

## Why no contract fits

- HTTP features (Part 2): they start from a request (route, token, roles). `process` runs later, but only for an item that a request gave. Nothing here is a request, and `feature.json` has no field for a schedule.
- Saga (Part 3): it starts from a route with an `Idempotency-Key` and calls services in steps. This job calls no service.
- Consumer (Part 4): it starts from a message on a topic. No message starts this work.
- Projection (Part 5): it builds a view from events, and `Project` may not read the clock. This job reads the clock and changes rows.
- The only way to do it today is to call `Scheduler.Every` and `platform.Scoped` in `NewService`, and to log. B01 and the reference ban `platform.Scoped`, the log and the clock outside `env`, so that would be plumbing in `contracts.go`. There is also no `feature.json` kind for a scheduled job.

## The decision the contract asks for

Which rows of the tenant are due, and what they become: "a `held` row that is 10 minutes old or older is `expired`, and it publishes `hold.expired`". The build does everything else.

## The proposed signature

A new kind `"kind": "job"` with `feature.json` fields `{"kind": "job", "every": "1m", "table": "seat-holds"}`, and one function:

```go
// Expire decides what one run of the job does to one row of the tenant. It returns the next row, and
// changed=false to leave the row as it is. The build calls it for each row, with the clock's time.
func Expire(env factory.Env, row Row) (next Row, changed bool, err error)
```

`Row` is the type of the stored row (`id`, `eventId`, `customer`, `quantity`, `status`, `createdAt`). The function publishes with `env.Publish("hold.expired", ...)` and reads the time with `env.Clock.Now()`.

## What the build must guarantee around it

- Registering the job with `Scheduler.Every` at the `every` interval, and running it for each tenant with a transaction scoped to that tenant (`platform.Scoped`). The job sees no rows of other tenants.
- One transaction for each run (or each row): the row write and the published event commit together. A failure rolls both back. The event goes out only after the commit.
- The scan of the table, in key order, and the write of each changed row with a version check, so that two runs at the same moment change a row once and publish one event.
- A run that comes again gives no second change and no second event for a row that already changed (the row is no longer `held`, and the write checks its version).
- The time comes from the clock of the build (`env.Clock`), never from `time.Now`.
- One log line for each run and tenant (tenant, rows changed, error or not, trace id), written by the build and not by the contract.
- A failure of one tenant's run does not stop the run for other tenants.
