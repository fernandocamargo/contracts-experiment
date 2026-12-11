# Running One Way A Task

These steps start one isolated Way A run from a fresh copy of the repository and one feature specification file.

## 1. Prerequisites

1. **Go** on `PATH` (tested with `go1.27.5`).
2. **OpenCode CLI** on `PATH` (tested with `opencode 2.4.0`).
3. **For local models (`qwen3-coder:30b`, `gpt-oss:20b`, `llama3.1:8b`):** Ollama running at `http://localhost:11434` with sufficient context length (`65536` for `qwen3-coder:30b` and `gpt-oss:20b`, `32768` for `llama3.1:8b`). Verify active context size before launching a batch:
   ```bash
   ollama ps
   ```
   Ensure `CONTEXT` matches the `-64k` / `-32k` target (e.g., set `OLLAMA_CONTEXT_LENGTH=65536` or use the `-64k` / `-32k` Modelfile aliases declared in `opencode.json`).
4. **No internet required** during the run except the model API when running `opencode/deepseek-v4.1-flash-free`. All Go libraries (`kit/*`) and the custom linter (`tools/rulecheck`) use the Go standard library only.

## 2. Prepare a Fresh Workspace

Copy the frozen repository commit into a fresh run directory and enter it:

```bash
RUN_DIR="/tmp/way-a-run-01"
rm -rf "${RUN_DIR}"
cp -R /path/to/checkout-way-a-design "${RUN_DIR}"
cd "${RUN_DIR}"
```

Ensure you have the feature specification saved as a plain text or YAML/Markdown file, e.g. `/tmp/feature-spec.md`.

## 3. Start One Run (Recommended: Automated Loop)

Run `arms/a/harness/scripts/run-task.sh` with one of the three experiment model IDs:

```bash
# DeepSeek V4.1 Flash (OpenCode free tier)
./arms/a/harness/scripts/run-task.sh \
  opencode/deepseek-v4.1-flash-free \
  /tmp/feature-spec.md \
  --timeout-sec 1200 \
  --output-dir /tmp/way-a-logs/run-01

# Qwen3-Coder 30B (local Ollama)
./arms/a/harness/scripts/run-task.sh \
  ollama/qwen3-coder:30b \
  /tmp/feature-spec.md \
  --timeout-sec 1200 \
  --output-dir /tmp/way-a-logs/run-02

# Llama 3.1 8B (local Ollama floor model)
./arms/a/harness/scripts/run-task.sh \
  ollama/llama3.1:8b \
  /tmp/feature-spec.md \
  --timeout-sec 1200 \
  --output-dir /tmp/way-a-logs/run-03
```

What `run-task.sh` does automatically:
1. Calls `./arms/a/harness/scripts/setup-workspace.sh` to install `AGENTS.md`, `.opencode/`, pre-built `.opencode/bin/rulecheck`, and merge `opencode.json` (preserving any runner-added permissions or providers).
2. Writes the remaining turn budget into `agents.build.steps` in `opencode.json` before each phase, enforcing `--max-turns 30` inside OpenCode 2.4 rather than only between phases.
3. Runs Phase 1 (`opencode run --model <MODEL> --auto --standalone --archived --format json --print-logs`) with the protocol's mandatory working instruction, the feature spec, the `CONFLICT.md` escape hatch, and a 2-file fast-start hint to `KIT-API.md` and the closest example on `llama3.1:8b`.
4. Runs `./arms/a/harness/scripts/check.sh` (`go build`, `go vet`, `rulecheck`, `CONFLICT.md` validation, mandatory non-stub feature package + real `Test*` gate, and `go test -race -count=1` on non-harness packages; pass `--all` to also run harness self-tests).
5. Tracks cumulative model turns (`--max-turns 30`) and wall-clock time (`--timeout-sec 1200`) across phases; if `check.sh` fails and budget remains, runs up to `--max-repairs 2` fresh-context repair rounds with only the failing check output, changed file list, and spec.
6. Writes all OpenCode transcripts (`phase*.jsonl`, `phase*.stderr` with server/plugin logs, `check.log`) into `--output-dir` and exits with `check.sh`'s status code.

### Optional Flags

- `--max-repairs N`: override the default `2` fresh-context repair rounds.
- `--timeout-sec N`: override the default `1200` seconds (20 minutes).
- `--max-turns N`: override the default `30` cumulative model turns across phases.
- `--skip-review`: deprecated no-op retained for runner compatibility (the Phase 3 LLM reviewer was removed).

## 4. Alternative: Manual Single-Shot Run

If an external harness orchestrator drives `opencode run` directly:

```bash
# 1. Install harness files into workspace root
./arms/a/harness/scripts/setup-workspace.sh

# 2. Run OpenCode directly
SPEC_TEXT="$(cat /tmp/feature-spec.md)"
opencode run \
  --model ollama/qwen3-coder:30b \
  --auto --standalone --archived --format json \
  "Work with your tools now: read the files you need, edit the code, and run the build. Do not stop to describe a plan. Do not stop until the build passes.

Implement the following feature following checkout/TEAM-RULES.md and AGENTS.md, then run ./arms/a/harness/scripts/check.sh until it exits 0.

${SPEC_TEXT}"

# 3. Verify locally
./arms/a/harness/scripts/check.sh
```

## 5. Post-Run Evaluation Notes

- Before copying in hidden tests and counting reviewable diff lines, exclude the overlaid harness files (`AGENTS.md`, `opencode.json`, `.opencode/`) and `arms/a/harness/`.
- Hidden tests can run normally via `go test -race ./...` without removing `arms/a/harness/kit` because feature code imports `github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/...`.
