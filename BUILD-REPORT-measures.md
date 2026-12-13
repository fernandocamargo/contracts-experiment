# Build report: runner measures and way-C smoke

Implemented on branch `measures`; all changes are uncommitted. No files in `checkout/arms/` changed.

## Files changed

- `checkout/runner/score.py`: training-gap extraction, driver-summary measures, and `--measures` to refresh existing scores without rerunning checks.
- `checkout/runner/report.py`: all five ways in the comparison table, the training-gap sequence and trend, common edit-error counts, and way-C measures.
- `checkout/runner/smoke.sh`: opt-in `c` dispatch; defaults remain `0 a b bp`.
- `checkout/runner/smoke-c.py`: public-example preparation, one driver invocation with a 20-call limit, and the record/transport gate.
- `checkout/runner/test_measures.py`: handwritten transcript and summary fixtures, plus stubbed smoke tests.
- `.gitignore`: excludes the requested `.build-measures/` cache, temporary files, and local test dependencies.
- `BUILD-REPORT-measures.md`: this report.

## How the training-gap measure works

For ways `b` and `bp`, `summary.json` now contains `training_gap` with `counts`, `slope`, `first`, `last`, and `truncated`.

The scorer reads completed/error `tool_use` records in `agent/*.jsonl`. It recognizes shell invocations of `go generate`, direct `go run ./cmd/generate` excluding `-slots`, and `check.sh`. Quoted mentions in `echo` or file reads do not count as invocations. It also reads the plugin's `[harness post-edit check]` report after an edit, write, or patch. B+'s loop checks come from `check_finish` events and their individual `check-round-N.log` files. Copied final/latest logs and hook timing records do not create extra observations. Repeated tool call IDs are counted once.

Each check contributes its observed vocabulary-error count, including zero when generation succeeds and a later compiler or test check fails. Separate emitted `the build stopped` blocks in one shell result contribute separate observations. Observations are ordered by tool completion/event timestamps and loop timestamps, with stable source order as the fallback.

Vocabulary errors are matched against the generator's actual diagnostic forms:

- Under a `(feature NAME):` header: missing types, types that take a contract's name, missing contracts, wrong contract signatures, `Input must be a struct`, and `Input.FIELD` binding/tag errors.
- Under a `feature.json:` header: feature-setting validation bullets, excluding folder-name errors. Inline unknown-field/type-decoding errors and duplicate route/topic diagnostics also count.
- Continuation lines such as `Declare it as:` do not count again. Compiler diagnostics, Go syntax errors, test failures, arbitrary prose, and generic file/JSON-syntax failures do not count.

`slope` is the ordinary least-squares slope against the zero-based check index, in errors per check. Fewer than two checks gives a null slope; no checks gives an empty sequence and null endpoints. The fixture `[3, 1, 0]` produces first `3`, last `0`, and slope `-1.5`. Recognized checker truncation markers set `truncated: true`; those counts only describe visible diagnostics.

## Way-C measures and smoke

The scorer takes `calls`, `failed_answers`, `repeated_helpers`, `edit_errors`, `unassigned_share`, and `variant` from `agent/summary.json`. Driver `status` is preserved as `driver_status`, separate from the runner's exit/build outcome. Driver counters take precedence over transcript-derived counters. The report displays all failure-kind counts, repeated helpers, status, calls, and unassigned share beside the shared build/check, elapsed-time, lines, tokens, and edit-error measures.

`smoke.sh <alias> c` uses the existing public-example preparation helper on `capture-payment`, in a temporary copy. It removes the example's contracts/generated source through that helper, builds the driver, and invokes it once with `-calls 20 -timeout 300s`. Inherited diagnostic variants are cleared. A non-pass or nonzero driver exit is acceptable when there is a readable, nonempty call record and summary with calls. Missing/malformed records or any transport failure in either the summary or call records fail the smoke. Successful temporary runs are removed; failed runs retain their files at the printed path. Way C remains outside the default list.

## Validation

All commands ran from `/Users/fernando.camargo/_dev/contracts-experiment-measures` with:

```bash
export GOCACHE=/Users/fernando.camargo/_dev/contracts-experiment-measures/.build-measures/gocache
export TMPDIR=/Users/fernando.camargo/_dev/contracts-experiment-measures/.build-measures/tmp
export PYTHONDONTWRITEBYTECODE=1
```

The system interpreter initially lacked the existing qualification suite's `jsonschema` dependency. Its pinned requirements were installed locally, without changing repository dependency files:

```bash
PIP_DISABLE_PIP_VERSION_CHECK=1 python3 -m pip install \
  --target .build-measures/python --cache-dir .build-measures/pip --no-compile \
  -r checkout/runner/qualify/requirements.txt
```

Checks:

```bash
PYTHONPATH="$PWD/.build-measures/python" QUALIFY_GO_CHECK=1 \
  python3 -m unittest discover -s checkout/runner -p 'test_*.py'
# 40 tests passed, including the optional offline compilation of all 20 qualification exercise packages.

GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local go test ./checkout/runner/rules
# Passed compilation; this package has no test files.

bash -n checkout/runner/smoke.sh
# Passed; this is the only changed shell script.

git diff --check
# Passed.

git diff --name-only -- checkout/arms
# Empty.
```

The new tests cover no invocation, zero vocabulary errors, falling counts, compiler/test exclusions, feature-field and tag diagnostics, duplicate call records, timestamp ordering, B+ loop checks, output truncation, repeated visible generator failures, preservation of existing scores during refresh, authoritative way-C summaries, and the shared comparison table. Smoke tests invoke the actual shell entry point with executable build/driver stubs: a recorded budget stop passes, while transport failure and a missing record fail. No live inference or service was started.

## Command for recorded runs

For each recorded run, replace the placeholder with its run folder. Multiple run folders may follow `--measures`:

```bash
python3 -I checkout/runner/score.py --measures \
  runs/checkout/REPLACE_WITH_RECORDED_RUN_ID
python3 -I checkout/runner/report.py REPLACE_WITH_BATCH_NAME
```

To refresh every recorded run listed in a selected batch:

```bash
batch='REPLACE_WITH_BATCH_NAME'
while IFS= read -r run || [ -n "$run" ]; do
  [ -n "$run" ] || continue
  python3 -I checkout/runner/score.py --measures "runs/checkout/$run"
done < "runs/checkout/batches/$batch.txt"
python3 -I checkout/runner/report.py "$batch"
```

Refresh updates only the measures in the existing top-level `summary.json`; it preserves existing build/hidden-check results and other fields. It reads no hidden expectations and executes no build, test, or driver. Recorded runs were not inspected or refreshed during this work.

## Gaps

- Capped output supplies visible error counts, not a reconstruction of omitted diagnostics; the score/report flags recognized truncation. Redacted/discarded output and missing loop logs cannot be recovered.
- Silent repeated generation inside a single shell result, opaque scripts/loops, and redirected output have no distinct trace boundaries. They cannot provide an exact per-invocation sequence through this extractor; separate emitted failure blocks are handled. Per-invocation telemetry would be needed for those cases.
- Missing timestamps fall back to deterministic source order rather than a reconstructed chronology.
- When a driver's summary is absent or unreadable, existing transcript counters remain available during normal scoring, but driver status and repeated-helper counts are null.
- The live way-C smoke and rescoring of recorded runs remain for the curator. Only the smoke's preparation/dispatch/record gate was exercised with stubs.
