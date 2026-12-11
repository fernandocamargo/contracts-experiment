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
rm -rf "${REPO_ROOT}/.opencode"
cp -R "${PLUS}/.opencode" "${REPO_ROOT}/.opencode"
mkdir -p "${REPO_ROOT}/.opencode/bin"
go build -o "${REPO_ROOT}/.opencode/bin/contractcheck" ./checkout/arms/b/plus/contractcheck
echo "Way B+ workspace ready: AGENTS.md, .opencode/, and .opencode/bin/contractcheck installed."
