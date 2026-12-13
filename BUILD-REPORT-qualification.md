# Qualification harness build report

## Files

Added under `checkout/runner/qualify/`:

- `run.sh`, `run.py`: one fresh bare OpenCode run as `agent`, transcript, configuration, budget, complete workspace diff, submitted workspace, independent offline public-test result and verdict.
- `verdict.py`: completed parsed tool calls, file read/edit/test facts and solution-file changes.
- `json.py`, `common.py`: exactly ten native Ollama fill calls, exact narrowed schemas, full requests/responses, validation and completion records, no retries.
- `candidate.sh`, `candidate.py`, `gate.py`: twenty exercises, ten fills, raw CLI/API residency and NVIDIA records, four-part gate and model provenance in `summary.json`.
- `format-probe.py`, `probe.py`: adversarial/control pairs for all four requested keywords, reasoning variants, per-request JSONL and conservative summaries.
- `exercises.json`, `exercises/`: twenty offline practice exercises (159 files including the shared MIT license). Each has unchanged upstream stubs/tests/module, the allowed instruction documents, a prompt made only from those documents, and human attribution in `.meta/config.json`. Reference solutions are excluded.
- `fill.schema.json`, `json-inputs.jsonl`: exact way-C fill schema and ten copied input objects with source path/line/owner. All nine public examples are represented; the selection includes an optional slot and the complete saga group.
- `fixtures/{cycle,no-tools,no-solution-edit,probe-answers}.jsonl`, `test_qualification.py`: handwritten records and 22 tests.
- `README.md`, `requirements.txt`, `__init__.py`: usage, pinned validator and package entry.

Added under `checkout/runner/models/`:

- `qwen3-32b-64k.Modelfile` → `qwen3:32b-64k`, 65536 context.
- `gpt-oss-20b-low-64k.Modelfile` → `gpt-oss:20b-low-64k`, 65536 context, low default reasoning.
- `rnj-1-8b-32k.Modelfile` → `rnj-1:8b-32k`, 32768 context.

Changed `.gitignore` to ignore `.build-qual/`. Changed `checkout/runner/linux/setup.sh` to accept the two new bases in `MODELS`, create the low GPT-OSS alias alongside its existing alias, and install `jsonschema==4.25.1` in an isolated virtual environment exposed by `/etc/experiment.env`.

Added this report. Nothing was committed. All project changes are in this worktree. The way-C checkout was read only. The prohibited task, hidden-test, command and run directories were not read. No Ollama process or model was started on the Mac.

## Exercises and prompt lengths

