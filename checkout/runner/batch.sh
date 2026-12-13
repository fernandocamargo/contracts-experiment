#!/bin/bash
# A batch of runs, one at a time, in a shuffled order: checkout/runner/batch.sh <name> <models> <seed> <task> [task ...]
# <models> is one model, or several separated by commas. Each task runs with every model, in every way of WAYS
# (default: a b bp). The run folders are listed in runs/checkout/batches/<name>.txt, for report.py, with a timed log
# beside it. The batch starts only when the smoke test passes, and stops at the first run that the model's provider refused.
set -uo pipefail
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
NAME=$1; MODELS=$2; SEED=$3; shift 3
NATIVE=0; OTHER=0
for model in ${MODELS//,/ }; do
  case "$model" in vllm/*) NATIVE=1 ;; *) OTHER=1 ;; esac
done
if [ "$NATIVE" = 1 ] && [ "$OTHER" = 1 ]; then
  echo "native parsing is a separate serving condition: do not mix vllm with other providers in one batch" >&2
  exit 2
fi
LIST="$ROOT/runs/checkout/batches/$NAME.txt"
mkdir -p "$(dirname "$LIST")"
WAYS=${WAYS:-a b bp}
RUNS=$(for model in ${MODELS//,/ }; do for task in "$@"; do for way in $WAYS; do echo "$way $model $task"; done; done; done | python3 -I -c "
import sys, random
runs = [line.split() for line in sys.stdin if line.strip()]
random.Random(int(sys.argv[1])).shuffle(runs)
print('\n'.join(' '.join(run) for run in runs))" "$SEED")
# Every way's harness must load before the batch (smoke.sh); a batch never runs with a dead harness again.
for model in ${MODELS//,/ }; do
  # One retry: a model can miss one short call (gpt-oss did on one machine of the budget batch, and passed on another).
  # A dead harness fails both times.
  for attempt in 1 2; do
    "$ROOT/checkout/runner/smoke.sh" "$model" $WAYS >> "$LIST.smoke" 2>&1; SMOKE_STATUS=$?
    [ "$SMOKE_STATUS" = 0 ] && break
    if [ "$SMOKE_STATUS" = 4 ]; then
      echo "The token scan did not pass: the batch does not start. See $LIST.smoke"; exit 4
    fi
  done
  if [ "$SMOKE_STATUS" != 0 ]; then
    echo "The smoke test failed for $model: the batch does not start. See $LIST.smoke"; exit 3
  fi
done
echo "$RUNS" > "$LIST.order"
echo "$(date '+%Y-%m-%d %H:%M:%S') start: $(echo "$RUNS" | wc -l | tr -d ' ') runs" >> "$LIST.log"
while read -r way model task; do
  line=$("$ROOT/checkout/runner/run.sh" "$way" "$model" "$task" 2>&1 | tail -1); STATUS=$?
  echo "$line"
  echo "$(date '+%Y-%m-%d %H:%M:%S') $line" >> "$LIST.log"
  record=${line%%:*}; record=${record##*/}
  echo "$record" >> "$LIST"
  if ! python3 -I "$ROOT/checkout/runner/token_scan.py" --check "$ROOT/runs/checkout/$record"; then
    echo "The token scan did not pass: the batch stops here."
    exit 4
  fi
  if [ "$STATUS" != 0 ]; then
    echo "The runner failed: the batch stops here."
    exit 1
  fi
  if [[ "$line" == *INVALID* ]]; then
    echo "The model's provider refused a run: the batch stops here. Runs after it would be invalid too."
    exit 2
  fi
done <<< "$RUNS"
echo "$(date '+%Y-%m-%d %H:%M:%S') done" >> "$LIST.log"
