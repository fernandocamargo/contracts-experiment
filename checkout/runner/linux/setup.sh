#!/bin/bash
# Sets up a rented Linux machine (Ubuntu or Debian, NVIDIA GPU, run as root) for the experiment's runs, with the same
# versions as the author's Mac: Go 1.27.5, Ollama 0.30.10, OpenCode 2.4.0, and the three models with their context
# aliases (models.sh). SERVING=vllm VLLM_MODEL=<name> selects native parsing instead. Run it from the repository:
# checkout/runner/linux/setup.sh. It writes /etc/experiment.env,
# which run.sh and batch.sh need: source it before a batch.
#
# The isolation (run.sh): the runner runs as root; each agent runs as the user "agent", which owns only its own
# cell under /srv/cells. The repository lives in root's home, which "agent" cannot enter.
set -eu
ROOT=$(cd "$(dirname "$0")/../../.." && pwd)
SERVING=${SERVING:-ollama}
case "$SERVING" in
  ollama) VLLM_MODEL= ;;
  vllm)
    [ -n "${VLLM_MODEL:-}" ] || { echo "SERVING=vllm requires VLLM_MODEL" >&2; exit 2; }
    python3 -I "$ROOT/checkout/runner/model_settings.py" --vllm-args "$VLLM_MODEL" > /dev/null ;;
  *) echo "unknown SERVING=$SERVING (choose ollama or vllm)" >&2; exit 2 ;;
esac
case "$(uname -m)" in x86_64) GOARCH=amd64; OCARCH=x64 ;; aarch64|arm64) GOARCH=arm64; OCARCH=arm64 ;; *) echo "unknown CPU $(uname -m)"; exit 1 ;; esac

