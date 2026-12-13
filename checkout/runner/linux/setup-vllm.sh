#!/bin/bash
set -eu
ROOT=$(cd "$(dirname "$0")/../../.." && pwd)
VLLM_VERSION=0.21.0
VENV=/opt/contracts-vllm
PIDFILE=/run/contracts-vllm.pid
LOG=/var/log/vllm.log

stop_server() {
  if [ -f "$PIDFILE" ]; then
    local pid
    pid=$(cat "$PIDFILE")
    [[ "$pid" =~ ^[0-9]+$ ]] && [ "$pid" -gt 1 ] || { echo "invalid $PIDFILE" >&2; exit 1; }
    kill -TERM -- "-$pid" 2>/dev/null || true
    for _ in $(seq 1 30); do
      kill -0 -- "-$pid" 2>/dev/null || break
      sleep 1
    done
    if kill -0 -- "-$pid" 2>/dev/null; then
      echo "previous server did not stop; see $LOG" >&2; exit 1
    fi
    rm -f "$PIDFILE"
  fi
}
if [ "${1:-}" = --stop ]; then stop_server; exit 0; fi

NAME=${1:?pass one model name}
ARGS=$(python3 -I "$ROOT/checkout/runner/model_settings.py" --vllm-args "$NAME")
SERVE_ARGS=()
while IFS= read -r arg; do SERVE_ARGS+=("$arg"); done <<< "$ARGS"
stop_server
# Keep the environment outside the checkout: pushing a new bundle replaces that folder.
python3 -m venv "$VENV"
"$VENV/bin/python" -m pip install "vllm==$VLLM_VERSION"
# Initial startup downloads this one repository into the persistent cache.
# vLLM's samplers build kernels at startup with ninja, which pip puts in the environment's bin.
# The PyTorch sampler avoids that build, so startup does not depend on the image's CUDA compiler.
(cd / && exec setsid nohup env HF_HOME=/opt/contracts-huggingface PATH="$VENV/bin:$PATH" \
  VLLM_USE_FLASHINFER_SAMPLER=0 "$VENV/bin/vllm" "${SERVE_ARGS[@]}" > "$LOG" 2>&1 < /dev/null) > /dev/null 2>&1 < /dev/null &
PID=$!
echo "$PID" > "$PIDFILE"
for _ in $(seq 1 900); do
  if ! kill -0 "$PID" 2>/dev/null; then
    echo "server exited during startup; see $LOG" >&2; rm -f "$PIDFILE"; exit 1
  fi
  if curl -fsS --max-time 2 http://127.0.0.1:8000/v1/models 2>/dev/null | \
      python3 -I -c 'import json,sys; data=json.load(sys.stdin)["data"]; sys.exit(not any(m["id"] == sys.argv[1] and m["max_model_len"] == 32768 for m in data))' "$NAME" 2>/dev/null; then
    echo "native parsing ready: vllm/$NAME (version $VLLM_VERSION, context 32768)"
    exit 0
  fi
  sleep 1
done
echo "server did not become ready; see $LOG" >&2
stop_server
exit 1
