#!/bin/bash
# The experiment's local models, each with its context fixed in the model, so no server setting can shrink it:
# qwen3-coder:30b-64k, gpt-oss:20b-64k and devstral:24b-64k, and llama3.1:8b-32k from the pilot (#1460). An alias
# shares the model's weights: nothing downloads. A model that this machine does not have is skipped.
set -eu
DIR=$(cd "$(dirname "$0")/models" && pwd)
ollama create qwen3-coder:30b-64k -f "$DIR/qwen3-coder-30b-64k.Modelfile"
ollama create gpt-oss:20b-64k -f "$DIR/gpt-oss-20b-64k.Modelfile"
ollama create llama3.1:8b-32k -f "$DIR/llama3.1-8b-32k.Modelfile"
if ollama list | grep -q "^devstral:24b "; then ollama create devstral:24b-64k -f "$DIR/devstral-24b-64k.Modelfile"; fi
ollama list | grep -E '64k|32k'
