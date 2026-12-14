# Request for a contract

## The need

> This work runs on time, not on a request.
>
> Register a job with Scheduler.Every, to run every 1 minute(s). The platform runs it for each tenant.

Each run expires the tenant's held seats that are at least ten minutes old and publishes one `hold.expired` event per transition.

## Why no contract fits

- HTTP `Steps` and `Process` can run transactional work, but both start from an HTTP request. The `import-catalogue` example runs in the background only after a request is accepted.
- HTTP `Apply` and `Claim` act on a single resource selected by a request, not on rows visited by a scheduled tenant scan.
- A saga starts from a request and coordinates steps across services. It cannot register a recurring job.
- A consumer's `Handle` requires a queue message. A projection's `Project` requires an event and can only transform its view. Neither can start from a scheduler tick.

## The decision the contract asks for

Decide the transition for one current `seat-holds` row. If its status is `held` and its RFC 3339 `createdAt` is at or before `now - 10 minutes`, return a change to `expired` and a `hold.expired` event body containing `holdId` from the row's `id` and `eventId` from the row's `eventId`. Otherwise return no change and no event. The decision does not scan, write, or publish.

## The proposed signature

```go
func ExpireHold(now time.Time, hold Hold) (change *HoldExpiration, err error)
```

`Hold` is the decoded row. A nil `change` means skip. `HoldExpiration` contains the next status and the typed event payload; the build applies only the status change to the stored row so that all other fields are preserved.

## What the build must guarantee around it

- Generate `NewService(deps platform.Dependencies) platform.Service` and register `expire-seat-holds` with `Scheduler.Every` at a one-minute interval. Use the tenant supplied by the platform; do not require a request or a queue message.
- Read `deps.Clock.Now()` once per run and pass the same time to every decision. Use one transaction for the run, with `platform.Scoped(tx, tenant)` for all row access.
- Visit the tenant's `seat-holds` rows. Lock each row before loading the authoritative value used for the decision, and write against the version read under the lock. Only publish for an actual transition from `held`, so repeat or overlapping runs do not emit a second event.
- Publish `hold.expired` through the scoped transaction's outbox, in the same transaction as the status change. A failed run rolls back its writes and events; let the scheduler run again at the next interval.
- Carry the tenant and a trace ID through the run and its messages, and write exactly one shared `Logger` line per tenant run, with its outcome, including no-op and failed runs.
