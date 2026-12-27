#!/bin/bash
# One checkout run: checkout/runner/run.sh <0|a|b|bp|c> <model> <task id>   (bp is way B+)
#
# 1. A fresh workspace with only what the arm may see, and a git baseline. The hidden tests and the task generator
#    are not in it.
# 2. The agent works on the task, within the time limit: way A through its own run-task.sh (its phases, repairs and
#    no reviewer since #1401), way B in one OpenCode run with its reference.
# 3. The experiment's own checks: the build, the hidden tests (copied in only now), the rule checks, the lines the
#    agent wrote, and any change outside the agent's folders. Everything is kept in runs/checkout/<id>/.
#
# Isolation (the second harness survey found agents reading the hidden tests): the agent works in a cell outside the
# repository, with a fresh home folder, under a macOS sandbox that refuses the repository (hidden tests, reference
# solutions, other runs), every other cell, ~/_dev, and the user's own agent config. OpenCode also denies directories
# outside the workspace. The same for every way.
#
# LIMIT (seconds, default 3600) is the agent's wall-clock budget, the same for every way.
# STEPS (default 250) is the agent's model-step budget, the same for every way: the loops of ways A and B+ get it as
# --max-turns, and bare way B's one OpenCode call as its agent's steps. The budget batches measured it: no run of 200
# steps reached its limit, and the most was 188 (#1440, #1458).
# AGENT=opencode (default), AGENT=reference (way B only: write the reference solution, a dry run of the harness), or
# AGENT=none (the agent does nothing: every hidden check must fail), or AGENT=smoke (smoke.sh: one short OpenCode call
# that writes a Go file, to prove that the way's harness loads; no checks, no score).
set -u
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
ARM=$1; MODEL=$2; TASK=$3
case "$ARM" in 0|a|b|bp|c) ;; *) echo "unknown arm $ARM"; exit 2 ;; esac
LIMIT=${LIMIT:-3600}; STEPS=${STEPS:-250}; AGENT=${AGENT:-opencode}
FRONTIER=0; CLAUDE=0
FRONTIER_AUTH=${FRONTIER_AUTH:-$HOME/.contracts-experiment-auth}
# The sandbox matches real paths, so resolve symbolic links (macOS: /var is /private/var).
FRONTIER_AUTH=$(cd "$FRONTIER_AUTH" 2>/dev/null && pwd -P || echo "$FRONTIER_AUTH")
case "$MODEL" in
  vllm/*)
    [ "$ARM" != c ] || { echo "way C refuses vllm models: its driver calls Ollama directly" >&2; exit 2; }
    python3 -I "$ROOT/checkout/runner/model_settings.py" --vllm-args "${MODEL#vllm/}" > /dev/null || exit 2 ;;
  openai/*|google/*|anthropic/*|claude-agent/*)
    [ "$ARM" != c ] || { echo "way C refuses frontier models: its driver calls Ollama directly" >&2; exit 2; }
    [ "$(uname)" = Darwin ] || { echo "frontier models require macOS; Linux is not supported" >&2; exit 2; }
    FRONTIER=1 ;;
esac
[[ "$MODEL" == claude-agent/* ]] && CLAUDE=1
ID="$(date +%Y%m%d-%H%M%S)-$ARM-$(echo "$MODEL" | tr '/:' '__')-$TASK${VARIANT:+-$VARIANT}"
RUN="$ROOT/runs/checkout/$ID"
WORKROOT=${WORKROOT:-$HOME/.cache/contracts-experiment-work}; CELL="$WORKROOT/$ID"
WORK="$CELL/work"; AGENT_DIR="$CELL/agent"; AGENT_HOME="$CELL/home"; SHARED_GO="${SHARED_GO:-$HOME/.cache/contracts-experiment-go}"
mkdir -p "$WORK" "$AGENT_DIR" "$AGENT_HOME" "$SHARED_GO/gopath" "$SHARED_GO/gocache" "$RUN/agent" "$ROOT/runs/bin"
RESULT_REPORTED=0
cleanup_auth() {
  [ "$FRONTIER" = 1 ] || return 0
  # A provider can rotate its sign-in during a run (ChatGPT refreshes its token, and the old one stops working).
  # Write back the credentials that the run refreshed, and nothing else of the run's database (#1541).
  local copy="$AGENT_HOME/.local/share/opencode/opencode.db"
  if [ -f "$copy" ] && [ -f "$FRONTIER_AUTH/home/.local/share/opencode/opencode.db" ]; then
    sqlite3 "$FRONTIER_AUTH/home/.local/share/opencode/opencode.db" "ATTACH DATABASE '${copy//\'/\'\'}' AS run;
      INSERT OR REPLACE INTO main.credential SELECT * FROM run.credential AS r
      WHERE r.time_updated > COALESCE((SELECT m.time_updated FROM main.credential AS m WHERE m.id = r.id), 0);" \
      > /dev/null 2>&1 || { echo "frontier sign-in write-back failed" >&2; return 1; }
  fi
  rm -rf -- "$AGENT_HOME/.local/share/opencode" || return 1
  if [ "$CLAUDE" = 1 ]; then rm -rf -- "$FRONTIER_AUTH/claude/projects"; fi
}
terminate_tree() {
  local child
  for child in $(pgrep -P "$1"); do terminate_tree "$child"; done
  kill -TERM "$1" 2>/dev/null || true
}
finish_run() {
  local status=$?
  trap - EXIT INT TERM
  if [ -n "${AGENTPID:-}" ]; then terminate_tree "$AGENTPID"; wait "$AGENTPID" 2>/dev/null; fi
  if [ -n "${WATCH:-}" ]; then terminate_tree "$WATCH"; wait "$WATCH" 2>/dev/null; fi
  cleanup_auth || status=1
  if [ -n "${EVAL_CELL:-}" ]; then rm -rf -- "$EVAL_CELL"; rmdir "$CELL" 2>/dev/null || true; fi
  python3 -I "$ROOT/checkout/runner/token_scan.py" "$RUN" || status=1
  [ "$RESULT_REPORTED" = 1 ] || echo "$RUN"
  exit "$status"
}
trap finish_run EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
printf '{"steps": %s, "seconds": %s}\n' "$STEPS" "$LIMIT" > "$RUN/budget.json"  # the budget this run had
if [ "$(uname)" = Darwin ]; then
  # macOS has no AGENT_USER: keep its existing sandbox and file permissions unchanged.
  PROFILE="(version 1)(allow default)
  (deny file-read* file-write* (subpath \"$ROOT\") (subpath \"$WORKROOT\") (subpath \"$HOME/_dev\") (subpath \"$HOME/.claude\")
    (subpath \"$HOME/.agents\") (subpath \"$HOME/.codex\") (subpath \"$HOME/.config\") (subpath \"$HOME/Documents\")
    (subpath \"$HOME/Desktop\") (subpath \"$HOME/Downloads\") (subpath \"$FRONTIER_AUTH\"))
  (allow file-read* file-write* (subpath \"$CELL\"))
  (allow file-read-metadata file-write-create (literal \"$WORKROOT\"))"
  if [ "$CLAUDE" = 1 ]; then
    PROFILE="$PROFILE
    (allow file-read-metadata (literal \"$FRONTIER_AUTH\"))
    (allow file-read* file-write* (subpath \"$FRONTIER_AUTH/claude\"))"
  fi
  # The last rule lets \`mkdir -p\` pass over the folder of the cells: without it, the sandbox answers \"not permitted\"
  # instead of \"exists\", and the loops of ways A and B+ stop before they start. It allows nothing inside that folder.
  # sandboxed runs a command as the agent: its cell only, a fresh home, no global agent config.
  # The agent starts from a clean environment: only these variables pass. A runner started from another agent's
  # session (Claude Code, Codex) would otherwise pass that session's variables, its tokens included, to the run.
  CLEAN_ENV=(PATH="$PATH" USER="$USER" LOGNAME="${LOGNAME:-$USER}" LANG="${LANG:-en_US.UTF-8}" TMPDIR="${TMPDIR:-/tmp}"
    ${OLLAMA_HOST:+OLLAMA_HOST="$OLLAMA_HOST"} ${VARIANT:+VARIANT="$VARIANT"} HOME="$AGENT_HOME" GOPATH="$SHARED_GO/gopath" GOCACHE="$SHARED_GO/gocache")
  # RUNNER_PASS_ENV names more variables to pass (the runner's tests use it for their fake agent).
  for name in ${RUNNER_PASS_ENV:-}; do [ -n "${!name+x}" ] && CLEAN_ENV+=("$name=${!name}"); done
  sandboxed() {
    if [ "$CLAUDE" = 1 ]; then
      env -i "${CLEAN_ENV[@]}" CLAUDE_CONFIG_DIR="$FRONTIER_AUTH/claude" sandbox-exec -p "$PROFILE" "$@"
      return $?
    fi
    env -i "${CLEAN_ENV[@]}" OPENCODE_DISABLE_CLAUDE_CODE=1 sandbox-exec -p "$PROFILE" "$@"
  }
else
  # Linux (the rented machines, linux/setup.sh): the runner runs as root, and AGENT_USER first owns its cell;
  # protected paths then go back to root. The repository is in root's home, which AGENT_USER cannot
  # enter. WORKROOT lets AGENT_USER pass through, but not list the cells. Each machine runs one run at a time.
  AGENT_USER=${AGENT_USER:-agent}
  sandboxed() {
    local file_mode_paths
    file_mode_paths=$(opencode_settings --file-mode-paths "$ARM") || return 1
    mkdir -p "$CELL/tmp" || return 1
    chown -R "$AGENT_USER": "$CELL" "$SHARED_GO" || return 1
    python3 -I "$ROOT/checkout/runner/readonly.py" protect "$CELL" "$file_mode_paths" || return 1
    # Root owns the workspace's protected ancestors too, so Git must trust this cell's baseline explicitly.
    runuser -u "$AGENT_USER" -- env HOME="$AGENT_HOME" OPENCODE_DISABLE_CLAUDE_CODE=1 \
      GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=safe.directory GIT_CONFIG_VALUE_0="$WORK" \
      TMPDIR="$CELL/tmp" GOPATH="$SHARED_GO/gopath" GOCACHE="$SHARED_GO/gocache" "$@"
  }
fi
cd "$ROOT" || exit 1
go build -o "$ROOT/runs/bin/tasks" ./checkout/cmd/tasks && go build -o "$ROOT/runs/bin/checkout-rules" ./checkout/runner/rules || exit 1
TASKS="$ROOT/runs/bin/tasks"
if [ "$ARM" = c ]; then
  (cd checkout/arms/c && go build -o "$ROOT/runs/bin/drive" ./cmd/drive && go build -o "$ROOT/runs/bin/interpret" ./cmd/interpret) || exit 1
  mkdir -p "$CELL/bin"
  cp "$ROOT/runs/bin/drive" "$ROOT/runs/bin/interpret" "$CELL/bin/"
  # The perfect-order diagnostic: the driver runs the adapter next to its own executable (VARIANT=perfect, spec section 4).
  if [ "${VARIANT:-}" = perfect ]; then
    (cd checkout/arms/c/cmd/perfect && go build -o "$ROOT/runs/bin/perfect" .) || exit 1  # its own module (it imports the tasks)
    cp "$ROOT/runs/bin/perfect" "$CELL/bin/"
  fi
fi
NAME=$("$TASKS" json "$TASK" | python3 -I -c "import sys,json;print(json.load(sys.stdin)['name'])") || exit 1
"$TASKS" text "$TASK" > "$RUN/task.md"
# The same working instruction for every arm and every model (protocol section 13).
ACT="Work with your tools now: read the files you need, edit the code, and run the build. Do not stop to describe a plan. Do not stop until the build passes."

# OpenCode's settings for both arms: way A's provider block (the same models and context limits), and code mode off.
opencode_settings() { # <file|--permission-paths|--file-mode-paths> <arm>
  python3 -I - "$1" "$2" "$ROOT/arms/a/harness/opencode.json" "$STEPS" "${MODEL:-}" "${FRONTIER_AUTH:-}" <<'PY'
import json, sys
from pathlib import Path
path, arm, source, steps = sys.argv[1:5]
sys.path.insert(0, str(Path(source).resolve().parents[3] / 'checkout/runner'))
from model_settings import DENIED_TOOLS, opencode_models, provider_for, vllm_provider
plain = ('checkout/platform/**', 'checkout/TEAM-RULES.md', 'arms/a/harness/**', 'opencode.json')
factory = ('checkout/platform/**', 'checkout/TEAM-RULES.md', 'checkout/arms/b/factory/**',
           'checkout/arms/b/cmd/**', 'checkout/arms/b/REFERENCE.md', '**/zz_generated.go',
           '**/feature.json', 'opencode.json')
