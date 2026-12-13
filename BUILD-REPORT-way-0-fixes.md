# Build report: way 0 fixes

Completed the four changes on branch `way-c`, starting from `9d51eb6`. No commit was made. Temporary work used `TMPDIR=/Users/fernando.camargo/_dev/contracts-experiment-wayc/.build-wayc/tmp`.

Files changed:

- `checkout/runner/setup-way0.py`: validates the exact contents of `AGENTS.md` lines 17 and 30 before copying any file, naming the line in a `ValueError` if it differs or is missing. Appends a blank line, the verbatim heading from line 13, a blank line, and the verbatim table from lines 17–30 to the copied `KIT-API.md`. All text reads and writes explicitly use `encoding="utf-8"`; allowlisted files continue to be copied as bytes.
- `checkout/runner/run.sh`: adds only the requested protection sentence to way 0's first message.
- `checkout/runner/smoke.sh`: changes the documented and actual default ways to `0 a b bp`. Its existing plugin-presence check already skips the after-edit requirement for bare ways 0 and B.
- `checkout/runner/test_ways_0_and_c.py`: verifies the independent allowlist, all seven excluded names, the exact appended heading and table, setup under `LC_ALL=C` and `LANG=C` with Python UTF-8 mode disabled, and rejection of changed lines 17 and 30 before copying.
- `BUILD-REPORT-way-0-fixes.md`: this report.

Validation commands used the `TMPDIR` above:

| Command | Result |
|---|---|
| `PYTHONDONTWRITEBYTECODE=1 python3 -m pytest -p no:cacheprovider checkout/runner/test_ways_0_and_c.py` | Unavailable: `No module named pytest`; used the brief's unittest fallback. |
| `PYTHONDONTWRITEBYTECODE=1 python3 -m unittest checkout/runner/test_ways_0_and_c.py` | PASS: 5 tests, including both boundary subtests. |
| `bash -n checkout/runner/run.sh checkout/runner/smoke.sh` | PASS. |
| `PYTHONDONTWRITEBYTECODE=1 python3 .build-wayc/check-smoke-way0.py` | PASS: a local runner stub exercised the copied smoke script's defaults in order `0 a b bp`. Ways 0 and B passed without plugins or after-edit output; A and B+ supplied a fixture plugin and matching output. |
| `git diff --check` | PASS. |

The new setup tests were also run before the implementation change: they detected the missing heading, the ASCII decoding failure in the C locale, and the missing boundary validation. The smoke fixture helper is an ignored build artifact under `.build-wayc/`; it invokes no real runner or service.

No OpenCode or model was run. No files in `checkout/hidden/`, `checkout/tasks/`, `checkout/cmd/` or `runs/` were read. No files in `checkout/arms/c/` or `arms/a/` were changed. Live smoke execution remains untested, as required by the brief.

Way 0's new first message follows. `<task text>` and `<feature name>` stand for the runtime task text and `$NAME`; the final working instruction is shown expanded.

```text
You work in a Go service. Write this feature.

<task text>

## In this repository

Write the feature in the folder arms/a/features/<feature name>/, as one Go package.
Read arms/a/harness/KIT-API.md and checkout/TEAM-RULES.md first, then the examples in arms/a/harness/examples/.
Do not edit checkout/platform/, checkout/TEAM-RULES.md or arms/a/harness/.
When you finish, run: go build ./... && go test ./arms/a/features/<feature name>/...

Work with your tools now: read the files you need, edit the code, and run the build. Do not stop to describe a plan. Do not stop until the build passes.
```
