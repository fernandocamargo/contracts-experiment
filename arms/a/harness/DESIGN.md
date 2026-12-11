# Way A Harness Design

This document describes the Way A harness in `arms/a/harness/`. Every component lives inside `arms/a/harness/` and is overlaid into the workspace root at run start by `scripts/setup-workspace.sh`.

The harness obeys the Way A boundary: the model writes every feature (handler or consumer, wiring, policies, tests) by hand. Nothing generates feature plumbing from a declaration. All Go tools and libraries use the Go standard library only, so runs work completely offline.

## Architecture & Survey Mapping

| Component | Path | What it does | Why | Survey technique |
|---|---|---|---|---|
| **Short standing instructions** | `AGENTS.md` | 42-line checklist: working instruction, 4-step workflow, lookup table of `kit/*` + `examples/*`, and hard bans. | Keeps every turn lean on 32K–64K context windows; avoids the instruction-bloat penalty found in ETH Zurich (2026). | §2.9 Short, human-written `AGENTS.md` |
| **Single-read API cheat-sheet** | `KIT-API.md` | 90-line exact import paths and 1-line copy-pasteable signatures for all 7 `kit/*` packages plus HMAC/Clock notes. | Lets `llama3.1:8b` learn every helper signature in 1 `read` call instead of 7 exploratory reads or unreliable `skill` tool calls. | §2.9 Progressive disclosure tuned for 8B |
| **OpenCode config** | `opencode.json` | Plain tools only (`lsp: false`, `mcp: {}`), local Ollama models declared with `tool_call: true` and 32K/64K limits, deny rules on edit/write/bash mutations of platform/rules/harness files. | Prevents small models from wasting context on LSP/MCP schemas, ensures Ollama receives tool definitions, and stops the agent from weakening rules or platform code. | §2.5, §2.11, §2.13, §2.14 |
| **Reusable Go policy library** | `kit/{httpkit,resilience,idempotency,ratelimit,backpressure,consumer,saga}` | Zero-dependency stdlib helpers covering all 15 concerns: auth/trace/safe errors/logging (`WriteRawJSON`), `Clock`-driven `NewRetry` + monotonic jittered backoff + panic-safe `Breaker`, concurrency-safe scoped `idempotency.Run` (with empty-key pass-through and `UseNumber` hashing), `AllowCaller` per-`(tenant, apiKey)` limiter, bounded pool + `Stop`, `ProcessOnce` (attempt fallback + `TraceID` on DLQ) + `ApplyOrdered`/`ScanOrdered`, and `saga.Runner` (parallel DAG, single Clock+context deadline, `saga.Retry`, per-step persistence, reverse once-only compensation on detached trace context, concurrent `Idempotency-Key` dedup, and cross-tenant `Recover`). | Gives models tested, deterministic building blocks with positional constructors so small models cannot omit `Clock` or miswire concurrency/DLQ/saga state machines. | Allowed free Go libraries (`BRIEF.md` §Limits, `scenario.md` #9–10) |
| **Executable reference examples** | `examples/{capture,webhook,patterns,ordersaga}` | Four complete, `-race`-tested features covering all 28 rules: HTTP write + outbox + idempotency + resilience (`capture`), queue consumer + DLQ + `ScanOrdered` read model (`webhook`), `If-Match` 412 / `tx.Lock` / graceful degradation / rate limit + backpressure (`patterns`), and the full parallel-DAG order saga with reverse compensation, single deadline, and `Service.Recover` (`ordersaga`). | Concrete working Go code is far more reliable for 8B–30B models to imitate accurately than prose rules alone. | §2.7 Tested reference patterns |
| **Custom Go AST rule linter** | `tools/rulecheck/` | Offline stdlib AST analyzer checking 20 statically verifiable rule violations (`R01`, `R03`, `R04`, `R06`, `R09`, `R10`, `R11`, `R12`, `R13`, `R14`, `R16`, `R17`, `R18`, `R20`, `R21`, `R22`, `R23`, `R24`, `R26`, `R27`), including per-request breaker/limiter/pool/saga-runner instantiation, `ErrNotFound`->403 leaks, missing `"tenant"` in logs, unlocked idempotency/consumer dedup, `RetryPolicy` missing `Clock`, mutating saga steps missing `Undo`, fresh `context.WithTimeout` inside a saga step, and saga services missing `Service.Recover`. Emits `file:line: [Rxx] message \| FIX: <hint>`. | Turns prose team rules into fast (<50 ms), model-independent diagnostics pointing straight to the offending line and exact fix without false positives on `tx = platform.Scoped(tx, tenant)`. | §2.6 Custom linters encoding team rules |
| **Post-edit hook & guardrail plugin** | `.opencode/plugins/check-after-edit.ts` | OpenCode v2.4 plugin: `permission.evaluate` denies edit/write and mutating bash commands targeting protected paths; `tool.execute.after` runs `go build ./...` and (short-circuiting on build failure) pre-built `rulecheck` after every `.go` edit/write, capped to ≤35 lines. | Catches compile and rule violations immediately with minimal noise while closing bash-redirection bypasses. | §2.10 Post-edit hooks & §2.13 Guardrails |
| **Deterministic check gate** | `scripts/check.sh` | Runs `go build ./...`, `go vet ./...`, `rulecheck .`, a non-empty `*_test.go` check on every feature package, and `go test -race -count=1` on non-harness packages (pass `--all` to test harness packages too); caps failure output to 60 lines. | Prevents agents from passing with zero tests, speeds up inner-loop checks ~4x, and keeps output compact for 32K models. | §2.1 & §2.7 Executable exit condition |
| **Fresh-context repair loop** | `scripts/run-task.sh` | Enforces both `--timeout-sec 1200` (20 min) and `--max-turns 30` across all phases; gives `llama3.1:8b` a 2-file fast-start pointer (`KIT-API.md` + closest example including `ordersaga`); runs up to 2 fresh-context repair rounds fed only the spec, changed files, and failing `check.sh` output. | Small models spiral when error history accumulates; fresh context + turn/time accounting keeps every run inside protocol limits. | §2.1 & §2.14 Ralph-style fresh-context loop |
| **On-demand skills & commands** | `.opencode/skills/*` (7 skills) & `.opencode/commands/{check,review}.md` | Seven short concern-specific recipes (`http-endpoint`, `idempotency-and-concurrency`, `resilience-and-degradation`, `rate-limit-and-backpressure`, `queues-and-read-models`, `sagas`, `testing-checkout`) plus `/check` and `/review` shortcuts. | Progressive disclosure for models that invoke the `skill` tool cleanly (`deepseek`, `qwen3-coder`), while `KIT-API.md` covers `llama3.1:8b` directly. | §2.9 Agent Skills & commands |
| **Guarded read-only reviewer** | `.opencode/agents/reviewer.md` (invoked in Phase 3 of `run-task.sh`) | Read-only subagent auditing the passing diff against all 28 rules (`REVIEW OK` or `FILE:LINE [Rxx] defect -> exact fix`). Skipped on `llama3.1:8b`. Snapshots passing `.go` files before any fix round and rolls back automatically if `check.sh` regresses. | Captures semantic edge cases on stronger models while guaranteeing zero regressions and zero overhead on the 8B floor model. | §2.3 Role-split reviewer (bounded & guarded) |

## Deliberate Omissions

- **`gopls` LSP (§2.5):** Off (`"lsp": false`). Not installed offline, consumes context/memory, and OpenCode's own docs warn it is not always a net positive.
- **MCP servers (§2.11):** Empty (`"mcp": {}`). Extra tool schemas consume context and degrade tool-calling reliability on `llama3.1:8b`.
- **Spec-driven planning phase (§2.2):** Omitted. Protocol setup trials showed models announce plans and stall without writing code.
- **Best-of-N rollouts (§2.8):** Omitted. Local GPU inference serializes rollouts, so `N > 1` exhausts the 20-minute budget; fresh-context repair rounds recover more per minute.
- **Cross-task memory (§2.12):** Omitted to preserve isolated per-task runs.
- **Third-party Go linters (`golangci-lint`, `rapid`):** Omitted so runs work 100% offline with zero downloads.

## Summary

The Way A harness pairs **fast offline static and runtime gates** (`go build`, `go vet`, 17-rule AST `rulecheck` with `FIX:` hints, mandatory feature tests, and `-race` execution) with **zero-dependency stdlib policy libraries and tested reference examples** (`kit/*`, `KIT-API.md`, `examples/*`), **lean context tuned for 32K–64K local models** (40-line `AGENTS.md`, LSP/MCP disabled, single-read `KIT-API.md`, keyword-routed 2-file start for `llama3.1:8b`), **post-edit enforcement and write/bash guardrails**, and a **30-turn / 20-minute bounded fresh-context repair loop with a rollback-protected reviewer**.

## Review & Hardening Changes

Adversarial review against `BRIEF.md`, `research/harness-survey.md`, `checkout/TEAM-RULES.md`, and `checkout/platform/memory` uncovered and fixed the following weaknesses:

1. **Circuit breaker & retry (`kit/resilience`, `kit/httpkit`, `rulecheck`):**
   - Converted per-attempt `context.DeadlineExceeded` (when parent `ctx` is live) into `platform.ErrTimeout` and mapped `context.DeadlineExceeded` to `503` in `httpkit.WriteError`, so real downstream timeouts retry, trip the breaker, and return `503` instead of `500`.
   - Made `Breaker.Execute` panic-safe in half-open state so a panic cannot permanently wedge `probeInFlight = true`.
   - Fixed `backoffDelay` monotonicity at the `maxDelay` cap so waits strictly increase with jitter across all attempts.
   - Added positional constructor `resilience.NewRetry(clock, breaker, attempts)` plus a nil-`Clock` safety guard and `rulecheck [R13]`/`[R14]` checks (catching `RetryPolicy{}` missing `Clock` and `NewBreaker` constructed inside an HTTP handler).
2. **Dead letters & queue consumers (`kit/consumer`, `examples/webhook`, `rulecheck`):**
   - Copied the resolved/generated trace ID onto `msg.TraceID` before calling `Queue.DeadLetter` so dead-lettered messages always carry a trace ID even when incoming `msg.TraceID` was empty (Rule 21).
   - Added safe `uintptr`-keyed attempt tracking (`max(msg.Attempt, trackedAttempt)`) so messages still dead-letter at `maxAttempts` even if a test driver leaves `msg.Attempt == 0`.
   - Added generic `consumer.ScanOrdered[T](tx, table, prefix)` so models never have to unwrap `ApplyOrdered`'s private JSON envelope manually when building read-model queries.
   - Added `rulecheck [R10]` flagging queue consumers that lack `consumer.ProcessOnce` or `tx.Lock` deduplication.
3. **Idempotency under concurrency (`kit/idempotency`, `kit/httpkit`, `examples/capture`, `rulecheck`):**
   - Separated `scope` and `key` in `idempotency.Run(ctx, store, tenant, scope, key, bodyHash, work)` so an empty `Idempotency-Key` executes cleanly once without colliding on a shared empty key across requests.
   - Upgraded `HashBody` to `json.NewDecoder` + `UseNumber()` to preserve exact `int64` precision > 2^53.
   - Added `httpkit.WriteRawJSON`, relaxed `ParseIfMatch` to allow `"0"` (so `If-Match: "0"` reaches `tx.Put` and returns `412`), added sorted-key deadlock guidance to skills, and added `rulecheck [R09]` flagging handlers reading `Idempotency-Key` without `idempotency.Run` or `tx.Lock`.
4. **Tenant isolation (`tools/rulecheck`, `kit/ratelimit`):**
   - Fixed a major `rulecheck [R03]` false positive when idiomatic Go code reassigns `tx = platform.Scoped(tx, caller.Tenant)` inside `Store.Transaction`.
   - Added package-level `[R03]` checking for `Store.Transaction` without `platform.Scoped` (catching named helper callbacks), `[R03]` checking for `ErrNotFound` mapped to `403`, `[R04]` checking direct `Logger.Log` calls omitting `"tenant"`, and `[R16]`/`[R17]` checks for per-request `ratelimit.New` / `backpressure.New`.
   - Added `ratelimit.AllowCaller(caller)` scoping automatically by `(caller.Tenant, caller.APIKey)` with `UserID` fallback so small models cannot create global rate limits or empty-key collisions.
5. **Small-model (`llama3.1:8b`) ergonomics, protocol alignment & guardrails:**
   - Added single-read `KIT-API.md` (exact imports and signatures in one file) and a 2-file keyword-routed start hint in `run-task.sh` for `llama3.1:8b` so it does not waste turns reading 6 files or mis-calling the `skill` tool.
   - Added cumulative `--max-turns 30` accounting across phases in `run-task.sh` (alongside the 20-minute watchdog) to strictly obey `BRIEF.md`.
   - Updated `scripts/check.sh` to require at least one `*_test.go` in every feature package (preventing zero-test false passes) and to test only non-harness packages by default (`--all` tests harness packages too) for ~4x faster feedback.
   - Aligned `.opencode/agents/reviewer.md` output format (`REVIEW OK` / `FILE:LINE [Rxx] defect -> exact fix`) with `scripts/run-task.sh` (previously mismatched on `PASS` vs `REVIEW OK`).
   - Short-circuited `rulecheck` in `.opencode/plugins/check-after-edit.ts` when `go build` fails (eliminating duplicate parse noise) and closed bash-redirection bypasses against protected paths in both the plugin and `opencode.json`.

## Fifteenth Concern Extension: The Saga (Rules 24–28)

Extended the harness to the same offline stdlib standard for cross-service saga graphs (`checkout/TEAM-RULES.md` §8, `research/scenario.md` #10):

1. **`kit/saga` (`saga.go`, `saga_test.go`):**
   - **DAG execution & parallelism (Rule 25):** `NewRunner` validates step dependencies and acyclicity (Kahn's algorithm); independent ready steps run concurrently in goroutines with mutex-protected JSON `State` and safe panic propagation back to the caller goroutine.
   - **Single end-to-end deadline (Rule 26):** Persists one `Clock`-based `Deadline` on the saga `Record` and derives one `sagaCtx` with `context.WithTimeout` once at start; shrinks each step's remaining deadline whenever `Clock` advances, stops immediately with `platform.ErrTimeout` when budget hits 0, and provides `saga.Retry` (retries transient errors within the single deadline without creating a fresh per-call timeout).
   - **Reverse-order once-only compensation (Rules 24, 28):** Persists `CompletedOrder` after every step and `CompensatedSteps` after every undo; walks `CompletedOrder` in reverse on a detached non-canceled context carrying the saga's `TraceID` (`context.WithoutCancel`) so forward deadline expiry never aborts compensation, with transient undo retries.
   - **Crash recovery & tenant isolation (Rules 3, 4, 27, 28):** `Runner.Recover(ctx)` scans unfinished `running`/`compensating` sagas across all tenants and resumes or compensates each strictly inside `platform.Scoped(tx, rec.Tenant)` with `rec.TraceID` — skipping already-completed steps (0 double charges) and already-compensated undos (each undo runs once).
   - **Concurrent `Idempotency-Key` safety (Rule 9):** Built directly into `Runner.Execute` without nesting `Store.Transaction`s, handling simultaneous identical keys and `422` payload mismatch cleanly.
2. **Reference example (`examples/ordersaga`):** Full `POST /orders` DAG (`price`/`tax`/`fraud` in parallel -> `reserve` -> `authorize` -> `shipment` -> atomic `orders` write + `"orders.confirmed"` outbox) + `GET /orders/{id}` + `Service.Recover: runner.Recover`, with `-race` tests for failures at every node, crash recovery (finish & expired-compensate), concurrent idempotency, and cross-tenant 404.
3. **Static linter (`tools/rulecheck`):** Extended `downstreamMethods` (`Authorize`, `Void`, `Cancel`, `Reserve`, `Release`) and added static checks `[R24]` (mutating `saga.Step` without `Undo`, or multi-service orchestration without compensation), `[R26]` (fresh `context.WithTimeout`/`WithDeadline` inside a saga step), and `[R27]` (`saga.NewRunner` inside an HTTP handler, or saga `platform.Service` omitting `Recover`).
4. **Skills, quick reference & routing:** Added `.opencode/skills/sagas/SKILL.md`, updated `KIT-API.md`, `AGENTS.md`, `.opencode/agents/reviewer.md`, and `scripts/run-task.sh` small-model routing to point saga specs straight to `examples/ordersaga/ordersaga.go`.

## Team Rule 10 Update: Deduplication by Sender Event ID

Updated consumer deduplication across the harness to match the revised Rule 10 (deduplicating by the id that the sender gives the event, across both queue redeliveries and the same event resent in a new message):

1. **`kit/consumer` (`consumer.go`, `consumer_test.go`):** Updated `ProcessOnce` to take an explicit `eventID string` argument and lock/deduplicate on `(tenant, consumerName, eventID)` instead of `msg.ID`. Added `consumer.DeadLetter` so malformed payloads failing decode before `eventID` extraction still carry a `TraceID`, route to DLQ, log `"dead_lettered"`, and return `nil`. Added `-race` tests covering redeliveries, resent new messages, concurrent new-message deliveries, tenant isolation, missing `eventID`, and `DeadLetter`.
2. **`examples/webhook` (`webhook.go`, `webhook_test.go`):** Added `EventID` to `PaymentEvent`, decode/validate before `ProcessOnce` (using `consumer.DeadLetter` on invalid payloads), and tested resending the same event in a new message.
3. **`tools/rulecheck` (`checker.go`, `checker_test.go`):** Updated `[R10]` wording to specify the sender's event ID, added an `[R10]` check flagging `msg.ID` passed directly as `eventID` to `ProcessOnce`, and verified with tests that both `ProcessOnce(..., evt.ID, ...)` and hand-rolled `tx.Lock` consumers pass with 0 findings.
4. **Guidance (`AGENTS.md`, `KIT-API.md`, `.opencode/agents/reviewer.md`, `.opencode/skills/queues-and-read-models/SKILL.md`):** Updated deduplication instructions and signatures to use the sender's event ID and `consumer.DeadLetter`.