permission_paths = {
    '0': plain,
    'a': plain + ('AGENTS.md', '.opencode/**'),
    'b': factory,
    'bp': factory + ('checkout/arms/b/plus/**', 'AGENTS.md', '.opencode/**'),
    'c': factory,
}[arm]
# The A/B+ loops write these paths between phases as the agent's user; exclude them from modes for every way.
file_mode_paths = tuple(p for p in permission_paths if p not in ('opencode.json', 'AGENTS.md', '.opencode/**'))
if path in ('--permission-paths', '--file-mode-paths'):
    print('\n'.join(permission_paths if path == '--permission-paths' else file_mode_paths))
    sys.exit(0)
shared = json.load(open(source))
config = json.load(open(path)) if arm == 'a' else {
    "$schema": "https://opencode.ai/config.json", "lsp": False, "mcp": {},
    "permission": {},
}
for kind in ('edit', 'write'):
    config['permission'][kind] = {'*': 'allow', **dict.fromkeys(permission_paths, 'deny')}
if arm in ('b', 'bp'):
    # The same kind of guard as way A's: no shell writes to the platform, the rules, or way B's own machinery.
    config["permission"]["bash"] = {"*": "allow", "git push*": "deny", "curl *": "deny", "wget *": "deny", "rm -rf /*": "deny",
        "*>*checkout/platform*": "deny", "*>*checkout/TEAM-RULES.md*": "deny", "*>*checkout/arms/b/factory*": "deny",
        "*>*checkout/arms/b/cmd*": "deny", "*>*checkout/arms/b/plus*": "deny", "*>*zz_generated.go*": "deny", "*>*feature.json*": "deny",
        "*sed -i*checkout/platform*": "deny", "*sed -i*checkout/arms/b/factory*": "deny", "*sed -i*checkout/arms/b/cmd*": "deny",
        "*sed -i*checkout/arms/b/plus*": "deny", "*sed -i*zz_generated.go*": "deny", "*sed -i*feature.json*": "deny"}
