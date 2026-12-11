# Way A Pilot Tuning Plan

Per `BRIEF.md`, this design is frozen before the 5-task pilot. After the pilot finishes, only concrete failure modes observed in pilot transcripts and hidden-test scores should be tuned, within the same tuning-round budget allotted to Way B.

## 1. What to Measure in the Pilot

Inspect the pilot transcripts (`phase*.jsonl`, `phase*.stderr`, `check.log`) and hidden-test breakdowns per model (`qwen3-coder:30b`, `gpt-oss:20b`, `llama3.1:8b`, and frontier models):

1. **Plugin hook activation & latency (Survey 2 F1, T7, T8):** Confirm in `phase*.stderr` that `.opencode/plugins/check-after-edit.ts` loaded cleanly (no `PluginModule.LoadError`), that `[harness post-edit check]` appears in edit/write/patch tool outputs, and measure per-edit check time.
2. **Ollama effective context length & compaction (Survey 2 M2, F3):** Confirm via `ollama ps` during local runs that `qwen3-coder:30b` / `gpt-oss:20b` run at 64K and `llama3.1:8b` runs at 32K, and check whether compaction triggers cleanly without truncating needed context.
3. **Rule-failure Pareto:** Which of the 28 rules in `checkout/TEAM-RULES.md` fail hidden tests most often despite passing `check.sh`?
4. **Repair-loop yield & step cap (Survey 2 T5):** How often does Phase 2 convert a failing Phase 1 into a passing build, and how often do phases hit `agents.build.steps` or the 20-minute wall clock?
5. **Skill & kit adoption on `llama3.1:8b` (Survey 2 T10, M5):** Does `llama3.1:8b` import `arms/a/harness/kit/*` and read `arms/a/harness/examples/*`, or does it re-implement plumbing by hand?
6. **Tool-call fidelity on `gpt-oss:20b` and `qwen3-coder:30b` (Survey 2 M9):** Count malformed tool calls or failed `edit` `oldString` lookups per model to decide if native API / provider adjustments are warranted.

## 2. Planned Tuning Levers (Ranked by Expected Payoff)

Apply only the levers justified by pilot data:

1. **Tighten `tools/rulecheck` for high-frequency missed rules or false positives (Survey 2 M3).**
   - *Symptom:* Models repeatedly fail a statically checkable rule or hit a noisy `rulecheck` false positive that wastes repair turns.
   - *Change:* Add targeted AST checks (with `FIX:` hints and unit tests in `checker_test.go`) for the top 1–2 missed rules, or relax any rule that triggered false positives in the pilot.
2. **Tune `llama3.1:8b` prompt, skill listing, and compaction headroom (Survey 2 M2, T10).**
   - *Symptom:* `llama3.1:8b` ignores `.opencode/skills/*` or compacts early on 32K context.
   - *Change:* Adjust `compaction.keep.tokens` / `tool_output` limits, or inline a minimal copy-pasteable skeleton into `run-task.sh` for 8B runs while keeping `AGENTS.md` under 50 lines.
3. **Calibrate `--max-repairs` and per-phase step allocation (Survey 2 T5).**
   - *Symptom A:* Local runs time out at 20 minutes during Phase 2.
     - *Change:* Lower `--max-repairs` to `1` for local models or reserve a guaranteed turn slice for repair.
   - *Symptom B:* Fast frontier runs still fail after round 2 with budget left.
     - *Change:* Increase `--max-repairs` from `2` to `3` on fast API runs.
4. **Expand `kit/*` ergonomics if models misuse a helper signature (requires author approval per `BRIEF.md`).**
   - *Symptom:* Compiler errors in Phase 1 repeatedly stem from the same `kit/*` signature friction.
   - *Change:* Propose a simplified helper signature and matching example update.

## 3. What NOT to Tune

- **Do not** add feature-specific code generators or task-specific templates (that crosses into Way B).
- **Do not** inflate `AGENTS.md` past ~50 lines (Survey 2 T2: longer standing files add ~20% cost with no accuracy gain).
- **Do not** re-add an LLM reviewer gate or MCP servers without controlled evidence of gain (Survey 2 Fashion).
- **Do not** look at hidden tests to tune rules or examples; tune strictly from aggregate rule-failure categories and agent transcripts.
