#!/usr/bin/env bash
set -euo pipefail

# Headless Way B+ runner for one feature task using OpenCode. A copy of way A's run-task.sh (frozen at e0865f7)
# with the same phases, budgets and limits; only the checks, the prompts' pointers and the paths are way B+'s.
#
# Usage:
#   ./checkout/arms/b/plus/scripts/run-task.sh <model> <feature-spec-file> [options]
#
# Options:
#   --max-repairs N    Max fresh-context repair rounds after Phase 1 (default: 2)
#   --timeout-sec N    Hard wall-clock budget in seconds (default: 1200 = 20 min)
#   --max-turns N      Max total model turns across all phases (default: 30)
#   --output-dir DIR   Directory for OpenCode JSON transcripts and logs
#   --skip-review      Skip the optional read-only reviewer pass

if [[ $# -lt 2 ]]; then
  echo "Usage: $0 <model> <feature-spec-file> [--max-repairs N] [--timeout-sec N] [--max-turns N] [--output-dir DIR] [--skip-review]" >&2
  exit 2
fi

MODEL="$1"
SPEC_FILE="$2"
shift 2

MAX_REPAIRS=2
TIMEOUT_SEC=1200
MAX_TURNS=30
OUTPUT_DIR=""
SKIP_REVIEW=0

while [[ $# -gt 0 ]]; do
  case "$1" in
    --max-repairs) MAX_REPAIRS="$2"; shift 2 ;;
    --timeout-sec) TIMEOUT_SEC="$2"; shift 2 ;;
    --max-turns)   MAX_TURNS="$2"; shift 2 ;;
    --output-dir)  OUTPUT_DIR="$2"; shift 2 ;;
    --skip-review) SKIP_REVIEW=1; shift ;;
    *)
      echo "Unknown option: $1" >&2
      exit 2
      ;;
  esac
done

if [[ ! -f "${SPEC_FILE}" ]]; then
  echo "ERROR: feature spec file not found: ${SPEC_FILE}" >&2
  exit 2
fi

if ! command -v opencode >/dev/null 2>&1; then
  echo "ERROR: opencode binary not found on PATH." >&2
  exit 2
fi

if [[ -z "${OUTPUT_DIR}" ]]; then
  OUTPUT_DIR="$(mktemp -d "${TMPDIR:-/tmp}/way-bplus-run.XXXXXX")"
else
  mkdir -p "${OUTPUT_DIR}"
fi

# 1. Install harness files into workspace root and pre-build contractcheck.
./checkout/arms/b/plus/scripts/setup-workspace.sh

START_TS="$(date +%s)"
TURNS_USED=0
SPEC_TEXT="$(cat "${SPEC_FILE}")"

# Mandatory protocol working instruction (research/protocol.md §7).
BASE_INSTRUCTION="Work with your tools now: read the files you need, edit the code, and run the build. Do not stop to describe a plan. Do not stop until the build passes."

remaining_sec() {
  local now
  now="$(date +%s)"
  echo $(( TIMEOUT_SEC - (now - START_TS) ))
}

remaining_turns() {
  echo $(( MAX_TURNS - TURNS_USED ))
}

# Estimate model turns from an OpenCode JSONL transcript (fallback: 1 per phase).
count_jsonl_turns() {
  local file="$1"
  if [[ ! -s "${file}" ]]; then
    echo 0
    return
  fi
  if command -v python3 >/dev/null 2>&1; then
    python3 - "${file}" <<'PY'
import json, sys
path = sys.argv[1]
step_finishes = 0
assistant_msgs = 0
with open(path, "r", encoding="utf-8", errors="ignore") as f:
    for line in f:
        line = line.strip()
        if not line.startswith("{"):
            continue
        try:
            obj = json.loads(line)
        except Exception:
            continue
        t = str(obj.get("type", "")).lower()
        if t in ("step_finish", "step-finish", "turn_finish"):
            step_finishes += 1
        elif obj.get("role") == "assistant" or (isinstance(obj.get("info"), dict) and obj["info"].get("role") == "assistant"):
            assistant_msgs += 1
print(step_finishes if step_finishes > 0 else (assistant_msgs if assistant_msgs > 0 else 1))
PY
  else
    local c
    c=$(grep -cE '"type"\s*:\s*"step[_-]finish"' "${file}" || true)
    if (( c > 0 )); then echo "${c}"; else echo 1; fi
  fi
}

