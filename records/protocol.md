# Protocol: prose or code as the agent's primary source (draft 2)

*For the third article (#1292 to #1299). Draft by the curator, for the author's review. Nothing in it runs until he approves it. After his approval, this file is frozen and published before the first counted run: that is the pre-registration.*

*Draft 2 (11 December) replaces the first task set (one endpoint shape with different names) with the checkout service of [scenario.md](scenario.md). Draft 1 is in the git history of this file. Section 13 lists what changed and why.*

## 1. The question

When an agent adds many features to a real backend service, what should be its primary source of guidance: prose, or code?

The question is not whether a harness helps (#1374). Tools around a model help. The question is what sits at the center. Is it rules in prose, which the model must read and follow? Or rules in code, which the build enforces? So there are three ways:

- **Way A, prose at the center:** the team's rules live in prose, in a tested library and in tools around the model. The tools are instructions, examples, a linter, check scripts, repair loops and a reviewer. The model writes the whole feature, and wires the library's policies into it.
- **Way B, the bare contracts:** the build writes the plumbing. The model only fills in small functions with fixed signatures, one decision each. The build checks each signature, and the compiler checks the rest. No other tool helps the model.
- **Way B+, the codebase as the harness:** way B, plus the same kind of loop as way A's. Its checks come from the framework's own code. It is the thesis in its full form: the code is the primary source, and the code also drives the harness.

Two more ways came from the author (#1467 to #1477). Their specification is [spec-ways-0-and-c.md](spec-ways-0-and-c.md):

- **Way 0, plain Go, bare:** way A's codebase without way A's harness. One agent run, the same shape as way B. It is the "no contracts, no help" baseline.
- **Way C, the build drives:** the contracts with no chat loop. The driver calls the model once for each job, and a schema holds every answer. It tests the thesis that human language is a poor interface between people and agents.

Way A against way B+ is the core test: the same kind of harness, around prose or around code. Way B against way B+ shows what the framework's tools add to the contracts. Way 0 against way B is contracts or not, with no help. Way A against way C is the community's practice against the thesis in full.

The experiment tests the environment, not the model (#1300). Every model is an open model that anyone can run again.

## 2. Hypotheses

Stated before any counted run. Each one can fail.

- **H1.** With the same model, way B passes every hidden check on more tasks than way A.
- **H2.** The weakest model on way B passes every hidden check on at least as many tasks as the middle model on way A.
- **H3.** Way B breaks fewer team rules than way A, with every model.
- **H4.** A person reviews fewer lines per task on way B than on way A.
- **H5.** Way B costs fewer tokens per fully passing task than way A, with every model.
- **H6.** The weakest model on way B fully passes at least as many tasks as the strongest model on way A (#1301). It is the hardest test for way B. It is also the one most likely to fail.
- **H7.** When ways B and B+ have no contract for a feature, the agent asks for one (`REQUEST.md`) and writes no plumbing (#1326). This holds in most runs of the strong and strongest models.

- **H9.** With the same model, way B+ passes every hidden check on more tasks than way A. This is the core test (#1374).
- **H10, exploratory.** With the same model, way B+ passes every hidden check on more tasks than way B. So the framework's tools add to the contracts.
- **H11.** With the same model, way B passes every hidden check on more tasks than way 0.
- **H12.** With the same model, way C passes every hidden check on at least as many tasks as way B+. Way C's lower token use is close to certain by design, so we report it as a property, not as a win.
- **H13, exploratory.** The weakest model in way C fully passes at least as many tasks as the strongest model in way A.
- **H14, exploratory.** At least 99 % of way C's answers have no failure of kinds 2 to 4 (spec, section 3.10), with every model.
- **H8, exploratory** (#1372, #1373). The gap between the ways narrows as the model's strength rises. The strength of a model is its public SWE-bench Verified score, with the source and the date, fixed before the first counted run. The two ends give the points (section 3).

We also record what we did not predict: the kinds of errors in each way.

## 3. Design: two ends, three models, five ways

**Two ends** (#1371). The model's strength can change the size of the difference between the ways. So we test both ends of the range: the cheapest models, which run without limits, and the most expensive ones.

- **The free end** is the main experiment: three open models that run on the author's Mac, as often as needed. The grid and the runs below are the free end.
- **The expensive end** follows: frontier models through the author's own subscriptions, on as many tasks as their tokens allow. Section 14 lists what the author decides for it. Its runs use the same runner, settings and limits.

The free end's grid:

| | Way 0: plain Go, bare | Way A: prose | Way B: bare contracts | Way B+: the codebase as the harness | Way C: the build drives |
|---|---|---|---|---|---|
| **The strongest model** | 0-strongest | A-strongest | B-strongest | B+-strongest | C-strongest |
| **The middle model** | 0-middle | A-middle | B-middle | B+-middle | C-middle |
| **The weakest model** | 0-weakest | A-weakest | B-weakest | B+-weakest | C-weakest |

Each model runs in every way, so the difference between the columns is the environment. The comparisons that carry the article:

- **Same model, prose against the codebase as the harness** (H9): A against B+, model by model.
- **Same model, prose against the bare contracts** (H1), and **what the framework's tools add** (H10): B against A, and B+ against B.
- **Do the contracts close the gap between models** (H2): A-middle against B-weakest.
- **A-strongest against B-weakest** (H6, #1301): the strongest model inside the strongest prose harness, against the weakest model inside the bare contracts.
- **Contracts or not, with no help** (H11): 0 against B. **A chat agent or a driver** (H12): B+ against C.

**Runs:**

| Part | Runs |
|---|---|
| Pilot (section 12): one task of each of 5 families, in each of the 15 arms | 75 |
| Main run: 60 tasks in each of the 15 arms | 900 |
| Variation: one task of each of the 14 families, two more times in each arm | 420 |
| Request runs (section 5.4): 2 tasks, in ways B and B+, for each model. In way C, H7 holds by construction | 12 |
| **Counted** | **1,407** |
| Diagnostics of way C (spec, section 4): five variants on the 14 variation tasks, every model, never counted | 210 |

The pilot only checks the setup and the cost. Its results do not count.

## 4. The service

A **checkout service** in Go: orders, payments, stock, shipments, refunds, webhooks and a partner API ([scenario.md](scenario.md)). It lives in a repository of its own, with:

- **The platform** (`checkout/platform`), the same for both ways. It gives mechanisms, never policies:
  - a store with transactions, versioned rows, row locks, scans and an outbox.
  - a view of a transaction that sees one tenant only (`platform.Scoped`).
  - a queue that delivers at least once, and a dead letter queue.
  - clients for the payment provider, the carrier, the catalogue, the fraud service and the inventory, which can fail or refuse.
  - partners with shared secrets (signed webhooks), and a scheduler for timed work.
  - a clock the tests control, identity, a logger and trace ids.
- **In-memory versions of all of it** (`checkout/platform/memory`), which the tests script: a failure, an outage, a refusal, a crash, a slow write, the time.
- **The team's 28 rules** (`checkout/TEAM-RULES.md`), the same for both ways. They come in eight groups: identity and tenants, data integrity, repeated requests, other services, load, queues, errors and traces, sagas.

The rules cover fifteen concerns:

- idempotency, atomicity, optimistic locking and pessimistic locking
- eventual consistency, at-least-once delivery and dead letters
- rate limiting, backpressure, circuit breakers with backoff, and graceful degradation
- tracing, authentication with authorization, multi-tenancy, and sagas

## 5. The tasks

### 5.1 The families

**One task = one real feature.** A generator makes every task from a fixed seed, so anyone can make them again (`go run ./checkout/cmd/tasks list`). The tasks come in **14 families**, one for each main concern, with **4 variants** each: 56 tasks. The variants of a family differ in their domain, their rules and their numbers, as features of one kind differ in a real team. Each task also carries two to five other concerns.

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

No task repeats an example of either way.

### 5.2 What the agent reads

Each task has **one text, the same for both ways**. It gives the route or the topic, who may call, the data's shape and the request. It gives each step, each answer with its status, and the events. It also gives the numbers: retries, waits, limits and deadlines. When a hidden check depends on a detail, the text states that detail. For example, the text says how much jitter a wait may have, and that every failed attempt counts toward the breaker.

Way B also gets the same facts as the team's `feature.json`. Way B's run adds the folder, the reference and the build command. Way A's run adds the folder.

### 5.3 The hidden tests

No agent sees the hidden tests. They check behaviour only, through HTTP, the queue and the scheduler, never the code. So they are the same for both ways. A feature only has to export `NewService(deps platform.Dependencies) platform.Service`.

The tests come in **groups**: from 1 to 25 a task, 382 in all. Each group checks many things. Every family's tests also check the shared rules. They check 401, 403, another tenant's data as 404, safe error messages, and one log line with the trace id and the tenant. Many groups run requests at the same moment: 200 buyers for 50 seats, 60 transfers in both directions, 20 requests with one idempotency key.

**Each task is proven before any agent sees it.** For each task, a self-check builds a fresh workspace as the runner does. It puts in a correct solution, and runs the hidden tests. Every task passes. The correct solutions are way B's contracts for the 56 tasks, and plain Go in way A's layout for the 4 growth tasks. To check that the tests can fail, we broke the solutions more than thirty times on purpose, in the references and in way B's runtime. Examples: no lock, no version check, no deduplication, undos in the wrong order. Every broken solution failed its hidden tests.

### 5.4 Growing the factory (scenario decision 7)

Four more tasks come outside the fourteen families, in two pairs. **Signed webhooks:** tell a partner that its order shipped, then about a refund. **Timed work:** expire seat holds, then cancel unpaid orders. In all: 60 tasks.

On way A, they are ordinary tasks. On way B, the first task of each pair needs a contract that does not exist yet:

1. **The request run.** The agent gets the task. Way B's reference tells every agent, in every task, to write `REQUEST.md` when no contract fits. The run measures H7: did the agent ask for the contract, and did it stay away from plumbing?
2. **The human step**, outside the runs. The author, or the curator in his name, adds the contract to the build, the runtime and the reference, from the request. We record its size and the time it took.
3. **The feature run.** The agent writes the feature with the new contract. The second task of the pair then needs no request.

## 6. The ways

### Way A: the harness

**Its design is not ours.** Gemini 4 Neon, in Antigravity, designed it as way A's advocate. Its brief asked for the strongest harness it could build. It then reviewed its own design at its highest setting. When the fifteenth concern arrived, it extended the design for sagas. We use its design as it is, frozen at its commit `e0865f7`:

- `AGENTS.md`, the always-loaded instructions (42 lines), and `KIT-API.md`, the kit's signatures.
- a tested policy kit: `httpkit`, `resilience`, `idempotency`, `ratelimit`, `backpressure`, `consumer`, `saga`.
- four complete examples, and skills for OpenCode.
- `rulecheck`, a linter for the team rules.
- `check.sh`: the build, `go vet`, `rulecheck`, a test file in every feature, and the tests under the race detector.
- `run-task.sh`: a first phase, then up to two repair rounds with the failing checks. Then a read-only reviewer and one fix round, except for the 8B model. All of it within 20 minutes and 30 model turns.

The author kept the kit (#1344): serious teams have internal libraries. So the question is: **with the same policies available, which is better: the agent wires them into every feature, or the build wires them?**

### Way B: the contracts

The build owns the plumbing. The team writes each feature's `feature.json`. It holds the kind (an HTTP route, a saga, a consumer, a projection), the route or topic, the roles and the settings. `go generate` checks the feature's contracts against one vocabulary, and writes the feature's wiring (`zz_generated.go`) and a stub of each contract. The agent writes only the contracts, in `contracts.go`. For example, a lock on a shared resource:

```go
func Validate(input Input) error
func Authorize(caller platform.Identity, resource Resource, input Input) error
func Claim(ctx context.Context, env factory.Env, resource Resource, input Input) (Resource, Output, error)
```

The policies live in the runtime (`factory/`), tested once under the race detector. The agent's guide is `REFERENCE.md` (685 lines): every contract with its decision, its signature, what the build guarantees, an example and the mistakes to avoid. A test fails when the reference misses a contract, a type or a setting of the build.

**Way B has no hooks, no repair loop and no reviewer.** It has one OpenCode run, the build's messages, the compiler and its reference. That asymmetry is part of what we test, and the article says so.

### Way B+: the codebase as the harness

Way B+ is way B with a harness around it, built from the framework's own code (#1373, #1374). Three rules keep it fair:

1. **The same loop as way A.** Way B+ runs through a copy of the structure of way A's `run-task.sh`. It has a first phase, and up to two repair rounds with the failing checks. Then a read-only reviewer and one fix round run, except for the 8B model. All of it fits in 20 minutes and 30 model turns. So way A and way B+ differ in what sits at the center, not in the loop around it.
2. **Checks from the code, never from the tasks.** The checks are the generator's messages, the compiler, `go vet`, and a contract linter. Each linter rule comes from one "mistake to avoid" in `REFERENCE.md`. For example: `Project` reads and calls nothing. `Apply` does not write its resource. A saga step passes its key to the service. `contracts.go` holds no plumbing. A hook runs the checks after each edit, as way A's plugin does. No check knows a task, and none comes from the hidden tests.
3. **Built and frozen before the pilot.** The curator builds it, so before the freeze, way A's designer reviews its checks for any task knowledge. Way B and way B+ freeze together, at the same point as way A.

**As built (11 December, `f85d1c4`).** Way B+ lives in `checkout/arms/b/plus/`:

- `scripts/run-task.sh`: way A's loop, copied. 64 lines differ, all of them checks, pointers to files, and paths. Way A's copy backs up the feature files before its fix round, but its backup skips `./arms/`, where way A's features live. Way B+ backs up its own feature folders. We note way A's case for its tuning round, and do not change it.
- `scripts/check.sh`: the generator, the compiler, `go vet`, `contractcheck`, and the race tests of the features. It also fails a feature folder with no contracts and no `REQUEST.md`, and a contract still left as its stub. Way A's check passes in both cases (mini-pilot 1).
- `contractcheck`: six rules (B01 to B06), one for each "mistake to avoid" of the reference. It finds nothing in way B's nine examples, and nothing in the contracts of the trials.
- An after-edit plugin, a read-only reviewer, two commands and a 30-line `AGENTS.md`, each the same shape as way A's.
- Five skills, each a digest of one part of `REFERENCE.md` (since `1047f66`). A test checks that each skill cites a part that exists. Each name in backticks must be in the reference or in the skill's example, or be a path that exists (`826bce4`).

### Way 0: plain Go, bare

Way A's codebase without its harness, as way A's designer approved (#1476). The workspace is an allowlist: the platform, the team rules, the kit, `KIT-API.md` and the four examples. No `AGENTS.md`, no skills, no scripts and no loop. Way 0's copy of `KIT-API.md` gets the map of the examples from `AGENTS.md`. One OpenCode run, with bare way B's configuration. Details: [spec-ways-0-and-c.md](spec-ways-0-and-c.md), section 2.

### Way C: the build drives

No chat loop. The driver runs seven stages. They are the manifest of the slots, the work order from the task's text, the declarations, the fills, the checks, the repairs and the finish. Each call to the model has one job, and Ollama's `format` holds each answer to a JSON Schema. The fill calls get the reference's text as data, so way B+ against way C changes the interface, not the knowledge. The driver writes each answer with `go/ast`. So way C makes no edit errors, and the article says so. Repairs stop at the shared budget (250 calls, 60 minutes) or the stall rule. Details: [spec-ways-0-and-c.md](spec-ways-0-and-c.md), section 3.

### The models

The free end: three open models that run on this Mac, as often as needed (#1300 to #1303, #1368):

| Model | Where | Why |
|---|---|---|
| `qwen3-coder:30b` (Alibaba, 30B with 3B active) | Ollama, local | Built for coding agents, with tool calls. The middle model by the ranking below. |
| `gpt-oss:20b` (OpenAI's open weights, 21B with 3.6B active) | Ollama, local | Strong at tool calls. It replaced DeepSeek (see below). The strongest model by the ranking below. |
| `devstral:24b` (Mistral, 24B) | Ollama, rented GPU | **Out (#1466):** it makes no tool call that OpenCode parses. The weakest model is open: see section 13, the freeze. |

**The ranking is not ours.** Before the first counted run, we rank the three by their public SWE-bench Verified scores. We record the source and the date. The top one is "the strongest" in H6, and the last one is "the weakest".

**The ranking (#1459, 12 December).** From [research-models-and-tools.md](research-models-and-tools.md):

| Rank | Model | SWE-bench Verified | Source |
|---|---|---|---|
| The strongest | `gpt-oss:20b` | 53.2 % at medium reasoning (60.7 % at high) | OpenAI's model card, [arXiv 2508.10925](https://arxiv.org/html/2508.10925v1), Table 3, 2025-08-05 |
| The middle | `qwen3-coder:30b` | 51.9 % | Nebius with OpenHands v0.54.0, [blog](https://nebius.com/blog/posts/openhands-trajectories-with-qwen3-coder-480b), 2025-12-23 |
| The weakest | `devstral:24b` | 46.8 % | Mistral with OpenHands, [announcement](https://mistral.ai/news/devstral), 2025-05-21 |

- **The score at our setting counts.** Our runs set no reasoning level for `gpt-oss:20b`, so Ollama's template gives it "Reasoning: medium". So its medium score counts, not its best one. That OpenCode sends no level is inferred from its configuration: no way sets a reasoning option.
- **The top two are almost level.** 1.3 points apart, from two different setups, one of them the vendor's. The article says so. H6 and H8 name `gpt-oss:20b` as the strongest, but no claim rests on a large gap between the two.
- **The weakest model changed after the pilot (#1460).** `llama3.1:8b` has no public score, and it changed no line in 13 of 15 pilot runs. A model that fails in every way shows no difference between the ways. The author left the choice to the curator, who chose `devstral:24b`: the one candidate with a public score below the other two, tool calls and an Ollama tag ([research-models-and-tools.md](research-models-and-tools.md), section 1.2).
- **The range is narrow:** 46.8 % to 53.2 %. "The weakest" means weaker, not weak. The expensive end gives the wide range (section 3).
- **Before any counted run,** a smoke test proves that `devstral:24b` makes tool calls in OpenCode in all three ways. Way A's loop has a hint for its small model, which names `llama3.1:8b`. Way B+ copies it. Whether `devstral:24b` gets that hint is way A's design, so its designer decides ([notice-gemini-weakest-model.md](notice-gemini-weakest-model.md)).

**The floor.** The weakest model must be able to drive the agent: read a file, edit a file, run a command. In the setup trials (10 December), `qwen2.5-coder:1.5b` and `qwen3:0.6b` made no tool call, and `llama3.1:8b` did. So `llama3.1:8b` was the floor. In pilot 1 it could call the tools, but it changed no line in 13 of 15 runs. So a model that can call tools is not enough: it must also change code (#1460).

**Why not DeepSeek.** We first chose `deepseek-v4.1-flash-free`, through OpenCode's free tier. That tier has a usage limit: mini-pilot 1 stopped after about six runs, with a wait of about 14 hours ([mini-pilot-1.md](mini-pilot-1.md)). The author asked for models that run without limits (#1368), and only local open weights do.

**Context.** Both ways use the same model settings, from way A's design. Each model runs as an Ollama alias that fixes its context in the model, so no server setting can shrink it (`checkout/runner/models.sh`). The aliases are `qwen3-coder:30b-64k` and `gpt-oss:20b-64k` with 64K tokens, and `llama3.1:8b-32k` with 32K.

**Limits we know now:** OpenCode on this machine also lists models through Google Vertex. We do not use them: that access is not part of a personal, public experiment.

## 7. One run

The runner (`checkout/runner/run.sh <a|b> <model> <task>`) does these steps:

1. It makes a fresh workspace with only what the way may see: `go.mod`, the platform, the team rules, and the way's folder. The hidden tests and the task generator are not in it. A git commit marks the start.
2. It starts the agent through OpenCode 2.4 (`opencode run --auto --standalone --archived`). The settings are the same for both ways:
   - **Plain tools**: OpenCode's experimental code mode is off.
   - **The same models and context**, from way A's settings.
   - **One working instruction for every run:** *"Work with your tools now: read the files you need, edit the code, and run the build. Do not stop to describe a plan. Do not stop until the build passes."*
   - OpenCode denies edits to the platform, the team rules and each way's own machinery.
3. **Way A** runs through its own `run-task.sh`, with its phases. **Way B** runs one OpenCode call. **Way B+** runs through the same loop as way A, with its own checks. All three get **60 minutes** of wall-clock time and **250 model steps** (#1458). The loops of ways A and B+ get the steps as their turns, and way B's one call as its agent's steps.
4. No internet except the model's API. No human help.
5. After the run, the experiment's own scripts check the work, not the agent:
   - **the build** (for way B, the generator and then the compiler, as the team's CI would run them).
   - **the hidden tests**, copied in only now, under the race detector, with a 10-minute limit.
   - **the rule checks** on the agent's files: time outside the Clock, logging outside the Logger, direct HTTP calls.
   - **the lines** the agent added or changed, without generated files and test files.
   - **any change outside the agent's folders**.
   - for way B, whether the agent wrote `REQUEST.md`.
6. **A check group that did not pass counts as failed**, also when the build failed or the tests stopped.
7. We keep everything: the full transcripts, the diff, the test output, the tokens and the time.

Runs go one or two at a time on the Mac. We shuffle their order, so no arm always runs when the machine is quiet.

## 8. Measures

**Primary:** the share of tasks where **every hidden check group passes**.

**Secondary:**

- the share of hidden check groups passed.
- team rules broken: rule findings, and changes outside the agent's folders.
- lines a person must review.
- tokens in and out per task, and per fully passing task.
- tool calls per task, and the calls to tools that the agent does not have (#1460).
- time per task.
- for way B's request runs: a request written, and no plumbing written (H7).
- for the growth pairs: the size of each new contract (lines in the build, the runtime and the reference) and the time it took.
- the kinds of errors, sorted after the runs into a list we publish with the data.
- for way C: the calls per task, and the failed answers by kind (spec, section 3.10).
- for way C: the share of the task's text that no slot took.
- for every way: the edit errors.
- for ways B and B+: the generator's vocabulary errors in order, for the training gap (section 11).

## 9. Analysis

- For H1, H2 and H6: the difference in the primary measure, with a 95% interval from a bootstrap over tasks. Each task appears in every arm, so we compare the arms task by task.
- For H3 to H5: medians and intervals per arm.
- For H7: the count of request runs that asked for the contract, per model. Six runs only, so we report them as they are.
- The variation runs tell us how much one model varies on one task. We report it beside every comparison.
- For H8: each way's share of fully passed tasks against each model's strength, with its interval, from both ends. With five or six models, we describe the shape (the gap narrows, stays, widens, or the lines cross). We fit no curve, and we claim no law.
- No other test decides the result. We label anything else we find as exploratory.
- **A hypothesis holds** only if its whole interval is on its side. Otherwise we say it did not hold, or that the data cannot tell.

## 10. Fairness

- **Its advocate built way A**, from its own brief, and we froze its design before the pilot.
- **Way B+ copies way A's loop**, and its checks come only from the framework's reference. Way A's designer reviews them before the freeze. When the fifteenth concern (sagas) arrived, way A's designer got it too, and extended its kit.
- **The same platform, the same team rules, the same task texts and the same limits** for both ways. The platform's later additions (partners and the scheduler) went to both ways at once.
- **We wrote the hidden tests before any counted run,** and no agent sees them. They check behaviour only.
- **An independent audit checked every detail of the hidden tests** against the team rules and way A's kit (section 13). Where the rules are silent, the tests accept every defensible answer.
- **When a hidden check depends on a detail, the task text states it.** Two such details came to light while we wrote the tests. One is how much jitter a wait may have. The other is how the breaker counts attempts. We added both to every task's text before any run.
- **No task repeats an example** of either way.
- **Tuning rounds are equal** for both ways, and we log every change.
- **When a shared rule changes after the freeze,** each way's designer may update its design for that change only. We log every such update.
- **The pilot may repair the setup** (a broken script, a missing file), never a way's design. We log every repair.
- **We publish everything,** win or lose: the protocol, the repository, every transcript, every diff, every number, as a record page like the articles' backstage.

## 11. Threats to validity

- **The tests were proven on way B's solutions.** The 56 references are way B contracts (the 4 growth ones are plain Go). A hidden check could reward a reading of a task that suits way B. Against it, the tests check behaviour only, and every detail they check is in the text. The pilot also runs way A on every family it samples. When a task's text proves unclear, we correct it for both ways before the main run.
- **The tasks suit way B.** Features with cross-cutting concerns are the case we made way B for. We say so in the article.
- **The harnesses differ in shape.** Way A has repair loops and a reviewer, and way B has none. That difference is part of each way, and we report both ways' time and tokens.
- **One language, one service.** The result says something about this kind of work in Go, not about all software.
- **Models change.** We record the exact model versions and dates. Open weights make the local models' runs repeatable.
- **The training gap** (#1467). No model saw our contracts in its training. Way A's feature code is ordinary Go, and only its kit is new. So the novelty works against the ways with contracts. If they win, the result is stronger. If they lose, the novelty and the design cannot be told apart. Against it, we count the generator's vocabulary errors in each run, and their trend within the run ([spec-ways-0-and-c.md](spec-ways-0-and-c.md), section 4).
- **We are not neutral.** The author designed way B, and the curator is a model from one of the vendors. Open models in both ways, the pre-registration, way A's independent design and the full record are there to answer that.

## 12. Effort and cost

- **Built:** the platform and the 28 rules, way B's runtime and build, and way A's frozen harness. Also the 60 tasks with their hidden tests and proofs, and the runner.
- **Pilot:** 30 runs on the author's Mac, free (#1319). It gives the real time per run before we commit to the main run. Its five families: one HTTP write, one consumer, one projection, one saga and one growth task.
- **Main run:** 804 runs (section 3). In the gpt-oss trial, a run took from 4 to 20 minutes. At about 10 minutes a run, the main run needs about 134 hours, almost six days, on the Mac. If the main run is too long for the Mac, we rent GPUs for up to 50 EUR (#1320). The author sets up the account and the payment.
- **The human step** of the growth pairs: two contracts, added from the requests.

## 13. What changed

**The freeze (13 December, #1514).** The designs of the five ways freeze at the tag `freeze-2026-12-13` in `contracts-experiment`. After it, the pilot may repair the setup only (section 10).

- **Ways 0 and C are part of this protocol.** Their specification, [spec-ways-0-and-c.md](spec-ways-0-and-c.md), counts as protocol text. That covers way 0 (section 2), way C (section 3), the diagnostics (section 4), the hypotheses H11 to H14 (section 7) and the size (section 8).
- **The models.** `gpt-oss:20b` is the strongest, and `qwen3-coder:30b` the middle. `devstral:24b` is out: it makes no tool call that OpenCode parses (#1466). The weakest model is open. We fixed its rule before its last runs ([synthesis-2.md](committee-weakest-model/synthesis-2.md)). In each part of the gate, a candidate must reach the lower count of the two admitted models. If no candidate passes, the free end has two models in the counted grid, and `qwen3:14b` with thinking off runs in way C only, outside the counted grid. With two models, H2, H6, H8 and H13 lose their test or become weak, and the article says so.
- **The pilot** runs with the two admitted models now. The weakest model joins by the fixed rule. Pilot tasks: `idempotency-2`, `delivery-2`, `views-2`, `sagas-2` and `growth-3`. That is 5 tasks in 5 ways with 2 models: 50 runs. Its results do not count.
- **Changes to the setup before the freeze,** the same for every way:
  - The runner denies OpenCode's `execute`, `webfetch`, `websearch`, `subagent` and `question` (`d44b586`, `588a0d5`).
  - On Linux, the agent's user cannot write the protected paths (`1b89853`).
  - One table of model settings feeds the runner, the qualification harness and way C's driver (`8aac096`).
  - The earlier pilots and budget batches had the web and JavaScript tools. They do not count.
- **Checks:** way B+ finds an unfinished stub by its syntax tree, not by grep (`c1ad1de`). Way C's driver relies on the same check (`eb1cab0`). The B+ skills test checks digests (`826bce4`).
- **Measures added:** the training-gap measure, proven on the generator's real output (`9784c76`, `a2ac87e`), and way C's measures in the score and the report.
- **The build-run measure** (the committee, #1499, built after the freeze as a scorer change). For each model and way: how often the agent ran the build, the generator and the tests. In the calibration, `gpt-oss:20b` ran the tests after its edit in only 5 of 20 runs, and every test failure came from a run without them. So a gap between ways can come from skipped commands, not from the contracts. The analysis reports this measure beside the pass rates.
- **The C-prose diagnostic is in** (the author, #1519): a sixth variant of way C, with way B+'s skill digest in the driver's calls. Diagnostics run after the pilot, outside the counted grid.
- **Pilot 2 (13 December, 50 runs, not counted).** Ways B and B+ fully passed 6 of 8 tasks. Ways 0 and A passed 1 of 8, and way C none ([pilot-2.md](pilot-2.md)). The setup held. One finding is in way C's design.
- **Way C drops the quotes that are not in the task** (the author, #1520). This changes a frozen design, so this log records it. In pilot 2, way C's interpret stage looped. With `qwen3-coder:30b`, the driver refused all 250 calls in 4 of 5 runs. The model quoted the manifest, not the task. Now the driver drops each such quote, keeps the rest of the order, and counts the drops (`dropped_quotes`). This is the same rule as the repeated helpers (#1490). A new pilot of way C alone (5 tasks, 2 models) checks the change before the counted runs. The other ways do not change.
- **Setup repair 1, before any pilot run** (way A's designer found it, #1514). Read-only paths on Linux broke the loops of ways A and B+: they copy protected folders, and a copy kept the read-only modes. Now root keeps the only write bit. The agent still cannot write a protected path, and its copies stay writable. No way's design changed. An isolation check proves both.
- **Linters for the Go framework (14 December, L-1572, `e059321`).** The author asked for golangci-lint and staticcheck on way B's framework. golangci-lint 2.16.0 runs its standard set with every staticcheck check, plus linters for correctness and security. staticcheck 2026.2.2 also runs alone, with every check. `lint.sh` pins both versions. The configuration stays at the repository root, so no agent sees it. All 102 findings are fixed in the code, and none is suppressed. The race tests of the framework and way C's tests pass, and `go generate` changes no file. (Corrected 14 December: this line first named the selfcheck too, but `selfcheck/` proves the first task set, not the checkout tasks. The proof of the 60 checkout tasks, `go run ./checkout/cmd/selfcheck`, has not run since this change.) A new test pins the exact bytes of a saga's answer. The agents see two kinds of change: the doc comments of the nine examples now start with their names, and `place-order` compares an error with `errors.Is`. Way C's copies of the examples follow word for word, so ways B and C still get the same examples. The pilot ran before this change.


**The setup trials (10 December)**, on the first task set. Each change applies to every way and every model:

1. OpenCode's code mode off, so every model gets plain tools.
2. Tool calls declared for the local models.
3. One working instruction for every run.
4. A build failure counts as every hidden check failed.
5. The floor rule, after `qwen2.5-coder:1.5b` made no tool call.

**Draft 2 (11 December).** The first task set was one endpoint shape with different names (#1314). The author asked for the daily work of a backend team, with the hard cases in it (#1315 to #1317). The checkout service and its 60 tasks replace it. Sagas and multi-tenancy joined the concerns (#1333, #1347), and way A's designer got both.

**The first checkout trial (11 December).** DeepSeek on one task, renaming a wishlist with a version check, in both ways. Both passed all 4 check groups. Way B took 61 s, 29 lines and 26K input tokens. Way A took 198 s, 125 lines (test files not counted) and 59K input tokens, and passed its own checks after its first phase. One task and one run prove the runner works, not a result. The trial found one runner bug: a timer kept each run open for the full 20 minutes. We repaired it.


**Mini-pilot 1 (11 December).** DeepSeek on one task of each family, in both ways. OpenCode's free tier stopped it after four valid runs, which all passed every check. It led to three changes (#1368 to #1371). The runner marks a run invalid when the model's provider refuses it. The free end uses local models only. Both ends get tested. See [mini-pilot-1.md](mini-pilot-1.md).

**The gpt-oss trial (11 December).** `gpt-oss:20b-64k` on the wishlist task, in both ways. Ollama served it with 65,536 tokens of context, on the GPU. Way B passed all 4 check groups in 260 s, with 23 lines and 336K tokens. Way A passed 1 of 4: it hit the 20-minute limit in its first repair round, after 48 model turns. Its feature missed the owner check, and counted the name's length in bytes, not characters. It also answered 400 for a missing If-Match, where the task asks for 428. The last one shows a gap between the team rules and the task texts. Rule 7 does not say what a missing If-Match gets, and way A's kit answers 400. One run proves nothing about the ways, but it shows that `gpt-oss:20b` can drive the agent in both.

**The audit of the hidden tests (11 December).** An independent agent checked 314 details that the hidden tests check ([audit-hidden-tests.md](audit-hidden-tests.md)). It never saw way B's code. 116 are in the team rules. 187 are only in the task texts. Way A's kit agrees with 95 of them, has no default for 67, and differs on 25. (Corrected 14 December, L-1570: this line first said 162, an arithmetic slip. Its own parts, 95 + 67 + 25, and the audit's table give 187.) 11 were in no text. The author adopted a policy for them (#1376):

1. Where the team rules are silent and two answers are defensible, the test accepts both. The cases:
   - 403 or 404 for a customer who does not own the resource.
   - 428 or 400 without If-Match, and 422 or 400 over a limit.
   - 409 or 412 for a conflict, and 422 or 503 for a refused tax.
   - An empty optional part, the same as a missing one.
2. Where a test went against a rule, the test now follows the rule. Two tests allowed no retry inside a run or a delivery, against rules 12 and 13. They now allow it.
3. A domain requirement that a task text states plainly stays, also where way A's kit has another default. Examples: the retry numbers, a saga's deadline, a required Idempotency-Key.
4. The 11 details that no text stated are now in the task texts, for every way.

All 60 tasks pass the self-check after the changes, and the broken solutions are still caught.

**Rule 10, amended (11 December, #1377).** The audit left one case. Ten tasks deliver one event again inside a new message, and expect one effect. Rule 10 said "each message once, by its id". It now says that a consumer handles each event once, by the id that the sender gives it. This also covers a sender that sends the event again in a new message. The rule changed after way A's freeze. So way A's designer may update its design for this change only (section 10). Way A's designer then updated its design (#1381). Its commit `d1fc950` changes 12 files, all about rule 10. `ProcessOnce` now deduplicates by the sender's event id, and its linter, reviewer and guides follow. A new helper dead-letters a body that fails to decode before its event id is known. The experiment holds the update at `f1d10cf`, and every package of way A passes under the race detector.

**The B+ trial (11 December).** `gpt-oss:20b-64k` on the wishlist task, through way B+. It passed all 4 check groups in 595 s, with 36 lines and 825K input tokens, and its own checks passed after the first phase. With the same model on the same task, way A passed 1/4 (out of time). Way B passed 4/4 (260 s), and way B+ 4/4 (595 s). One run each proves nothing about the ways. The trial found two things that hold for both loops:

- **The after-edit plugins never fire** in OpenCode 2.4, in way A or in way B+: their reports appear in no transcript. Way A's own tuning plan names this as its first item. Both plugins stay as they are until the shared tuning round.
- **The 30-turn limit counts only between phases.** One phase can use more. Way B+'s first phase used 41 turns, and way A's runs also went past 30.

**The audit of way B (11 December, #1393).** A second independent agent looked for reasons why way B could win unfairly ([audit-way-b.md](audit-way-b.md)). No code or text of way B's runtime, build, reference or examples names a task. A contract cannot reach a route, a consumer, the queue or the store, so no agent can wire a feature outside the build. It found these advantages:

- **Fixed at once (`778a4ea`):** way B+'s example picker for the 8B model used words from the task texts. It now picks from the feature's `feature.json`. Ways B and B+ now have a shell guard like way A's. Bare way B's workspace no longer holds way B+'s tools. A run that changes a protected file is never a full pass, in any way.
- **Decided by the author (#1395):**
  1. The self-check ran the hidden tests on way B's runtime only, and two runtime changes came from it. In the polishing round, a neutral agent writes one way A solution for each family with way A's kit, and runs the hidden tests. It reports each gap of the kit to way A's designer as a capability note, never as test content. The designer may then fix the kit.
  2. The runner no longer runs way B's generator after the agent (`501c650`). Ways B and B+ are judged on the files their agent left, as way A is.
  3. Bare way B gets the same 30-turn limit as ways A and B+, when OpenCode can enforce it. The second harness survey looks for the way.
  4. The new growth contracts come from the agents' requests. The author, or another party, writes them, not the author of the hidden tests. Way A's designer reviews them before any run uses them.

**The second harness survey (11 December, #1394).** An independent agent surveyed the state of the art ([harness-survey-2.md](harness-survey-2.md)). It also checked OpenCode 2.4's source, and read the recorded runs. It found:

- **Agents read the hidden tests in two runs**, the reference solutions included. The workspaces sat inside the repository, and OpenCode allows other folders by default. Both runs are invalid. The user's own agent config also reached every run. The runner now isolates every run in the same way (`caae065`). Each agent works in a cell outside the repository, with a fresh home folder and no global agent config. A macOS sandbox refuses the repository and every other cell, and OpenCode denies `external_directory`.
- **Both after-edit plugins fail to load** in OpenCode 2.4, because they export a function where OpenCode needs an object with an `id` and `setup`. They also read field names that 2.4 does not have.
- **The 30-turn limit is not enforced inside a phase.** OpenCode's agent `steps` enforces it. Bare way B now stops at 30 steps (`145261d`).
- **The reviewers of ways A and B+ cannot run their own commands**: the shell guard refuses compound commands. One reviewer answered "REVIEW OK" without the diff.
- **Way B+'s skills are too long** for the measured gain of skills: 556 lines in five.

Its list of table stakes and measured techniques is the base of the polishing round. Each designer fixes its own harness from the same survey.

**The polishing round (11 December, #1399).** At first, the pilot of tonight was to run on a frozen copy of commit `145261d`, in its own worktree. Later the author chose the polished harnesses for it (#1412): it runs on a frozen copy of `a05a3da` (`~/_dev/contracts-experiment-pilot-1p`), and its batch starts only when the smoke test passes. The text below describes the first plan. Its one change is a sandbox fix (`254557b`). Without it, `mkdir -p` failed inside the sandbox, and the loops of ways A and B+ stopped at once. So it is the baseline before the polishing. Both plugins are dead in it, so neither way gains from a plugin.

- **Way A.** Its designer gets the same survey, without one private detail ([brief-gemini-polish-way-a.md](brief-gemini-polish-way-a.md)). The designer decides each fix, and writes why for each item left as it is.
- **Way B+.** The curator made these changes (`1047f66`), each from the survey:
  - The plugin has OpenCode 2.4's shape. Its checks run asynchronously, also after `patch`. The configuration's deny rules guard the protected files, because the plugin's guard could never work.
  - Before each phase, the loop writes the turns that remain into the agent's `steps`. A test with Qwen3-Coder showed that `steps` stops a run: 3 steps with the limit, 11 without it.
  - The loop gives the diff to the reviewer, and the reviewer runs no shell command.
  - The five skills are short digests of the reference's parts: 125 lines, from 556. Each skill points to the full part and to the example to copy.
- **Every way.** Before a batch, a smoke test runs each way once through the runner. The batch does not start when a plugin did not load, or when an after-edit check did not report. On 11 December, way B and way B+ passed it, and way A failed, because its plugin does not load.
- **The first full run after the polish** (way B+, gpt-oss, idempotency-1): all 10 hidden checks passed in 533 seconds. The after-edit check reported 3 times. The step limit held: 21, 1 and 8 steps, 30 in total. The reviewer saw the diff, but its 3 findings were wrong: each one contradicts the reference. The fix phase acted on them and broke nothing. The survey calls an LLM reviewer as a gate fashion. The author removed the reviewer from both loops (#1401, `06705df`). Way B+ has no reviewer phase now, and the runner turns way A's reviewer off with way A's own option, until its designer removes it.
- **Every improvement serves both harnesses** (#1402). The work to improve them continues after this round. An improvement found for one way goes to the other way too.
- **Way A after its designer's polish** ([report-gemini-polish-way-a.md](report-gemini-polish-way-a.md), #1407, `94e6a37`). The designer changed something for each item 1 to 9, or wrote why not. The plugin has OpenCode 2.4's shape, and each phase sets its steps. The 32K model gets compaction settings. `CONFLICT.md` is way A's stop for a spec that conflicts with the rules. The check fails when the agent wrote no code or no tests. There is no reviewer. The team rules do not ask for feature tests, so that gate is way A's own choice. The runner allows `CONFLICT.md` and keeps it in the run's record, as it keeps way B+'s `REQUEST.md` (`a05a3da`).
- **Improvements for both ways** (#1402). Way B+ took the designer's improvements for both ways (`94e6a37`). It has the same compaction and tool-output settings, and `--print-logs` in each phase. Its plugin reads a patch's file headers, and compiles an edited test file's package. Way B+ already fails on an unfinished contract, so it did not take the stub check. The designer also asks to watch gpt-oss's tool calls through Ollama's `/v1` endpoint in the pilot, for both ways.
- **The smoke test after both polishes** (11 December, 18:03, Qwen3-Coder, `a05a3da`): ways A, B+ and B all passed. Both plugins loaded, and both after-edit checks reported.
- **A correction to the survey.** It says that way B+ has only three shell guards. The runner gives ways B and B+ 18 shell guards since `778a4ea`, with redirects and `sed -i` to the protected paths. The survey read only the first line of that rule.
**Pilot 1 (11 to 12 December, #1437).** All 45 runs on the polished harnesses (`a05a3da`) were valid, and the isolation held. Its results do not count. It found four problems in the setup: the request run's task text contradicts way B's reference, gpt-oss calls tools that OpenCode does not have, the 30-step limit ends almost every strong run in its first phase, and llama3.1:8b changes no line in most runs. See [pilot-1.md](pilot-1.md).

**The request runs after pilot 1 (#1438, `7a3215d`).** The task's text stays the same for every way. Way B+'s instructions now say that the agent writes `REQUEST.md` instead of contracts when no contract fits. The runner tells ways B and B+ that the build wrote no `contracts.go` in an empty folder. One check run on growth-3 with Qwen3-Coder in each way: both asked for the contract.

**The step budget and the rented machines (#1440, #1441, `27fe050`).** In pilot 1, the 30-step limit ended all 8 runs of way A with the two larger models. So before the counted runs, a budget batch measures where each way stops by itself. It has 24 runs: the four shared tasks, the two larger models and the three ways, with 90 steps and 60 minutes. Then one limit for every way, above what most runs need, replaces the 30 steps. The runner now has one setting for it (`STEPS`), and each run records its budget. The batch runs on rented Linux machines with 48 GB GPUs, one stream of runs on each machine. There the runner isolates the agent as its own Unix user, which owns only its cell. A check proves the isolation before each batch. Every counted run then uses the same kind of machine. Speed and even the models' outputs can differ between the Mac and an NVIDIA GPU, so pilot 1 stays the Mac's.

**The limits for the counted runs (#1453 to #1458, `1f2c4d2`).** Budget batch 1 gave 18 runs 90 steps, and a third of them ended at the limit ([budget-batch-1.md](budget-batch-1.md)). Budget batch 2 gave the other 12 runs 200 steps ([budget-batch-2.md](budget-batch-2.md)). No run reached 200 steps: the most was 188, and the longest run took 24 minutes. The author approved the curator's proposal: **250 steps and 60 minutes for every way**. The runner has them as its defaults now.

**gpt-oss and the tools it does not have (#1460, `509034c`).** In pilot 1, `gpt-oss:20b` called tools that OpenCode does not have, mostly `search`. They are the browser tools from its training ([research-models-and-tools.md](research-models-and-tools.md), section 2). The author left the choice to the curator. The curator chose to **change nothing**:
- OpenCode already answers each such call with an error: "No tool named "search" is currently available. Please use a tool from the available tool list." That is what a stub tool would say, so a stub adds nothing.
- A stub for one model would change the environment for that model only.
- In the two budget batches, 103 of `gpt-oss:20b`'s 581 tool calls (17.7 %) went to tools it does not have, and none of `qwen3-coder:30b`'s 1,161. With 250 steps, those calls cost steps, not the result: `gpt-oss:20b` fully passed all four tasks in way B+.
- Each run now records its tool calls and its calls to unknown tools. The article reports them per model and way.

**The devstral smoke test (#1461, 12 December, one A40 pod, `32b097a`).** Three rounds of the smoke test, each in ways A, B and B+, with `devstral:24b-64k`. Rounds 1 and 2 passed in all three ways: the model made tool calls, wrote the file, and the after-edit checks reported. Round 3 failed in all three ways. Each time, the model answered in one step with text only. It said that it had written the file and showed the code, but it made no tool call. So **6 of 9 smoke runs passed**. The isolation check passed (8 ok, 0 FAIL). The records of the three failures are in `runs/checkout/20261212-1754*-ollama_devstral_24b-64k-limits-1`.
- What it means: `devstral:24b` makes tool calls in OpenCode in every way, but not always. A run where it answers with text only is the weakest model's own limit, as most of llama3.1:8b's runs were in pilot 1. So such a run stays a valid, counted result. The batch's smoke gate retries once, so the counted runs can start.
- Cost: $1.16, not the $0.30 planned. The setup ended early, but the push's SSH session stayed open, because `ollama serve` kept its input. The pod waited for almost two hours. `setup.sh` now detaches Ollama from the session (`3f4f2f4`). That fix has not run on a pod yet.

**The devstral probe (#1466, 12 December, one A40 pod, $0.23).** Ten more smoke rounds, then each of the four shared tasks once in each way, capped at 6 steps and 4 minutes, because a text-only answer shows at the first step.
- **Smoke:** 25 of 30 runs passed. Round 3 failed in all three ways again, and round 10 in ways A and B. With the first test, 31 of 39 (79 %).
- **The real tasks:** in 17 of 24 agent phases, the model made no tool call. Way B's one call was text-only on all four tasks. Ways A and B+ called a tool in their first phase on 2 of 4 tasks each. The repair rounds of their loops gave them more tries, so a text-only first answer costs way B its whole run, and costs ways A and B+ one phase.
- **Why:** the model writes its tool calls as text, in a format that Ollama does not parse. One example from way B on sagas-2: a `<functioncall>` block with an empty tool name and a path. So OpenCode sees only text, and the run ends.
- **What it means:** with the real tasks' long instructions, `devstral:24b` in OpenCode through Ollama is not a working agent most of the time. A failure here measures the tool-call format, not the way. It also falls hardest on way B, which has no second try. So `devstral:24b` cannot be the weakest model as it is. The records are in `runs/checkout/20261212-19*-ollama_devstral_24b-64k-*`.


**Way 0 and way C (#1467 to #1469).** The author found two gaps. Way B against way A changes two things at once, the center and the loop. And no way tests the thesis that human language is a poor interface between people and agents. The author approved two more ways, and all the options. Way 0 is way A's codebase with no harness, one agent run, the same shape as way B. Way C is driven by the build: no chat agent, and every answer of the model is JSON that a schema constrains. The task's interpretation comes from outside the framework, through a work order that any interpreter can write. The specification is [spec-ways-0-and-c.md](spec-ways-0-and-c.md), draft 1, for the author's review. The training gap is now a threat (section 11). Sections 1, 2, 3, 6 and 8 change when the author approves the specification.

**The step limit's key (#1476, `3539176`).** The runner wrote bare way B's step limit under `agent`, OpenCode's V1 key. Ways A and B+ use `agents`, the key of OpenCode 2.4. The runner now uses `agents`. A check on the Mac with `qwen3-coder:30b`, delivery-2 and 6 steps: three runs with each key gave 6 steps and 5 tool calls each. So both keys held the limit, and the change alters no result. One more run in that check made 1 step: the model wrote its tool call as text, which OpenCode did not parse. So the failure that stopped `devstral:24b` (the probe above) also occurs with `qwen3-coder:30b`, in 1 of 7 runs here. The scorer's count of tool calls shows it: such a run has none.

**The committee on way C, and draft 2 (#1471 to #1477).**
A committee of three frontier models designed way C: Claude, Codex `gpt-6-astra` and Gemini 4 Neon. It worked in two rounds and a third critique ([committee-way-c/synthesis.md](committee-way-c/synthesis.md)). The author accepted its four recommendations (#1476) and approved draft 2 of the specification with its suggested points (#1477). This protocol took its parts: sections 1, 2, 3, 6 and 8. The weakest model now comes from one qualification round (spec, section 5).

## 14. Open decisions for the author

1. ~~The models~~ Settled (#1302 to #1304): see section 6.
2. ~~Who designs way A~~ Settled: Gemini 4 Neon (#1340 to #1352).
3. ~~The size~~ Proposed in section 3: 60 tasks, three ways, 804 runs.
4. **The repository.** `contracts-experiment` has no remote yet. A new public repository of its own (proposed), when the protocol is frozen.
5. **The pilot's five tasks.** The curator proposes one task from each of: idempotency, delivery, views, sagas, and growth (expire seat holds).
6. **When it runs.** Before the docs week, or after it.
7. ~~An audit of the hidden tests~~ Done (#1375 to #1377): see section 13. The author amended rule 10, and way A's designer gets a notice ([notice-gemini-rule-10.md](notice-gemini-rule-10.md)).
8. **The expensive end** (#1371). Which frontier models, through which of the author's subscriptions, and on which tasks. The curator proposes the 14 variation tasks first (one of each family), in every way, then more as the tokens allow. OpenCode must reach each model with the same settings as the free end.

   **Decided (#1522 to #1526): a proof of concept.** It answers one question: does the effect hold with the best models? The local grid gives the statistical weight. The frontier runs give a direction only, and the report says so.

   - **Models:** the best model of each provider: `gpt-6.3-astra` (OpenAI), `gemini-4-carbon` (Google) and the best Claude model on the author's plan ([frontier-access.md](frontier-access.md)).
   - **Ways and tasks:** ways 0, A and B+ on 5 tasks, one from each of the pilot's families. Ways B and C join where they cost nothing.
   - **Budget:** 100 EUR at most, for all three providers. Each paid route gets a hard limit in its console. A probe of 1 task in each way runs first and measures the cost.
   - **Routes:** the author's subscriptions where the route is clean. ChatGPT signs in through OpenCode. Gemini uses an AI Studio API key with a hard limit of $25 (#1532): OpenCode 2.4.0 has no AI Ultra sign-in, and a newer OpenCode would differ from the local runs. The author's plans are Claude Max, ChatGPT Pro and Google AI Ultra (#1528). The sign-ins live in folders for the experiment only (#1530). Way C does not run here: its driver calls Ollama directly.
   - **Claude's route** is an Anthropic API key for `claude-fable-5-2`, with a hard limit of $40 (#1533). The Claude Agent provider, which would use the author's Claude Max plan, has no route in OpenCode 2.4.0: OpenCode never starts Claude Code ([frontier-access.md](frontier-access.md)). So Claude runs with OpenCode's own harness, as the other models do. The two limits make the most that the proof of concept can spend $65. ChatGPT and Claude run first. Gemini runs the same frozen tasks when its prepaid credit is in (#1536, #1538): each model is compared only with itself across the ways, so the delay changes no comparison.
9. **Way 0 and way C** (#1469). The specification's open decisions, section 7: way C without `REFERENCE.md`, the perfect work order as a diagnostic, and the weakest model.
10. **A middle model, later** (#1539). The frontier proof of concept may show no gap between the ways. Then a middle model between the local models and the frontier shows whether the benefit of the contracts falls in a straight line with the model's strength, or drops at a threshold. Candidates (suggested): a smaller model of the same providers, for example `gpt-6.1-sol` on the author's ChatGPT plan, or a smaller Claude through the API key.
