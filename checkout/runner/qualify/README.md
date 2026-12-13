# Qualification and format probe

Run measurements as root on the Linux GPU pod after `linux/setup.sh`, with
`source /etc/experiment.env`. The executables refuse measurement calls on macOS.
They require Ollama 0.30.10; exercise runs also require OpenCode 2.4.0 and Go 1.27.5.

```bash
checkout/runner/qualify/run.sh qwen3:32b affine-cipher /root/one-exercise
checkout/runner/qualify/json.py qwen3:32b /root/ten-fills
checkout/runner/qualify/format-probe.py qwen3:32b /root/format-probe
checkout/runner/qualify/candidate.sh --calibrate gpt-oss:20b-64k
checkout/runner/qualify/candidate.sh --calibrate qwen3-coder:30b-64k
checkout/runner/qualify/candidate.sh qwen3:32b
```

Explicit output directories must not exist. Candidate records go under
`runs/checkout/qualification/<UTC timestamp>-<alias>/`, so `linux/pull.sh` retrieves
them. Pass a base candidate name or its pinned alias (an `ollama/` prefix is also
accepted):

| Base candidate | Alias | Context | Reasoning |
|---|---|---:|---|
| `qwen3:14b` | `qwen3:14b-nothink-32k` | 32768 | Off |
| `qwen3:4b-instruct-2507-q4_K_M` | `qwen3:4b-instruct-2507-32k` | 32768 | None (Instruct) |
| `qwen2.5-coder:7b` | `qwen2.5-coder:7b-32k` | 32768 | None |
| `qwen3:8b` | `qwen3:8b-nothink-32k` | 32768 | Off |
| `qwen2.5-coder:14b` | `qwen2.5-coder:14b-32k` | 32768 | None |
| `qwen3:32b` | `qwen3:32b-nothink-32k` | 32768 | Off |
| `mistral-small3.2:24b` | `mistral-small3.2:24b-32k` | 32768 | None |