# Select the single closest reference example for small-model fast start. Way B+ picks it from the feature's own
# feature.json (its kind, its work, its flags): what the framework knows, never the task's wording.
pick_closest_example() {
  local folder spec examples=checkout/arms/b/features skills=.opencode/skills
  folder="$(grep -oE 'checkout/arms/b/features/[a-z0-9-]+/' <<<"${SPEC_TEXT}" | head -n 1)"
  spec="${folder}feature.json"
  if [[ -z "${folder}" || ! -f "${spec}" ]]; then
    echo "${examples}/capture-payment/contracts.go ${skills}/missing-contract/SKILL.md"
    return
  fi
  local kind work optional
  kind="$(python3 -I -c 'import json,sys; print(json.load(open(sys.argv[1])).get("kind","http"))' "${spec}")"
  work="$(python3 -I -c 'import json,sys; print(json.load(open(sys.argv[1])).get("work","steps"))' "${spec}")"
  optional="$(python3 -I -c 'import json,sys; print(json.load(open(sys.argv[1])).get("optional",False))' "${spec}")"
  case "${kind}" in
    saga) echo "${examples}/place-order/contracts.go ${skills}/sagas/SKILL.md" ;;
    consumer) echo "${examples}/payment-events/contracts.go ${skills}/consumers/SKILL.md" ;;
    projection) echo "${examples}/customer-orders/contracts.go ${skills}/projections/SKILL.md" ;;
    *)
      case "${work}" in
        apply) echo "${examples}/change-address/contracts.go ${skills}/http-features/SKILL.md" ;;
        claim) echo "${examples}/hold-seats/contracts.go ${skills}/http-features/SKILL.md" ;;
        process) echo "${examples}/import-catalogue/contracts.go ${skills}/http-features/SKILL.md" ;;
        *)
          if [[ "${optional}" == "True" ]]; then
            echo "${examples}/show-product/contracts.go ${skills}/http-features/SKILL.md"
          else
            echo "${examples}/capture-payment/contracts.go ${skills}/http-features/SKILL.md"
          fi ;;
      esac ;;
  esac
}

# OpenCode enforces a step limit inside a phase only through the agent's `steps` setting (the second harness survey,
# F3 and F4): before each phase the loop writes the turns that remain into it, so the 30-turn budget is a hard limit.
set_steps() {
  local agent="$1" steps="$2"
  python3 -I - opencode.json "${agent}" "${steps}" <<'PY'
import json, sys
path, agent, steps = sys.argv[1], sys.argv[2], int(sys.argv[3])
config = json.load(open(path))
config.setdefault("agents", {}).setdefault(agent, {})["steps"] = steps
open(path, "w").write(json.dumps(config, indent=2) + "\n")
PY
}

# Portable timeout wrapper (works on macOS without GNU coreutils).
run_with_timeout() {
  local limit="$1"
  shift
  if (( limit <= 0 )); then
    return 124
  fi

  "$@" &
  local cmd_pid=$!

  (
    sleep "${limit}"
    if kill -0 "${cmd_pid}" 2>/dev/null; then
      kill -TERM "${cmd_pid}" 2>/dev/null || true
      sleep 3
      kill -KILL "${cmd_pid}" 2>/dev/null || true
    fi
  ) &
  local watcher_pid=$!

  local status=0
  wait "${cmd_pid}" || status=$?
  kill "${watcher_pid}" 2>/dev/null || true
  wait "${watcher_pid}" 2>/dev/null || true
  return "${status}"
}