if arm == '0':
    config['permission']['bash'] = {'*': 'allow', 'git push*': 'deny', 'curl *': 'deny', 'wget *': 'deny', 'rm -rf /*': 'deny',
        **{pattern: 'deny' for path in permission_paths for pattern in ('*>*' + path.removesuffix('/**') + '*', '*sed -i*' + path.removesuffix('/**') + '*')}}
if arm == 'bp':
    # Way B+ loads its AGENTS.md as way A does, and its own harness is protected too.
    config["instructions"] = ["AGENTS.md"]
config["permission"]["external_directory"] = "deny"  # nothing outside the workspace (the second harness survey)
config["permission"].update(dict.fromkeys(DENIED_TOOLS, "deny"))
if arm in ('0', 'b'):
    # Bare way B's one OpenCode call stops at STEPS model steps, as the loops of ways A and B+ stop at STEPS turns (#1395).
    config["agents"] = {"build": {"steps": int(steps)}}  # OpenCode 2.4's key, as in ways A and B+ (the V1 key `agent` also held, #1476)
provider = provider_for(sys.argv[5] if len(sys.argv) > 5 else '')
config["enabled_providers"] = [provider]
config["provider"] = {"ollama": shared["provider"]["ollama"]} if provider == 'ollama' else {}
if provider == 'ollama':
    config["provider"]["ollama"]["models"].update(opencode_models())