case "$ROOT" in /root/*) ;; *) echo "Put the repository in root's home (for example /root/contracts-experiment): the agent must not reach it"; exit 1 ;; esac
chmod 700 /root

export DEBIAN_FRONTEND=noninteractive
apt-get update -q
apt-get install -y -q git python3 python3-venv curl ca-certificates zstd procps util-linux iproute2 tar gzip rsync

python3 -m venv "$ROOT/.build-qual/venv"
"$ROOT/.build-qual/venv/bin/python" -m pip install -r "$ROOT/checkout/runner/qualify/requirements.txt"

if ! /usr/local/go/bin/go version 2>/dev/null | grep -q 'go1.27.5 '; then
  curl -fsSL "https://go.dev/dl/go1.27.5.linux-$GOARCH.tar.gz" -o /tmp/go.tgz
  rm -rf /usr/local/go && tar -C /usr/local -xzf /tmp/go.tgz && rm /tmp/go.tgz
fi

if [ "$SERVING" = ollama ] && ! ollama --version 2>/dev/null | grep -q '0.30.10'; then
  curl -fsSL https://ollama.com/install.sh | OLLAMA_VERSION=0.30.10 sh
fi

if ! opencode --version 2>/dev/null | grep -q '2.4.0'; then
  curl -fsSL "https://github.com/anomalyco/opencode/releases/download/v2.4.0/opencode-linux-$OCARCH.tar.gz" -o /tmp/opencode.tgz
  tar -C /usr/local/bin -xzf /tmp/opencode.tgz opencode && chmod 755 /usr/local/bin/opencode && rm /tmp/opencode.tgz
fi

id agent >/dev/null 2>&1 || useradd --create-home --shell /bin/bash agent
id evaluator >/dev/null 2>&1 || useradd --create-home --shell /usr/sbin/nologin evaluator
mkdir -p /srv/cells /srv/go && chown root:root /srv/cells && chmod 711 /srv/cells && chown -R agent: /srv/go

cat > /etc/experiment.env <<ENV
export PATH=$ROOT/.build-qual/venv/bin:/usr/local/go/bin:/usr/local/bin:\$PATH
export WORKROOT=/srv/cells
export SHARED_GO=/srv/go
export AGENT_USER=agent
export EVAL_USER=evaluator
export SERVING=$SERVING
export VLLM_MODEL=${VLLM_MODEL:-}
ENV

if [ "$SERVING" = vllm ]; then
  pkill -x ollama 2>/dev/null || true
  bash "$ROOT/checkout/runner/linux/setup-vllm.sh" "$VLLM_MODEL"
else
  bash "$ROOT/checkout/runner/linux/setup-vllm.sh" --stop
# Ollama: a container has no systemd, so the server runs in the background here, with its log in /var/log. It always
# restarts, from /: push.sh deletes and clones the repository again, and a server whose folder was deleted cannot start
# a model ("cannot get current path"; every smoke test of the second budget batch failed on it, #1452). pkill exits 1
# when no server runs, as on a fresh machine: "|| true" keeps set -e from ending the setup there (#1453).
pkill -x ollama 2>/dev/null || true; sleep 2
# Detached from the SSH session: the subshell and Ollama keep no stdin, stdout or stderr of it, or push.sh waits for ever (#1461; 3f4f2f4 freed only Ollama, the subshell still held the session).
(cd / && setsid nohup ollama serve > /var/log/ollama.log 2>&1 < /dev/null &) > /dev/null 2>&1 < /dev/null
for _ in $(seq 1 30); do curl -fsS http://127.0.0.1:11434/api/version >/dev/null 2>&1 && break; sleep 1; done
# MODELS: the base models this machine runs (default: all three), "none" for no model. Each gets its context alias
# from checkout/runner/models/, as models.sh makes them on the Mac.
MODELS=${MODELS:-qwen3-coder:30b gpt-oss:20b devstral:24b}
if [ "$MODELS" != none ]; then
  for model in $MODELS; do
    ollama pull "$model"
    case "$model" in
      qwen3-coder:30b) ollama create qwen3-coder:30b-64k -f "$ROOT/checkout/runner/models/qwen3-coder-30b-64k.Modelfile" ;;
      gpt-oss:20b)
        ollama create gpt-oss:20b-64k -f "$ROOT/checkout/runner/models/gpt-oss-20b-64k.Modelfile"
        ollama create gpt-oss:20b-low-64k -f "$ROOT/checkout/runner/models/gpt-oss-20b-low-64k.Modelfile" ;;
      qwen3:32b)
        ollama create qwen3:32b-64k -f "$ROOT/checkout/runner/models/qwen3-32b-64k.Modelfile"
        ollama create qwen3:32b-nothink-32k -f "$ROOT/checkout/runner/models/qwen3-32b-nothink-32k.Modelfile" ;;
      qwen3:14b) ollama create qwen3:14b-nothink-32k -f "$ROOT/checkout/runner/models/qwen3-14b-nothink-32k.Modelfile" ;;
      qwen3:4b-instruct-2507-q4_K_M) ollama create qwen3:4b-instruct-2507-32k -f "$ROOT/checkout/runner/models/qwen3-4b-instruct-2507-32k.Modelfile" ;;
      qwen2.5-coder:7b) ollama create qwen2.5-coder:7b-32k -f "$ROOT/checkout/runner/models/qwen2.5-coder-7b-32k.Modelfile" ;;
      qwen3:8b) ollama create qwen3:8b-nothink-32k -f "$ROOT/checkout/runner/models/qwen3-8b-nothink-32k.Modelfile" ;;
      qwen2.5-coder:14b) ollama create qwen2.5-coder:14b-32k -f "$ROOT/checkout/runner/models/qwen2.5-coder-14b-32k.Modelfile" ;;
      mistral-small3.2:24b) ollama create mistral-small3.2:24b-32k -f "$ROOT/checkout/runner/models/mistral-small3.2-24b-32k.Modelfile" ;;
      rnj-1:8b) ollama create rnj-1:8b-32k -f "$ROOT/checkout/runner/models/rnj-1-8b-32k.Modelfile" ;;
      devstral:24b) ollama create devstral:24b-64k -f "$ROOT/checkout/runner/models/devstral-24b-64k.Modelfile" ;;
      llama3.1:8b) ollama create llama3.1:8b-32k -f "$ROOT/checkout/runner/models/llama3.1-8b-32k.Modelfile" ;;
      *) echo "unknown model $model"; exit 1 ;;
    esac
  done
fi
fi

. /etc/experiment.env
echo "--- versions"; go version; opencode --version
if [ "$SERVING" = ollama ]; then
  ollama --version
  echo "--- models (the Mac has qwen3-coder:30b 06c1097efce0, gpt-oss:20b f38aa0c53da5, llama3.1:8b 46e0c10c039e)"
  ollama list || true
fi
nvidia-smi --query-gpu=name,memory.total --format=csv 2>/dev/null || echo "no NVIDIA GPU found"
