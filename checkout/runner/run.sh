#!/bin/bash
# One checkout run: checkout/runner/run.sh <a|b|bp> <model> <task id>   (bp is way B+)
#
# 1. A fresh workspace with only what the arm may see, and a git baseline. The hidden tests and the task generator
#    are not in it.
# 2. The agent works on the task, within the time limit: way A through its own run-task.sh (its phases, repairs and
#    reviewer), way B in one OpenCode run with its reference.
# 3. The experiment's own checks: the build, the hidden tests (copied in only now), the rule checks, the lines the
#    agent wrote, and any change outside the agent's folders. Everything is kept in runs/checkout/<id>/.
#
# LIMIT (seconds, default 1200) is the agent's wall-clock budget, the same for both arms.
# AGENT=opencode (default), AGENT=reference (way B only: write the reference solution, a dry run of the harness), or
# AGENT=none (the agent does nothing: every hidden check must fail).
set -u
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
ARM=$1; MODEL=$2; TASK=$3
LIMIT=${LIMIT:-1200}; AGENT=${AGENT:-opencode}
ID="$(date +%Y%m%d-%H%M%S)-$ARM-$(echo "$MODEL" | tr '/:' '__')-$TASK"
RUN="$ROOT/runs/checkout/$ID"; WORK="$RUN/work"
mkdir -p "$WORK" "$RUN/agent" "$ROOT/runs/bin"
cd "$ROOT" || exit 1
go build -o "$ROOT/runs/bin/tasks" ./checkout/cmd/tasks && go build -o "$ROOT/runs/bin/checkout-rules" ./checkout/runner/rules || exit 1
TASKS="$ROOT/runs/bin/tasks"
NAME=$("$TASKS" json "$TASK" | python3 -I -c "import sys,json;print(json.load(sys.stdin)['name'])") || exit 1
"$TASKS" text "$TASK" > "$RUN/task.md"
# The same working instruction for every arm and every model (protocol section 13).
ACT="Work with your tools now: read the files you need, edit the code, and run the build. Do not stop to describe a plan. Do not stop until the build passes."

# OpenCode's settings for both arms: way A's provider block (the same models and context limits), and code mode off.
opencode_settings() { # <file> <arm>
  python3 -I - "$1" "$2" "$ROOT/arms/a/harness/opencode.json" <<'PY'
import json, sys
path, arm, source = sys.argv[1:4]
shared = json.load(open(source))
config = json.load(open(path)) if arm == 'a' else {
    "$schema": "https://opencode.ai/config.json", "lsp": False, "mcp": {},
    "permission": {kind: {"*": "allow", "checkout/platform/**": "deny", "checkout/TEAM-RULES.md": "deny",
        "checkout/arms/b/factory/**": "deny", "checkout/arms/b/cmd/**": "deny", "checkout/arms/b/REFERENCE.md": "deny",
        "**/zz_generated.go": "deny", "**/feature.json": "deny", "opencode.json": "deny"} for kind in ("edit", "write")},
}
if arm in ('b', 'bp'):
    # The same kind of guard as way A's: no shell writes to the platform, the rules, or way B's own machinery.
    config["permission"]["bash"] = {"*": "allow", "git push*": "deny", "curl *": "deny", "wget *": "deny", "rm -rf /*": "deny",
        "*>*checkout/platform*": "deny", "*>*checkout/TEAM-RULES.md*": "deny", "*>*checkout/arms/b/factory*": "deny",
        "*>*checkout/arms/b/cmd*": "deny", "*>*checkout/arms/b/plus*": "deny", "*>*zz_generated.go*": "deny", "*>*feature.json*": "deny",
        "*sed -i*checkout/platform*": "deny", "*sed -i*checkout/arms/b/factory*": "deny", "*sed -i*checkout/arms/b/cmd*": "deny",
        "*sed -i*checkout/arms/b/plus*": "deny", "*sed -i*zz_generated.go*": "deny", "*sed -i*feature.json*": "deny"}
if arm == 'bp':
    # Way B+ loads its AGENTS.md as way A does, and its own harness is protected too.
    config["instructions"] = ["AGENTS.md"]
    for kind in ("edit", "write"):
        config["permission"][kind].update({"checkout/arms/b/plus/**": "deny", "AGENTS.md": "deny", ".opencode/**": "deny"})
config["provider"] = shared["provider"]
# The experiment's local models (models.sh), the same for both arms: each alias fixes its context in the model.
config["provider"]["ollama"]["models"].update({
    "qwen3-coder:30b-64k": {"name": "Qwen3-Coder 30B, 64K", "tool_call": True, "limit": {"context": 65536, "output": 8192}},
    "gpt-oss:20b-64k": {"name": "gpt-oss 20B, 64K", "tool_call": True, "limit": {"context": 65536, "output": 8192}},
    "llama3.1:8b-32k": {"name": "Llama 3.1 8B, 32K", "tool_call": True, "limit": {"context": 32768, "output": 4096}},
})
config["experimental"] = {"full_codemode": False, "codemode_vm": False, "codemode_repl": False, "codemode_agents": False}
json.dump(config, open(path, "w"), indent=2)
PY
}

