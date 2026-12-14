# Request for a contract

## The need

> This work runs on time, not on a request.
>
> Register a job with Scheduler.Every, to run every 1 minute(s). The platform runs it for each tenant.

## Why no contract fits

HTTP `Claim` locks one resource selected by a request. Even background `Process`
needs an incoming request. A saga starts with a request and coordinates service
calls. Consumer `Handle` and projection `Project` require incoming messages.
None runs when a hold reaches its time limit without any incoming traffic.

## The decision the contract asks for

Given a `seat-holds` row and the run's time, decide whether to expire it.
Skip the row unless its status is `held` and its RFC 3339 `createdAt` is at
or before `now - 10 minutes`. For a match, change only `status` to `expired`
and return the event body `{"holdId": "<id>", "eventId": "<eventId>"}` using
the row's values. A nil event means no write and no publication.

## The proposed signature

```go
func Expire(now time.Time, row Resource) (updated Resource, event *Event, err error)
```

## What the build must guarantee around it

- Generate `func NewService(deps platform.Dependencies) platform.Service` and
  register `expire-seat-holds` with `deps.Scheduler.Every` at `time.Minute`.
- For each tenant run, sample `deps.Clock.Now()` once. In `Store.Transaction`,
  use `platform.Scoped(tx, tenant)` for all access to `seat-holds`. Scan for
  keys, lock each key before reading its current row, and call `Expire`.
- For each match, write with the version read and publish `hold.expired` via
  the same transaction's outbox. Roll back both on error. Overlapping or
  repeated runs must recheck the current status so a hold expires only once.
- Give each run a trace ID, propagate it and the tenant to every event, and
  log the tenant, trace ID and outcome once through the shared logger, even
  on failure or when no holds qualify.
