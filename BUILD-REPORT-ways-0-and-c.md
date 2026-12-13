# Build report: ways 0 and C

Work is confined to this worktree on branch `way-c`. No commit was made. No experiment task, hidden test, task-generator source, or existing recorded run was read or executed.

The manifest, driver stages, schemas, reference/example tables, checks, repairs, records, runner integration, and scoring are implemented. The perfect-order diagnostic stops explicitly because its public task-generator adapter cannot be implemented under the brief's prohibition on reading that generator. The other four diagnostic variants are implemented.

## 1. Files

Changed:

- `.gitignore`: ignores this build's temporary `.build-wayc/` cells, logs, binaries, and Go cache.
- `checkout/arms/b/cmd/generate/main.go`: `-slots` entry point; normal generation remains the default.
- `checkout/runner/run.sh`: ways `0` and `c`, way 0's bare configuration and prompt, external C binaries invoked inside `sandboxed()`, and mapping the new arms to the existing evaluation glue.
- `checkout/runner/score.py`: import-safe fixture testing, new-arm records, six failure counts, call counts, uncovered-text share, variants, and edit errors.

Added:

- `checkout/arms/b/cmd/generate/slots.go`, `slots_test.go`: manifest, vocabulary order, pipeline groups, optional slots, saga groups, and projection ordering.
- `checkout/runner/setup-way0.py`, `test_ways_0_and_c.py`: explicit workspace allowlist, verbatim example map, configuration and scorer tests.
- `checkout/arms/c/go.mod`, `go.sum`, `README.md`, `examples-dry-run.py`.
- `checkout/arms/c/cmd/drive/main.go`, `cmd/interpret/main.go`.
- `checkout/arms/c/driver/{schema,knowledge,model,source,checks,drive}.go`.
- `checkout/arms/c/driver/{schema,model,source,checks,variants}_test.go`.
- `checkout/arms/c/driver/schemas/{order,declarations,fill}.schema.json`: the three specified schemas, narrowed in code for the manifest and group.
- `checkout/arms/c/driver/data/REFERENCE.md` and `data/<example>/{feature.json,contracts.go.txt}` for all nine examples: frozen public data embedded in the binary. Tests compare every snapshot with its original, and every selected reference section is verbatim. The nine names are `capture-payment`, `change-address`, `hold-seats`, `show-product`, `import-catalogue`, `payment-events`, `customer-orders`, `list-customer-orders`, and `place-order`.
- This report.

No original file in way A, way B's runtime, the platform, the team rules, or the reference was changed.

## 2. Checks

Go commands used `GOCACHE=$WORKTREE/.build-wayc/gocache` and `TMPDIR=$WORKTREE/.build-wayc/tmp`, where `WORKTREE` is this worktree's absolute path. Root-module checks also used `GOMODCACHE=$WORKTREE/.build-wayc/root-modcache` where noted.

| Directory | Command | Result |
|---|---|---|
| `checkout/arms/c` | `go build ./...` | PASS |
| `checkout/arms/c` | `go vet ./...` | PASS |
| `checkout/arms/c` | `go test ./... -count=1` | Corrected-control-flow final run pending |
| repository | `go build -o .build-wayc/generate ./checkout/arms/b/cmd/generate` | PASS |
| repository | `go vet ./checkout/arms/b/cmd/generate` | PASS |
| repository | `go test ./checkout/arms/b/cmd/generate` | PASS |
| repository | `python3 -m unittest discover -s checkout/runner -p test_ways_0_and_c.py -v` | PASS: 3 tests |
| repository | `bash -n checkout/runner/run.sh` | PASS |
| repository | `git diff --check` | PASS |
| `checkout/arms/c` | `go test ./driver -run TestChecksAgreeWithBPlusOnNineExamples -v -count=1` | PASS: all nine examples, plus rejection of a deliberately broken public example |
| `checkout/arms/c` | `go test ./driver -run TestRepairStopsAfterTwoUnchangedOwnerRepairs -v -count=1` | PASS: exactly two repairs; earlier answer and findings supplied to the second repair |
| `checkout/arms/c` | `go test ./driver -run 'TestWhole|TestSplice' -v -count=1` | PASS: projection and reader filled together in one call; resulting checks pass |
| `.build-wayc/allowed-module` | `go build ./...` and `go vet ./...` | PASS |
| `.build-wayc/allowed-module` | `go test ./...` | FAIL: existing B+ skill/reference test, described below |
| repository | `go test ./checkout/arms/b/plus/contractcheck -run TestTheSkillsAreTheReferencesParts -count=1` | FAIL: reproduces that existing test failure in the original files |

The root module's `./...` was checked in an allowlisted snapshot, rather than traversing the prohibited directories. It contains the unchanged `go.mod`, platform, all of way B, runner rule checker, and way A's kit/examples. The only test failure there is `TestTheSkillsAreTheReferencesParts`: it requires `## Part ` in five B+ skill files, whereas those files contain digests with headings such as `## What you decide`. The original files reproduce all five failures. This unrelated test was left unchanged. A repository-wide root-module test traversal was not run because it would read the prohibited source folders.

The driver tests cover closed folder/slot schemas, required optional destinations, exact quotes and rejected quotes, uncovered text, all six answer-failure kinds, one-message requests, call-budget accounting, source validation/splicing, optional defaults, position/rule ownership, declaration-change users, repair history and stall, and the diagnostic interfaces. Rejected initial declare/fill/whole answers consume exactly one call; rejected repair answers also re-run the checks and obey the two-repair stall rule. Rejected answers remain owner findings until a valid replacement clears them, including when the six workspace checks otherwise pass. The whole-file test uses two folders and makes exactly one model call through a test double.