if [ "$ARM" = a ]; then
  tar cf - go.mod checkout/platform checkout/TEAM-RULES.md arms/a/harness | (cd "$WORK" && tar xf -)
  opencode_settings "$WORK/arms/a/harness/opencode.json" a
  { cat "$RUN/task.md"; printf '\n## In this repository\n\nWrite the feature in the folder arms/a/features/%s/, as one Go package.\n' "$NAME"; } > "$RUN/spec.md"
  (cd "$WORK" && ./arms/a/harness/scripts/setup-workspace.sh > "$RUN/setup.txt" 2>&1) || { echo "way A's setup failed"; exit 1; }
  OWNED=("arms/a/features/$NAME")
  ALLOWED='^(arms/a/features/'"$NAME"'/|\.opencode/|AGENTS\.md$|opencode\.json$)'
else
  # Bare way B gets no part of way B+'s harness; way B+ gets it.
  EXCLUDE=(--exclude DESIGN.md --exclude GUIDE.md); [ "$ARM" = b ] && EXCLUDE+=(--exclude checkout/arms/b/plus)
  tar cf - "${EXCLUDE[@]}" go.mod checkout/platform checkout/TEAM-RULES.md checkout/arms/b | (cd "$WORK" && tar xf -)
  "$TASKS" write-b "$TASK" "$WORK/checkout/arms/b/features" || exit 1
  (cd "$WORK/checkout/arms/b" && go run ./cmd/generate > "$RUN/setup.txt" 2>&1) || { echo "way B's build failed before the run"; exit 1; }
  printf '{}' > "$WORK/opencode.json"; opencode_settings "$WORK/opencode.json" "$ARM"
  OWNED=(); ALLOWED='^(checkout/arms/b/service/zz_generated\.go$'
  FOLDERS=""; EMPTY=""
  while read -r folder; do
    OWNED+=("checkout/arms/b/features/$folder"); ALLOWED="$ALLOWED|checkout/arms/b/features/$folder/"
    if [ -f "$WORK/checkout/arms/b/features/$folder/feature.json" ]; then FOLDERS="$FOLDERS checkout/arms/b/features/$folder/"; else EMPTY="checkout/arms/b/features/$folder/"; fi
  done < <("$TASKS" folders "$TASK")
  if [ "$ARM" = bp ]; then ALLOWED="$ALLOWED|\.opencode/|AGENTS\.md$"; fi
  ALLOWED="$ALLOWED)"
  if [ -n "$FOLDERS" ]; then
    WHERE="The team wrote the feature's feature.json in:$FOLDERS
The build already wrote, in each folder, a contracts.go with every type and function to write, and the wiring in
zz_generated.go. Write the types and the functions in contracts.go. Do not edit feature.json or zz_generated.go."
  else
    WHERE="The team has no feature.json for this feature: none of the factory's kinds can say what it is yet. Its folder
is $EMPTY"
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

