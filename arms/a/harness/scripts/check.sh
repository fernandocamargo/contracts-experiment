#!/usr/bin/env bash
set -euo pipefail

# Deterministic verification gate for Way A:
#   1. go build ./...
#   2. go vet ./...
#   3. rulecheck (custom Go AST linter encoding TEAM-RULES.md)
#   4. Non-empty test check on all feature packages (outside platform & harness)
#   5. go test -race -count=1 (feature + platform packages by default; pass --all to include harness tests)
#
# Output is capped to keep context compact for 32K-64K local models.

RUN_ALL=0
if [[ "${1:-}" == "--all" ]]; then
  RUN_ALL=1
fi

MAX_LINES="${CHECK_MAX_LINES:-60}"
FAILED=0
REPORT=""

append_section() {
  local title="$1"
  local body="$2"
  REPORT+=$'\n'"=== ${title} ==="$'\n'"${body}"$'\n'
}

print_capped() {
  local text="$1"
  local total
  total=$(printf '%s\n' "${text}" | wc -l | tr -d ' ')
  if (( total > MAX_LINES )); then
    printf '%s\n' "${text}" | head -n "${MAX_LINES}"
    echo "... ($((total - MAX_LINES)) more lines truncated; run the failing step directly to see full output)"
  else
    printf '%s\n' "${text}"
  fi
}

# 1. Build (stop early on compile errors so downstream tools do not echo duplicates)
if ! BUILD_OUT=$(go build ./... 2>&1); then
  append_section "FAIL: go build ./..." "${BUILD_OUT}"
  print_capped "${REPORT}"
  exit 1
fi

# 2. Vet
if ! VET_OUT=$(go vet ./... 2>&1); then
  FAILED=1
  append_section "FAIL: go vet ./..." "${VET_OUT}"
fi

# 3. Custom TEAM-RULES AST linter
if [[ -x ".opencode/bin/rulecheck" ]]; then
  LINT_CMD=(".opencode/bin/rulecheck" ".")
else
  LINT_CMD=("go" "run" "./arms/a/harness/tools/rulecheck/cmd/rulecheck" ".")
fi

if ! LINT_OUT=$("${LINT_CMD[@]}" 2>&1); then
  FAILED=1
  append_section "FAIL: rulecheck" "${LINT_OUT}"
fi

# 4. Require at least one *_test.go file in every feature package (outside checkout/platform & arms/a/harness)
MISSING_TESTS=""
while IFS=' ' read -r pkg internal_n external_n; do
  [[ -z "${pkg}" ]] && continue
  if [[ "${pkg}" == *"/checkout/platform"* || "${pkg}" == *"/arms/a/harness"* ]]; then
    continue
  fi
  if (( internal_n + external_n == 0 )); then
    MISSING_TESTS+="${pkg}: no *_test.go files | FIX: Add unit/concurrency tests using memory.NewWorld() (see arms/a/harness/examples/capture/capture_test.go)."$'\n'
  fi
done < <(go list -f '{{.ImportPath}} {{len .TestGoFiles}} {{len .XTestGoFiles}}' ./... 2>/dev/null || true)

if [[ -n "${MISSING_TESTS}" ]]; then
  FAILED=1
  append_section "FAIL: missing feature tests" "${MISSING_TESTS%$'\n'}"
fi

# 5. Race-enabled tests (no test cache). Default skips already-verified harness packages for fast loops.
TEST_PKGS=()
if (( RUN_ALL == 1 )); then
  TEST_PKGS=("./...")
else
  while IFS= read -r pkg; do
    [[ -n "${pkg}" ]] && TEST_PKGS+=("${pkg}")
  done < <(go list ./... 2>/dev/null | grep -v '/arms/a/harness/' || true)
  if (( ${#TEST_PKGS[@]} == 0 )); then
    TEST_PKGS=("./...")
  fi
fi

if ! TEST_OUT=$(go test -race -count=1 "${TEST_PKGS[@]}" 2>&1); then
  FAILED=1
  COMPACT_TEST=$(printf '%s\n' "${TEST_OUT}" | grep -E '^(---|FAIL|panic:|WARNING: DATA RACE|[[:space:]]+[a-zA-Z0-9_.-]+\.go:[0-9]+:)' || printf '%s\n' "${TEST_OUT}")
  append_section "FAIL: go test -race -count=1" "${COMPACT_TEST}"
fi

if (( FAILED != 0 )); then
  print_capped "${REPORT}"
  exit 1
fi

echo "ALL CHECKS PASSED (go build, go vet, rulecheck, feature tests, go test -race)"
