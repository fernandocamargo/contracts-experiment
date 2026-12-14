# Request for a contract

## The need
The feature "Expire seat holds" runs on time, not on a request. Quoting the task:

> Register a job with Scheduler.Every, to run every 1 minute(s). The platform runs it for each tenant.
> Every row whose status is "held" and whose createdAt is 10 minutes or more before now, by the Clock, gets the status "expired". Keep every other field.
> In the same transaction, publish the event `hold.expired` with {"holdId": "<id>", "eventId": "<the row's eventId>"}.
> A row changes once, with one event, also when the job runs again.

The table is `seat-holds`. Each row is `{"id", "eventId", "customer", "quantity", "status", "createdAt"}`.

## Why no contract fits
- Part 2 (HTTP: `Steps`, `Apply`, `Claim`, `Process`): every one starts from a request with a route and a caller. This feature has no route, no caller and no token. `Process` runs accepted work later, but only after a request gave it an item.
- Part 3 (saga): a saga is a change across services, started by a request with an `Idempotency-Key`. This feature calls no service.
- Part 4 (consumer): it is started by a message on a topic. Here the trigger is the time. (The feature also publishes `hold.expired`, but it does not consume it.)
- Part 5 (projection): it builds a view from events. This feature changes rows and publishes events.
- `feature.json` has no field for an interval, and the build has no kind that registers a job with `platform.Scheduler.Every`. A job needs a tenant from the scheduler instead of a caller. A hand-written `NewService` with `Scheduler.Every`, `platform.Scoped`, a transaction, `tx.Publish` and a `Logger` call would be plumbing, which Part 1 and Part 6 forbid in `contracts.go`.

## The decision the contract asks for
Which rows of one tenant must change in this run, and what each becomes. In other words: given the current time and one row, is the row due, and what is the row after the change, and which events does the change publish?

The build does everything else: the schedule, the tenant, the scoping, the scan, the transaction, the publishing and the log line.

## The proposed signature
Kind `"schedule"`, with `feature.json`:

```json
{"kind": "schedule", "name": "expire-seat-holds", "every": "1m", "table": "seat-holds"}
```

```go
// Row is the stored row of the table.
type Row struct {
	ID        string `json:"id"`
	EventID   string `json:"eventId"`
	Customer  string `json:"customer"`
	Quantity  int    `json:"quantity"`
	Status    string `json:"status"`
	CreatedAt string `json:"createdAt"`
}

// Due decides if a row changes now. It returns the next row, and true when it changed.
func Due(now time.Time, row Row) (Row, bool)

// Announce decides the events that a changed row publishes. Each pair is a topic and a body.
func Announce(row Row) []factory.Event
```

For this feature: `Due` returns the row with `Status: "expired"` when `Status == "held"` and `CreatedAt` is 10 minutes or more before `now`. `Announce` returns `hold.expired` with `{"holdId": row.ID, "eventId": row.EventID}`.

## What the build must guarantee around it
- Registration: it calls `Scheduler.Every(name, interval, job)` once, in `NewService`.
- Tenant: for each run, it opens one `Store.Transaction` and scopes it with `platform.Scoped(tx, tenant)`. It never reads or writes another tenant's rows.
- Time: `now` is `Clock.Now()` read once for the run. It never uses `time.Now`.
- Scan: it scans the table, calls `Due` for each row, and writes the changed rows with the version that it read, so that two runs at the same moment cannot change a row twice.
- Events: it publishes the events with `tx.Publish` (the outbox) in the same transaction as the writes. A failure rolls everything back and publishes nothing.
- Once only: a row that `Due` already changed is not due on the next run (that is `Due`'s decision), and the build does not publish for a row that did not change.
- Log: each run for a tenant gives one log line through `Logger`, with the tenant, the trace id and the outcome (for example the number of rows that changed). No `fmt.Print`, `log` or `slog`.
- Errors: a failed run returns the error to the scheduler, which runs the job again at its next time.
