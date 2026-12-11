# Way A Pilot Tuning Plan

Per `BRIEF.md`, this design is frozen before the 5-task pilot. After the pilot finishes, only concrete failure modes observed in pilot transcripts and hidden-test scores should be tuned, within the same tuning-round budget allotted to Way B.

## 1. What to Measure in the Pilot

Inspect the pilot transcripts (`phase*.jsonl`, `check.log`) and hidden-test breakdowns per model (`deepseek-v4.1-flash-free`, `qwen3-coder:30b`, `llama3.1:8b`):

1. **Plugin hook activation (Survey §4 Gap #1):** Confirm in `phase1-build.jsonl` that `.opencode/plugins/check-after-edit.ts` actually executes on `opencode v2.4.0` (`[harness post-edit check]` appears in edit/write tool results and protected paths are denied).
2. **Ollama effective context length (Survey §4 Gap #6):** Confirm via `ollama ps` during local runs that neither `qwen3-coder:30b` nor `llama3.1:8b` is silently truncated to 2048/4096 tokens.
3. **Rule-failure Pareto:** Which of the 23 rules in `checkout/TEAM-RULES.md` fail hidden tests most often despite passing `check.sh`?
4. **Repair-loop yield:** How often does Phase 2 convert a failing Phase 1 into a passing build, and do repair rounds exhaust the 20-minute wall clock on local models?
5. **Skill & kit adoption on `llama3.1:8b`:** Does `llama3.1:8b` import `arms/a/harness/kit/*` and read `arms/a/harness/examples/*`, or does it ignore skills and re-implement plumbing by hand?
6. **Reviewer precision (Phase 3):** How often does `--agent reviewer` catch a real hidden-test bug vs. triggering an unnecessary fix round or rollback?

## 2. Planned Tuning Levers (Ranked by Expected Payoff)

Apply only the levers justified by pilot data:

1. **Fix OpenCode v2.4 plugin hook wiring (if hook did not fire).**
   - *Symptom:* No `[harness post-edit check]` lines in tool outputs, or plugin load error in `phase*.stderr`.
   - *Change:* Adjust the plugin export signature / event name in `.opencode/plugins/check-after-edit.ts` to match the installed `opencode v2.4.0` runtime contract (Survey §4 Gap #1). If the plugin API blocks synchronous tool-result mutation, fall back cleanly to `scripts/check.sh` + Phase 2 repair rounds.
2. **Tighten `tools/rulecheck` for high-frequency missed rules or false positives.**
   - *Symptom:* Models repeatedly fail a statically checkable rule (e.g., forgetting `httpkit.EnsureTrace`, missing `scopedTx.Publish` in write endpoints, returning `403` on cross-tenant lookup, or missing `If-Match` parsing on `PATCH`) or hit a noisy `rulecheck` false positive that wastes repair turns.
   - *Change:* Add targeted AST checks (with `FIX:` hints and unit tests in `checker_test.go`) for the top 1–2 missed rules, or relax any rule that triggered false positives in the pilot.
3. **Tune `llama3.1:8b` prompt / skill balance.**
   - *Symptom:* `llama3.1:8b` ignores `.opencode/skills/*` or burns turns failing to call the `skill` tool, OR forgets to import `kit/*`.
   - *Change:* If `llama3.1:8b` never invokes skills, inline a 10-line "copy this exact import + handler skeleton from `examples/capture/capture.go`" snippet into `run-task.sh` for 8B runs (keeping `AGENTS.md` short for all models) or disable skills for 8B so skill listings stop consuming per-step context tokens.
4. **Calibrate `--max-repairs` and Phase 3 reviewer threshold.**
   - *Symptom A:* Runs time out at 20 minutes during Phase 2 or Phase 3 on `qwen3-coder:30b` / `llama3.1:8b`.
     - *Change:* Lower `--max-repairs` to `1` for local models, or pass `--skip-review` for `qwen3-coder:30b` if Phase 3 rarely fixes real bugs.
   - *Symptom B:* Phase 2 succeeds on round 2 often and still has > 5 minutes left when round 2 fails.
     - *Change:* Increase `--max-repairs` from `2` to `3` on fast API runs (`deepseek-v4.1-flash-free`).
5. **Expand `kit/*` ergonomics if models misuse a helper signature.**
   - *Symptom:* Compiler errors in Phase 1 repeatedly stem from the same `kit/*` signature friction (e.g., struct tags, `Clock` argument order, or `idempotency.Run` closure signature).
   - *Change:* Simplify the helper API and update the matching example in `examples/*` so the idiomatic call is shorter and harder to mis-type.

## 3. What NOT to Tune

- **Do not** add feature-specific code generators or task-specific templates (that crosses into Way B).
- **Do not** inflate `AGENTS.md` past ~50 lines (ETH Zurich 2026 study warns longer standing files degrade pass rate and raise cost).
- **Do not** enable `lsp` or `mcp` unless a specific pilot failure proves `go build` + `rulecheck` is insufficient and context headroom is confirmed.
- **Do not** look at hidden tests to tune rules or examples; tune strictly from aggregate rule-failure categories and agent transcripts.