The full experiment runner was not executed: the brief prohibits task runs. Its shell syntax, way 0's actual copy/configuration code, and C's sandbox invocation path are checked without invoking the task generator. No statement here claims an end-to-end task or hidden-test result.

## 3. Public-example dry run

Command, from the repository root:

```sh
GOCACHE="$PWD/.build-wayc/gocache" TMPDIR="$PWD/.build-wayc/tmp" \
PYTHONDONTWRITEBYTECODE=1 python3 checkout/arms/c/examples-dry-run.py \
  .build-wayc/drive-reviewed .build-wayc/reviewed-examples
```

The model is `ollama/qwen3-coder:30b-64k`, served locally at `127.0.0.1:11434`, with 8,192 output tokens, 250 calls, and 60 minutes per example. No reasoning option is set. Runs are sequential. The command needed local-network permission because the command sandbox refused the initial connection.

Each fresh cell retains all nine public examples: the service tests import several of them. Only the selected example's `contracts.go` and wiring are removed. Its synthetic input text consists of `feature.json`, the public generator's type/slot signatures and comments, and the selected example's existing public tests. The driver receives the frozen complete example through its prescribed `example` field. These are reconstruction/driver checks, not task-solving evidence. No model-written tests are added.

Final records are under `.build-wayc/reviewed-examples/<example>/agent/`. The table will be filled after all nine runs finish. Final B+ checks will also be run against the resulting workspaces, including workspaces where model calls ended before stage 4.

| Example | Calls | Transport | Output limit | Not JSON | Schema | Go parse | Refused | Checks at end |
|---|---:|---:|---:|---:|---:|---:|---:|---|
| capture-payment | 15 | 0 | 1 | 0 | 0 | 3 | 5 | FAIL |
| change-address | 14 | 0 | 0 | 0 | 0 | 3 | 3 | FAIL |
| hold-seats | 12 | 0 | 0 | 0 | 0 | 3 | 5 | FAIL |
| show-product | 13 | 0 | 0 | 0 | 0 | 3 | 0 | FAIL |
| import-catalogue | 12 | 0 | 0 | 0 | 0 | 1 | 7 | FAIL |
| payment-events | 13 | 0 | 0 | 0 | 0 | 0 | 7 | FAIL |
| customer-orders | 6 | 0 | 0 | 0 | 0 | 0 | 1 | PASS |
| list-customer-orders | 12 | 0 | 3 | 0 | 0 | 0 | 0 | FAIL |
| place-order | pending | | | | | | | |

Development probes are preserved separately and do not belong to that final table:

| Probe directory | Example | Calls recorded | Failed answers | Outcome |
|---|---|---:|---|---|
| `.build-wayc/dry-run` | capture-payment | 250 | 250 transport | local connection denied by the command sandbox |
| `.build-wayc/dry-run-local` | capture-payment | 14 | 14 refused | stopped during interpreter development; model quoted manifest text absent from input |
| `.build-wayc/dry-run-final` | capture-payment | 7 | 7 refused | stopped development probe |
| `.build-wayc/dry-run-final` | change-address | 3 | 3 refused | stopped development probe |
| `.build-wayc/reconstruction` | capture-payment | 1 | 1 refused | stopped code-quote fixture probe; whitespace changed in quotes |
| `.build-wayc/examples` | capture-payment | 86 | 85 Go parse | stopped development probe; model returned names instead of Go source |
| `.build-wayc/verified-examples` | capture-payment | 5 | 4 refused | stopped development probe; declaration answer included reserved functions |

Stage instructions were clarified during those probes to request Go definitions and body statements explicitly. Final runs use the same fixed instructions for every example. A prior batch in `.build-wayc/final-dry-run` was invalidated after finding a control-flow bug: rejected Go answers retried within a stage instead of proceeding to checks and bounded repair rounds. It recorded 250 calls/249 Go-parse failures for capture-payment, 250/249 for change-address, and 3 calls for hold-seats (one output-limit failure and one cancellation transport failure). These are development evidence only. The control flow is fixed and covered by explicit rejected-initial-stage and rejected-repair regression tests. A short follow-up probe in `.build-wayc/spec-dry-run` recorded 10 capture-payment calls (one Go-parse failure, one refused answer and one cancellation transport failure). It was stopped to add retention of answer-validation findings on their original owners. The reviewed batch is `.build-wayc/reviewed-examples`; both issues have regression tests.

Quote validation, reserved names, optional defaults, schemas, budgets, and counted order behavior were not relaxed.

## 4. Incomplete or unverified parts

- **Perfect order, specification section 4:** the `perfect` variant deliberately returns an explicit blocking error. Building its generator-specific public-data adapter would require reading `checkout/tasks/` or `checkout/cmd/`, both expressly prohibited. No substitute order was invented. The external `-order` interface is implemented and applies the same schema and quote audit, but is not claimed to be the perfect-order diagnostic.
- **A completely green root-module `go test ./...`:** the existing B+ skill/reference test fails in unchanged original files. The allowed root packages were checked in an isolated snapshot; prohibited packages were not traversed.
- **Task-based runner/hidden-test validation:** intentionally not performed under the brief. The runner's actual task-generator glue remains for curator validation.
- **Other pre-freeze experiments:** no weakest-model qualification, GPU experiment, multi-model schema probe, or audit of OpenCode's actual sampling requests was run. Those are curator/pre-freeze work beyond the executor's example-only build checks. The driver leaves sampling defaults alone, uses the pinned model alias, sets only the specified output limit, and sets no reasoning level.
