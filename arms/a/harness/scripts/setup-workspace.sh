#!/usr/bin/env bash
set -euo pipefail

# Overlay Way A harness files from arms/a/harness/ into the repository root
# of a fresh experiment workspace, and pre-build the rulecheck binary.

REPO_ROOT="$(pwd)"
HARNESS_DIR="${REPO_ROOT}/arms/a/harness"

if [[ ! -f "${REPO_ROOT}/go.mod" || ! -d "${HARNESS_DIR}" ]]; then
  echo "ERROR: run setup-workspace.sh from the repository root (go.mod and arms/a/harness must exist)." >&2
  exit 1
fi

cp "${HARNESS_DIR}/AGENTS.md" "${REPO_ROOT}/AGENTS.md"

# Preserve runner-added opencode.json fields (such as permission.external_directory or provider overrides)
# when opencode.json already exists in the workspace.
if [[ -f "${REPO_ROOT}/opencode.json" ]] && command -v python3 >/dev/null 2>&1; then
  python3 - "${HARNESS_DIR}/opencode.json" "${REPO_ROOT}/opencode.json" <<'PY'
import json, sys

base_path, dst_path = sys.argv[1], sys.argv[2]
with open(base_path, "r", encoding="utf-8") as f:
    base = json.load(f)
try:
    with open(dst_path, "r", encoding="utf-8") as f:
        existing = json.load(f)
except Exception:
    existing = {}

def merge(defaults, override):
    if isinstance(defaults, dict) and isinstance(override, dict):
        out = dict(defaults)
        for k, v in override.items():
            if k in out:
                out[k] = merge(out[k], v)
            else:
                out[k] = v
        return out
    return override

merged = merge(base, existing)
with open(dst_path, "w", encoding="utf-8") as f:
    json.dump(merged, f, indent=2)
    f.write("\n")
PY
else
  cp "${HARNESS_DIR}/opencode.json" "${REPO_ROOT}/opencode.json"
fi

rm -rf "${REPO_ROOT}/.opencode"
cp -R "${HARNESS_DIR}/.opencode" "${REPO_ROOT}/.opencode"

mkdir -p "${REPO_ROOT}/.opencode/bin"
go build -o "${REPO_ROOT}/.opencode/bin/rulecheck" ./arms/a/harness/tools/rulecheck/cmd/rulecheck

echo "Way A workspace ready: AGENTS.md, opencode.json, .opencode/, and .opencode/bin/rulecheck installed."
