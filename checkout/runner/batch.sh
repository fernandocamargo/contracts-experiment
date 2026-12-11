#!/bin/bash
# A batch of runs, one at a time, in a shuffled order: checkout/runner/batch.sh <name> <model> <seed> <task> [task ...]
# Each task runs in both ways. The run folders are listed in runs/checkout/batches/<name>.txt, for report.py.
set -u
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
NAME=$1; MODEL=$2; SEED=$3; shift 3
LIST="$ROOT/runs/checkout/batches/$NAME.txt"
mkdir -p "$(dirname "$LIST")"
PAIRS=$(for task in "$@"; do echo "a $task"; echo "b $task"; done | python3 -I -c "
import sys, random
pairs = [line.split() for line in sys.stdin if line.strip()]
random.Random(int(sys.argv[1])).shuffle(pairs)
print('\n'.join(' '.join(pair) for pair in pairs))" "$SEED")
echo "$PAIRS" > "$LIST.order"
while read -r arm task; do
  line=$("$ROOT/checkout/runner/run.sh" "$arm" "$MODEL" "$task" 2>&1 | tail -1)
  echo "$line"
  echo "${line%%:*}" >> "$LIST"
  if [[ "$line" == *INVALID* ]]; then
    echo "The model's provider refused a run: the batch stops here. Runs after it would be invalid too."
    exit 2
  fi
done <<< "$PAIRS"
