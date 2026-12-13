# Qualification and format probe

Run measurements as root on the Linux GPU pod after `linux/setup.sh`, with
`source /etc/experiment.env`. The executables refuse measurement calls on macOS.
They require Ollama 0.30.10; exercise runs also require OpenCode 2.4.0 and Go 1.27.5.

```bash
checkout/runner/qualify/run.sh qwen3:32b affine-cipher /root/one-exercise
checkout/runner/qualify/json.py qwen3:32b /root/ten-fills
checkout/runner/qualify/format-probe.py qwen3:32b /root/format-probe
checkout/runner/qualify/candidate.sh qwen3:32b
```

Explicit output directories must not exist. Candidate records go under
`runs/checkout/qualification/<UTC timestamp>-<alias>/`, so `linux/pull.sh` retrieves
them. Pass a base candidate name or its pinned alias (an `ollama/` prefix is also
accepted):

| Base candidate | Alias | Context | Reasoning |
|---|---|---:|---|
| `qwen2.5-coder:14b` | `qwen2.5-coder:14b-32k` | 32768 | None |
| `qwen3:32b` | `qwen3:32b-nothink-32k` | 32768 | Off |
| `qwen3:14b` | `qwen3:14b-nothink-32k` | 32768 | Off |
| `mistral-small3.2:24b` | `mistral-small3.2:24b-32k` | 32768 | None |

This is the round-2 order: public SWE-bench Verified scores of 19.4%, 23.2%,
27.4%, then no measured score found. These scores use different scaffolds and
do not measure the quantized, thinking-off aliases. Sources, fit estimates and
limitations are in `BUILD-REPORT-qualification-round-2.md` at the repository root.

`MODELS='qwen2.5-coder:14b qwen3:32b qwen3:14b mistral-small3.2:24b'` selects
these bases in `linux/setup.sh` or `linux/push.sh`. Run `candidate.sh` for each
base in table order, stopping at the first gate pass. Qwen's Modelfiles include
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
native requests still use `think: "low"`. The format probe can override it to high.
Sources and template digest are in `BUILD-REPORT-qualification.md`.

Each exercise starts in a fresh `agent`-owned cell and home, with no harness or
instructions file. Its configuration uses the bare runner's provider, permissions,
disabled code modes, 250 steps and 3600 seconds. `STEPS` and `LIMIT` override the
budgets, as in the existing runner. The configuration, command and budgets are
saved in each record. Go runs with `GOPROXY=off`, `GOSUMDB=off`, and the local
toolchain. The runner kills the process group at the deadline, then reclaims the
cell. Its final test uses the submitted solution with pristine public tests and
`go.mod`; changes to tests are still visible in the diff.

`verdict.json` records completed parsed `tool_use` events, file reads, edits,
test invocations, changed solution files, agent status and the independent test
result. Text that claims a tool call does not count. Named read/edit/write/patch
tools and common direct shell read/edit/test commands count; a pending or denied
tool does not. A completed Bash test invocation counts even if its tests fail.
The saved tool inputs make the classification reviewable.

`summary.json` gives the four gate parts separately. At least 19 of 20 runs must
have both a tool cycle and a solution-file diff. All ten fill answers must be
complete and schema-valid, without retries. The GPU check requires the same alias
at its pinned context, `100% GPU` in `ollama ps`, matching full VRAM residency in
`/api/ps`, and one NVIDIA board exposing 45000–50000 MiB (the 48 GB class). Raw
`ollama ps`, `/api/ps`, and `nvidia-smi` records are retained. Exercise tests are
reported separately and do not decide the gate. Run one measurement at a time;
`candidate.sh` takes a nonblocking candidate lock.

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
export GOCACHE="$PWD/.build-qual/gocache" TMPDIR="$PWD/.build-qual/tmp"
mkdir -p "$GOCACHE" "$TMPDIR"
python3 -m venv .build-qual/venv
.build-qual/venv/bin/python -m pip install -r checkout/runner/qualify/requirements.txt
QUALIFY_GO_CHECK=1 PYTHONDONTWRITEBYTECODE=1 PYTHONPATH=checkout/runner \
  .build-qual/venv/bin/python -m unittest qualify.test_qualification -v
bash -n checkout/runner/qualify/run.sh
bash -n checkout/runner/qualify/candidate.sh
bash -n checkout/runner/linux/setup.sh
```

The Go check compiles all stubs and tests offline using `go test -run '^$' ./...`.
The untouched stubs are intentionally unfinished; this is a compilation check,
not an exercise pass. Linux process isolation, real provider requests, residency
and measured gate outcomes require the pod.
