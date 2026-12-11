#!/usr/bin/env bash
set -euo pipefail
# Overlay way B+'s harness files into the workspace root, and build contractcheck once.
REPO_ROOT="$(pwd)"
PLUS="${REPO_ROOT}/checkout/arms/b/plus"
if [[ ! -f "${REPO_ROOT}/go.mod" || ! -d "${PLUS}" ]]; then
  echo "ERROR: run setup-workspace.sh from the repository root." >&2
  exit 1
fi
cp "${PLUS}/AGENTS.md" "${REPO_ROOT}/AGENTS.md"
# Way B+'s OpenCode settings (compaction, tool output) go into the workspace's opencode.json. The keys that the runner
# wrote there (permissions, providers) win: way A's designer's improvement for both ways (#1407).
python3 -I - "${PLUS}/opencode.json" "${REPO_ROOT}/opencode.json" <<'PY'
import json, os, sys
base, target = sys.argv[1], sys.argv[2]
def merge(defaults, override):
    if isinstance(defaults, dict) and isinstance(override, dict):
        out = dict(defaults)
        for key, value in override.items():
            out[key] = merge(out[key], value) if key in out else value
        return out
    return override
existing = json.load(open(target)) if os.path.exists(target) else {}
open(target, "w").write(json.dumps(merge(json.load(open(base)), existing), indent=2) + "\n")
PY
rm -rf "${REPO_ROOT}/.opencode"
cp -R "${PLUS}/.opencode" "${REPO_ROOT}/.opencode"
mkdir -p "${REPO_ROOT}/.opencode/bin"
go build -o "${REPO_ROOT}/.opencode/bin/contractcheck" ./checkout/arms/b/plus/contractcheck
echo "Way B+ workspace ready: AGENTS.md, .opencode/, and .opencode/bin/contractcheck installed."
