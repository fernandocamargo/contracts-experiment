# Perfect-order adapter build report

## Files added or changed

Added:

- `checkout/arms/c/cmd/perfect/main.go`: command, identifier/text lookup, generated or workspace manifest, schema validation and exact-substring validation.
- `checkout/arms/c/cmd/perfect/order.go`: explicit assignments for all 15 task families, with explanations for empty slots.
- `checkout/arms/c/cmd/perfect/order_test.go`: all 60 generated tasks, destination assertions, command tests and rejection cases.
- `checkout/arms/c/cmd/perfect/go.mod` and `go.sum`: a separate diagnostic module with local replacements for the repository and way C. The ordinary way C module does not acquire a task-generator dependency.
- `BUILD-REPORT-perfect-order.md`: this report.

Changed:

- `checkout/arms/c/driver/drive.go`: only the `perfect` branch. It invokes the sibling `perfect` executable, saves its output as `perfect-order.json`, and passes that file through the existing external-order path. That path applies the normal closed schema and quote audit and computes `unassigned`. Adapter execution consumes the shared wall-clock budget.
- `checkout/arms/c/driver/variants_test.go`: only `TestNullOrderAndBlockedPerfectOrder`, renamed `TestNullOrderAndPerfectOrder`. It retains the null-order checks and adds successful request handling, schema rejection, quote rejection and adapter-failure checks. The subprocesses are test stubs, and the call budget is zero.

A comparison against copies taken before editing confirms that the rest of both driver files is unchanged. Other existing changes in the shared worktree were left alone. Build binaries, logs, smoke-test output and Go caches are under `.build-wayc/`.

## Command and hook

Build `perfect` from its own module and place its executable in the same directory as `drive`. For example, from the repository root:

```sh
export GOCACHE=/Users/fernando.camargo/_dev/contracts-experiment-wayc/.build-wayc/gocache
export TMPDIR=/Users/fernando.camargo/_dev/contracts-experiment-wayc/.build-wayc/tmp

(cd checkout/arms/c/cmd/perfect && go build -o /Users/fernando.camargo/_dev/contracts-experiment-wayc/.build-wayc/perfect .)
(cd checkout/arms/c && go build -o /Users/fernando.camargo/_dev/contracts-experiment-wayc/.build-wayc/drive-perfect ./cmd/drive)
```

The build commands used for validation below use explicit absolute output paths. Both executables must be copied together when packaging the diagnostic; runner changes are outside this brief.

The identifier interface is:

```sh
.build-wayc/perfect idempotency-1 > order.json
```

Without `-root`, the command calls `tasks.Find`, creates temporary feature settings from `Task.Feature` and `Task.Extra`, and asks the public B generator for the actual slot manifest. `Task.Request()` suppresses the initial growth feature settings as required by that task's setup. A nil feature also leaves the folder without settings.

With `-root workspace`, it uses the workspace's actual manifest and feature-file presence. The driver invokes:

```text
perfect -root <workspace> -task <absolute-task.md> <owned-folder> ...
```

The `-task` mode matches the file exactly against generated task text inside the adapter. The driver needs no task-family or identifier knowledge. Changed text, unknown identifiers, duplicate folders and a different set of owned folders fail explicitly. A workspace folder without `feature.json` always produces `request`, even for an otherwise ordinary task. Its `need` quotes the complete task verbatim; the other required request fields explain the missing build contract.

Task knowledge is compiled into the adapter. The hook does not require the task generator's source in the task workspace. The public B manifest generator and Go toolchain are still needed, as they are for the existing driver.

## Family mappings and empty slots

Assignments use `Task.Family`, feature settings and typed parameters. Text sections, numbered items and bullet boundaries are the generator's fixed formatting grammar; they are used to copy exact substrings, not to infer a destination from domain words. In particular, optional-call positions follow `Degrade.Required`, view ownership follows `Projected.Read`, tracing follows `Trace.Variant`, and saga destinations follow `Flow.Steps` and `tasks.Undoes`.