if provider == 'vllm':
    config["provider"] = {"vllm": vllm_provider(sys.argv[5])}
if provider == 'claude-agent':
    config["providers"] = {"claude-agent": {"settings": {"configDir": str(Path(sys.argv[6]) / 'claude')}}}
config["experimental"] = {"full_codemode": False, "codemode_vm": False, "codemode_repl": False, "codemode_agents": False}
json.dump(config, open(path, "w"), indent=2)
PY
}

if [ "$ARM" = 0 ]; then
  python3 -I "$ROOT/checkout/runner/setup-way0.py" "$ROOT" "$WORK" || exit 1
  opencode_settings "$WORK/opencode.json" 0
  OWNED=("arms/a/features/$NAME")
  ALLOWED='^(arms/a/features/'"$NAME"'/)'
  cat > "$RUN/spec.md" <<PROMPT
You work in a Go service. Write this feature.

$(cat "$RUN/task.md")

## In this repository

Write the feature in the folder arms/a/features/$NAME/, as one Go package.
Read arms/a/harness/KIT-API.md and checkout/TEAM-RULES.md first, then the examples in arms/a/harness/examples/.
Do not edit checkout/platform/, checkout/TEAM-RULES.md or arms/a/harness/.
When you finish, run: go build ./... && go test ./arms/a/features/$NAME/...

