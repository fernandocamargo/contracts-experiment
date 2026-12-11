# Way B design: the factory

The counterpart of way A's `DESIGN.md`. Written by the curator from the author's design (the senior and the intern, #1294 to #1296; contracts as a living layer, #1324 to #1327).

## The idea in one paragraph

Each feature is a folder with two files the team owns: `feature.json` says **what** the feature is (its kind, its route or topic, its roles, which concerns it has and their parameters), and `contracts.go` holds **the feature's decisions**, as small functions with fixed names and signatures. The build (`go generate`) reads `feature.json` and writes `zz_generated.go`: the whole pipeline of the feature, calling the runtime for every policy and the contracts for every decision. The agent writes only `contracts.go`.

## The parts

| Part | Path | What it does |
|---|---|---|
| **Runtime** | `factory/` | The tested policies: tracing, authentication, tenant scope, idempotency, transactions, version checks, locks, retries with backoff and jitter, the circuit breaker, degradation, rate limits, bounded queues, deduplication, dead letters, projections, logs. The same quality bar as way A's kit: tested under the race detector. |
| **Build** | `cmd/generate/` | Reads every `features/*/feature.json`, writes each feature's `zz_generated.go`, a stub `contracts.go` when it is missing, and the route and consumer tables. |
| **Contracts** | `features/*/contracts.go` | The decisions. The agent's only file. |
| **Reference** | `REFERENCE.md` | For agents first: every contract's purpose, signature, what the build guarantees around it, an example, and the mistakes to avoid. Plus how to ask for a contract that does not exist (#1326). |
| **Examples** | `features/` | One feature per concern, correct, with the hidden tests' behaviour. |

## The pipeline the build writes

**HTTP feature:** trace id → authentication (401) → role check (403) → tenant scope → rate limit (429) → decode (400) → `Validate` (400) → `Authorize` (403, or 404 across tenants) → idempotency (`Same`; replay, or 422) → transaction (`Steps`, `Apply` with the version check, `Claim` with the lock) → calls to other services through the resilient client (`Transient`, backoff, breaker; `Optional` parts degrade) → answer → one log line.

**Consumer:** trace id → tenant from the message → `Identify` (deduplication) → transaction (`Handle`, outbox) → acknowledge; on failure, `Poison` or the attempt limit sends it to the dead letter queue → one log line.

**Projection:** `Project` applies each event once and in order; a replay gives the same view.

## What the agent never writes

HTTP handling, decoding, status codes for the rules, transactions, locks, version checks, idempotency storage, retries, backoff, the breaker, rate limits, buffers, acknowledgements, dead letters, trace ids, logs, time, tenant scoping.

## What the agent always writes

The decisions, in `contracts.go`: what is invalid, who may act, what makes two requests the same, what the change writes, what one request takes, which failures may pass, what the feature can live without, what one message changes, which failures never pass, how an event changes a view.

## When no contract fits (#1326)

The agent does not write plumbing. It stops and writes `REQUEST.md` in the feature's folder: what the missing contract must decide, a proposed signature, and why no existing contract fits. A human adds the contract to the runtime, the build and the reference.

## Fair to way A

- The runtime and way A's kit cover the same fourteen concerns, at the same test standard.
- Both arms get the same platform, the same team rules, the same examples (in each arm's own form) and the same features.
- Way B gets no hooks, no repair loop and no reviewer. It has the compiler and its reference. That asymmetry is the point being tested, and the article says so.
