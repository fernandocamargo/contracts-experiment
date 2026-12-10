#!/bin/bash
# One run of the experiment: run.sh <arm a|b> <model> <task index>
# 1. A fresh copy of the arm, with a git baseline. 2. The agent (OpenCode) works on the task, with a time limit.
# 3. The experiment's own checks: the build, the hidden tests, the rule checks, the lines to review. 4. Everything kept.
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
ARM=$1; MODEL=$2; INDEX=$3
LIMIT=${LIMIT:-1200}
ID="$(date +%Y%m%d-%H%M%S)-$ARM-$(echo "$MODEL" | tr '/:' '__')-$INDEX"
RUN="$ROOT/runs/$ID"; WORK="$RUN/work"
mkdir -p "$WORK"
cd "$ROOT"
tar cf - go.mod platform "arms/$ARM" | (cd "$WORK" && tar xf -)
TASK_TEXT=$(go run ./cmd/tasks "$INDEX")
TASK_JSON=$(go run ./cmd/tasks "$INDEX" json)
PACKAGE=$(echo "$TASK_JSON" | python3 -I -c "import sys,json;print(json.load(sys.stdin)['name'].replace('-',''))")
echo "$TASK_TEXT" > "$RUN/task.txt"
cat > "$WORK/opencode.json" <<JSON
{
  "\$schema": "https://opencode.ai/config.json",
  "experimental": { "full_codemode": false, "codemode_vm": false, "codemode_repl": false, "codemode_agents": false },
  "provider": {
    "ollama": {
      "npm": "@ai-sdk/openai-compatible",
      "name": "Ollama (local)",
      "options": { "baseURL": "http://127.0.0.1:11434/v1" },
      "models": {
        "qwen3-coder:30b": { "name": "qwen3-coder:30b", "tool_call": true },
        "qwen2.5-coder:1.5b": { "name": "qwen2.5-coder:1.5b", "tool_call": true },
        "qwen2.5-coder:3b": { "name": "qwen2.5-coder:3b", "tool_call": true },
        "qwen3:0.6b": { "name": "qwen3:0.6b", "tool_call": true },
        "llama3.1:8b": { "name": "llama3.1:8b", "tool_call": true },
        "qwen3:14b": { "name": "qwen3:14b", "tool_call": true },
        "gpt-oss:20b": { "name": "gpt-oss:20b", "tool_call": true }
      }
    }
  }
}
JSON
# The same working instruction for every arm and every model (the pilot found that some models announce a plan and stop).
ACT="Work with your tools now: read the files you need, edit the code, and run the build. Do not stop to describe a plan. Do not stop until the build passes."
if [ "$ARM" = b ]; then
  mkdir -p "$WORK/arms/b/endpoints/$PACKAGE"
  echo "$TASK_JSON" > "$WORK/arms/b/endpoints/$PACKAGE/task.json"
  (cd "$WORK/arms/b" && go run ./cmd/generate . >/dev/null)
  PROMPT="You work in a Go service. Add this endpoint.

$TASK_TEXT
The build already wrote the endpoint's plumbing in arms/b/endpoints/$PACKAGE/zz_generated.go. Do not edit that file.
Write the three functions in arms/b/endpoints/$PACKAGE/contracts.go: Validate, Call and Retry. Their comments say what each one does.
Look at the other folders in arms/b/endpoints/ for examples. When you finish, run: cd arms/b && go build ./...

$ACT"
else
  if [ -d "$ROOT/arms/a/harness" ]; then cp -R "$ROOT/arms/a/harness/." "$WORK/"; fi
  PROMPT="You work in a Go service. Add this endpoint.

$TASK_TEXT
Write it in arms/a/endpoints/$PACKAGE/, and register it in arms/a/service/service.go. Follow the team rules in AGENTS.md if it exists, and the examples in arms/a/endpoints/. When you finish, run: go build ./...

$ACT"
fi
(cd "$WORK" && git init -q -b main && git add -A && git -c user.name=experiment -c user.email=experiment@localhost commit -q -m baseline)
START=$(date +%s)
(cd "$WORK" && opencode run --format json -m "$MODEL" "$PROMPT" > "$RUN/transcript.jsonl" 2> "$RUN/agent.err") & AGENT=$!
( sleep "$LIMIT"; kill -TERM $AGENT 2>/dev/null ) & WATCH=$!
wait $AGENT; STATUS=$?
kill $WATCH 2>/dev/null
END=$(date +%s)
# The checks: the experiment's own code, copied in only now.
mkdir -p "$WORK/hidden" "$WORK/spec" "$WORK/zzcheck"
cp "$ROOT/hidden/hidden.go" "$WORK/hidden/"; cp "$ROOT/spec/spec.go" "$WORK/spec/"
cat > "$WORK/zzcheck/check_test.go" <<GO
package zzcheck

import (
	"testing"

	service "github.com/fernandocamargo/contracts-experiment/arms/$ARM/service"
	"github.com/fernandocamargo/contracts-experiment/hidden"
	"github.com/fernandocamargo/contracts-experiment/spec"
)

func TestHidden(test *testing.T) { hidden.Run(test, service.New, spec.All()[$INDEX]) }
GO
(cd "$WORK" && go build ./... > "$RUN/build.txt" 2>&1); BUILD=$?
(cd "$WORK" && go test -json ./zzcheck/ > "$RUN/hidden.jsonl" 2>&1)
(cd "$ROOT" && go build -o "$ROOT/runs/bin/rules" ./runner/rules) && (cd "$WORK" && "$ROOT/runs/bin/rules" "arms/$ARM/endpoints/$PACKAGE" > "$RUN/rules.txt" 2>&1)
(cd "$WORK" && git add -A -- "arms/$ARM" ':!*zz_generated.go' ':!*_test.go' && git diff --cached --numstat -- "arms/$ARM" > "$RUN/diff.numstat"; git diff --cached -- "arms/$ARM" > "$RUN/diff.patch")
python3 -I "$ROOT/runner/summarize.py" "$RUN" "$ARM" "$MODEL" "$INDEX" "$STATUS" "$BUILD" "$((END-START))"
