> **Superseded** by `REFERENCE.md`, the agent's reference. Do not give this page to agents. `Allowance` and `Capacity` became settings in `feature.json`, and sagas, projections and background work have contracts of their own.

# How features are written here (one page)

**You do not write plumbing.** No HTTP handling, no transactions, no retries, no locks, no queue acknowledgements, no logs. The build writes all of that for every feature, the same way every time.

**You write small functions.** Each feature has a folder with a `feature.json` (what the feature is) and a `contracts.go`. The build reads `feature.json`, writes the plumbing in `zz_generated.go`, and asks you for a few functions in `contracts.go`. Each function makes **one decision**. The build calls it at the right moment, with everything it needs.

**The deal.** If each function is right for the feature's requirements, the feature works: the build guarantees the rest. Do not edit `zz_generated.go`. Do not change a function's signature. Run `go generate ./... && go build ./...` when you finish.

## What each function name means

| Name | The decision you make | The build then |
|---|---|---|
| `Validate` | which arguments, or combinations, are wrong | answers 400 with the field |
| `Authorize` | whether this caller may do this to this resource | answers 403, or hides another tenant's data as 404 |
| `Same` | what makes two requests the same operation | keeps the first answer and returns it for a repeat |
| `Steps` | what the operation writes, inside one transaction | commits all of it, or none |
| `Apply` | how a change turns the current row into the next one | checks the version, answers 412 on a stale one |
| `Claim` | what one request takes from a shared resource | holds the lock, so two requests never take the same thing |
| `Project` | how one event changes a read model | applies events in order, once each |
| `Allowance` | how many requests a caller may make, and how fast | answers 429 with `Retry-After` |
| `Transient` | which failures of another service may be retried | retries with growing waits, and opens the breaker |
| `Optional` | which parts of an answer the feature can live without | answers without them, and says so |
| `Identify` | the id that recognises a message delivered again | handles each message once |
| `Handle` | what one message changes | acknowledges it after the change commits |
| `Poison` | which failures will never succeed | moves the message to the dead letter queue |
| `Capacity` | how much work may wait at once | answers 429 when it is full, and loses nothing |

Tenants, trace ids, logs and authentication need no function: the build does them for every feature. Every transaction you receive already sees only the caller's tenant.

**Look at the examples** in `features/`: one for each name above.