For HTTP folders, declarations receive the route, available stored-data and request shapes, and answer text. Tracing's quote variant additionally supplies the money-valued answer shape before its final error clause. Consumer declarations receive the event and relevant stored-row shape; projections receive event and view shapes; sagas receive request, state, step and final-answer descriptions. Every emitted quote is checked against the task text. `unassigned` is left to the driver.

| Family; tasks tested | Data and text assigned to slots | Slots with no quote |
| --- | --- | --- |
| `idempotency`; 1–4 | Request → `Validate`; roles/ownership → `Authorize`; required key and repeat semantics → `Same`; ordered provider call, state change, event and answer → `Steps`; `Money.Policy.Service` selects the provider policy for `Transient`. | None. |
| `optimistic`; 1–4 | Request field limits/choices and If-Match → `Validate`; roles/ownership → `Authorize`; feature `work=apply` selects `Apply` for the versioned update, optional state check and answer. | `Transient`: no service retry classification is specified; retain the build default. |
| `pessimistic`; 1–4 | Quantity limits → `Validate`; roles → `Authorize`; feature `work=claim` selects `Claim` for locking, available capacity, any per-customer limit, row update and answer. | `Transient`: no service retry classification is specified. |
| `delivery`; 1–4 | Fixed event-id clause → `Identify`; parameterized table/key/amount update and tenant-scoped deduplication → `Handle`; event constraints and malformed-message rules → `Poison`; the transient-write/redelivery clause → `Transient`. | None. |
| `dead-letters`; 1–4 | Fixed event-id clause → `Identify`; parameterized row update and once-only effect → `Handle`; field constraints, permanent failure, late-record distinction and message rules → `Poison`; late-record redelivery → `Transient`. | None. |
| `views`; 1–4, both folders | Projection event key/sequence → `Order`; entry list, ordering and replay → `Project`; invalid-event rules → `Poison`. `Projected.Read` identifies the other folder: its customer/support ownership rule → `Authorize`, and its read/answer clauses → `Steps`. | Read-folder `Validate`: no field constraints are specified. Read-folder `Transient`: no service retry classification is specified. No projection slot is empty. |
| `limits`; 1–4 | Partner rule → `Authorize`; stored-row lookup/answer and the allowance described by the task's rate/burst settings → `Steps`. | `Validate`: no field constraints are specified. `Transient`: no service retry classification is specified. |
| `backpressure`; 1–4 | Item count, SKU and value constraints → `Validate`; partner rule → `Authorize`; parameterized tenant/table/key item write → `Process`. Capacity, admission and shutdown behavior remain the build's responsibility through the feature settings and uncovered task context. | `Transient`: no service retry classification is specified. |
| `degradation`; 1–4 | Roles/ownership → `Authorize`; row lookup and any required call selected by `Degrade.Required` → `Steps`; the optional call and optional-answer semantics → `Optional`; service policy → `Transient`. Shared answer text goes to both work slots. | `Validate`: no field constraints are specified. |
| `breaker`; 1–4 | Roles → `Authorize`; parameterized precondition, service call, refusal, state/result update and answer → `Steps`; `Breaker.Service` selects the policy and breaker/refusal distinction for `Transient`. | `Validate`: no field constraints are specified. |
| `atomicity`; 1–4 | Transfer identifiers/amount constraints → `Validate`; roles/ownership → `Authorize`; parameterized source/target fields, journal, event, concurrency and answer → `Steps`. | `Transient`: no service retry classification is specified. |
| `authorization`; 1–4 | Generated role grants, ownership, statuses, amount and time conditions → `Authorize`; tenant lookup, state update and answer → `Steps`. | `Validate`: no field constraints are specified. `Transient`: no service retry classification is specified. |
| `tracing`; 1–4 | `Trace.Variant` chooses HTTP or consumer assignments. HTTP request rules → `Validate` when present; caller rule → `Authorize`; calls, state/event/answer and trace propagation → `Steps`. Consumers use the event-id clause for `Identify`, calls/transaction/trace rules for `Handle`, invalid-message rules for `Poison`, and service-failure redelivery for `Transient`. | HTTP `Transient`: no retry classification is specified. Pickup HTTP `Validate`: no field constraints are specified. No consumer slot is empty. |
| `sagas`; 1–4 | Request → `Validate` and `Begin`; caller rule → `Authorize`; key/fingerprint rule → `Same`. Each `Flow.Steps` entry selects its corresponding exact do clause for `Step<Name>`; `tasks.Undoes` selects and separates its undo clause for `Undo<Name>`. Step keys, failures, deadlines and service policy accompany these slots. Final transaction/event/answer → `Finish`; service retry classification → `Transient`. | None, including every dynamically generated step and undo. |
| `growth`; 1–4 | Initial webhook and both scheduler tasks have no feature file and produce `request`. The second webhook is a ready consumer: event id → `Identify`; outgoing JSON, signing and delivery/log/deduplication behavior → `Handle`; invalid-event, unknown-partner and permanent-failure rules → `Poison`; retry/redelivery rules → `Transient`. | No slot is empty in the ready webhook. Request folders have no manifest slots. |

