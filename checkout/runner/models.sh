#!/bin/bash
# The experiment's local models, each with its context fixed in the model, so no server setting can shrink it:
# qwen3-coder:30b-64k, gpt-oss:20b-64k and llama3.1:8b-32k. An alias shares the model's weights: nothing downloads.
set -eu
DIR=$(cd "$(dirname "$0")/models" && pwd)
ollama create qwen3-coder:30b-64k -f "$DIR/qwen3-coder-30b-64k.Modelfile"
ollama create gpt-oss:20b-64k -f "$DIR/gpt-oss-20b-64k.Modelfile"
ollama create llama3.1:8b-32k -f "$DIR/llama3.1-8b-32k.Modelfile"
ollama list | grep -E '64k|32k'