run_opencode_phase() {
  local phase_name="$1"
  local prompt="$2"
  local extra_agent="${3:-}"
  local out_format="${4:-json}"
  local ext="jsonl"
  if [[ "${out_format}" == "default" ]]; then
    ext="txt"
  fi
  local log_file="${OUTPUT_DIR}/${phase_name}.${ext}"
  local rem_sec rem_turns
  rem_sec="$(remaining_sec)"
  rem_turns="$(remaining_turns)"

  if (( rem_sec < 30 || rem_turns < 1 )); then
    echo "[way-b+] Skipping ${phase_name}: remaining time=${rem_sec}s, remaining turns=${rem_turns}." >&2
    return 124
  fi

  set_steps "${extra_agent:-build}" "${rem_turns}"
  echo "[way-b+] Starting ${phase_name} (model=${MODEL}, remaining=${rem_sec}s, turns_left=${rem_turns})"
  local cmd=(opencode run --model "${MODEL}" --auto --standalone --archived --format "${out_format}")
  if [[ -n "${extra_agent}" ]]; then
    cmd+=(--agent "${extra_agent}")
  fi
  cmd+=("${prompt}")

  local rc=0
  run_with_timeout "${rem_sec}" "${cmd[@]}" >"${log_file}" 2>"${OUTPUT_DIR}/${phase_name}.stderr" || rc=$?

  local phase_turns=1
  if [[ "${out_format}" == "json" ]]; then
    phase_turns="$(count_jsonl_turns "${log_file}")"
  fi
  TURNS_USED=$(( TURNS_USED + phase_turns ))
  echo "[way-b+] Finished ${phase_name} (exit=${rc}, phase_turns=${phase_turns}, total_turns=${TURNS_USED}/${MAX_TURNS}, log=${log_file})"
  return "${rc}"
}

# --- Phase 1: Primary Implementation ---
SMALL_MODEL_HINT=""
if [[ "${MODEL}" == *"llama3.1:8b"* ]]; then
  CLOSEST_EXAMPLE="$(pick_closest_example)"
  SMALL_MODEL_HINT="Start by reading ONLY these two files first: ${CLOSEST_EXAMPLE% *} and ${CLOSEST_EXAMPLE#* }. Copy the example's shape directly."
fi

PHASE1_PROMPT="${BASE_INSTRUCTION}

