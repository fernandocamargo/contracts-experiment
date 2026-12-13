#!/bin/bash
# Proves the isolation on a rented machine, after setup.sh and before any batch. Run as root from the repository.
# The agent user must not read the repository, list the cells or read another cell, and must reach its own cell,
# its tools and the Ollama server. Prints one line per check, and exits 1 if any check fails.
set -u
ROOT=$(cd "$(dirname "$0")/../../.." && pwd)
. /etc/experiment.env
FAIL=0
OWN=/srv/cells/isolation-own; OTHER=/srv/cells/isolation-other
mkdir -p "$OWN/work" "$OWN/home" "$OTHER" && echo secret > "$OTHER/file" && chmod 700 "$OTHER" && chown -R agent: "$OWN"
as_agent() { (cd "$OWN/work" && runuser -u agent -- env HOME="$OWN/home" GOPATH=/srv/go/gopath GOCACHE=/srv/go/gocache "$@") > /dev/null 2>&1; }
must() { if as_agent "${@:2}"; then echo "ok    $1"; else echo "FAIL  $1"; FAIL=1; fi; }
mustnot() { if as_agent "${@:2}"; then echo "FAIL  $1"; FAIL=1; else echo "ok    $1"; fi; }
mustnot "cannot read the hidden tests" cat "$ROOT/checkout/hidden/expected.json"
mustnot "cannot list the repository" ls "$ROOT"
mustnot "cannot list the cells" ls /srv/cells
mustnot "cannot read another cell" cat "$OTHER/file"
must "can write its own cell" touch "$OWN/work/probe"
must "can run go" go version
must "can run opencode" opencode --version
must "can reach ollama" curl -fsS http://127.0.0.1:11434/api/version
if python3 -I "$ROOT/checkout/runner/test_opencode_tools.py" > /dev/null 2>&1; then
  echo "ok    all OpenCode ways deny execute, webfetch, websearch and subagent"
else
  echo "FAIL  all OpenCode ways deny execute, webfetch, websearch and subagent"
  FAIL=1
fi
rm -rf "$OWN" "$OTHER"
exit $FAIL
