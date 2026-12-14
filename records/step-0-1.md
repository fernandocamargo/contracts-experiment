# Steps 0 and 1 of the committee's plan (13 December, #1548)

*The committee's order of work ([committee-full-power/synthesis.md](committee-full-power/synthesis.md)). Step 0 needs no GPU. Step 1 costs about $3.*

## Step 0

### Why way C's runs failed (the curator read the call records)

Sixteen coded runs: the re-pilot (8) and the perfect-order diagnostic (8), without growth-3. Growth-3 is a request in way C, and all four of its runs wrote the request.

**Six runs stalled in repair, each on one compile error that two repairs left unchanged:**

| Run | The error that stayed | Cause |
|---|---|---|
| qwen3-coder, delivery-2 | `platform.ErrUnavailable (variable of interface type error) is not a type` | the service's API: the calls never see it |
| qwen3-coder, delivery-2, perfect order | `undefined: platform.IsNotFound` | the service's API |
| qwen3-coder, sagas-2, perfect order | `too many return values` (a platform call) | the service's API |
| gpt-oss, idempotency-2, perfect order | an import of a package path that does not exist | the service's API |
| qwen3-coder, sagas-2 | `state.Authorization undefined (type State has no field or method Authorization)` | a missing field on a shared type, which the slot's repair cannot add |
| qwen3-coder, idempotency-2 | `duplicate declaration currency` | a helper declared twice |

So 4 of the 6 stalls come from the missing API, and 1 from the shared-type defect. In each one, the repair had no way to see the fix. This supports the committee's diagnosis.

**The other ten runs built and passed the driver, but some passed few checks.** Views-2 passed 0 or 1 of 5 in all four runs, also with a perfect order. Delivery-2 (1 of 6) and sagas-2 (13 of 25) were low with the real interpreter, where the fills never saw the task text. These are faults in behavior, not in the build.

**No replay is possible yet.** The pods' records hold no workspaces (`*/work` stays on the pod). The step-1 runs keep them.

## Step 1 (pods, 13 December, experiment `2130904`, the vLLM repair `a31c8fa`)

One run per cell. The four shared tasks: idempotency-2, delivery-2, views-2, sagas-2 (46 check groups for each model).

### Way C: the null order and way C repaired

| Model | Frozen C, re-pilot | Perfect order | **Null order** | **C repaired** | B+, pilot 2 |
|---|---:|---:|---:|---:|---:|
| gpt-oss | 23/46, 0 full | 31/46, 1 full | 19/46, 2 full | **32/46, 2 full** | 44/46, 2 full |
| qwen3-coder | 3/46, 0 full | 10/46, 0 full | 9/46, 0 full | **30/46, 1 full** | 46/46, 4 full |
| qwen3:14b (thinking off) | not run | not run | not run | 3/46, 0 full | not run |

Per task, C repaired (gpt-oss / qwen3-coder / qwen3:14b): idempotency-2 10, 8, 2 of 10. Delivery-2 6, 6, 0 of 6. Views-2 1, 1, 1 of 5. Sagas-2 15, 15, 0 of 25.

**What this shows:**

- **The repairs work.** qwen3-coder went from 3 to 30 checks, more than the perfect order gave. gpt-oss went from 23 to 32. So most of way C's failure was the four defects, not the idea.
- **The interpreter adds little.** With no interpret call (the null order), gpt-oss lost 4 checks and qwen3-coder gained 6. This agrees with the perfect-order result.
- **Way C repaired is still below B+.** 32 and 30 against 44 and 46. Views-2 passed 1 of 5 with every model and every variant: a fault in behavior that no build check finds.
- **qwen3:14b fails in way C too.** Its Go did not parse in 31 of its 59 calls.
- **Stalls remain.** Three of qwen3-coder's four runs stopped on a repeated set of findings, but each still passed most of its checks (6/6, 8/10, 15/25). No gpt-oss run stalled.
- **The workspaces are kept** (`runs/checkout/*/work` for these runs), so the typed-repair replay of step 0 can now run without a GPU.

