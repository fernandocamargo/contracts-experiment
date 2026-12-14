# Request for a contract

Feature: `expire-seat-holds`. It waits for a contract for work that runs on time. This folder has no
`feature.json` and no `contracts.go`, and I wrote no plumbing.

## The need

The task says:

> This work runs on time, not on a request.

> Register a job with Scheduler.Every, to run every 1 minute(s). The platform runs it for each tenant.

> Register the job in NewService. Follow every rule in checkout/TEAM-RULES.md: time comes from the Clock, every read
> and write of the tenant's rows goes through platform.Scoped, and each run of the job for a tenant gives one log line.

In each run, for the tenant that the run gets:

> 1. Every row whose status is "held" and whose createdAt is 10 minutes or more before now, by the Clock,
>    gets the status "expired". Keep every other field.
> 2. In the same transaction, publish the event `hold.expired` with {"holdId": "<id>", "eventId": "<the row's eventId>"}.
> 3. A row changes once, with one event, also when the job runs again.
> 4. Rows of other tenants are not this run's.

So the feature needs something to start it on time (`platform.Scheduler.Every`, with a `platform.Job` that gets
`ctx` and `tenant`), a transaction that is scoped to that tenant, an outbox, a trace id and one log line for each
run. No request and no message starts it.

## Why no contract fits

The generator accepts four kinds (`kind must be http, saga, consumer or projection`). I checked each one:

| Contract | Why it does not fit |
|---|---|
| HTTP `Steps`, `Apply`, `Claim` (Part 2) | They run when a caller sends a request to a `route`. This work has no route, no token, no caller, no input and no answer. The tenant comes from the scheduler, not from a token. |
| HTTP `Process` (Part 2.9) | It is background work, but a request must be accepted first (202), and it runs with the caller of that request. Nothing here sends that request every minute. |
| Saga (Part 3) | It starts from a route with an `Idempotency-Key`, and its steps call other services. This work calls no service, and has nothing to undo. |
| Consumer `Identify`, `Handle` (Part 4) | `Handle` has the right shape (one transaction, scoped to a tenant, `env.Caller` holds only the tenant), but a message of a `topic` starts it. No topic carries a message every minute for each tenant, and I must not publish one with a timer. |
| Projection `Order`, `Project` (Part 5) | `Project` reads nothing and may not use the clock. This work is a decision about the clock. |

What is missing is the trigger, and the plumbing around it. All of it is what `contracts.go` must never hold:
`Scheduler.Every` in `NewService`, `Store.Transaction`, `platform.Scoped` (ban B01), the `Logger` line (ban B01),
and the trace id of a run. So I stopped here.

## The decision the contract asks for

One decision: **what one run of the job changes for one tenant, at the clock's time.**

For this feature: which holds are too old (status `held`, `createdAt` 10 minutes or more before
`env.Clock.Now()`), what they become (status `expired`, every other field kept), and which event tells it
(`hold.expired` with `holdId` and `eventId`).

The name of the job and its interval are settings, not decisions. They belong in `feature.json`, like a consumer's
`topic` and `attempts`:

```json
{"kind": "job", "every": "1m"}
```

| Field | Meaning |
|---|---|
| `kind` | `job`: work that runs on time, for each tenant |
| `every` | the interval that the build gives to `Scheduler.Every`. The job's name is the folder's name (`expire-seat-holds`). |
| `calls` | the policy of each service, as in Part 2 (this feature calls none) |

## The proposed signature

```go
func Run(ctx context.Context, env factory.Env) error
```

`env` is the same `factory.Env` that `Handle` gets: `env.Tx` is scoped to the run's tenant, `env.Caller` holds only
the tenant, `env.Clock` is the clock, and `env.Publish` sends an event when the transaction commits. The contract
needs no new type from the build.

With that contract, this feature's `contracts.go` would be only this (a sketch, not in the build):

```go
// Run expires the tenant's holds that are 10 minutes old or more, and tells it with one event for each.
func Run(ctx context.Context, env factory.Env) error {
	limit := env.Clock.Now().Add(-10 * time.Minute)
	type due struct {
		key string
		row map[string]any // the whole row, so every other field stays
	}
	var expired []due
	var failure error
	err := env.Tx.Scan("seat-holds", "", func(key string, raw json.RawMessage) bool {
		var hold struct {
			Status    string    `json:"status"`
			CreatedAt time.Time `json:"createdAt"`
		}
		row := map[string]any{}
		if failure = json.Unmarshal(raw, &hold); failure == nil {
			failure = json.Unmarshal(raw, &row)
		}
		if failure != nil {
			return false
		}
		if hold.Status == "held" && !hold.CreatedAt.After(limit) {
			expired = append(expired, due{key, row})
		}
		return true
	})
	if err != nil {
		return err
	}
	if failure != nil {
		return failure
	}
	for _, each := range expired {
		each.row["status"] = "expired"
		if _, err := env.Tx.Put("seat-holds", each.key, each.row, platform.Any); err != nil {
			return err
		}
		if err := env.Publish("hold.expired", map[string]any{"holdId": each.row["id"], "eventId": each.row["eventId"]}); err != nil {
			return err
		}
	}
	return nil
}
```

A row changes once, with one event, because the decision reads the status in the same transaction that writes it:
the next run sees `expired` and skips the row.

## What the build must guarantee around it

The plumbing that the team writes once, for every feature of the kind `job`:

1. **Registration.** `NewService` calls `deps.Scheduler.Every(<folder's name>, <every>, job)` once for the feature.
   The feature starts no goroutine and no timer.
2. **The tenant.** For each call of the job, the build opens one `Store.Transaction` and gives `Run` the transaction
   as `platform.Scoped(tx, tenant)`, with the `tenant` that the scheduler gives. `Run` never sees a row of another
   tenant (rules 3 and 4). `env.Caller` holds only that tenant.
3. **One transaction, with the outbox.** Everything that `Run` writes commits together, or nothing does.
   `env.Publish` goes through `tx.Publish`: the events go out only after the commit, and never when `Run` returns an
   error (rules 5 and 6). The build adds the message's id, its topic, the trace id and the tenant.
4. **Time.** `env.Clock` is `deps.Clock`. Nothing in the run uses `time.Now` (rule 23).
5. **The trace id.** No request brings one, so the build makes a new trace id for each run of each tenant. It goes to
   the context, to every published event and to the log line (rule 21).
6. **One log line.** Each run of the job for a tenant gives one line through `deps.Logger`, with the job's name,
   the tenant and the outcome (rule 22). No internal error text in a place that a caller can read (rule 20).
7. **Failures.** The build returns the error of `Run` to the scheduler, after the rollback and the log line. It does
   not retry: the platform runs the job again at its next time. A failure for one tenant does not stop the run of
   another tenant.
8. **Runs that overlap.** The platform runs a job on one instance. If two runs for the same tenant can still be
   active at the same moment, the build must make them wait for each other (or the store's transaction must do it),
   so a hold never gets two `hold.expired` events.
9. **Other services.** With `calls` in `feature.json`, `env.Provider` and the others get their timeout, retries and
   circuit breaker, as in a consumer's `Handle` (rules 11 to 14). This feature calls none.
10. **The reference and the checks.** A Part for `"kind": "job"` in `REFERENCE.md`, the stub of `Run` in the
    generated `contracts.go`, and `contractcheck` rules for it (B01 applies as it is; B07 for the stub).
