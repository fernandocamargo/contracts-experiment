# Qualification harness fixes (#1499)

Implemented on branch `pod-2026-12-13`, starting at `edbe409`. No commit was made. Changes follow the executor brief and the curator's decisions; the brief's precise early-stop rule takes precedence over the synthesis's suggested five-exercise wording.

## Files changed

| File | Change |
|---|---|
| `checkout/runner/qualify/verdict.py` | Ordered read/edit/test classification, shell wrappers and output evidence, failed/incomplete call records, actual model-step count. |
| `checkout/runner/qualify/candidate.py` | Persist metadata, warmup, GPU and JSON checks first; exercise records; in-process early stop; calibration mode. |
| `checkout/runner/qualify/candidate.sh` | Describe the forwarded calibration option and early stop. |
| `checkout/runner/qualify/common.py` | Resolve alias context/reasoning from the shared table; admit calibration aliases; shared calibration path. |
| `checkout/runner/qualify/run.py` | Use shared provider settings, default to 900 seconds, record actual steps and configured budgets separately. |
| `checkout/runner/qualify/gate.py` | Require 19/20 valid read/edits; apply measured test-run threshold; write calibration records; mark absent threshold as `not judged`. |
| `checkout/runner/qualify/test_fixes.py` | Hand-written transcript regressions and mocked candidate/preflight/calibration tests. |
| `checkout/runner/qualify/test_qualification.py` | Update the existing gate test for separate read/edit and test-run rules with calibration. |
| `checkout/runner/qualify/README.md` | Document records, calibration, early stop, shared settings and the 15-minute default. |
| `checkout/runner/model_settings.py` | Read the single table and build OpenCode model entries. |
| `checkout/runner/run.sh` | Generate every way's provider model entries from the shared settings helper. |
| `checkout/runner/test_model_settings.py` | Check all Modelfiles against the table and generated settings across every way. |
| `checkout/arms/c/driver/model-settings.json` | Single canonical settings table for all eleven pinned aliases. |
| `checkout/arms/c/driver/model.go` | Embed that same table and apply context and native reasoning controls to requests. |
| `checkout/arms/c/driver/model_test.go` | Inspect serialized driver requests for every table alias, including omitted/default reasoning controls. |
| `BUILD-REPORT-qualification-fixes.md` | This report. |

## Fixes and their tests

1. **Executed tools, order and solution edits.** `read_edit_valid` requires a completed read followed by an edit targeting a solution file, together with a real solution diff. `tested_after_edit` additionally requires a subsequent shell test with Go output. A later solution edit requires another test. `sh -c`, `bash -c` and nested wrappers are unwrapped. Known `false &&` commands and inactive literal conditional branches are excluded. Test failure output still proves execution; the independent grading result remains `tests_passed` and does not decide the gate.

   Hand-written transcript tests cover both wrappers, `false && go test ./...`, inactive and active branches, test-before-edit, edit-before-read, wrong edit targets, multiple actions inside one shell call, JSON test output, patch targets, and another edit after a test. Prose and a copy source are not treated as solution edits. Combined output cannot reliably place repeated tests across an edit; ambiguous calls receive no after-edit credit. Silent or fully redirected tests without observable Go output receive no execution credit.

2. **Every failed or unfinished call remains reviewable.** `tool_calls` retains status, input, output and error. `errored_calls` records failed/incomplete calls with their tool and error; missing completion gets an explicit status explanation. Lifecycle updates keep the final state once per call ID. Tests cover denied edits, running shell calls, lifecycle updates, duplicate IDs and malformed transcript lines. `steps` counts `step_start` events, while `step_budget` records the configured limit.

3. **Preflight checks precede exercises.** The candidate records raw model show/tags data and metadata, sends one short warmup request, checks GPU residency, and runs all ten JSON fills. Each part is persisted in `summary.json` with its pass/fail result before exercises start. A failure in one part does not prevent recording the others. Metadata or warmup failure also prevents an overall pass. Tests inspect the saved summary at the first exercise and inject a failure in each preflight part; direct helper tests inspect raw identity records and the single warmup request.

4. **Early stop is synchronous.** Candidate mode stops after two runs that are not `read_edit_valid`, including nonconsecutive failures. A run missing only its test contributes nothing to this count. The reason is saved immediately. Each exercise record includes seconds, actual steps, tool calls, errored calls, `read_edit_valid`, `tested_after_edit`, `solution_changed`, `tests_passed`, and `timed_out`. Tests verify immediate stopping, nonconsecutive failures, twenty read/edit-valid runs without tests, and the complete record shape.

5. **Calibration and gate are separate from test correctness.** `candidate.sh --calibrate <alias>` accepts either admitted alias, runs the same twenty exercises without early stop, and reports the share of `tested_after_edit` runs. Successful preflight and twenty completed exercise records are required to update calibration. Both admitted models' records are retained in the shared calibration file; once both exist, `gpt-oss:20b-64k`, the strongest model, supplies the threshold from its measured share. It is not replaced by the larger of the two measured rates. The default file is `runs/checkout/qualification/calibration.json`; `--calibration-file` selects another shared location.

   Tests verify all twenty runs despite read/edit failures, no threshold update after failed preflight, strongest-model reference selection, threshold boundaries, 19/20 read/edits, and independence from whether exercise tests passed. Without a calibration threshold, the test-run gate reports its observed share, `status: "not judged"` and `pass: null`; an otherwise successful overall gate is also unjudged, and cannot pass.

