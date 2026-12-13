#!/bin/bash
# The harness smoke test (the second harness survey, T8): before a batch, each way runs one short OpenCode call through
# the runner, in the same sandbox and with the same settings as a real run. It fails when OpenCode could not load a
# plugin, when a way with an after-edit check did not report after the write, or when the agent wrote nothing.
#   checkout/runner/smoke.sh <model> [way ...]     (default ways: 0 a b bp)
# Way c is opt-in: one public-example driver run, up to 20 calls, requiring a record without transport failures.
set -uo pipefail
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
MODEL=$1; shift; WAYS=${*:-0 a b bp}; FAILED=0
case "$MODEL" in
  vllm/*)
    case " $WAYS " in *" c "*) echo "way C refuses vllm models: its driver calls Ollama directly" >&2; exit 2 ;; esac ;;
  openai/*|google/*|anthropic/*|claude-agent/*)
    [ "$(uname)" = Darwin ] || { echo "frontier models require macOS; Linux is not supported" >&2; exit 2; }
    case " $WAYS " in *" c "*) echo "way C refuses frontier models: its driver calls Ollama directly" >&2; exit 2 ;; esac ;;
esac
for way in $WAYS; do
  if [ "$way" = c ]; then
    python3 -I -B "$ROOT/checkout/runner/smoke-c.py" "$MODEL" || FAILED=1
    continue
  fi
  RUN=$(AGENT=smoke LIMIT=300 "$ROOT/checkout/runner/run.sh" "$way" "$MODEL" limits-1 | tail -1); STATUS=$?
  problems=(); SCAN_STATUS=0
  [ -d "$RUN" ] || { echo "$way: FAIL (the runner gave no run folder)"; FAILED=1; continue; }
  [ "$STATUS" = 0 ] || problems+=("the runner failed")
  python3 -I "$ROOT/checkout/runner/token_scan.py" --check "$RUN" || { problems+=("the token scan did not pass"); SCAN_STATUS=4; }
  grep -q 'failed to load plugin' "$RUN/agent.out" && problems+=("a plugin did not load: $(grep -m1 -o 'failed to load plugin.*' "$RUN/agent.out" | cut -c1-200)")
  [ -f "$RUN/work/smokecheck/smoke.go" ] || problems+=("the agent wrote no file")
  if ls "$RUN"/work/.opencode/plugins/* > /dev/null 2>&1; then
    grep -q 'harness post-edit check' "$RUN/agent/transcript.jsonl" || problems+=("the after-edit check did not report")
  fi
  if [ ${#problems[@]} -eq 0 ]; then echo "$way: ok ($RUN)"; rm -rf "$RUN"
  else FAILED=1; echo "$way: FAIL ($RUN)"; printf '  - %s\n' "${problems[@]}"; fi
  [ "$SCAN_STATUS" = 0 ] || exit 4
done
exit $FAILED