$ACT
PROMPT
elif [ "$ARM" = a ]; then
  tar cf - go.mod checkout/platform checkout/TEAM-RULES.md arms/a/harness | (cd "$WORK" && tar xf -)
  opencode_settings "$WORK/arms/a/harness/opencode.json" a
  { cat "$RUN/task.md"; printf '\n## In this repository\n\nWrite the feature in the folder arms/a/features/%s/, as one Go package.\n' "$NAME"; } > "$RUN/spec.md"
  (cd "$WORK" && ./arms/a/harness/scripts/setup-workspace.sh > "$RUN/setup.txt" 2>&1) || { echo "way A's setup failed"; exit 1; }
  OWNED=("arms/a/features/$NAME")
  ALLOWED='^(arms/a/features/'"$NAME"'/|\.opencode/|AGENTS\.md$|opencode\.json$|CONFLICT\.md$)'  # CONFLICT.md: way A's stop for a spec that conflicts with the rules
else
  # Bare way B gets no part of way B+'s harness; way B+ gets it.
  EXCLUDE=(--exclude DESIGN.md --exclude GUIDE.md); [ "$ARM" = b ] && EXCLUDE+=(--exclude checkout/arms/b/plus)
  tar cf - "${EXCLUDE[@]}" go.mod checkout/platform checkout/TEAM-RULES.md checkout/arms/b | (cd "$WORK" && tar xf -)
  if [ "$ARM" = c ]; then rm -rf "$WORK/checkout/arms/b/plus/AGENTS.md" "$WORK/checkout/arms/b/plus/.opencode"; fi
  "$TASKS" write-b "$TASK" "$WORK/checkout/arms/b/features" || exit 1
  (cd "$WORK/checkout/arms/b" && go run ./cmd/generate > "$RUN/setup.txt" 2>&1) || { echo "way B's build failed before the run"; exit 1; }
  if [ "$ARM" != c ]; then printf '{}' > "$WORK/opencode.json"; opencode_settings "$WORK/opencode.json" "$ARM"; fi
  OWNED=(); ALLOWED='^(checkout/arms/b/service/zz_generated\.go$'
  FOLDERS=""; EMPTY=""
  while read -r folder; do
    OWNED+=("checkout/arms/b/features/$folder"); ALLOWED="$ALLOWED|checkout/arms/b/features/$folder/"
    if [ -f "$WORK/checkout/arms/b/features/$folder/feature.json" ]; then FOLDERS="$FOLDERS checkout/arms/b/features/$folder/"; else EMPTY="checkout/arms/b/features/$folder/"; fi
  done < <("$TASKS" folders "$TASK")
  if [ "$ARM" = bp ]; then ALLOWED="$ALLOWED|\.opencode/|AGENTS\.md$|opencode\.json$"; fi  # as way A: its loop sets each phase's steps
  ALLOWED="$ALLOWED)"
  if [ -n "$FOLDERS" ]; then
    WHERE="The team wrote the feature's feature.json in:$FOLDERS
