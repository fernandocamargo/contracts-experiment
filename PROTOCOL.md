# Protocol: rules in prose against rules in code (draft 1)

*For the third article (#1292 to #1299). Draft by the curator, for the author's review. Nothing in it runs until he approves it. After his approval, this file is frozen and published before the first run: that is the pre-registration.*

## 1. The question

When an agent adds the same kind of change many times to a backend service, what gives better results?

- **Way A, the harness:** the team's rules live in prose and in tools around the model (instructions, retrieval, hooks, linters, review loops). The model writes the whole change.
- **Way B, the contracts:** the build writes the plumbing. The model only fills in small functions with fixed signatures, one concern each. The compiler refuses a function that breaks its signature.

The experiment tests the environment, not the model (#1300). Both models are open models that anyone can run again.

## 2. Hypotheses

Stated before any run. Each one can fail.

- **H1.** With the same model, way B passes more hidden tests than way A.
- **H2.** The weakest model on way B passes at least as many hidden tests as DeepSeek on way A.
- **H3.** Way B breaks fewer team rules than way A, with either model.
- **H4.** A person reviews fewer lines per task on way B than on way A.
- **H5.** Way B costs less per passing task than way A, with either model.
- **H6.** The weakest model on way B passes at least as many hidden tests as the strongest open model on way A (#1301). This is the hardest test for way B, and the one most likely to fail.

We also record what we did not predict: the kinds of errors in each arm.

## 3. Design: three models, two environments

| | Way A: harness | Way B: contracts |
|---|---|---|
| **The strongest open model** | A-strongest | B-strongest |
| **DeepSeek** (a strong open model) | A-strong | B-strong |
| **The weakest local model** | A-weakest | B-weakest |

Each model runs in both environments, so the difference between the columns is the environment. Two comparisons carry the article:

- **Same model, two environments** (H1), and **does way B close the gap between models** (H2): A-strong against B-weakest.
- **A-strongest against B-weakest** (H6, #1301): the best model the open world has, inside the best harness, against the weakest model, inside the contracts.

The full grid costs two more arms than the extreme pair alone. But with it, we can say which part of the result comes from the environment, and which part from the model.

**Tasks:** the same set of tasks in each arm. 40 tasks per arm in the main run (240 runs), after a pilot of 5 tasks per arm (30 runs). The pilot only checks the setup and the cost. Its results are not counted.

## 4. The service

A small HTTP service in **Go** (standard library `net/http`, no framework), in a public repository of its own. It has:

- an in-memory store.
- one downstream service, simulated, that the tests can make slow, fail once, fail always, or answer.
- **eight existing endpoints**, written by hand, that follow every team rule. They are the examples.

**The team rules** (the cross-cutting concerns). Every endpoint must:

1. **Authenticate:** reject a request without a valid token with 401.
2. **Validate:** reject invalid arguments, and invalid combinations of them, with 400 and a message that names the field.
3. **Call the downstream service through the shared client,** never with `http.Get` or a new `http.Client`.
4. **Retry** the downstream call by the task's policy (number of attempts, which errors to retry), and never retry a 4xx.
5. **Map errors:** downstream unavailable gives 503, downstream rejection gives 422, an unexpected error gives 500. Never leak an internal error message.
6. **Log** one line per request through the shared logger, with the request id. Never log the token.

## 5. The tasks

**One task = one new endpoint.** A generator writes 50 task specs from a seed, so anyone can rebuild them. Each spec gives:

- the resource and its fields, with types.
- validation rules, including two or three invalid combinations.
- the downstream call and its retry policy.
- the expected answers, in plain words.

Example, as the model sees it:

```yaml
task: create-shipment
method: POST
path: /shipments
fields:
  orderId: { type: string, required: true }
  weightKg: { type: number, min: 0.1, max: 70 }
  express: { type: boolean }
  country: { type: string, enum: [DE, BR, PT] }
rules:
  - express is not allowed when weightKg > 30
  - country BR requires weightKg <= 20
downstream: carrier.quote(orderId, weightKg, express)
retry: { attempts: 3, on: [unavailable] }
answer: 201 with the quote id
```

**Hidden acceptance tests.** Each task gets about 15 HTTP tests that no arm sees. There is one or more for each team rule and each validation rule. They check behaviour, not code: for example, that the downstream service got exactly three calls before the 503.

**Rule checks.** A static analyser (Go's `go/analysis`) checks rules 3 and 6 in the code: no direct HTTP calls, no token in a log call. It runs after the arm finishes, never during the run.

## 6. The arms

### Way A: the harness

**Its design is not ours.** An independent agent (Gemini, as the architect) gets the service and the team rules. Its one instruction: *build the strongest harness you can for this task, with the tools of today.* We use its design as it is. We expect it to include:

- an `AGENTS.md` with the team rules and the conventions.
- retrieval over the eight example endpoints.
- hooks that run `go build`, `go vet`, `golangci-lint` with custom rules, and the visible tests after each edit.
- a plan, then act, then self-review loop.

The model writes the handler, its wiring and its visible tests.

### Way B: the contracts

The build owns the plumbing. For each endpoint folder, `go generate` writes the handler: authentication, decoding, the shared client, the retry loop, error mapping and logging. The model only writes the functions the generated code calls:

```go
// endpoints/<task>/contracts.go: the model writes these three functions

// Validate returns a platform.FieldError for the first argument, or combination of arguments, that breaks a rule.
func Validate(input Input) error

// Call calls the downstream service once, through the shared client, and returns its answer.
func Call(ctx context.Context, downstream platform.Downstream, input Input) (Result, error)

// Retry reports whether the build should call the downstream service again after this failed attempt.
func Retry(attempt int, err error) bool
```

The build reads the task's `task.json` for the input type, writes the handler (`zz_generated.go`), writes a stub of `contracts.go` that compiles and fails, and registers the route. The answer (201 with the id) is plumbing, so the build writes it too. The model gets the same task text as way A. It is told to write the three functions and not to edit the generated file.

**Way B has no hooks, no retrieval and no review loop.** It only has the compiler.

### The models

Three open models, all free to run as often as needed (#1300 to #1303). The author asked for free and repeatable, so two of them run on this machine:

| Model | Where | Size | Why |
|---|---|---|---|
| `qwen3-coder:30b` (Alibaba, 30B with 3B active) | Ollama, local | 18 GB | The strongest coding model on this machine. Built for coding agents, with tool calls. It was already installed. |
| `deepseek-v4.1-flash-free` | OpenCode's free tier | none | A strong open model we already use. |
| `qwen2.5-coder:1.5b` (Alibaba) | Ollama, local | 986 MB | The floor: a real coding model, but tiny. |

**The ranking is not ours.** Before the first run, we rank the three by their public SWE-bench Verified scores, with the source and the date. The top one is "the strongest" in H6, and the last one is "the weakest". DeepSeek may outrank Qwen3-Coder: then DeepSeek is the strongest.

**The floor.** The weakest model must be able to drive the agent: read a file, edit a file, run a command. Below that, the experiment would only measure that a model cannot use tools, which says nothing about the environments. We test the floor on one pilot task. In the setup trials (10 December), `qwen2.5-coder:1.5b` made no tool call at all. If `qwen3:0.6b` (already installed) also cannot, we step up to `qwen2.5-coder:3b` (1.9 GB), then larger, until one can. We record each step.

**What "strongest" means here.** The top open models score about 80% on SWE-bench Verified. They are far too large for a laptop, and their free tiers have daily limits. So "strongest" means the strongest we can run without limits. The article says so.

**Limits we know now:**

- OpenCode on this machine also lists models through Google Vertex. We do not use them: that access is not part of a personal, public experiment.
- This machine has 32 GB of memory. We cleared about 12 GB of package caches (#1304). A download of Devstral Small 2 then failed for lack of disk, and we found `qwen3-coder:30b` already installed, so we use it instead.

## 7. One run

1. A fresh copy of the repository at a fixed commit, in its own folder: `go.mod`, `platform/` and the arm's folder only. The hidden tests and the task generator are not in it.
2. The task text goes to the agent with the arm's setup, through OpenCode (`opencode run`). The project configuration is the same for every run:
   - **Plain tools** (read, edit, write, shell). OpenCode's experimental code mode is off. In the setup trials, it gave the model a JavaScript sandbox instead of tools, and no model could use it.
   - **Tool calls declared** for the local models, so OpenCode offers them the tools.
   - **One working instruction for every arm and every model:** *"Work with your tools now: read the files you need, edit the code, and run the build. Do not stop to describe a plan. Do not stop until the build passes."* In the setup trials, a model announced a plan and stopped without acting.
3. The agent works until it says the task is complete, or until a limit: **20 minutes, or 30 model turns**, whichever comes first.
4. No internet except the model's API. No human help.
5. After the run, the experiment's own scripts run the checks, not the agent. They copy in the hidden tests only now, then run the build, the hidden tests, the rule checks and the line count of the diff. **If the build fails, every hidden test of the task counts as failed.**
6. We keep everything: the full transcript, the diff, the test output, the token count, the time.

Runs go 3 or 4 at a time. We shuffle the order of runs, so no arm always runs when the machine is quiet.

## 8. Measures

**Primary:** the share of tasks where **every hidden test passes**.

**Secondary:**

- hidden tests passed, out of all of them.
- team rules broken, by rule (from the hidden tests and the rule checks).
- lines a person must review: lines the model added or changed, excluding generated files (way B) and test files (both ways).
- cost: tokens in and out, and money at list price.
- time and model turns per task.
- the kinds of errors, sorted after the runs into a list we publish with the data.

## 9. Analysis

- For H1 and H2: the difference in the primary measure, with a 95% interval from a bootstrap over tasks. Each task appears in all arms, so we compare the arms task by task.
- For H3 to H5: medians and intervals per arm.
- No other test decides the result. We label anything else we find as exploratory.
- **A hypothesis holds** only if its whole interval is on its side. Otherwise we say it did not hold, or that the data cannot tell.

## 10. Fairness

- **Its advocate builds way A** (section 6), and we freeze its design before the pilot.
- **Same tasks, same specs, same limits** for all arms.
- **We write the hidden tests before any run,** and no arm sees them.
- **The pilot may fix the setup** (a broken script, a missing file), never the arms' design. We log every fix.
- **We publish everything,** win or lose: the protocol, the repository, every transcript, every diff, every number, as a record page like the articles' backstage.

## 11. Threats to validity

- **The task suits way B.** Endpoints with cross-cutting concerns are the case we made way B for. We say so in the article. A second task type (for example, a consumer of a message queue) would widen it, as a later run.
- **One language, one service.** The result says something about this kind of work in Go, not about all software.
- **Models change.** We record the exact model versions and dates. Open weights make the small model's runs repeatable.
- **We are not neutral.** The author designed way B, and the curator is a model from one of the vendors. Open models in both arms, the pre-registration, way A's independent design and the full record are there to answer that.

## 12. Effort and cost

- **Build:** one to two days. The service, the eight examples, the generator of tasks, the hidden tests, way B's code generator, the run harness. Go has to be installed: it is not on this machine yet.
- **Way A's design:** about one hour, with Gemini.
- **Pilot:** 30 runs. It gives the real cost per run before we commit to the main run.
- **Main run:** 240 runs, about one to two days of machine time at 3 or 4 runs at a time.
- **Money:** none. DeepSeek's free tier and a local model. The cost is machine time: the pilot tells us how much.

## 13. What the setup trials changed (10 December)

Trial runs on one pilot task, before any result counts. Each change applies to every arm and every model:

1. OpenCode's code mode off, so every model gets plain tools.
2. Tool calls declared for the local models.
3. One working instruction for every run (section 7).
4. A build failure counts as every hidden test failed.
5. The floor rule (section 6), after `qwen2.5-coder:1.5b` made no tool call.

With these, `qwen3-coder:30b` read and edited the contract file on way B in about four minutes. It did not keep the given signatures, so the build failed. That is a result of the kind the experiment measures, not a setup problem. The trials do not count.

## 14. Open decisions for the author

1. ~~The models~~ Settled (#1302 to #1304): see section 6.
2. **The repository.** A new public repository of its own (proposed), or a folder in the framework demo.
3. **Who designs way A.** Gemini as proposed, or another party.
4. **The size.** 40 tasks per arm (proposed, 240 runs), or more.
5. **When it runs.** Before the docs week, or after it.