6. **Settings match across consumers.** The canonical file lives next to the Go driver so `go:embed` can include the exact same bytes in standalone binaries; no duplicate table or extra module is needed. The Python helper reads this file for qualification and runner configuration. Native driver requests explicitly pin its context. Low reasoning is sent through both request paths, and both no-thinking aliases send the requested controls. Other aliases retain default reasoning. Existing OpenCode output limits and the driver's 8192-token generation budget are preserved.

   `test_model_settings.py` checks all eleven Modelfile contexts and generated provider entries for ways 0, A, B, B+ and C. It exercises low reasoning, both no-thinking aliases, and a default-reasoning alias in both qualification request paths. `TestRequestsUseSharedAliasSettings` inspects serialized native requests for every table alias, checking exact `think` values and omission where default behavior is required. Existing unknown-model request behavior is also covered by the original driver tests.

## Single settings table

Source: `checkout/arms/c/driver/model-settings.json`. Empty provider options omit the model `options` field. Null native `think` omits that request field.

| Alias | Context | OpenCode output limit | OpenCode model options | Native `think` |
|---|---:|---:|---|---|
| `qwen3-coder:30b-64k` | 65536 | 8192 | `{}` | omitted |
| `gpt-oss:20b-64k` | 65536 | 8192 | `{}` | omitted |
| `gpt-oss:20b-low-64k` | 65536 | 8192 | `{"reasoningEffort":"low"}` | `"low"` |
| `devstral:24b-64k` | 65536 | 8192 | `{}` | omitted |
| `llama3.1:8b-32k` | 32768 | 4096 | `{}` | omitted |
| `qwen3:32b-64k` | 65536 | 8192 | `{}` | omitted |
| `rnj-1:8b-32k` | 32768 | 8192 | `{}` | omitted |
| `qwen2.5-coder:14b-32k` | 32768 | 8192 | `{}` | omitted |
| `qwen3:32b-nothink-32k` | 32768 | 8192 | `{"reasoningEffort":"none"}` | `false` |
| `qwen3:14b-nothink-32k` | 32768 | 8192 | `{"reasoningEffort":"none"}` | `false` |
| `mistral-small3.2:24b-32k` | 32768 | 8192 | `{}` | omitted |

## Pod commands, in order

Run as root after the curator has reviewed, committed and deployed these changes. Assume the pod is already set up, with Ollama 0.30.10, OpenCode 2.4.0, Go 1.27.5, the two admitted aliases and all four round-2 aliases available. These commands do not install or pull models.

```bash
cd /root/contracts-experiment
source /etc/experiment.env
export LIMIT=900 STEPS=250

# Calibration first; run both to populate the shared threshold.
checkout/runner/qualify/candidate.sh --calibrate gpt-oss:20b-64k
checkout/runner/qualify/candidate.sh --calibrate qwen3-coder:30b-64k

# Round 2, in shortlist order. Inspect each printed result and summary.json.
checkout/runner/qualify/candidate.sh qwen2.5-coder:14b
# Continue only if the previous candidate did not pass.
checkout/runner/qualify/candidate.sh qwen3:32b
# Continue only if the previous candidate did not pass.
checkout/runner/qualify/candidate.sh qwen3:14b
# Continue only if the previous candidate did not pass.
checkout/runner/qualify/candidate.sh mistral-small3.2:24b
```

If calibration reports `calibration_written: false` in its saved summary, resolve the failed preflight part and repeat that calibration before judging round 2. No calibration threshold has been invented or measured locally.

## Validation performed

All commands ran inside the assigned worktree, using its existing virtual environment, the required Go cache and temporary directory:

```bash
export GOCACHE=/Users/fernando.camargo/_dev/contracts-experiment-pod/.build-wayc/gocache
export TMPDIR=/Users/fernando.camargo/_dev/contracts-experiment-pod/.build-qual/tmp

QUALIFY_GO_CHECK=1 PYTHONDONTWRITEBYTECODE=1 PYTHONPATH=checkout/runner \
  .build-qual/venv/bin/python -m unittest discover -s checkout/runner -p 'test_*.py' -v

(cd checkout/arms/c && GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local go test ./...)

(cd checkout/arms/c && GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local \
  go test ./driver -run 'TestRequestsUseSharedAliasSettings|TestEveryFailedAnswerIsRecordedAndConsumesBudget|TestTextVariantOmitsFormat' -v)

bash -n checkout/runner/run.sh checkout/runner/qualify/run.sh checkout/runner/qualify/candidate.sh
PYTHONDONTWRITEBYTECODE=1 .build-qual/venv/bin/python checkout/runner/qualify/candidate.py --help
git diff --check
```

- Python: all 72 tests passed, with no skips. The full-suite result is recorded in `.build-qual/qualification-fixes-python.log`; all twenty vendored exercise packages are compiled offline with `go test -run '^$' ./...` as part of this suite. The unfinished stubs are not expected to pass their exercise tests.
- Way C: `go test ./...` passed, with the driver package completing in 161.825 seconds; both command packages compiled and reported no test files. Log: `.build-qual/qualification-fixes-go.log`.
- Focused driver regressions: passed, including every shared-table alias.
- Shell syntax, calibration CLI help and whitespace checks: passed.
- The first discovery attempt used `test*.py`, which imported the command-line utility `tests_record.py` and failed on its missing positional arguments. Corrected discovery uses `test_*.py` and includes every actual runner test module.

No model, real Ollama service, model download, GPU measurement, or pod execution was started. No files in `arms/a/` or `checkout/arms/b/` were changed. The prohibited source and run directories were not inspected. Real endpoint behavior, residency, timing and calibration rates remain for the pod.