The first four rows are the small-candidate order fixed before any run (#1548).
The remaining rows are retained for round-2 reproduction; its original order,
sources and limitations are in `BUILD-REPORT-qualification-round-2.md` at the
repository root. The Instruct 2507 tag uses the same Q4_K_M weights as Ollama's
default `qwen3:4b-instruct` tag and has no thinking mode. All three added bases
use their default Q4_K_M quantization; tag sources are in
`BUILD-REPORT-small-models.md` at the repository root.

`MODELS='qwen3:14b qwen3:4b-instruct-2507-q4_K_M qwen2.5-coder:7b qwen3:8b'`
selects the small candidates in `linux/setup.sh` or `linux/push.sh`. Run
`candidate.sh` for each of the first four bases in table order, stopping at the
first gate pass. The thinking-capable candidates' Modelfiles include
the documented soft default `SYSTEM /no_think`; native qualification requests
pin `think: false`, and OpenCode's per-model `options.reasoningEffort: "none"`
sends `reasoning_effort: "none"` through the OpenAI-compatible endpoint. The
request controls are necessary because OpenCode supplies its own system prompt
and Ollama 0.30.10 has a custom-template regression. The format probe can still
explicitly request thinking on. The existing 64K Qwen alias is still created by
setup for other runners, but qualification resolves the base to the new alias.

`gpt-oss:20b` and `rnj-1:8b` remain available for round-1 reproduction and probes;
they are outside the round-2 shortlist. Setting up `gpt-oss:20b` creates both the
existing 64K alias and the qualification low-reasoning alias. The latter preserves the published template
except for changing its default `Reasoning: medium` to `Reasoning: low`; explicit
native requests still use `think: "low"`. OpenCode also sends
`reasoningEffort: "low"` for this alias. The format probe can override it to high.
Sources and template digest are in `BUILD-REPORT-qualification.md`.

Each exercise starts in a fresh `agent`-owned cell and home, with no harness or
instructions file. Its configuration uses the bare runner's provider, permissions,
disabled code modes, 250 steps and 900 seconds. `STEPS` and `LIMIT` override the
budgets, as in the existing runner. The configuration, command and budgets are
saved in each record. Go runs with `GOPROXY=off`, `GOSUMDB=off`, and the local
toolchain. The runner kills the process group at the deadline, then reclaims the
cell. Its final test uses the submitted solution with pristine public tests and
`go.mod`; changes to tests are still visible in the diff.

`verdict.json` retains parsed `tool_use` events, including failed and incomplete
calls with their errors, and counts model steps from `step_start` events.
`read_edit_valid` requires a completed read followed by a solution-file edit and
a real solution diff. `tested_after_edit` additionally requires a subsequent
shell test, with recognizable Go test output. Test failures still count as test
runs; the independent grading result is `tests_passed`. A later solution edit
requires another test. Shell commands unwrap `sh -c` and `bash -c`; skipped
commands and tool-like prose do not count. Combined output cannot place repeated
tests on either side of an edit reliably, so those ambiguous calls receive no
after-edit credit. Saved inputs and outputs make the classification reviewable.

The candidate records metadata, makes one short warmup request, checks GPU
residency, and runs all ten JSON fills before starting exercises. Each preflight
part is saved in `summary.json` as it finishes, including failures. Each exercise
records seconds, steps, tool calls, errored calls, read/edit validity, testing
after the edit, solution changes, grading success, and timeout status. Candidate
mode stops immediately after two runs that are not `read_edit_valid`; missing
only a test does not count toward the stop. The stop reason is saved.

Calibration accepts only the two admitted aliases above, runs the same twenty
exercises without early stop, and reports the `tested_after_edit` share. Both
models' measurements are saved in `runs/checkout/qualification/calibration.json`.
Once both have completed with successful preflight checks, the strongest model,
`gpt-oss:20b-64k`, supplies `test_run_threshold` from its measured share. Use
`--calibration-file <path>` on calibration and candidate calls to override this
shared file. Failed preflight checks never update the threshold.

`summary.json` gives four gate parts separately. At least 19 of 20 runs must be
`read_edit_valid`. The `tested_after_edit` share must meet the calibration
threshold. Without a threshold the test-run part says `not judged`, with a null
pass; the overall result cannot pass. All ten fill answers must be
complete and schema-valid, without retries. The GPU check requires the same alias
at its pinned context, `100% GPU` in `ollama ps`, matching full VRAM residency in
`/api/ps`, and one NVIDIA board exposing 45000–50000 MiB (the 48 GB class). Raw
`ollama ps`, `/api/ps`, and `nvidia-smi` records are retained. Exercise tests are
reported separately and do not decide the gate. Run one measurement at a time;
`candidate.sh` takes a nonblocking candidate lock.

The single settings table is `checkout/arms/c/driver/model-settings.json`. It
holds each pinned alias's context, OpenCode output limit, provider options and
native `think` control. Qualification and the runner read it through
`checkout/runner/model_settings.py`; way C embeds it at build time so the same
settings travel with the standalone binary into the cell. Null `think` and empty
provider options leave reasoning at its existing default. Way C keeps its
8192-token generation budget, including for aliases whose OpenCode output limit
is smaller.

The format probe pairs a request to violate each rule with a request obeying it.
It tests const, closed properties, string/null type lists, and required fields.
Qwen runs with thinking off and on; GPT-OSS runs low and high because its reasoning
cannot be disabled; nonreasoning models use their default. Each request records
the exact schema, options, raw response, reasoning, parse/schema errors and
completion state. A failed control, transport error, or truncated answer makes
the summary inconclusive. Successful pairs establish only observed behavior for
these requests. `reasoning_observed` reports whether reasoning text was returned.

The twenty exercises are pinned in `exercises.json` and vendored with MIT license
and human attribution. They contain no reference solutions. The ten fill inputs
retain the source record path and line: one from each public example (including
one optional slot), plus the whole saga group. No experiment task is included.

Local verification (no model):

```bash
export GOCACHE="$PWD/.build-wayc/gocache" TMPDIR="$PWD/.build-qual/tmp"
mkdir -p "$GOCACHE" "$TMPDIR"
python3 -m venv .build-qual/venv
.build-qual/venv/bin/python -m pip install -r checkout/runner/qualify/requirements.txt
QUALIFY_GO_CHECK=1 PYTHONDONTWRITEBYTECODE=1 PYTHONPATH=checkout/runner \
  .build-qual/venv/bin/python -m unittest discover -s checkout/runner -p 'test_*.py' -v
bash -n checkout/runner/qualify/run.sh
bash -n checkout/runner/qualify/candidate.sh
bash -n checkout/runner/linux/setup.sh
```

The Go check compiles all stubs and tests offline using `go test -run '^$' ./...`.
The untouched stubs are intentionally unfinished; this is a compilation check,
not an exercise pass. Linux process isolation, real provider requests, residency
and measured gate outcomes require the pod.