The tests cover all four variants of every family: 60 tasks, 64 folders, 61 ready sections and three request sections. Each actual manifest slot must have a quote or a nonempty explanation; unexplained empty slots fail. Explanations are printed in verbose test output and summarized above.

## Validation results

Every Go command used:

```sh
export GOCACHE=/Users/fernando.camargo/_dev/contracts-experiment-wayc/.build-wayc/gocache
export TMPDIR=/Users/fernando.camargo/_dev/contracts-experiment-wayc/.build-wayc/tmp
```

Commands and results:

```sh
cd checkout/arms/c/cmd/perfect
go mod tidy
go test -count=1 -v ./...
go build -o /Users/fernando.camargo/_dev/contracts-experiment-wayc/.build-wayc/perfect .
go vet ./...
```

All passed. The final adapter test run completed in 10.930 seconds; its verbose output is in `.build-wayc/perfect-tests.log`. It includes:

- `TestEveryFamilyOrder`: all 60 tasks use the real public manifest generator and pass the interpreter's actual schema and exact-quote audit. An in-memory test response invokes that validation path; no inference or network transport runs.
- Destination assertions for feature-selected work, required/optional services, both view folders, every saga step/undo, and tracing's output declarations.
- `TestCommandAndTaskTextLookup`: identifier and exact-text interfaces agree; invalid inputs and changed text fail.
- `TestMissingFeatureAlwaysRequestsAndInvalidOrdersFail`: ordinary tasks also request when settings are absent; fabricated quotes and a wrong outcome fail.
- `TestRoutingFollowsDataDespiteDifferentCallWords`: changing service-call words preserves the required/optional assignments selected by the data.
- `TestWorkspaceFeaturePresence`: the real workspace manifest produces `request` without a feature file and `ready` after that file is supplied; both pass the interpreter audit.

From `checkout/arms/c`:

```sh
go test -count=1 -run '^(TestNullOrderAndPerfectOrder|TestOrderClosesEveryDestinationAndChecksQuotes|TestFillClosesGroupAndOnlyOptionalSlotAllowsNull|TestBareAndTextStageInputs)$' -v ./driver
go build -o /Users/fernando.camargo/_dev/contracts-experiment-wayc/.build-wayc/drive-perfect ./cmd/drive
```

Both passed. The selected driver tests completed in 1.277 seconds. The hook test verifies the sibling command's workspace/task/folder arguments, a request with zero interpretation calls, normal schema and quote rejection, and adapter error propagation. Build-tool subprocesses are stubbed in that test; it is not an experiment run.

From the repository root, executable smoke checks also passed:

```sh
.build-wayc/perfect views-1 > .build-wayc/perfect-views-order.json
.build-wayc/perfect growth-1 > .build-wayc/perfect-request-order.json
```

The view command emitted both expected ready folders with their complete slot maps. The growth command emitted a request with no slots. The environment exports above were also applied to these invocations because they invoke the public Go manifest generator.

No hidden tests or recorded runs were read. No model, runner or experiment run was executed. No commit was made. The complete unrelated driver suite was not run; validation is limited to the adapter, the hook and the existing schema/stage tests listed above.