### The small-model screen (qualification, 20 exercises each)

| Candidate (Q4_K_M) | Tests pass | Valid read-edit-test cycle | Tool calls | Failed calls | Verdict |
|---|---:|---:|---:|---:|---|
| qwen3:14b, thinking off | 4/20 | 15/20 | 476 | 175 | fails |
| Qwen3-4B-Instruct-2507 | 6/20 | 6/20 | 132 | 8 | fails |
| qwen2.5-coder:7b | 0/20 | 0/20 | 0 | 0 | fails: no tool call parses |
| qwen3:8b, thinking off | 2/20 | 2/20 | 202 | 74 | fails |

**What this shows:**

- **No small model qualifies** for the counted grid with plain tools.
- **The edit tool is the main obstacle.** For qwen3:14b, 172 of the 175 failed calls are the edit tool's exact-text match ("Could not find oldString", "No changes to apply"). For qwen3:8b, 73 of 74. These models know what to change, but cannot quote the old text exactly. This is direct evidence for the committee's proposal 1: a tool that writes a whole slot by name, through `go/ast`, with no old text to quote.
- **qwen2.5-coder writes its calls as text.** With Ollama, the 7B model made no tool call at all. With vLLM, the 14B model wrote the call as a fenced JSON block, which the hermes parser does not read (below).

### Native tool-call parsing on vLLM (pod C)

**The setup failed first, then the curator repaired it** (`a31c8fa`). vLLM 0.21.0 left its sampler without `ninja` on the server's PATH, so the server stopped at startup. The repair puts the environment's `bin` on PATH and uses the PyTorch sampler. The GPU driver (595) was not the cause.

**qwen2.5-coder-14b-instruct fails the smoke test.** It writes each tool call as a fenced JSON block in the text, not in the `<tool_call>` tags that the hermes parser reads. So no call reaches OpenCode, and the batch did not start.

**qwen3-14b (thinking off) passes the smoke test but fails the tasks:**

| Task | Way 0 | Way B+ | B+ failed edits |
|---|---|---|---:|
| idempotency-2 | 0/10, build fails | 2/10 | 25 |
| delivery-2 | 0/6, build fails | 0/6, build fails (55 min) | 81 |
| views-2 | 0/5, build fails | 1/5 | 2 |
| sagas-2 | 0/25, build fails | 0/25, build fails | 293 |
| **Total** | **0/46** | **3/46** | **401** |

**What this shows:**

- **Native parsing does not rescue qwen3-14b.** Its tool calls parse with Ollama too. Its fault is the code and the edits, not the call format.
- **The edit tool is again the obstacle.** B+ made 401 failed edits in four runs. This agrees with the qualification screen, and it is the fault that way H's slot tool removes.
- **Native parsing does not help qwen2.5-coder either,** because its calls are text in a fence, which no standard parser reads. A tolerant parser in the harness is the only route for such models (the committee's open question of a JSON-only way).

**Cost of step 1:** $4.62 (balance $112.95 → $108.33). No pods remain. The throwaway key and its agent are deleted.

### Step 0, the plugin-tool proof (13 December, after #1554)

**OpenCode 2.4.0 registers a tool from our own plugin, and the model uses it.** On the Mac, with `gpt-oss:20b-64k` through Ollama, in a fresh home:

- The plugin `.opencode/plugins/probe.ts` ([committee-way-h/proof-probe.ts](committee-way-h/proof-probe.ts)) calls `ctx.tool.transform((editor) => editor.add({ name, description, input, execute }))`. The `input` is a JSON Schema object, and `execute` returns `{ content }`.
- The prompt asked for one call. The model called `set_slot` with the correct slot and source, the plugin wrote the call to a file, and the model received `PROBE-OK: slot Validate written (36 chars)`. Then it replied `DONE`.
- So way H's slot tools can be OpenCode plugin tools, beside the plain tools. Proposals 1 and 7 of the synthesis no longer wait on this.
