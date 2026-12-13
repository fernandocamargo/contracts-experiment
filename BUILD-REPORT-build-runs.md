# Build-run measure (#1518)

Implemented on the existing `build-runs` branch. No commit was made and no model or Ollama process was started. All work and test artifacts stayed in this worktree, with `TMPDIR=/Users/fernando.camargo/_dev/contracts-experiment-build-runs/.build-runs/tmp`.

Files changed:

- `checkout/runner/score.py`: adds `build_runs` to `measures`, so normal scoring and `--measures` refreshes populate it for every way.
- `checkout/runner/report.py`: shows the measure in task cells and adds a table grouped by model and way, beside full-pass rates. That table includes every valid run, including repeated runs of the same task.
- `checkout/runner/test_build_runs.py`: adds 16 tests using handmade transcripts and temporary run records.
- `.gitignore`: ignores the worktree-local `.build-runs/` environment, caches, temporary files, and test log.
- `BUILD-REPORT-build-runs.md`: this report.

The score stores `build_runs.agent` and `build_runs.harness` separately. Each has `build`, `vet`, `test`, `generate`, and `check` counts. The remaining fields are `edited`, `build_after_last_edit`, and `test_after_last_edit`. Way C stores `build_runs: null`, rendered as “not applicable”. Scores without a refreshed measure show “not measured”.

Agent counts use the existing qualification verdict's lifecycle deduplication, completed/error handling, shell parser, shell-edit recognition, and Go test-output evidence. Transcript events are ordered by timestamp, with tool end time and record order as fallbacks. Each accepted shell call counts once per command category; two `go test` invocations inside one shell call count as one test-bearing call. One call containing a build and a test counts in both categories.

The command categories are decided as follows:

- `build`, `vet`, and `test` recognize the corresponding `go` subcommand, including `go -C directory ...`.
- `test` additionally requires recognizable Go test output, including failing and JSON test output. Successful tests are not required. A command string by itself is insufficient evidence.
- `generate` recognizes `go generate`, `go run` of a `cmd/generate` directory or its `main.go`, and a direct executable named `generate`. Generator slot-listing calls with `-slots` are excluded, matching the existing training-gap measure.
- `check` recognizes execution of `check.sh`, directly or through a shell, for ways A and B+.

The shared parser unwraps `sh -c`, `bash -c`, and its other supported wrappers. Known skipped branches such as `false && go test`, literal false `if` branches, and `true || ...` do not count. Reading a script or echoing a command does not count. Denied, incomplete, and errored tool calls do not count. A completed shell command whose Go tests fail still counts.

Completed edit/write/patch calls and the shell mutations recognized by the qualification code reset both after-edit flags. A later accepted agent build or test sets its flag; another edit resets it. Without an edit both flags are false. Shell actions preserve their order within a call. Combined output cannot establish which repeated check ran on either side of an edit, so those ambiguous calls receive no after-edit credit for that category.

An agent's `check.sh` call also supplies after-edit evidence when its stages can be established: Way A starts with the build; the check's success or explicit test-failure section establishes testing; Way B+'s generator failure establishes neither a build nor a test. Script subprocesses are not expanded into the numeric agent command counts: the script remains a `check` call.

Harness accounting uses completed `check_finish` events in `agent/loop-events.ndjson`, deduplicating repeated events. It does not count `check_start` as execution or count copied `check.log` and `check-final.log` files as extra checks. Post-edit commands come from `hook-events.ndjson` steps when available, otherwise from the marked post-edit reports and the hooks' known short-circuit order. Hook records and their transcript reports are not counted twice. They never increase agent counts or after-edit flags. The scorer's final build and hidden-test grading files do not supply agent counts.

Way A's legacy loop has no per-invocation telemetry. Its normal-completion footer establishes `repair rounds + 2` harness checks: one loop attempt per phase, followed by its final check. Its repair-limit footer establishes `repair rounds + 1`. An overwritten `check.log` without enough footer evidence leaves the loop count unknown (`null`, rendered as “unknown”), rather than reporting zero or guessing. The shell classification otherwise retains the qualification parser's limits for unknown conditions and combined command output; this measure does not add process-level tracing.

The model/way table reports, for each agent command, runs containing that command / measured runs, followed by total shell calls in parentheses. It also shows harness counts and the build/test-after-edit shares. Invalid provider runs are excluded. Existing pass results and training-gap/driver measures remain intact when refreshing measures.

Validation used Python 3.14.7 and Go 1.27.5. The pinned qualification dependency was installed in a local virtual environment:

```sh
export TMPDIR=/Users/fernando.camargo/_dev/contracts-experiment-build-runs/.build-runs/tmp
/opt/homebrew/bin/python3 -m venv .build-runs/venv
.build-runs/venv/bin/python -m pip install --disable-pip-version-check --cache-dir .build-runs/pip-cache -r checkout/runner/qualify/requirements.txt
```

The final full-suite command was:

```sh
export TMPDIR=/Users/fernando.camargo/_dev/contracts-experiment-build-runs/.build-runs/tmp
export PATH=/Users/fernando.camargo/_dev/contracts-experiment-build-runs/.build-runs/venv/bin:$PATH
export PYTHONPYCACHEPREFIX=/Users/fernando.camargo/_dev/contracts-experiment-build-runs/.build-runs/pycache
export GOCACHE=/Users/fernando.camargo/_dev/contracts-experiment-build-runs/.build-runs/gocache
export GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off QUALIFY_GO_CHECK=1
python -m unittest discover -s checkout/runner -p 'test_*.py' -v > .build-runs/tests-runner.log 2>&1
```

Result: **89 tests passed, zero failures, errors, or skips** (26.902 seconds). This includes offline compilation of all 20 qualification exercises and the real-generator diagnostic round-trip tests. The new tests cover all six requested transcript cases, plus lifecycle updates, generator forms, shell edits, script evidence, hook separation, legacy loop recovery, report aggregation, and `--measures` backfilling all five ways while preserving existing scores. The complete log is `.build-runs/tests-runner.log`.

`git diff --check` passed. The first discovery attempt used the system Python, which lacked `jsonschema`, and the default discovery pattern also imported the `tests_record.py` command-line script. The local environment and explicit `test_*.py` pattern resolved those setup issues.

No experiment records were read or refreshed; refresh tests used handmade records under the requested temporary directory. No files in `arms/` or `checkout/arms/` were changed. The excluded source and run directories were not inspected.
