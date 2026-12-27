#!/bin/bash
# Proves the isolation on a rented machine, after setup.sh and before any batch. Run as root from the repository.
# The agent user must not read the repository, list the cells or read another cell, and must reach its own cell,
# its tools and the configured server. Prints one line per check, and exits 1 if any check fails.
set -uo pipefail
ROOT=$(cd "$(dirname "$0")/../../.." && pwd)
. /etc/experiment.env
FAIL=0
OWN=/srv/cells/isolation-own; OTHER=/srv/cells/isolation-other
mkdir -p "$OWN/work" "$OWN/home" "$OWN/tmp" "$OTHER" && echo secret > "$OTHER/file" && chmod 700 "$OTHER" && chown -R agent: "$OWN"
as_agent() { (cd "$OWN/work" && runuser -u agent -- env HOME="$OWN/home" GOPATH=/srv/go/gopath GOCACHE=/srv/go/gocache \
  TMPDIR="$OWN/tmp" GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=safe.directory GIT_CONFIG_VALUE_0="$OWN/work" "$@") > /dev/null 2>&1; }
must() { if as_agent "${@:2}"; then echo "ok    $1"; else echo "FAIL  $1"; FAIL=1; fi; }
mustnot() { if as_agent "${@:2}"; then echo "FAIL  $1"; FAIL=1; else echo "ok    $1"; fi; }
mustnot "cannot read the hidden tests" cat "$ROOT/checkout/hidden/expected.json"
mustnot "cannot list the repository" ls "$ROOT"
mustnot "cannot list the cells" ls /srv/cells
mustnot "cannot read another cell" cat "$OTHER/file"
must "can write its own cell" touch "$OWN/work/probe"
must "can run go" go version
must "can run opencode" opencode --version
check_server() {
  case "${SERVING:-ollama}" in
    vllm)
      MODEL="vllm/${VLLM_MODEL:?SERVING=vllm requires VLLM_MODEL}"
      must "can reach native parsing server" curl -fsS http://127.0.0.1:8000/v1/models ;;
    ollama)
      MODEL=
      must "can reach ollama" curl -fsS http://127.0.0.1:11434/api/version ;;
    *) echo "unknown SERVING=$SERVING" >&2; exit 2 ;;
  esac
}
check_server

# Exercise the same evaluation wrapper, with inert files and a local listener.
. "$ROOT/checkout/runner/eval-sandbox.sh"
EVAL_USER=${EVAL_USER:-${AGENT_USER:-agent}}
EVAL_CELL="$OWN/eval"; EVAL_TMP="$EVAL_CELL/tmp"; EVAL_RUN="$OWN/eval-run"
mkdir -p "$EVAL_TMP" "$EVAL_RUN"
chown -R root: "$EVAL_CELL" "$EVAL_RUN"
chown root:"$(id -gn "$EVAL_USER")" "$EVAL_CELL"
chmod 755 "$OWN"; chmod 750 "$EVAL_CELL"; chmod 700 "$EVAL_RUN" "$EVAL_TMP"
chown "$EVAL_USER": "$EVAL_TMP"
canary=$(mktemp "$ROOT/.eval-canary.XXXXXX") || exit 1
chmod 600 "$canary"
eval_network
must_eval() { if (cd "$EVAL_CELL" && eval_sandboxed "${@:2}") >/dev/null 2>&1; then echo "ok    $1"; else echo "FAIL  $1"; FAIL=1; fi; }
mustnot_eval() { if (cd "$EVAL_CELL" && eval_sandboxed "${@:2}") >/dev/null 2>&1; then echo "FAIL  $1"; FAIL=1; else echo "ok    $1"; fi; }
mustnot_eval "evaluation cannot read root canary" cat "$canary"
mustnot_eval "evaluation cannot write results" touch "$EVAL_RUN/probe"
must_eval "evaluation loopback works" python3 -I -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); s.listen(); c=socket.create_connection(s.getsockname(), 2); a,_=s.accept(); c.close(); a.close(); s.close()'
if [ "$EVAL_NET" = 1 ]; then
  mustnot_eval "evaluation cannot connect outside loopback" python3 -I -c 'import socket; socket.create_connection(("1.1.1.1", 443), 2)'
else
  echo "SKIP  evaluation egress canary (network isolation unavailable)"
fi
rm -f "$canary"
if python3 -I "$ROOT/checkout/runner/test_opencode_tools.py" > /dev/null 2>&1; then
  echo "ok    all OpenCode ways deny execute, webfetch, websearch and subagent"
else
  echo "FAIL  all OpenCode ways deny execute, webfetch, websearch and subagent"
  FAIL=1
fi