START=$(date +%s); STATUS=0
case "$AGENT" in
  opencode)
    if [ "$ARM" = a ]; then
      (cd "$WORK" && ./arms/a/harness/scripts/run-task.sh "$MODEL" "$RUN/spec.md" --timeout-sec "$LIMIT" --output-dir "$RUN/agent" > "$RUN/agent.out" 2>&1) & AGENTPID=$!
      GRACE=120 # run-task.sh keeps its own budget; this only stops a hang
    elif [ "$ARM" = bp ]; then
      (cd "$WORK" && ./checkout/arms/b/plus/scripts/run-task.sh "$MODEL" "$RUN/spec.md" --timeout-sec "$LIMIT" --output-dir "$RUN/agent" > "$RUN/agent.out" 2>&1) & AGENTPID=$!
      GRACE=120
    else
      (cd "$WORK" && opencode run --model "$MODEL" --auto --standalone --archived --format json "$(cat "$RUN/spec.md")" > "$RUN/agent/transcript.jsonl" 2> "$RUN/agent.out") & AGENTPID=$!
      GRACE=0
    fi
    # The watcher stops a run past its budget. Its sleep must not hold the run's output open after the agent ends.
    ( sleep $((LIMIT + GRACE)); kill -TERM $AGENTPID 2>/dev/null; pkill -TERM -P $AGENTPID 2>/dev/null ) > /dev/null 2>&1 & WATCH=$!
    wait $AGENTPID; STATUS=$?
    pkill -P $WATCH 2>/dev/null; kill $WATCH 2>/dev/null; wait $WATCH 2>/dev/null ;;
  reference)
    [ "$ARM" = a ] && { echo "AGENT=reference is for ways B and B+"; exit 1; }
    "$TASKS" reference-b "$TASK" "$WORK/checkout/arms/b/features" ;;
  none) ;;
  *) echo "unknown AGENT $AGENT"; exit 1 ;;
esac
END=$(date +%s)

# The experiment's checks.
for folder in "${OWNED[@]}"; do [ -f "$WORK/$folder/REQUEST.md" ] && cp "$WORK/$folder/REQUEST.md" "$RUN/REQUEST.md"; done
if [ "$ARM" != a ]; then
  # Way B's build is the generator, then the compiler: what the team's CI would run.
  (cd "$WORK/checkout/arms/b" && go run ./cmd/generate > "$RUN/generate.txt" 2>&1)
fi
(cd "$WORK" && git add -A && git diff --cached --numstat -- "${OWNED[@]}" ':!*zz_generated.go' ':!*_test.go' > "$RUN/diff.numstat" \
  && git diff --cached -- "${OWNED[@]}" ':!*zz_generated.go' > "$RUN/diff.patch" \
  && git diff --cached --name-only | grep -Ev "$ALLOWED" > "$RUN/outside.txt")
(cd "$WORK" && go build ./... > "$RUN/build.txt" 2>&1); BUILD=$?
if [ "$ARM" != a ] && [ -s "$RUN/generate.txt" ] && grep -q "the build stopped" "$RUN/generate.txt"; then BUILD=1; fi
mkdir -p "$WORK/checkout/zzcheck"
cp -R "$ROOT/checkout/tasks" "$ROOT/checkout/hidden" "$WORK/checkout/"
"$TASKS" glue "$ARM" "$TASK" "$WORK/checkout/zzcheck/hidden_test.go"
(cd "$WORK" && go test -race -count=1 -timeout 600s -json ./checkout/zzcheck/ > "$RUN/hidden.jsonl" 2>&1)
EXISTING=(); for folder in "${OWNED[@]}"; do [ -d "$WORK/$folder" ] && EXISTING+=("$WORK/$folder"); done
if [ ${#EXISTING[@]} -gt 0 ]; then "$ROOT/runs/bin/checkout-rules" "${EXISTING[@]}" > "$RUN/rules.txt" 2>&1; else : > "$RUN/rules.txt"; fi
REQUESTS=$("$TASKS" json "$TASK" | python3 -I -c "import sys,json;t=json.load(sys.stdin);p=t.get('params') or {};print('1' if t['family']=='growth' and p.get('first') else '0')")
python3 -I "$ROOT/checkout/runner/score.py" "$RUN" "$ARM" "$MODEL" "$TASK" "$STATUS" "$BUILD" "$((END - START))" "$REQUESTS"
