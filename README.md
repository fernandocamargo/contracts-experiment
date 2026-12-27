# Contracts, not plumbing

**Can a framework's contracts let cheaper AI models write correct backend features?**

A pilot experiment on a Go checkout service. A Go framework writes the plumbing of every feature: HTTP, transactions, locks, idempotency, retries, the circuit breaker, queues, sagas, logs and traces. The developer, or the model, writes only the decisions, as small functions with fixed signatures. The experiment compares that with a plain coding agent and with a prose harness, on tasks with hidden tests.

> [!IMPORTANT]
> **These are pilot numbers:** one run per cell, on four tasks that we wrote. They show a direction, not a result. Every run behind them is in [`results/`](results), and one command prints every table from it.

## Results at a glance

The same four tasks (46 hidden checks), first as a plain coding agent, then inside the contracts with their harness (setup B+):

| Model | Tier | Plain agent | Inside the contracts (B+) |
|---|---|---|---|
| GPT-6.2 Sol | everyday | 46/46 checks · $0.83 · 12.1 min · 1,191 lines | 46/46 checks · **$0.48** · **6.6 min** · **261 lines** |
| Claude Sonnet 5.5 | everyday | 46/46 checks · $0.89 · 4.3 min · 803 lines | 46/46 checks · **$0.45** · **3.2 min** · **213 lines** |
| gpt-oss 20B + qwen3-coder 30B | mid-size, open, self-hosted | 71/92 checks (77%) · **1 of 8 tasks** · $0.17 · 17.4 min · 1,280 lines | 90/92 checks (98%) · **6 of 8 tasks** · $0.11 · 11.5 min · 462 lines |
| GPT-6.3 Astra | frontier | 46/46 checks · $2.04 · 8.3 min · 799 lines | 46/46 checks · **$0.92** · **3.8 min** · **175 lines** |
| Claude Fable 5.2 | frontier | 46/46 checks · $9.77 · 24.4 min · 1,209 lines | 46/46 checks · **$2.20** · **3.8 min** · **258 lines** |

