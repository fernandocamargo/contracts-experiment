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
cp "${HARNESS_DIR}/opencode.json" "${REPO_ROOT}/opencode.json"

rm -rf "${REPO_ROOT}/.opencode"
cp -R "${HARNESS_DIR}/.opencode" "${REPO_ROOT}/.opencode"

mkdir -p "${REPO_ROOT}/.opencode/bin"
go build -o "${REPO_ROOT}/.opencode/bin/rulecheck" ./arms/a/harness/tools/rulecheck/cmd/rulecheck

echo "Way A workspace ready: AGENTS.md, opencode.json, .opencode/, and .opencode/bin/rulecheck installed."
