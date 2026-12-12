#!/bin/bash
# Scores a run's record again, after its scoring failed: checkout/runner/rescore.sh <run folder> [...]
# The agent's work, the hidden tests and the rule checks stay as recorded. It derives the rest again: the diff and the
# changes outside the agent's folders (as run.sh does), the build's result (go build in the work), and the agent's time
# (its transcripts' first and last timestamps). The agent's exit code is not recorded, so it counts as 0. Each record
# gets rescored.txt, which says so. For the budget batch, whose diff failed on git's ownership check (#1452).
set -u
ROOT=$(cd "$(dirname "$0")/../.." && pwd); TASKS="$ROOT/runs/bin/tasks"
for RUN in "$@"; do
  RUN=$(cd "$RUN" && pwd); ID=$(basename "$RUN")
  [[ "$ID" =~ ^[0-9]{8}-[0-9]{6}-(a|b|bp)-(.+)-([a-z]+-[0-9]+)$ ]] || { echo "$ID: not a run folder"; continue; }
  ARM=${BASH_REMATCH[1]}; MODEL=$(echo "${BASH_REMATCH[2]}" | sed 's/_/\//; s/_/:/g'); TASK=${BASH_REMATCH[3]}
  WORK="$RUN/work"; NAME=$("$TASKS" json "$TASK" | python3 -I -c "import sys,json;print(json.load(sys.stdin)['name'])")
  if [ "$ARM" = a ]; then
    OWNED=("arms/a/features/$NAME"); ALLOWED='^(arms/a/features/'"$NAME"'/|\.opencode/|AGENTS\.md$|opencode\.json$|CONFLICT\.md$)'
  else
    OWNED=(); ALLOWED='^(checkout/arms/b/service/zz_generated\.go$'
    while read -r folder; do OWNED+=("checkout/arms/b/features/$folder"); ALLOWED="$ALLOWED|checkout/arms/b/features/$folder/"; done < <("$TASKS" folders "$TASK")
    [ "$ARM" = bp ] && ALLOWED="$ALLOWED|\.opencode/|AGENTS\.md$|opencode\.json$"; ALLOWED="$ALLOWED)"
  fi
  for folder in "${OWNED[@]}"; do [ -f "$WORK/$folder/REQUEST.md" ] && cp "$WORK/$folder/REQUEST.md" "$RUN/REQUEST.md"; done
  [ -f "$WORK/CONFLICT.md" ] && cp "$WORK/CONFLICT.md" "$RUN/CONFLICT.md"
  # The hidden tests' copy (checkout/zzcheck, tasks, hidden) is not the agent's work: it stays out of the diff, and the
  # build runs without it, as in run.sh (which builds before it copies them in).
  (cd "$WORK" && git add -A -- . ':!checkout/zzcheck' ':!checkout/tasks' ':!checkout/hidden' \
    && git diff --cached --numstat -- "${OWNED[@]}" ':!*zz_generated.go' ':!*_test.go' > "$RUN/diff.numstat" \
    && git diff --cached -- "${OWNED[@]}" ':!*zz_generated.go' > "$RUN/diff.patch" \
    && git diff --cached --name-only | grep -Ev "$ALLOWED" > "$RUN/outside.txt")
  (cd "$WORK" && rm -rf checkout/zzcheck checkout/tasks checkout/hidden && go build ./... > "$RUN/build.txt" 2>&1); BUILD=$?
  SECONDS_USED=$(cat "$RUN"/agent/*.jsonl 2>/dev/null | python3 -I -c "
import sys, json
times = []
for line in sys.stdin:
    try: event = json.loads(line)
    except ValueError: continue
    if isinstance(event.get('timestamp'), (int, float)): times.append(event['timestamp'])
print(int((max(times) - min(times)) / 1000) if times else 0)")
  REQUESTS=$("$TASKS" json "$TASK" | python3 -I -c "import sys,json;t=json.load(sys.stdin);p=t.get('params') or {};print('1' if t['family']=='growth' and p.get('first') else '0')")
  printf 'Rescored on %s by rescore.sh: the diff, the build and the time are derived again; the agent exit code is not recorded and counts as 0.\n' "$(date '+%Y-%m-%d %H:%M')" > "$RUN/rescored.txt"
  python3 -I "$ROOT/checkout/runner/tests_record.py" "$RUN" "$TASK" || true
  python3 -I "$ROOT/checkout/runner/score.py" "$RUN" "$ARM" "$MODEL" "$TASK" 0 "$BUILD" "$SECONDS_USED" "$REQUESTS"
done