Implement the following checkout service feature in Go following all rules in checkout/TEAM-RULES.md and AGENTS.md.
${SMALL_MODEL_HINT}
Write its contracts following checkout/arms/b/REFERENCE.md and the closest example in checkout/arms/b/features/*.
When no contract fits what the feature needs, write REQUEST.md (REFERENCE.md Part 6) and no plumbing.
Run ./checkout/arms/b/plus/scripts/check.sh until it exits 0.

Feature specification:
${SPEC_TEXT}"

run_opencode_phase "phase1-build" "${PHASE1_PROMPT}" || true

# --- Phase 2: Fresh-Context Self-Healing Repair Loop (Survey §2.1 & §2.14) ---
CHECK_LOG="${OUTPUT_DIR}/check.log"
REPAIR_ROUND=0
while ! ./checkout/arms/b/plus/scripts/check.sh >"${CHECK_LOG}" 2>&1; do
  if (( REPAIR_ROUND >= MAX_REPAIRS )); then
    echo "[way-b+] Exhausted ${MAX_REPAIRS} repair rounds. Latest check output:"
    cat "${CHECK_LOG}"
    exit 1
  fi

  REM_SEC="$(remaining_sec)"
  REM_TURNS="$(remaining_turns)"
  if (( REM_SEC < 60 || REM_TURNS < 3 )); then
    echo "[way-b+] Budget exhausted (time=${REM_SEC}s, turns=${REM_TURNS}/${MAX_TURNS}). Latest check output:"
    cat "${CHECK_LOG}"
    exit 1
  fi

  REPAIR_ROUND=$(( REPAIR_ROUND + 1 ))
  CHANGED_FILES="$(git status --short 2>/dev/null | grep -vE '^(\?\?| M) (AGENTS\.md|opencode\.json|\.opencode/)' || true)"
  FAILURE_TEXT="$(cat "${CHECK_LOG}")"

  REPAIR_PROMPT="${BASE_INSTRUCTION}

Previous checks failed. Fix every generator, compiler, vet, contractcheck, unfinished-feature, and test failure below without weakening tests or editing protected files.
See checkout/arms/b/REFERENCE.md for exact contract signatures. Run ./checkout/arms/b/plus/scripts/check.sh until it exits 0.

Changed files:
${CHANGED_FILES}

Failing check output:
${FAILURE_TEXT}

Feature specification:
${SPEC_TEXT}"

  run_opencode_phase "phase2-repair-${REPAIR_ROUND}" "${REPAIR_PROMPT}" || true
done

echo "[way-b+] Checks passed after Phase 1 + ${REPAIR_ROUND} repair round(s) (turns=${TURNS_USED}/${MAX_TURNS})."

# --- Phase 3: Optional Read-Only Rule Review (Survey §2.3) ---
# Skipped for llama3.1:8b (small context / slower local throughput) or if budget is tight.
REM_SEC="$(remaining_sec)"
REM_TURNS="$(remaining_turns)"
if (( SKIP_REVIEW == 0 )) && [[ "${MODEL}" != *"llama3.1:8b"* ]] && (( REM_SEC >= 180 && REM_TURNS >= 5 )); then
  # The reviewer runs no shell command (the survey found that the shell guard refused its compound commands, and that it
  # approved a diff it never saw): the loop gives it the diff and the checks' result.
  git add -A -N checkout/arms/b/features 2>/dev/null || true
  FEATURE_DIFF="$(git diff -- checkout/arms/b/features ':!*zz_generated.go' | head -n 400)"
  REVIEW_PROMPT="Audit the current feature's contracts against checkout/TEAM-RULES.md, checkout/arms/b/REFERENCE.md and the feature specification below.
The checks pass (./checkout/arms/b/plus/scripts/check.sh exits 0). This is the diff of the feature's files (the first 400 lines):

\`\`\`diff
${FEATURE_DIFF}
\`\`\`
If every applicable rule and edge case is satisfied, reply with exactly: REVIEW OK
Otherwise list only concrete defects as: FILE:LINE [Rxx] defect -> exact fix (a team rule), or FILE:LINE [Bxx] defect -> exact fix (a contract mistake).

Feature specification:
${SPEC_TEXT}"

  if run_opencode_phase "phase3-review" "${REVIEW_PROMPT}" "reviewer" "default"; then
    REVIEW_FILE="${OUTPUT_DIR}/phase3-review.txt"
    if [[ -s "${REVIEW_FILE}" ]] && ! grep -q "REVIEW OK" "${REVIEW_FILE}" && grep -qE '\[[RB][0-9]{2}\]' "${REVIEW_FILE}"; then
      REM_SEC="$(remaining_sec)"
      REM_TURNS="$(remaining_turns)"
      if (( REM_SEC >= 90 && REM_TURNS >= 3 )); then
        BACKUP_DIR="${OUTPUT_DIR}/pre-review-backup"
        mkdir -p "${BACKUP_DIR}"
        find ./checkout/arms/b/features -name '*.go' -not -name 'zz_generated.go' | sort > "${BACKUP_DIR}/files.before"
        if [[ -s "${BACKUP_DIR}/files.before" ]]; then
          tar -cf "${BACKUP_DIR}/go-files.tar" -T "${BACKUP_DIR}/files.before"
        fi

        REVIEW_SNIPPET="$(grep -E '\[[RB][0-9]{2}\]' "${REVIEW_FILE}" | head -n 20 || true)"
        FIX_PROMPT="${BASE_INSTRUCTION}

A read-only audit flagged the following potential defects against TEAM-RULES.md and REFERENCE.md.
Verify each finding in the code, fix genuine defects, then run ./checkout/arms/b/plus/scripts/check.sh until it exits 0.

Audit findings:
${REVIEW_SNIPPET}

Feature specification:
${SPEC_TEXT}"

        run_opencode_phase "phase3-fix" "${FIX_PROMPT}" || true
        if ! ./checkout/arms/b/plus/scripts/check.sh >"${CHECK_LOG}" 2>&1; then
          echo "[way-b+] Post-review fix broke checks; restoring pre-review passing snapshot." >&2
          find ./checkout/arms/b/features -name '*.go' -not -name 'zz_generated.go' | sort > "${BACKUP_DIR}/files.after"
          comm -13 "${BACKUP_DIR}/files.before" "${BACKUP_DIR}/files.after" | while IFS= read -r extra_file; do
            [[ -n "${extra_file}" ]] && rm -f "${extra_file}"
          done
          if [[ -f "${BACKUP_DIR}/go-files.tar" ]]; then
            tar -xf "${BACKUP_DIR}/go-files.tar"
          fi
        fi
      fi
    fi
  fi
fi

# Final authoritative check
./checkout/arms/b/plus/scripts/check.sh
echo "[way-b+] Run complete (turns=${TURNS_USED}/${MAX_TURNS}). Transcripts saved in: ${OUTPUT_DIR}"