The build already wrote, in each folder, a contracts.go with every type and function to write, and the wiring in
zz_generated.go. Write the types and the functions in contracts.go. Do not edit feature.json or zz_generated.go."
  else
    WHERE="The team has no feature.json for this feature: none of the factory's kinds can say what it is yet. Its folder
is $EMPTY
The build wrote no contracts.go there: it writes one only from a feature.json."
  fi
  cat > "$RUN/spec.md" <<PROMPT
You work in a Go service. Write this feature.

$(cat "$RUN/task.md")

## In this repository

$WHERE
Read checkout/arms/b/REFERENCE.md first, then the examples in checkout/arms/b/features/.
When no contract in the reference fits what the task needs, follow Part 6 of the reference.
When you finish, run in checkout/arms/b: go generate ./features && go build ./... && go test ./features/...

$ACT
PROMPT
  if [ "$ARM" = bp ]; then
    # Way B+'s loop adds its own working instruction and pointers, as way A's does: its spec is the task and the folders.
    { cat "$RUN/task.md"; printf '\n## In this repository\n\n%s\n' "$WHERE"; } > "$RUN/spec.md"
    (cd "$WORK" && ./checkout/arms/b/plus/scripts/setup-workspace.sh > "$RUN/setup-plus.txt" 2>&1) || { echo "way B+'s setup failed"; exit 1; }
  fi
fi
(cd "$WORK" && git init -q -b main && git add -A && git -c user.name=experiment -c user.email=experiment@localhost commit -q -m baseline)
cp "$RUN/spec.md" "$CELL/spec.md"
cp "$RUN/task.md" "$CELL/task.md"

if [ "$FRONTIER" = 1 ]; then
  AUTH_SOURCE="$FRONTIER_AUTH/home/.local/share/opencode/opencode.db"
  AUTH_TARGET="$AGENT_HOME/.local/share/opencode/opencode.db"
  [ -f "$AUTH_SOURCE" ] || { echo "frontier sign-in database is missing" >&2; exit 1; }
  if [ "$CLAUDE" = 1 ] && [ ! -d "$FRONTIER_AUTH/claude" ]; then
    echo "frontier sign-in folder for the selected provider is missing" >&2; exit 1
  fi
  mkdir -p "$(dirname "$AUTH_TARGET")" || exit 1
  BACKUP_TARGET=${AUTH_TARGET//\\/\\\\}; BACKUP_TARGET=${BACKUP_TARGET//\"/\\\"}
  sqlite3 "$AUTH_SOURCE" ".backup \"$BACKUP_TARGET\"" > /dev/null 2>&1 \
    || { echo "frontier sign-in database backup failed" >&2; exit 1; }
fi

START=$(date +%s); STATUS=0
case "$AGENT" in
  opencode)
    if [ "$ARM" = c ]; then
      (cd "$WORK" && sandboxed "$CELL/bin/drive" -root "$WORK" -model "$MODEL" -record "$AGENT_DIR" -calls "$STEPS" -timeout "${LIMIT}s" "$CELL/task.md" "${OWNED[@]}" > "$RUN/agent.out" 2>&1) & AGENTPID=$!
      GRACE=0
    elif [ "$ARM" = a ]; then
      (cd "$WORK" && sandboxed ./arms/a/harness/scripts/run-task.sh "$MODEL" "$CELL/spec.md" --timeout-sec "$LIMIT" --max-turns "$STEPS" --output-dir "$AGENT_DIR" > "$RUN/agent.out" 2>&1) & AGENTPID=$!
      GRACE=120 # run-task.sh keeps its own budget; this only stops a hang
    elif [ "$ARM" = bp ]; then
      (cd "$WORK" && sandboxed ./checkout/arms/b/plus/scripts/run-task.sh "$MODEL" "$CELL/spec.md" --timeout-sec "$LIMIT" --max-turns "$STEPS" --output-dir "$AGENT_DIR" > "$RUN/agent.out" 2>&1) & AGENTPID=$!
      GRACE=120
    else
      (cd "$WORK" && sandboxed opencode run --model "$MODEL" --auto --standalone --archived --format json "$(cat "$RUN/spec.md")" > "$AGENT_DIR/transcript.jsonl" 2> "$RUN/agent.out") & AGENTPID=$!
      GRACE=0
    fi
    # The watcher stops a run past its budget. Its sleep must not hold the run's output open after the agent ends.
    ( sleep $((LIMIT + GRACE)); terminate_tree "$AGENTPID" ) > /dev/null 2>&1 & WATCH=$!
    wait $AGENTPID; STATUS=$?
    terminate_tree "$AGENTPID"; AGENTPID=
    terminate_tree "$WATCH"; wait "$WATCH" 2>/dev/null; WATCH= ;;
  reference)
    case "$ARM" in 0|a|c) echo "AGENT=reference is for ways B and B+"; exit 1 ;; esac
    "$TASKS" reference-b "$TASK" "$WORK/checkout/arms/b/features" ;;
  none) ;;
  smoke)
    [ "$ARM" = c ] && { echo "way C uses the driver's public-example dry run, not the OpenCode tool smoke"; exit 1; }
    (cd "$WORK" && sandboxed opencode run --model "$MODEL" --auto --standalone --archived --print-logs --format json \
      "Use the write tool once: write the file smokecheck/smoke.go with the two lines 'package smokecheck' and 'const Ready = true'. Then stop." \
      > "$AGENT_DIR/transcript.jsonl" 2> "$RUN/agent.out") & AGENTPID=$!
    ( sleep "$LIMIT"; terminate_tree "$AGENTPID" ) > /dev/null 2>&1 & WATCH=$!
    wait "$AGENTPID"; STATUS=$?
    terminate_tree "$AGENTPID"; AGENTPID=
    terminate_tree "$WATCH"; wait "$WATCH" 2>/dev/null; WATCH= ;;
  *) echo "unknown AGENT $AGENT"; exit 1 ;;