Source: [Exercism Go track](https://github.com/exercism/go/tree/514d499c3d7ea7e9d03fc52fbe6774cbc6a5e0b3/exercises/practice), revision `514d499c3d7ea7e9d03fc52fbe6774cbc6a5e0b3`. The approved clone is in ignored `.build-qual/exercism/`. Counts are whitespace-delimited tokens, including Markdown syntax, in each `prompt.md`. Each prompt concatenates only upstream `introduction.md` when present, `instructions.md`, and `instructions.append.md` when present. Source filenames and counts are listed in `exercises.json`.

| Exercise | Words |
|---|---:|
| `affine-cipher` | 509 |
| `all-your-base` | 324 |
| `anagram` | 340 |
| `baffling-birthdays` | 317 |
| `bank-account` | 432 |
| `binary-search` | 391 |
| `binary-search-tree` | 385 |
| `book-store` | 438 |
| `bottle-song` | 333 |
| `change` | 317 |
| `dnd-character` | 417 |
| `etl` | 328 |
| `food-chain` | 463 |
| `gigasecond` | 310 |
| `house` | 551 |
| `luhn` | 442 |
| `micro-blog` | 310 |
| `phone-number` | 332 |
| `pig-latin` | 389 |
| `sieve` | 587 |

Six initially considered stubs left required types undefined; they were excluded. Every final stub and test package compiles before any solution edit. The minimum prompt is 310 words.

## Validation performed on the Mac

The disposable validator environment was installed with:

```bash
python3 -m venv .build-qual/venv
.build-qual/venv/bin/python -m pip install -r checkout/runner/qualify/requirements.txt
```

The full suite passed: **22 tests, zero failures, zero skips**. This includes all twenty offline Go compilations, prompt provenance/lengths, exact required slot keys and optional nullability, ten mocked fill requests with persisted records, handwritten transcript verdicts, recorded probe summaries, gate thresholds, GPU parser and template provenance.

```bash
GOCACHE=/Users/fernando.camargo/_dev/contracts-experiment-qual/.build-qual/gocache \
TMPDIR=/Users/fernando.camargo/_dev/contracts-experiment-qual/.build-qual/tmp \
QUALIFY_GO_CHECK=1 PYTHONDONTWRITEBYTECODE=1 PYTHONPATH=checkout/runner \
  .build-qual/venv/bin/python -m unittest qualify.test_qualification -v
```

The Go check runs `go test -run '^$' ./...` in every vendored exercise with `GOPROXY=off`, `GOSUMDB=off`, `GOTOOLCHAIN=local`, `GOWORK=off`, and Go **1.27.5**. This verifies compilation and offline availability; unfinished stubs are not claimed to solve their exercises. Output: `.build-qual/unit-tests.txt`.

Additional offline validation copied each upstream `.meta/example.go` into a disposable `.build-qual/reference-check/<exercise>/` copy, replacing its stub, then ran this command in each copy:

```bash
GOCACHE=/Users/fernando.camargo/_dev/contracts-experiment-qual/.build-qual/gocache \
TMPDIR=/Users/fernando.camargo/_dev/contracts-experiment-qual/.build-qual/tmp \
GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local \
  go test -count=1 -timeout 120s ./...
```

**20/20 reference test suites passed.** Results are in ignored `.build-qual/offline-go-results.json`. None of those reference implementations is vendored.

These checks also passed:

```bash
bash -n checkout/runner/qualify/run.sh
bash -n checkout/runner/qualify/candidate.sh
bash -n checkout/runner/linux/setup.sh
git diff --check
```

All qualification Python sources passed `ast.parse`. Direct comparisons verified that the copied schema bytes and all ten input objects match the named way-C source records exactly. All four measurement entry points were checked to refuse macOS calls before contacting Ollama or creating measurement outputs (using the disposable environment on PATH).

Actual Linux user/process isolation, OpenCode provider behavior, live format enforcement, timing and GPU residency remain for the pod. No candidate has a measured pass or fail yet.

## Curator commands, in order

First review and commit the delivered files: `linux/push.sh` sends committed state only. The executor made no commit. On the Mac, from this worktree, send that reviewed state and set up all three candidates:

```bash
MODELS='qwen3:32b gpt-oss:20b rnj-1:8b' \
  checkout/runner/linux/push.sh root@HOST PORT
ssh -p PORT root@HOST
```

On the pod, as root:

```bash
cd /root/contracts-experiment
source /etc/experiment.env
mkdir -p .build-qual/gocache .build-qual/tmp
GOCACHE="$PWD/.build-qual/gocache" TMPDIR="$PWD/.build-qual/tmp" \
QUALIFY_GO_CHECK=1 PYTHONDONTWRITEBYTECODE=1 PYTHONPATH=checkout/runner \
  python3 -m unittest qualify.test_qualification -v
```

Run the format probe with each candidate. The explicit `ollama stop` calls keep residency observations from overlapping. Fresh output directories are required:

```bash
PROBES="runs/checkout/qualification/format-$(date -u +%Y%m%dT%H%M%SZ)"
mkdir -p "$PROBES"
checkout/runner/qualify/format-probe.py qwen3:32b "$PROBES/qwen3"
ollama stop qwen3:32b-64k
checkout/runner/qualify/format-probe.py gpt-oss:20b "$PROBES/gpt-oss"
ollama stop gpt-oss:20b-low-64k
checkout/runner/qualify/format-probe.py rnj-1:8b "$PROBES/rnj-1"
ollama stop rnj-1:8b-32k
```

Then run qualification candidates in the specified order. Each command prints its record directory and final pass value; inspect that directory's `summary.json` for the four gate parts. **Stop qualification at the first passing candidate.** Test correctness is recorded but is not part of this gate.

```bash
checkout/runner/qualify/candidate.sh qwen3:32b
```

Only if Qwen fails:

```bash
ollama stop qwen3:32b-64k
checkout/runner/qualify/candidate.sh gpt-oss:20b
```

Only if GPT-OSS also fails:

```bash
ollama stop gpt-oss:20b-low-64k
checkout/runner/qualify/candidate.sh rnj-1:8b
```

If all three fail, retain that result as “no third model.” The tools do not change context automatically. Each candidate uses 250 steps and 3600 seconds per exercise by default, matching the bare runner. Candidate records contain the actual budget/configuration, digest, quantization, template, pinned context and GPU observations. Their paths are `runs/checkout/qualification/<UTC timestamp>-<alias>/`.

For an individual rerun or isolated JSON check on the pod:

```bash
checkout/runner/qualify/run.sh qwen3:32b affine-cipher /root/qualification-one
checkout/runner/qualify/json.py qwen3:32b /root/qualification-json
```

Exit SSH, then retrieve the aggregate records from the Mac:

```bash
checkout/runner/linux/pull.sh root@HOST PORT
```

The aggregate candidate and probe directories are under `runs/checkout/`, so the existing pull script includes them. The optional `/root/qualification-one` and `/root/qualification-json` directories are separate manual records.

## Reasoning and Modelfile sources

- [Ollama 0.30.10 thinking documentation](https://github.com/ollama/ollama/blob/v0.30.10/docs/capabilities/thinking.mdx): GPT-OSS expects the string levels low, medium or high; booleans are ignored and its reasoning trace cannot be fully disabled. Native qualification calls explicitly set `think: "low"`; the probe tests low and high. Qwen's probe tests `think: false` and `think: true`.
- [Ollama 0.30.10 OpenAI compatibility implementation](https://github.com/ollama/ollama/blob/v0.30.10/openai/openai.go): an absent reasoning effort leaves `Think` unset. The low alias therefore changes the template's default branch for bare OpenCode. Explicit levels still use the template's existing `.ThinkLevel` branch.
- [Ollama 0.30.10 Modelfile documentation](https://github.com/ollama/ollama/blob/v0.30.10/docs/modelfile.mdx): `FROM`, `PARAMETER num_ctx`, and `TEMPLATE`. The two-line Qwen and Rnj files follow the existing `checkout/runner/models/` convention.
- Published bases: [qwen3:32b](https://ollama.com/library/qwen3:32b), [gpt-oss:20b](https://ollama.com/library/gpt-oss:20b), [rnj-1:8b](https://ollama.com/library/rnj-1:8b). Tags are mutable: the runtime summary records the actual alias digest and quantization instead of assuming today's registry values.
- The GPT-OSS template came from the [published registry manifest](https://registry.ollama.ai/v2/library/gpt-oss/manifests/20b) and [template blob](https://registry.ollama.ai/v2/library/gpt-oss/blobs/sha256:fa6710a93d78da62641e192361344be7a8c0a1c3737f139cf89f20ce1626b99c), not from model inference. The upstream template is 7240 bytes, SHA-256 `fa6710a93d78da62641e192361344be7a8c0a1c3737f139cf89f20ce1626b99c`. The sole substitution is its default `Reasoning: medium` → `Reasoning: low`. A unit test restores that substitution and checks the original digest.
- [Ollama 0.30.10 ps implementation](https://github.com/ollama/ollama/blob/v0.30.10/cmd/cmd.go): `100% GPU` means `size_vram == size`; the context column is an integer. The GPU parser verifies both the CLI representation and those API fields, plus one 48 GB class board.

The format probe reports observed paired-request enforcement, not a proof over all prompts. The raw parsed tool inputs in each exercise verdict allow review of shell-command classification alongside the transcript and solution diff.