- **Above the mid-size models, every model passed every check either way.** There, the contracts cut the cost (to between 23% and 58% of the plain agent's), the time, and the lines a reviewer reads (3.8 to 4.7 times fewer).
- **The mid-size open models are where the contracts change the outcome:** 6 of 8 task runs fully right, against 1 of 8 as plain agents.
- **A prose harness, today's usual practice, did not help** the mid-size models: 63 of 92 checks and 1 of 8 tasks, with about 4 times the time of the plain agent.
- **Small models do not work yet:** qwen3 14B passed at most 3 of 46 checks in the three setups we tried, and smaller candidates did not pass our qualification.

<sub>Costs: Claude at [Anthropic's list prices](https://platform.claude.com/docs/en/about-claude/pricing) (checked on 14 December 2026); GPT-6.2 Sol and GPT-6.3 Astra at OpenAI's usage prices (we used a flat ChatGPT plan); the open models at $0.59 an hour of GPU run time. "Lines" counts the lines that the agent added in the feature's own files, without tests and without generated code. The mid-size row adds two models on four tasks: 92 checks and 8 task runs. The rows ran on different days and commits; [`records/`](records) gives each one, with the full tables.</sub>

## The idea in code

> **You write the decisions. The build writes the plumbing.**

A feature is a folder with two hand-written files. `feature.json` says **what** the feature is. This is the declaration of a real example, capturing a payment:

```json
{
  "route": "POST /payments/{id}/capture",
  "roles": ["customer", "support"],
  "status": 201,
  "resource": {"table": "payments", "param": "id"},
  "idempotent": true,
  "calls": {"provider": {"attempts": 3, "base": "100ms", "max": "1s", "timeout": "2s", "failures": 5, "cooldown": "30s"}}
}
```

`contracts.go` holds the feature's **decisions**, one small function each. The build checks every signature:

```go
// Validate requires a positive amount in a three-letter currency.
func Validate(input Input) error {
	if input.Amount <= 0 {
		return platform.FieldError{Field: "amount", Message: "must be more than 0"}
	}
	if !currency.MatchString(input.Currency) {
		return platform.FieldError{Field: "currency", Message: "must be three capital letters"}
	}
	return nil
}

// Authorize allows the payment's owner or support staff.
func Authorize(caller platform.Identity, resource Resource, input Input) error {
	if caller.Has("support") || resource.Owner == caller.UserID {
		return nil
	}
	return factory.Forbidden("only the payment's owner or support may capture it")
}

// Same treats the same payment and amount as the same capture.
func Same(input Input) any {
	return input
}

// Steps captures the amount at the provider, and records it on the payment.
func Steps(ctx context.Context, env factory.Env, resource Resource, input Input) (Output, error) {
	if resource.Status != "authorized" {
		return Output{}, factory.Conflict("the payment is not waiting for a capture")
	}
	// ... checks the amount, calls env.Provider.Capture, writes the payment, publishes "payment.captured"
}

// Transient allows retries for provider outages and timeouts. A refusal is final.
func Transient(err error) bool {
	return errors.Is(err, platform.ErrUnavailable) || errors.Is(err, platform.ErrTimeout)
}
```

Add the imports, the input, resource and output types, and a currency pattern, and that is the whole feature. From those two files, the build wires the route, the token and role checks, the tenant scope, the decoding, the `Idempotency-Key` with its stored first answer, one transaction, the row load, the provider call with its timeout, up to three attempts with backoff and jitter, the circuit breaker, the outbox, the trace id and the log line.

A saga is declared the same way. Five services: three steps in parallel, then two in order, with three undos and one deadline:

```json
{
  "kind": "saga",
  "route": "POST /orders",
  "roles": ["customer"],
  "status": 201,
  "deadline": "10s",
  "steps": [
    {"name": "price", "calls": "catalogue"},
    {"name": "fraud", "calls": "fraud"},
    {"name": "reserve", "calls": "inventory", "undo": true},
    {"name": "authorize", "after": ["price", "fraud", "reserve"], "calls": "provider", "undo": true},
    {"name": "ship", "after": ["authorize"], "calls": "carrier", "undo": true}
  ]
}
```

Each step and each undo is one function. The `key` stays the same when a step runs again after a crash, so a service that honours it as an idempotency key makes no second effect:

```go
// StepReserve holds the stock.
func StepReserve(ctx context.Context, services factory.Services, key string, state *State) error {
	reservation, err := services.Inventory.Reserve(ctx, key, state.SKU, state.Quantity)
	state.Reservation = reservation.ID
	return err
}

// UndoReserve releases the stock.
func UndoReserve(ctx context.Context, services factory.Services, key string, state State) error {
	return services.Inventory.Release(ctx, state.Reservation)
}
```

The build runs independent steps in parallel, undoes the finished ones in reverse order when a later one fails, gives each call only the time left before the deadline, stores the state after each step, and finishes or undoes every interrupted saga after a crash.

## What the framework gives every feature

| Concern | What the runtime does | Answers |
|---|---|---|
| **Identity and tenants** | Checks the token and the roles. Scopes every read and write to the caller's tenant. Another tenant's data is never visible. | 401, 403, 404 |
| **Data integrity** | One transaction per request. The outbox: events leave only after the commit. Optimistic locking with versions (`ETag`, `If-Match`). Row locks for shared, limited stock. | 412 |
| **Repeated requests** | Idempotency keys: the same key returns the first answer, and a different request, as `Same` defines it, is refused. Queue messages are handled once, by the event's id. | 422 |
| **Other services** | Typed clients for five services. Every call gets a timeout, retries of only the failures that can pass, exponential backoff with jitter, and a circuit breaker. When an optional service fails, the answer leaves that part out and says so. | 503 |
| **Load** | A rate limit per caller. A bounded buffer with workers for background work. | 429 with `Retry-After`, 503 |
| **Queues** | At-least-once delivery, handled once. Dead letters that never block the next message. Read models that apply each event once and in order, so a replay gives the same view. | |
| **Sagas** | Steps in dependency order, independent steps in parallel, undos in reverse order, one deadline, the state stored after each step, recovery after a crash. | |
| **Errors, logs and traces** | Error answers that never show internals. A trace id on every call, message and log line. One log line per request. | |

### The closed vocabulary

The developer, or the model, writes only these functions. The feature's declaration decides which ones it needs:

| `feature.json` | The functions to write |
|---|---|
| an HTTP feature (`work: steps`, the default) | `Validate`, `Authorize`, `Steps` |
| `work: apply` (a version check) | `Validate`, `Authorize`, `Apply` |
| `work: claim` (a row lock) | `Validate`, `Authorize`, `Claim` |
| `work: process` (background work) | `Validate`, `Authorize`, `Process` |
| `idempotent: true` | adds `Same` |
| `optional: true` | adds `Optional` |
| `kind: saga` | `Validate`, `Authorize`, `Same`, `Begin`, a `Step…` for each step and an `Undo…` for each step marked `undo`, `Finish` |
| `kind: consumer` | `Identify`, `Handle` |
| `kind: projection` | `Order`, `Project` |
| when the defaults do not fit | `Transient` (HTTP features, sagas, consumers) and `Poison` (consumers, projections) |

When no function fits, the agent must stop and write a `REQUEST.md` for a new contract, not plumbing. Numbers are settings, not code: rate limits, buffers, retry policies, attempts before a dead letter, a saga's deadline.

### The build is a checker too

- It checks each feature's contracts before it writes that feature's wiring. A missing contract gets an error with its decision and its signature, and a wrong one gets the right signature.
- It lists every mistake in a `feature.json` at once, and refuses two features on one route or one topic.
- It gives a new feature a stub of each contract that it needs. The wiring that it writes (`zz_generated.go`) is never edited by hand.

<details>
<summary><b>None of this is new, and that is the point</b></summary>

Every capability above is a long-standing practice: ACID transactions ([Härder and Reuter, 1983](https://dl.acm.org/doi/10.1145/289.291)), optimistic concurrency ([Kung and Robinson, 1981](https://dl.acm.org/doi/10.1145/319566.319567)), [sagas](https://dl.acm.org/doi/10.1145/38713.38742) (Garcia-Molina and Salem, 1987), the circuit breaker (Nygard, *Release It!*, 2007; [second edition](https://pragprog.com/titles/mnee2/release-it-second-edition/)), the [dead letter channel](https://www.enterpriseintegrationpatterns.com/patterns/messaging/DeadLetterChannel.html) and the [idempotent receiver](https://www.enterpriseintegrationpatterns.com/patterns/messaging/IdempotentReceiver.html) (Hohpe and Woolf, 2003), the [transactional outbox](https://microservices.io/patterns/data/transactional-outbox.html), [idempotency keys](https://docs.stripe.com/api/idempotent_requests) as Stripe made them common, [backoff with jitter](https://aws.amazon.com/blogs/architecture/exponential-backoff-and-jitter/) (AWS, 2015), HTTP's [412](https://www.rfc-editor.org/rfc/rfc9110) and [429](https://www.rfc-editor.org/rfc/rfc6585), and distributed tracing ([Dapper](https://research.google/pubs/dapper-a-large-scale-distributed-systems-tracing-infrastructure/), Google, 2010). Underneath all of it sits separation of concerns ([Dijkstra, 1974](https://www.cs.utexas.edu/~EWD/transcriptions/EWD04xx/EWD447.html)): one function, one decision.

The framework does not invent a practice. It applies the known ones the same way in every feature: some always, the rest by one line in `feature.json`.

</details>

## How strict the framework is

| Check | Result |
|---|---|
| Its own tests, under Go's race detector | 104 test cases pass (63 tests and 41 subtests; 9 of the tests are for B+'s contract linter), including a crash before and after each saga step, crashes during the undos, and a full buffer that loses nothing it accepted |
| [golangci-lint](https://golangci-lint.run/) with every [staticcheck](https://staticcheck.dev/) check, plus linters for errors, security, HTTP, context use, shadowing and formatting | 0 findings. The first run found 102, and every one was fixed in the code, with none switched off |
| staticcheck alone, every check | 0 findings |
| `go vet` | clean |
| The reference | a test fails when it misses a contract's signature, a type, or one of 14 named `feature.json` fields |

## The experiment

### The domain

A **checkout service**: orders, payments, stock, shipments, refunds, webhooks and a partner API. It sits on a small platform that gives mechanisms, never policies: a store with transactions, versioned rows, row locks and an outbox; a queue that delivers at least once, with a dead letter queue; clients for the payment provider, the carrier, the catalogue, the fraud service and the inventory; signed partner webhooks; a scheduler; and a clock that the tests control. In the tests, the in-memory platform is scripted: an outage, a refusal, a crash, a slow write, the time.

Every setup gets the same [28 team rules](checkout/TEAM-RULES.md) in eight groups: identity and tenants, data integrity, repeated requests, other services, load, queues, errors and traces, and sagas.

### The tasks

A generator makes **60 tasks**: 14 families of 4 real features, plus 4 tasks in two pairs where the first of each pair needs a contract that does not exist yet. Each task is proven with a correct solution, and the hidden tests were checked by breaking the solutions on purpose more than 30 times in all.

<details>
<summary><b>The 14 families</b></summary>

| Family | Its four features |
|---|---|
| Idempotency | pay an installment, refund a payment, pay an invoice, settle a deposit |
| Optimistic locking | rename a wishlist, edit a cart's note, change a delivery slot, set a product's badge |
| Pessimistic locking | book a restaurant table, claim a coupon, book a delivery window, allocate stock |
| At-least-once delivery | credit loyalty points, credit store balance, restock returns, load a gift card |
| Dead letters | track shipments, record chargebacks, sync warehouse counts, apply review moderation |
| Eventual consistency | an order's timeline, a shipment's history, a ticket's thread, a return's progress |
| Rate limiting | four partner reads, each with its own limit per API key |
| Backpressure | four partner imports, each with its own buffer and workers |
| Graceful degradation | order tracking, an order's fraud score, a wishlist item with suggestions, an invoice preview with tax |
| Circuit breaker | create a return label, cancel a shipment, reserve a cart's stock, release a stock hold |
| Atomicity | transfer store credit, move stock, give loyalty points, shift a budget |
| Authorization | cancel an order, reopen a ticket, approve a return, waive a fee |
| Tracing | quote a price with tax, confirm a pickup, fulfil a paid order, refund an approved return |
| Sagas | place a preorder, send a replacement, place a gift order, start a subscription |

</details>

### The setups

| Setup | What the agent gets |
|---|---|
| **0, plain agent** | A coding agent ([OpenCode](https://opencode.ai)) in setup A's codebase: the team's rules, the same tested library and four reference examples. No instructions file, no checks, no repair loop. The baseline. |
| **A, prose harness** | Today's usual practice, made as strong as we could: rules in prose, a tested library and reference examples, a linter for 20 of the 28 rules, check scripts and repair rounds. Another vendor's model (Gemini) designed it as its advocate, and its design was frozen before the runs. |
| **B, bare contracts** | The framework. Each task comes with the team's `feature.json`, and the agent writes `contracts.go`. No checks and no repair loop: it has the reference, the examples, the build's messages and the compiler. |
| **B+, contracts plus harness** | B inside the same loop as A. Every check comes from the framework's own code, none from the tasks. |
| **C, the build drives** | No chat. A driver asks the model for one JSON answer per job and writes the code itself. |
| **H, being built** | B+ with a tool that writes a whole function at once, instead of edits that need an exact text match. Not on `main` yet. |

The chat setups have the same limits: 60 minutes and 250 model steps for each task.

### How every run is scored

- The agent works in a sandbox that cannot read the hidden tests. They are copied in only after it finishes.
- The code must build, and the hidden tests run under Go's race detector inside a separate unprivileged evaluation boundary ([`checkout/runner/eval-sandbox.sh`](checkout/runner/eval-sandbox.sh)): `git diff` is captured inside the agent sandbox, `go build` and `go test` run on a copied workspace with results redirected by the trusted parent shell, and Linux runs drop to `EVAL_USER` (`evaluator`, falling back to `AGENT_USER`) with network namespace egress isolation (keeping loopback for local test servers) when supported. [`checkout/runner/linux/check-isolation.sh`](checkout/runner/linux/check-isolation.sh) verifies both boundaries with inert filesystem, egress, and loopback canaries. Because Go tests still run in-process with candidate code, concealing hidden inputs from adversarial candidate code would require an out-of-process oracle.
- A rule checker flags calls that every feature must avoid: the real clock, direct logging, direct HTTP calls.
- A change outside the feature's folder stops a task from counting as fully right.
- An independent agent, which never saw the contracts' code, sorted the 314 distinct details that the hidden tests check, to look for any bias towards the contracts. Its report is in [`records/audit-hidden-tests.md`](records/audit-hidden-tests.md).

## Read this before you quote a number

- **It is a pilot.** One run per cell, on four tasks that we wrote. The counted runs (all 60 tasks, with repeats) and harder tasks from an independent author come next.
- **The contracts start with 5 free checks.** With no agent at all, the plumbing that the build writes passes 5 of each model's 46 checks in setups B, B+ and C. The numbers include them.
- **The tasks weigh differently.** A check is one group of hidden tests, and the saga task holds 25 of each model's 46. Without it, B+ passes 40 of 42 (95%) with the mid-size models, and the plain agent 24 of 42 (57%).
- **One point works against the plain agent and the prose harness.** Their shared library's default differs from what the hidden tests expect in some details that only the task text states.
- **Costs have different bases,** as the note under the results says. **Times are rough:** the machine was busy during some batches.
- **We are not neutral.** The author designed the contracts. AI assistants from both tested vendors helped: Claude ran the experiment, and Codex sat on its design committees. Against that: open models in every setup, a protocol with every change logged, a rival setup designed by another vendor's model, and the records of every run behind these numbers, here.

## Reproduce the numbers

Every table above comes from the published runs:

```bash
python3 -I records/setup-comparison.py
```

Check the framework:

```bash
./lint.sh                                                  # golangci-lint and staticcheck, at pinned versions
go vet ./checkout/arms/b/...
go test -race -count=1 ./checkout/arms/b/...
go run ./checkout/cmd/selfcheck                           # proves the 60 tasks with their correct solutions (slow)
```

Read a task, then run it yourself. You need Go 1.27, [OpenCode](https://opencode.ai) 2.4 and [Ollama](https://ollama.com) with the base models pulled ([`models.sh`](checkout/runner/models.sh) then creates the 64K-context aliases), on macOS (a sandbox per run) or Linux (see [`checkout/runner/linux`](checkout/runner/linux)):

```bash
go run ./checkout/cmd/tasks text idempotency-2             # the task, as the agent reads it
checkout/runner/run.sh bp ollama/qwen3-coder:30b-64k idempotency-2
WAYS="0 a b bp" checkout/runner/batch.sh my-batch ollama/qwen3-coder:30b-64k 1 idempotency-2 delivery-2
python3 -I checkout/runner/report.py my-batch
```

`run.sh` takes the setup (`0`, `a`, `b`, `bp` for B+, or `c`), the model and the task. Each run's record lands in `runs/checkout/<id>/`.

## What is here

| Path | What it holds |
|---|---|
| [`checkout/arms/b`](checkout/arms/b) | **The Go framework:** its runtime (`factory/`), its build (`cmd/generate/`), its [reference](checkout/arms/b/REFERENCE.md), its [design](checkout/arms/b/DESIGN.md) and nine example features. `plus/` is setup B+'s harness. |
| [`checkout/platform`](checkout/platform) | The platform that every setup gets, and its test doubles. |
| [`checkout/TEAM-RULES.md`](checkout/TEAM-RULES.md) | The 28 team rules. |
| [`checkout/tasks`](checkout/tasks), [`checkout/hidden`](checkout/hidden) | The task generator and the hidden tests. |
| [`arms/a/harness`](arms/a/harness) | Setup A's prose harness. |
| [`checkout/arms/c`](checkout/arms/c) | Setup C's driver. |
| [`checkout/runner`](checkout/runner) | The runner: workspace, sandbox, agent, scoring. |
| [`results/`](results) | The records of the 160 runs behind the published numbers, without the agents' workspace copies. Each run's `diff.patch` holds its changes. |
| [`records/`](records) | The current protocol, the analysis of each batch, and the script that prints every table. |
| [`PROTOCOL.md`](PROTOCOL.md) | An earlier draft of the protocol. The current one is [`records/protocol.md`](records/protocol.md). |
| `arms/b`, `cmd`, `hidden`, `platform`, `runner`, `spec`, `selfcheck`, `BUILD-REPORT-*.md` (at the root) | The first task set and the build reports, from 10 December, kept for history. |

## What comes next

1. **Setup H**, which replaces the exact-text edit step, where small models fail most.
2. **The counted runs:** all 60 tasks in every setup, with repeats, after the protocol is frozen.
3. **Harder tasks** from an independent author.
4. **A model fine-tuned on the framework alone,** on rented hardware. An idea, not a result yet: no model here could have seen these contracts in training (the code was private until 14 December), and in the 44 of 48 contract runs where the agent ran the build, the build reported no error in the framework's vocabulary. All 48 built at the end.

The aim is not to prove the idea right. It is to settle the question, with numbers that anyone can check.