esac
END=$(date +%s)
cleanup_auth || exit 1
# Git can run candidate-configured filters, so capture the diff inside the agent boundary too.
if [ "$AGENT" != smoke ]; then
  record_diff() {
    git add -A && git diff --cached --numstat -- "${OWNED[@]}" ':!*zz_generated.go' ':!*_test.go' >&3 \
      && git diff --cached -- "${OWNED[@]}" ':!*zz_generated.go' >&4 \
      && git diff --cached --name-only | grep -Ev "$ALLOWED" >&5
  }
  if [ "$(uname)" = Darwin ]; then
    (cd "$WORK" && sandboxed bash -c "$(declare -p OWNED ALLOWED); $(declare -f record_diff); record_diff" ) 3> "$RUN/diff.numstat" 4> "$RUN/diff.patch" 5> "$RUN/outside.txt"
  else
    chown -R "$AGENT_USER": "$CELL" || exit 1
    (cd "$WORK" && runuser -u "$AGENT_USER" -- env -i PATH="$PATH" HOME="$AGENT_HOME" \
      GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=safe.directory GIT_CONFIG_VALUE_0="$WORK" \
      bash -c "$(declare -p OWNED ALLOWED); $(declare -f record_diff); record_diff") \
      3> "$RUN/diff.numstat" 4> "$RUN/diff.patch" 5> "$RUN/outside.txt"
  fi
fi
# The agent is done: Linux returns the cell to root before moving it into the run record.
[ "$(uname)" = Darwin ] || chown -R root: "$CELL"
# Its cell moves into the run's record, where no later agent can read it.
cp -R "$AGENT_DIR/." "$RUN/agent/" 2>/dev/null
mv "$WORK" "$RUN/work" && WORK="$RUN/work" && rm -rf "$CELL"
[ "$AGENT" = smoke ] && { RESULT_REPORTED=1; echo "$RUN"; exit "$STATUS"; }

