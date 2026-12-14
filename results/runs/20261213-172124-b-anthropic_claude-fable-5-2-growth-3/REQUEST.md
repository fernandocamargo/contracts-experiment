# Request for a contract

## The need

The feature runs on time, not on a request or a message. The task says:

> Register a job with Scheduler.Every, to run every 1 minute(s). The platform runs it for each tenant.

> Every row whose status is "held" and whose createdAt is 10 minutes or more before now, by the Clock, gets the
> status "expired". [...] In the same transaction, publish the event `hold.expired`.

> each run of the job for a tenant gives one log line.

The build has no way to register a job with `platform.Scheduler`, to open the tenant's transaction for a run, or to
write the run's log line. The feature needs all three.

## Why no contract fits

| Contract | Why it does not fit |
|---|---|
| `Steps`, `Apply`, `Claim` (HTTP) | They start from a route, a token and a caller. A run has none of them. |
| `Process` (HTTP, background) | The work starts when a request is accepted (202). Nothing here sends a request, and the interval is not a setting of `capacity`. |
| `Handle` (consumer) | It starts from a message of a topic. No topic carries "a minute passed", and `Identify` would deduplicate by a message id that a run does not have. |
| `Project` (projection) | It reads nothing but the view and the event, and must not use the clock. This feature decides by the clock. |
| Saga steps, `Finish` | They are for one change across services, started by a request with an `Idempotency-Key`. |

`feature.json` also cannot say it: `kind` must be `http`, `saga`, `consumer` or `projection`, and no field holds an
interval.

## The decision the contract asks for

What one run changes for one tenant: which rows are due now, how each one changes, and which events that publishes.

For this feature the decision is already written in `contracts.go`, as `Run`, with the signature below. It uses only
what `factory.Env` gives today (`env.Tx`, `env.Clock`, `env.Publish`). Nothing calls it yet.

## The proposed signature

```go
func Run(ctx context.Context, env factory.Env) error
```

With a new kind in `feature.json`, for example:

```json
{"kind": "job", "every": "1m"}
```

## What the build must guarantee around it

- It registers the job once, with `Scheduler.Every(<the feature's name>, <every>, job)`, when the service is built.
  The feature's `Mount` and `NewService` in `zz_generated.go` do this, as for every other kind.
- For each run for a tenant, it makes a new trace id and opens one `Store.Transaction`, scoped with
  `platform.Scoped(tx, tenant)`. `env.Caller` holds only the tenant. `env.Clock` is the platform's clock.
- `env.Publish` goes through the outbox. The events carry an id, the trace id and the tenant, and go out only
  after the commit.
- When `Run` returns an error, or the commit fails with `platform.ErrConflict`, the transaction rolls back, nothing
  is published, and the build returns the error to the scheduler. The job runs again at its next time. The build
  does not retry inside a run.
- It writes one log line for each run of each tenant, with the tenant, the trace id and the outcome.
- A run of one tenant never sees another tenant's rows, and a failure for one tenant does not stop the run of the
  next one.
