#!/usr/bin/env bash
set -euo pipefail
# Way B+'s checks, run from the repository root: the generator, the compiler, go vet, contractcheck, unfinished
# features, and the features' tests under the race detector. Prints ALL CHECKS PASSED, or the failures.
MAX_LINES="${CHECK_MAX_LINES:-60}"
FAILED=0
REPORT=""
append_section() { REPORT+=$'\n'"=== $1 ==="$'\n'"$2"$'\n'; }
print_capped() {
  local total
  total=$(printf '%s\n' "$1" | wc -l | tr -d ' ')
  if (( total > MAX_LINES )); then
    printf '%s\n' "$1" | head -n "${MAX_LINES}"
    echo "... ($((total - MAX_LINES)) more lines truncated; run the failing step directly to see full output)"
  else
    printf '%s\n' "$1"
  fi
}
FEATURES=checkout/arms/b/features

if ! GEN_OUT=$(cd checkout/arms/b && go generate ./features 2>&1); then
  append_section "FAIL: go generate ./features (the build's check of the contracts)" "${GEN_OUT}"
  print_capped "${REPORT}"
  exit 1
fi
if ! BUILD_OUT=$(go build ./... 2>&1); then
  append_section "FAIL: go build ./..." "${BUILD_OUT}"
  print_capped "${REPORT}"
  exit 1
fi
if ! VET_OUT=$(go vet ./checkout/arms/b/... 2>&1); then
  FAILED=1
  append_section "FAIL: go vet" "${VET_OUT}"
fi
LINT=(go run ./checkout/arms/b/plus/contractcheck)
[[ -x .opencode/bin/contractcheck ]] && LINT=(.opencode/bin/contractcheck)
if ! LINT_OUT=$("${LINT[@]}" "${FEATURES}" 2>&1); then
  FAILED=1
  append_section "FAIL: contractcheck" "${LINT_OUT}"
fi
UNFINISHED=""
for dir in "${FEATURES}"/*/; do
  dir="${dir%/}"
  [[ "$(basename "${dir}")" == "check" ]] && continue
  if [[ -f "${dir}/REQUEST.md" ]]; then continue; fi
  if ! ls "${dir}"/*.go >/dev/null 2>&1; then
    UNFINISHED+="${dir}: no contracts and no REQUEST.md | FIX: write the contracts, or REQUEST.md when no contract fits (REFERENCE.md Part 6)."$'\n'
  elif grep -l "not decided yet" "${dir}"/contracts.go >/dev/null 2>&1; then
    UNFINISHED+="${dir}/contracts.go: a contract is still a stub ('not decided yet') | FIX: write its decision (REFERENCE.md)."$'\n'
  fi
done
if [[ -n "${UNFINISHED}" ]]; then
  FAILED=1
  append_section "FAIL: unfinished features" "${UNFINISHED%$'\n'}"
fi
if ! TEST_OUT=$(go test -race -count=1 "./${FEATURES}/..." 2>&1); then
  FAILED=1
  append_section "FAIL: go test -race ./${FEATURES}/..." "$(printf '%s\n' "${TEST_OUT}" | grep -v '^ok ' | grep -v 'no test files')"
fi
if (( FAILED == 1 )); then
  print_capped "${REPORT}"
  exit 1
fi
echo "ALL CHECKS PASSED (go generate, go build, go vet, contractcheck, unfinished features, go test -race)"