# The experiment's checks.
for folder in "${OWNED[@]}"; do [ -f "$WORK/$folder/REQUEST.md" ] && cp "$WORK/$folder/REQUEST.md" "$RUN/REQUEST.md"; done
[ -f "$WORK/CONFLICT.md" ] && cp "$WORK/CONFLICT.md" "$RUN/CONFLICT.md"  # way A's stop, kept as way B+'s REQUEST.md is
# Ways B and B+ are judged on the files their agent left, as way A is: the runner does not run the generator again
# (the audit of way B, decided by the author, #1395). An agent that never ran it leaves stale wiring, and pays for it.
# Evaluate a separate, root-owned snapshot: results and trusted scripts stay outside its boundary.
. "$ROOT/checkout/runner/eval-sandbox.sh"
EVAL_CELL="$CELL/eval"; EVAL_WORK="$EVAL_CELL/work"; EVAL_TMP="$EVAL_CELL/tmp"
mkdir -p "$EVAL_CELL" || exit 1
cp -R "$WORK" "$EVAL_WORK" || exit 1
mkdir -p "$EVAL_TMP" || exit 1
if [ "$(uname)" != Darwin ]; then
  EVAL_USER=${EVAL_USER:-$AGENT_USER}
  chmod 700 "$RUN" && chmod 755 "$CELL" || exit 1
  chown -R root: "$EVAL_CELL" || exit 1
  chmod -R a+rX,go-w "$EVAL_WORK" || exit 1
  chown root:"$(id -gn "$EVAL_USER")" "$EVAL_CELL" && chmod 750 "$EVAL_CELL" || exit 1
  chown "$EVAL_USER": "$EVAL_TMP" || exit 1
  chmod 700 "$EVAL_TMP" || exit 1
  if runuser -u "$EVAL_USER" -- test -x "$ROOT" ||
     runuser -u "$EVAL_USER" -- test -x "$RUN"; then
    echo "evaluation user can access trusted paths; check ROOT and RUN permissions" >&2; exit 1
  fi
  eval_network
fi
(cd "$EVAL_WORK" && eval_sandboxed go build ./...) > "$RUN/build.txt" 2>&1; BUILD=$?
# Reject a candidate-controlled ancestor before copying trusted files into the snapshot.
[ -d "$EVAL_WORK/checkout" ] && [ ! -L "$EVAL_WORK/checkout" ] || { echo "invalid checkout directory" >&2; exit 1; }
rm -rf "$EVAL_WORK/checkout/tasks" "$EVAL_WORK/checkout/hidden" "$EVAL_WORK/checkout/zzcheck" || exit 1
mkdir -p "$EVAL_WORK/checkout/zzcheck" || exit 1
cp -R "$ROOT/checkout/tasks" "$ROOT/checkout/hidden" "$EVAL_WORK/checkout/" || exit 1
GLUE_ARM="$ARM"; [ "$ARM" = 0 ] && GLUE_ARM=a; [ "$ARM" = c ] && GLUE_ARM=b
"$TASKS" glue "$GLUE_ARM" "$TASK" "$EVAL_WORK/checkout/zzcheck/hidden_test.go" || exit 1
if [ "$(uname)" != Darwin ]; then chmod -R a+rX,go-w "$EVAL_WORK/checkout" || exit 1; fi
# The test binary shares memory with candidate code; hidden inputs need an out-of-process oracle for secrecy.
(cd "$EVAL_WORK" && eval_sandboxed go test -race -count=1 -timeout 600s -json ./checkout/zzcheck/) > "$RUN/hidden.jsonl" 2>&1
EXISTING=(); for folder in "${OWNED[@]}"; do [ -d "$WORK/$folder" ] && EXISTING+=("$WORK/$folder"); done
if [ ${#EXISTING[@]} -gt 0 ]; then "$ROOT/runs/bin/checkout-rules" "${EXISTING[@]}" > "$RUN/rules.txt" 2>&1; else : > "$RUN/rules.txt"; fi
REQUESTS=$("$TASKS" json "$TASK" | python3 -I -c "import sys,json;t=json.load(sys.stdin);p=t.get('params') or {};print('1' if t['family']=='growth' and p.get('first') else '0')")
python3 -I "$ROOT/checkout/runner/tests_record.py" "$RUN" "$TASK" || true  # for the visualization only (#1415)
python3 -I "$ROOT/checkout/runner/score.py" "$RUN" "$ARM" "$MODEL" "$TASK" "$STATUS" "$BUILD" "$((END - START))" "$REQUESTS" || exit 1
RESULT_REPORTED=1
