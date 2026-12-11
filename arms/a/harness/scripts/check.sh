#!/usr/bin/env bash
set -euo pipefail

# Deterministic verification gate for Way A (Survey 2 T1, T6, M6):
#   1. go build ./...
#   2. go vet ./...
#   3. rulecheck (custom Go AST linter encoding TEAM-RULES.md)
#   4. CONFLICT.md escape hatch validation (when spec directly conflicts with TEAM-RULES.md)
#   5. Feature implementation, non-stub, and non-empty *_test.go / Test* check
#      (enforced on default runs; --all also tests harness packages on a clean harness repo)
#   6. go test -race -count=1 (feature + platform packages by default; --all includes harness tests)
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

# 4. Escape hatch: valid CONFLICT.md stops cleanly without requiring feature code (Survey 2 M6).
if [[ -f "CONFLICT.md" ]]; then
  NONEMPTY_LINES=$(grep -cvE '^[[:space:]]*$' CONFLICT.md || true)
  if (( NONEMPTY_LINES >= 2 )) && grep -qiE '(\bR0?[1-9]\b|\bR[12][0-9]\b|\bRule[[:space:]]+[0-9]+|TEAM-RULES\.md)' CONFLICT.md; then
    if (( FAILED != 0 )); then
      print_capped "${REPORT}"
      exit 1
    fi
    echo "CONFLICT REPORTED (CONFLICT.md cites a TEAM-RULES.md conflict; build, vet, and rulecheck clean)"
    exit 0
  else
    FAILED=1
    append_section "FAIL: invalid CONFLICT.md" \
      "CONFLICT.md exists but must name the conflicting TEAM-RULES.md rule (e.g. R09) and explain the conflict in at least 2 lines | FIX: Cite the specific rule and conflicting requirement in CONFLICT.md, or remove CONFLICT.md and implement the feature."
  fi
fi

# 5. Require at least one implemented, non-stub feature package with real Test* functions
#    outside checkout/platform and arms/a/harness (Survey 2 item 8).
FEATURE_CODE_PKGS=0
MISSING_IMPL=""
MISSING_TESTS=""
UNFINISHED_STUBS=""

while IFS=$'\t' read -r pkg pkg_dir go_n internal_n external_n; do
  [[ -z "${pkg}" ]] && continue
  if [[ "${pkg}" == *"/checkout/platform"* || "${pkg}" == *"/arms/a/harness"* ]]; then
    continue
  fi

  if (( go_n == 0 )); then
    MISSING_IMPL+="${pkg}: has no non-test .go implementation files | FIX: Add the feature implementation in this package."$'\n'
  else
    FEATURE_CODE_PKGS=$(( FEATURE_CODE_PKGS + 1 ))
    # Guard against unimplemented stubs left in feature code.
    if [[ -d "${pkg_dir}" ]]; then
      STUB_HITS=$(grep -rnEi '(panic\([[:space:]]*"[^"]*(not implemented|todo)[^"]*"[[:space:]]*\)|errors\.New\([[:space:]]*"[^"]*not implemented[^"]*"[[:space:]]*\))' --include='*.go' --exclude='*_test.go' "${pkg_dir}" 2>/dev/null || true)
      if [[ -n "${STUB_HITS}" ]]; then
        UNFINISHED_STUBS+="${STUB_HITS}"$'\n'
      fi
    fi
  fi

  if (( internal_n + external_n == 0 )); then
    MISSING_TESTS+="${pkg}: no *_test.go files | FIX: Add unit/concurrency tests using memory.NewWorld() (see arms/a/harness/examples/capture/capture_test.go)."$'\n'
  else
    TEST_LIST=$(go test -list '^Test' "${pkg}" 2>/dev/null || true)
    if ! printf '%s\n' "${TEST_LIST}" | grep -q '^Test'; then
      MISSING_TESTS+="${pkg}: *_test.go defines zero Test* functions | FIX: Add func Test*(t *testing.T) tests exercising the feature and applicable TEAM-RULES.md rules."$'\n'
    fi
  fi
done < <(go list -f '{{.ImportPath}}	{{.Dir}}	{{len .GoFiles}}	{{len .TestGoFiles}}	{{len .XTestGoFiles}}' ./... 2>/dev/null || true)

if (( RUN_ALL == 0 && FEATURE_CODE_PKGS == 0 )); then
  FAILED=1
  append_section "FAIL: no feature implementation found" \
    "No feature Go package exists outside checkout/platform and arms/a/harness | FIX: Implement the feature package and *_test.go tests per the specification (or write CONFLICT.md only if the spec directly conflicts with checkout/TEAM-RULES.md)."
fi

if [[ -n "${MISSING_IMPL}" ]]; then
  FAILED=1
  append_section "FAIL: missing feature implementation" "${MISSING_IMPL%$'\n'}"
fi

if [[ -n "${UNFINISHED_STUBS}" ]]; then
  FAILED=1
  append_section "FAIL: unfinished feature stub" "${UNFINISHED_STUBS%$'\n'}"
fi

if [[ -n "${MISSING_TESTS}" ]]; then
  FAILED=1
  append_section "FAIL: missing feature tests" "${MISSING_TESTS%$'\n'}"
fi

# 6. Race-enabled tests (no test cache). Default skips already-verified harness packages for fast loops.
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
