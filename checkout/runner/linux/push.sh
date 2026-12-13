#!/bin/bash
# From the Mac: copies the repository's committed state to a rented machine and sets it up.
# checkout/runner/linux/push.sh <user@host> [port]      e.g.  push.sh root@1.2.3.4 22022
# MODELS (optional) picks the base models for that machine, as in setup.sh. SERVING=vllm VLLM_MODEL=<name> selects
# native parsing instead. The repository has no remote, so a git
# bundle carries it: only committed files go, never runs/ or the Mac's caches.
set -eu
ROOT=$(cd "$(dirname "$0")/../../.." && pwd)
TARGET=$1; PORT=${2:-22}
# Quote environment values for the remote shell, including model names supplied by the caller.
printf -v SETUP_ENV 'MODELS=%q SERVING=%q VLLM_MODEL=%q' "${MODELS:-qwen3-coder:30b gpt-oss:20b devstral:24b}" "${SERVING:-ollama}" "${VLLM_MODEL:-}"
BUNDLE=$(mktemp -t contracts-experiment).bundle
git -C "$ROOT" bundle create "$BUNDLE" HEAD
scp -o StrictHostKeyChecking=accept-new -P "$PORT" "$BUNDLE" "$TARGET:/root/contracts-experiment.bundle"
rm -f "$BUNDLE"
ssh -o StrictHostKeyChecking=accept-new -p "$PORT" "$TARGET" "set -e; rm -rf /root/contracts-experiment; git clone -q /root/contracts-experiment.bundle /root/contracts-experiment
  cd /root/contracts-experiment && $SETUP_ENV checkout/runner/linux/setup.sh
  checkout/runner/linux/check-isolation.sh"