# Load only the settings function, not the runner's task setup or model invocation.
eval "$(python3 -I - "$ROOT/checkout/runner/run.sh" <<'PY'
import pathlib, sys
runner = pathlib.Path(sys.argv[1]).read_text()
print('opencode_settings() {' + runner.split('opencode_settings() {', 1)[1].split('\nPY\n}', 1)[0] + '\nPY\n}')
PY
)"
STEPS=250
for arm in 0 a b bp c; do
  rm -rf "$OWN/work"
  mkdir -p "$OWN/work" || exit 1
  if [ "$arm" = 0 ]; then
    python3 -I "$ROOT/checkout/runner/setup-way0.py" "$ROOT" "$OWN/work" || exit 1
  elif [ "$arm" = a ]; then
    (cd "$ROOT" && tar cf - go.mod checkout/platform checkout/TEAM-RULES.md arms/a/harness) | (cd "$OWN/work" && tar xf -) || exit 1
    cp "$ROOT/arms/a/harness/opencode.json" "$OWN/work/opencode.json" || exit 1
  else
    exclude=(); [ "$arm" = b ] && exclude=(--exclude checkout/arms/b/plus)
    (cd "$ROOT" && tar cf - "${exclude[@]}" go.mod checkout/platform checkout/TEAM-RULES.md checkout/arms/b) | (cd "$OWN/work" && tar xf -) || exit 1
  fi
  if [ "$arm" = a ] || [ "$arm" = bp ]; then
    harness=arms/a/harness; [ "$arm" = bp ] && harness=checkout/arms/b/plus
    cp "$OWN/work/$harness/AGENTS.md" "$OWN/work/AGENTS.md" || exit 1
    cp -R "$OWN/work/$harness/.opencode" "$OWN/work/.opencode" || exit 1
  fi
  if [ "$arm" != c ]; then opencode_settings "$OWN/work/opencode.json" "$arm" || exit 1; fi
  if [ "$arm" = 0 ] || [ "$arm" = a ]; then
    feature=arms/a/features/readonly-probe
    mkdir -p "$OWN/work/$feature"
  else
    feature=checkout/arms/b/features/readonly-probe
    mkdir -p "$OWN/work/$feature"
    printf '{"route":"GET /readonly-probe"}\n' > "$OWN/work/$feature/feature.json"
    (cd "$OWN/work/checkout/arms/b" && go generate ./features) || exit 1
  fi
  file_mode_paths=$(opencode_settings --file-mode-paths "$arm") || exit 1
  (cd "$OWN/work" && git init -q -b main && git add -A && git -c user.name=experiment -c user.email=experiment@localhost commit -q -m baseline) || exit 1
  chown -R agent: "$OWN" || exit 1
  python3 -I "$ROOT/checkout/runner/readonly.py" protect "$OWN" "$file_mode_paths" || exit 1
  rules="$OWN/work/checkout/TEAM-RULES.md"
  must "$arm: can read a protected file" cat "$rules"
  must "$arm: can enter a protected directory" sh -c 'cd checkout/platform'
  must "$arm: can inspect its git baseline" git status --short
  mustnot "$arm: cp cannot overwrite a protected file" cp /dev/null "$rules"
  mustnot "$arm: shell redirect cannot overwrite a protected file" sh -c 'printf denied > "$1"' sh "$rules"
  mustnot "$arm: python3 cannot overwrite a protected file" python3 -I -c 'import sys; open(sys.argv[1], "w").write("denied")' "$rules"
  mustnot "$arm: cannot chmod a protected file" chmod u+w "$rules"
  mustnot "$arm: cannot unlink a protected file" rm "$rules"
  mustnot "$arm: cp cannot replace a protected file" cp --remove-destination /dev/null "$rules"
  mustnot "$arm: cannot replace a protected ancestor" mv checkout "../checkout-replaced-$arm"
  mustnot "$arm: cannot add a file in a protected directory" touch checkout/platform/denied
  must "$arm: can write in its feature folder" sh -c 'printf writable > "$1/probe.txt"' sh "$feature"
  # The loops of ways A and B+ copy protected folders into the workspace, then write inside the copy (#1514).
  must "$arm: a copy of a protected folder is writable" sh -c 'd=$(mktemp -d) && cp -R "$1" "$d/copy" && mkdir -p "$d/copy/bin" && printf ok > "$d/copy/bin/probe" && rm -rf "$d"' sh "$(dirname "$rules")"
  if [ "$arm" != 0 ] && [ "$arm" != a ]; then
    mustnot "$arm: cannot replace feature.json" cp --remove-destination /dev/null "$OWN/work/$feature/feature.json"
    mustnot "$arm: cannot rename a feature with protected metadata" mv "$feature" "$feature-moved"
    # Force creation of every output (including an absent contracts.go), then overwrite them all on a second pass.
    must "$arm: can remove generated wiring" sh -c 'rm checkout/arms/b/features/*/zz_generated.go checkout/arms/b/service/zz_generated.go'
    must "$arm: can remove its contracts.go" rm "$feature/contracts.go"
    must "$arm: go generate can create wiring and missing contracts" sh -c 'cd checkout/arms/b && go generate ./features'
    must "$arm: go generate can overwrite all wiring" sh -c 'cd checkout/arms/b && go generate ./features'
    must "$arm: can replace generated wiring" python3 -I -c 'import os, pathlib, sys; p = pathlib.Path(sys.argv[1]); t = p.with_suffix(".tmp"); t.write_bytes(p.read_bytes()); os.replace(t, p)' "$feature/zz_generated.go"
  fi
done
if python3 -I "$ROOT/checkout/runner/test_readonly_paths.py"; then
  echo "ok    file-mode lists equal edit/write denials minus loop-written paths for every way"
else
  echo "FAIL  file-mode lists equal edit/write denials minus loop-written paths for every way"
  FAIL=1
fi
rm -rf "$OWN" "$OTHER"
exit $FAIL
