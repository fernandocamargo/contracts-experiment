# Build report: whole functions

Build, vet, and the full driver suite pass. Each of the nine public examples' own functions, supplied as whole-function values and spliced into generated stubs, passes the driver checks and the independent B+ checks. The fresh reconstruction dry run passes final B+ checks for **0/9 examples**, across **150 calls**.

Work stayed in the `way-c` worktree. Source changes are confined to `checkout/arms/c/`; `checkout/arms/c/cmd/perfect/` and the dry-run helper are unchanged. Existing changes elsewhere were left in place. No commit was made. No experiment task, hidden-test source, task-generator source, or existing `runs/` record was opened or executed.

## 1. Files changed

- `checkout/arms/c/README.md`
- `checkout/arms/c/driver/checks_test.go`
- `checkout/arms/c/driver/drive.go`
- `checkout/arms/c/driver/schema.go`
- `checkout/arms/c/driver/schema_test.go`
- `checkout/arms/c/driver/schemas/fill.schema.json`
- `checkout/arms/c/driver/source.go`
- `checkout/arms/c/driver/source_test.go`
- `checkout/arms/c/driver/variants_test.go`
- `BUILD-REPORT-whole-functions.md`: this report.

Fill answers now use `functions`, closed to the requested slot names with every key required. Optional slots still allow `null` to retain the build's default. Every non-null value is parsed as exactly one function with a body, no receiver or type parameters, the slot's name, and its parameter/result types in order. Grouped parameters/results are expanded for comparison; parameter and result names may differ. Doc comments are accepted and preserved. Parse failures use `go_parse`; declaration, name and signature refusals use `refused`, with the slot and cause in the recorded error.

The splicer inserts the checked declaration, including its parameter names and body. Slot repair and `C-whole` use the same whole-function form. `C-text` retains its Go-source interface. Fill and slot-repair job sentences request whole functions with the slot's name and signature; the declare sentence sends slot functions to fill rather than helpers. The helper/type rules, schemas for types, reference data, examples, check pipeline, ownership, budgets and stall rule are unchanged.

## 2. Test results and commands

All Go commands, including subprocesses launched by tests and the dry-run helper, used:

```sh
export GOCACHE=/Users/fernando.camargo/_dev/contracts-experiment-wayc/.build-wayc/gocache
export TMPDIR=/Users/fernando.camargo/_dev/contracts-experiment-wayc/.build-wayc/tmp
```

Commands below ran from `checkout/arms/c/` unless stated otherwise.

| Command | Result |
|---|---|
| `go build -o /Users/fernando.camargo/_dev/contracts-experiment-wayc/.build-wayc/drive-whole-functions ./cmd/drive` | PASS |
| `go vet ./driver ./cmd/drive ./cmd/interpret` | PASS |
| `go test ./driver ./cmd/drive ./cmd/interpret -v -count=1` | PASS; driver suite 147.999 seconds; both command packages compile |
| Focused command below | PASS; focused checks before the full suite |
| `git diff --check` (repository root) | PASS |
| `git diff --no-index --check <saved-before-file> <changed-file>` (each changed source file) | PASS; all nine changed files, including untracked files |
| `git diff --no-index --check /dev/null BUILD-REPORT-whole-functions.md` (repository root) | PASS |

Focused command:

```sh
go test ./driver -run 'TestWholeFunctionAnswers|TestSplice|TestFillCloses|TestTextVariant|TestRejectedInitial|TestRejectedWhole' -v -count=1
```

`TestWholeFunctionAnswersSpliceAndRecordRejectionCauses` checks accepted functions, preserved doc comments, renamed parameters, named results, and grouped parameters/results. It checks recorded causes for wrong names, parameter types/order/count, result types/order, two functions, an extra variable, a non-function declaration, receivers, type parameters, missing bodies, invalid Go, and the old body-only form. The existing schema test now also refuses missing optional keys and the old `bodies` field.

`TestWholeFunctionsPassChecksAndBPlusOnNineExamples` removes each example's original contracts, generates stubs, builds declarations from the unchanged explicit type fixtures, validates and splices the example's own whole functions, and runs both the driver checks and the independent B+ script. All nine subtests pass (88.05 seconds together). The test also confirms both paths reject a deliberately broken example.

The full suite also passes unchanged helper/type validation, repair ownership/history and bounded stalls, optional defaults, the two-folder `C-whole` case, and the `C-text` interface. The perfect-order boundary test uses a stub adapter; it does not execute the real adapter or inspect task-generator code.

The first full-suite attempt was interrupted by the command sandbox's dependency-network restriction before producing a result. The completed rerun used the needed network access. The live batch likewise used access to the required local server. No experiment task or repository-wide root-module test traversal was run.

Logs and scoped source patch: `.build-wayc/whole-functions-validation/tests.out`, `focused-tests.out`, `vet.out`, and `source.patch`.

## 3. Public-example dry run

Command from the repository root, with the cache and temporary-directory exports above:

```sh
PYTHONDONTWRITEBYTECODE=1 OLLAMA_HOST=http://127.0.0.1:11434 \
python3 checkout/arms/c/examples-dry-run.py \
  .build-wayc/drive-whole-functions .build-wayc/whole-functions \
  > .build-wayc/whole-functions-validation/dry-run.out 2>&1
```

The unchanged helper ran all nine examples sequentially with `ollama/qwen3-coder:30b-64k`, 8,192 output tokens, 250 calls and 60 minutes per example. The binary and stage instructions stayed fixed throughout the batch. The helper finished with exit 0; each individual driver run stalled, and each independent final B+ check exited 1. No partial or superseded batch is included in these counts.

Each fresh cell retains the other public examples because their service tests share imports. Only the selected example's contracts and generated wiring are removed. These are public-example reconstructions with the frozen example supplied to the driver; they do not establish experiment-task or hidden-test performance.

Records are under `.build-wayc/whole-functions/<example>/agent/`. Each cell's `end-check.json` and `checks.out` contain its independent final B+ verdict and output. Columns match section 3 of `BUILD-REPORT-types-as-data.md`.

| Example | Calls | Transport | Output limit | Not JSON | Schema | Go parse | Refused | Checks at end |
|---|---:|---:|---:|---:|---:|---:|---:|---|
| capture-payment | 19 | 0 | 0 | 0 | 0 | 6 | 11 | FAIL |
| change-address | 16 | 0 | 0 | 0 | 0 | 3 | 12 | FAIL |
| hold-seats | 16 | 0 | 0 | 0 | 0 | 6 | 9 | FAIL |
| show-product | 19 | 0 | 0 | 0 | 0 | 3 | 15 | FAIL |
| import-catalogue | 16 | 0 | 0 | 0 | 0 | 3 | 12 | FAIL |
| payment-events | 16 | 0 | 0 | 0 | 0 | 3 | 11 | FAIL |
| customer-orders | 13 | 0 | 0 | 0 | 0 | 3 | 7 | FAIL |
| list-customer-orders | 16 | 0 | 0 | 0 | 0 | 6 | 9 | FAIL |
| place-order | 19 | 0 | 0 | 0 | 0 | 3 | 12 | FAIL |
| **Total** | **150** | **0** | **0** | **0** | **0** | **36** | **98** | **0/9 pass** |

All nine runs stopped under the unchanged two-repair stall rule. Every cell records zero edit errors.

## 4. Failures by cause, across all calls

Every line of all nine `calls.jsonl` files is included. Counts agree with every `summary.json`: 150 completed calls, 134 rejected answers and 16 accepted answers (9 interpret, 1 fill, 6 repair). Each failed call contributes its first recorded validation cause.

| Recorded cause | Kind | Declare | Fill | Repair | Total |
|---|---|---:|---:|---:|---:|
| Function signature without a body | `refused` | 0 | 32 | 60 | 92 |
| Helpers contain prose instead of Go source | `go_parse` | 9 | 3 | 24 | 36 |
| Helpers redeclare a reserved slot name | `refused` | 0 | 2 | 4 | 6 |
| **Total** | | **9** | **37** | **88** | **134** |

The 92 function refusals contain signatures without braces/bodies, for example `func Validate(input Input) error`. The driver records the named slot's missing-body cause. All 36 Go-parse failures come from prose in `helpers`, including the 27 declarations answers (initial answers plus repairs). Those rejected declarations leave the generated placeholder types in place. The six remaining refusals put the reserved `Transient` function in `helpers`: three calls each for import-catalogue and payment-events.

Transport, output-limit, JSON and schema failure counts are all zero. There are no recorded wrong-name, wrong-parameter-type, wrong-result-type or multiple-declaration failures in this batch; the deterministic tests cover those refusals. The earlier nested-whole-function-inside-slot failure is absent. Accepted fill/repair functions still do not make a reconstruction pass when its types and other contracts remain unfinished.

Machine-readable tally and reproducible counting script: `.build-wayc/whole-functions-validation/analysis.json` and `analyze.py`.

## 5. First failed answer and final cause for every failing example

Call numbers below are one-based line numbers in each example's `agent/calls.jsonl`. Every first failed answer is reproduced verbatim. Each is a declarations answer whose `helpers` value is prose, so the entire answer is rejected before its declarations are installed. Final-check causes are stated separately because later whole-function repairs can be accepted.

### capture-payment

First failed answer: call 2, stage `declare`, owner `checkout/arms/b/features/capture-payment#declarations`, kind `go_parse`.

Why it failed: `helpers` contains an English explanation instead of Go declarations. `go/parser` refuses that text; the type data is not installed with a rejected answer.

Recorded error:

```text
contracts.go:2:1: expected declaration, found The (and 1 more errors)
```

Why the example still fails: Every declarations answer is rejected, leaving placeholder types. A complete Steps function is accepted during repair, but it refers to missing Resource fields such as Status, Amount, ID and Receipt, and missing Input fields such as Currency and Amount. The independent final B+ check fails at go build; signature-only slot answers also remain pending.

Driver end status: `stalled: two repairs left the same finding for checkout/arms/b/features/capture-payment#Authorize`. Independent final B+ exit: `1`. Full final-check output: `.build-wayc/whole-functions/capture-payment/checks.out`.

First failed answer:

```json
{
  "helpers": "The helpers package contains utility functions for working with the feature's types and logic. It includes functions to validate input data, authorize access, determine idempotency keys, and handle transient failures.",
  "types": {
    "Input": {
      "fields": [
        {
          "name": "PaymentID",
          "tags": {
            "json": "-",
            "path": "id"
          },
          "type": "string"
        },
        {
          "name": "Amount",
          "tags": {
            "json": "amount"
          },
          "type": "int64"
        },
        {
          "name": "Currency",
          "tags": {
            "json": "currency"
          },
          "type": "string"
        }
      ]
    },
    "Output": {
      "fields": [
        {
          "name": "PaymentID",
          "tags": {
            "json": "paymentId"
          },
          "type": "string"
        },
        {
          "name": "Receipt",
          "tags": {
            "json": "receipt"
          },
          "type": "string"
        },
        {
          "name": "Status",
          "tags": {
            "json": "status"
          },
          "type": "string"
        }
      ]
    },
    "Resource": {
      "fields": [
        {
          "name": "ID",
          "tags": {
            "json": "id"
          },
          "type": "string"
        },
        {
          "name": "Owner",
          "tags": {
            "json": "owner"
          },
          "type": "string"
        },
        {
          "name": "Amount",
          "tags": {
            "json": "amount"
          },
          "type": "platform.Money"
        },
        {
          "name": "Status",
          "tags": {
            "json": "status"
          },
          "type": "string"
        },
        {
          "name": "Receipt",
          "tags": {
            "json": "receipt,omitempty"
          },
          "type": "string"
        },
        {
          "name": "Captured",
          "tags": {
            "json": "captured,omitempty"
          },
          "type": "int64"
        }
      ]
    }
  }
}
```

### change-address

First failed answer: call 2, stage `declare`, owner `checkout/arms/b/features/change-address#declarations`, kind `go_parse`.

Why it failed: `helpers` contains an English explanation instead of Go declarations. `go/parser` refuses that text; the type data is not installed with a rejected answer.

Recorded error:

```text
contracts.go:2:1: expected declaration, found The
```

Why the example still fails: Declarations remain rejected and contracts remain unfinished. The placeholder Resource lacks ID, Owner, Status and Address. Final B+ vet and public-test compilation fail, and the unfinished-contract check also fails.

Driver end status: `stalled: two repairs left the same finding for checkout/arms/b/features/change-address#Apply`. Independent final B+ exit: `1`. Full final-check output: `.build-wayc/whole-functions/change-address/checks.out`.

First failed answer:

```json
{
  "helpers": "The helpers package is a collection of functions and types that assist in the implementation of features. It provides utilities for common tasks such as validation, authorization, and resource handling.",
  "types": {
    "Input": {
      "fields": [
        {
          "name": "OrderID",
          "tags": {
            "json": "-",
            "path": "id"
          },
          "type": "string"
        },
        {
          "name": "Address",
          "tags": {
            "json": "address"
          },
          "type": "platform.Address"
        }
      ]
    },
    "Output": {
      "fields": [
        {
          "name": "OrderID",
          "tags": {
            "json": "orderId"
          },
          "type": "string"
        },
        {
          "name": "Address",
          "tags": {
            "json": "address"
          },
          "type": "platform.Address"
        }
      ]
    },
    "Resource": {
      "fields": [
        {
          "name": "ID",
          "tags": {
            "json": "id"
          },
          "type": "string"
        },
        {
          "name": "Owner",
          "tags": {
            "json": "owner"
          },
          "type": "string"
        },
        {
          "name": "Status",
          "tags": {
            "json": "status"
          },
          "type": "string"
        },
        {
          "name": "Address",
          "tags": {
            "json": "address"
          },
          "type": "platform.Address"
        }
      ]
    }
  }
}
```

### hold-seats

First failed answer: call 2, stage `declare`, owner `checkout/arms/b/features/hold-seats#declarations`, kind `go_parse`.

Why it failed: `helpers` contains an English explanation instead of Go declarations. `go/parser` refuses that text; the type data is not installed with a rejected answer.

Recorded error:

```text
contracts.go:2:1: expected declaration, found The
```

Why the example still fails: Declarations remain rejected and contracts remain unfinished. The placeholder Resource lacks ID, Seats and Holds. Final B+ vet and public-test compilation fail, and the unfinished-contract check also fails.

Driver end status: `stalled: two repairs left the same finding for checkout/arms/b/features/hold-seats#Authorize`. Independent final B+ exit: `1`. Full final-check output: `.build-wayc/whole-functions/hold-seats/checks.out`.

First failed answer:

```json
{
  "helpers": "The `helpers` package is for reusable functions that assist in building or testing features, but do not contain core business logic. Helper functions are typically utility functions used across multiple features or to simplify common tasks like generating test data, validating inputs, or handling error cases. They should be kept separate from the main decision-making functions (`Validate`, `Authorize`, `Claim`, etc.) which belong in the `contracts.go` file.",
  "types": {
    "Input": {
      "fields": [
        {
          "name": "EventID",
          "tags": {
            "json": "-",
            "path": "id"
          },
          "type": "string"
        },
        {
          "name": "Quantity",
          "tags": {
            "json": "quantity"
          },
          "type": "int"
        }
      ]
    },
    "Output": {
      "fields": [
        {
          "name": "HoldID",
          "tags": {
            "json": "holdId"
          },
          "type": "string"
        },
        {
          "name": "Quantity",
          "tags": {
            "json": "quantity"
          },
          "type": "int"
        }
      ]
    },
    "Resource": {
      "fields": [
        {
          "name": "ID",
          "tags": {
            "json": "id"
          },
          "type": "string"
        },
        {
          "name": "Seats",
          "tags": {
            "json": "seats"
          },
          "type": "int"
        },
        {
          "name": "Holds",
          "tags": {
            "json": "holds"
          },
          "type": "[]Hold"
        }
      ]
    }
  }
}
```

### show-product

First failed answer: call 2, stage `declare`, owner `checkout/arms/b/features/show-product#declarations`, kind `go_parse`.

Why it failed: `helpers` contains an English explanation instead of Go declarations. `go/parser` refuses that text; the type data is not installed with a rejected answer.

Recorded error:

```text
contracts.go:2:1: expected declaration, found The
```

Why the example still fails: Contracts remain unfinished. The recommendations/price public test receives HTTP 500, and the breaker test observes zero catalogue calls before and after the expected breaker behavior. Final B+ reports unfinished contracts and failed public race tests.

Driver end status: `stalled: two repairs left the same finding for checkout/arms/b/features/show-product#Authorize`. Independent final B+ exit: `1`. Full final-check output: `.build-wayc/whole-functions/show-product/checks.out`.

First failed answer:

```json
{
  "helpers": "The helpers package contains reusable functions and utilities for common operations such as validation, authorization checks, or error handling. These are typically used by the `Steps` function to perform tasks like reading from storage or publishing events.",
  "types": {
    "Input": {
      "fields": [
        {
          "name": "ProductID",
          "tags": {
            "json": "-",
            "path": "id"
          },
          "type": "string"
        }
      ]
    },
    "Output": {
      "fields": [
        {
          "name": "ProductID",
          "tags": {
            "json": "productId"
          },
          "type": "string"
        },
        {
          "name": "Price",
          "tags": {
            "json": "price"
          },
          "type": "platform.Money"
        },
        {
          "name": "Recommendations",
          "tags": {
            "json": "recommendations"
          },
          "type": "[]string"
        }
      ]
    }
  }
}
```

### import-catalogue

First failed answer: call 2, stage `declare`, owner `checkout/arms/b/features/import-catalogue#declarations`, kind `go_parse`.

Why it failed: `helpers` contains an English explanation instead of Go declarations. `go/parser` refuses that text; the type data is not installed with a rejected answer.

Recorded error:

```text
contracts.go:2:1: expected declaration, found In
```

Why the example still fails: Contracts remain unfinished. The full-buffer public test reports 200 accepted, 0 stored and 0 refused. Final B+ reports unfinished contracts and a failed public race test. Transient is repeatedly returned in helpers, where its reserved slot name is forbidden.

Driver end status: `stalled: two repairs left the same finding for checkout/arms/b/features/import-catalogue#Authorize`. Independent final B+ exit: `1`. Full final-check output: `.build-wayc/whole-functions/import-catalogue/checks.out`.

First failed answer:

```json
{
  "helpers": "In Go, helpers are functions that assist in building or processing data but do not directly participate in the core logic of a feature. In this example, `helpers` would typically contain utility functions used by other parts of the system (e.g., validation utilities, error formatting, etc.), and these should be placed in the `fill` package rather than `helpers`. The key distinction is that `slot functions` like `Validate`, `Authorize`, `Process`, and `Transient` belong exclusively in `fill`, because they define how the feature behaves and must conform to specific contracts required by the build system.",
  "types": {
    "Input": {
      "fields": [
        {
          "name": "Items",
          "tags": {
            "json": "items"
          },
          "type": "[]Item"
        }
      ]
    }
  }
}
```

### payment-events

First failed answer: call 2, stage `declare`, owner `checkout/arms/b/features/payment-events#declarations`, kind `go_parse`.

Why it failed: `helpers` contains an English explanation instead of Go declarations. `go/parser` refuses that text; the type data is not installed with a rejected answer.

Recorded error:

```text
contracts.go:2:1: expected declaration, found The (and 1 more errors)
```

Why the example still fails: Declarations remain rejected, leaving a placeholder Event without ID. A complete Identify function is accepted during repair, but its event.ID reference cannot compile. The independent final B+ check fails at go build. Handle and Poison still receive signature-only answers, and Transient is repeatedly put in helpers.

Driver end status: `stalled: two repairs left the same finding for checkout/arms/b/features/payment-events#Handle`. Independent final B+ exit: `1`. Full final-check output: `.build-wayc/whole-functions/payment-events/checks.out`.

First failed answer:

```json
{
  "helpers": "The helpers package contains utility functions and types used across features but not part of the core contract logic. It's meant to provide reusable functionality without being tied directly to specific feature decisions.",
  "types": {
    "Event": {
      "fields": [
        {
          "name": "ID",
          "tags": {
            "json": "\"id\""
          },
          "type": "string"
        },
        {
          "name": "Type",
          "tags": {
            "json": "\"type\""
          },
          "type": "string"
        },
        {
          "name": "PaymentID",
          "tags": {
            "json": "\"paymentId\""
          },
          "type": "string"
        }
      ]
    }
  }
}
```

### customer-orders

First failed answer: call 2, stage `declare`, owner `checkout/arms/b/features/customer-orders#declarations`, kind `go_parse`.

Why it failed: `helpers` contains an English explanation instead of Go declarations. `go/parser` refuses that text; the type data is not installed with a rejected answer.

Recorded error:

```text
contracts.go:2:1: expected declaration, found In
```

Why the example still fails: Declarations remain rejected, leaving a placeholder Event without Customer and Sequence. Accepted whole-function repairs refer to those missing fields. The independent final B+ check fails at go build.

Driver end status: `stalled: two repairs left the same finding for checkout/arms/b/features/customer-orders#Poison`. Independent final B+ exit: `1`. Full final-check output: `.build-wayc/whole-functions/customer-orders/checks.out`.

First failed answer:

```json
{
  "helpers": "In Go code for features (like in `contracts.go`), helpers belong in the `fill` package, not in `helpers`. This means functions that support or assist with building or processing logic should go into `fill`, which is used by the build process.",
  "types": {
    "Event": {
      "fields": [
        {
          "name": "Customer",
          "tags": {
            "json": "\"customer\""
          },
          "type": "string"
        },
        {
          "name": "Sequence",
          "tags": {
            "json": "\"sequence\""
          },
          "type": "int64"
        },
        {
          "name": "OrderID",
          "tags": {
            "json": "\"orderId\""
          },
          "type": "string"
        },
        {
          "name": "Status",
          "tags": {
            "json": "\"status\""
          },
          "type": "string"
        },
        {
          "name": "Total",
          "tags": {
            "json": "\"total\""
          },
          "type": "int64"
        }
      ]
    },
    "View": {
      "fields": [
        {
          "name": "Customer",
          "tags": {
            "json": "\"customer\""
          },
          "type": "string"
        },
        {
          "name": "Orders",
          "tags": {
            "json": "\"orders\""
          },
          "type": "[]Line"
        }
      ]
    }
  }
}
```

### list-customer-orders

First failed answer: call 2, stage `declare`, owner `checkout/arms/b/features/list-customer-orders#declarations`, kind `go_parse`.

Why it failed: `helpers` contains an English explanation instead of Go declarations. `go/parser` refuses that text; the type data is not installed with a rejected answer.

Recorded error:

```text
contracts.go:2:1: expected declaration, found The (and 2 more errors)
```

Why the example still fails: Contracts remain unfinished. The shared place-order public service test panics because an expected array is nil (interface conversion: interface {} is nil, not []interface {}). Final B+ reports unfinished contracts and the failed public race test. Transient repairs also keep putting an English description in helpers instead of Go source.

Driver end status: `stalled: two repairs left the same finding for checkout/arms/b/features/list-customer-orders#Authorize`. Independent final B+ exit: `1`. Full final-check output: `.build-wayc/whole-functions/list-customer-orders/checks.out`.

First failed answer:

```json
{
  "helpers": "The `helpers` package is for reusable logic that supports multiple features but does not contain slot functions. It's used for utility functions or shared types that aren't tied to a specific feature's decision-making process.",
  "types": {
    "Input": {
      "fields": [
        {
          "name": "Customer",
          "tags": {
            "json": "-",
            "path": "id"
          },
          "type": "string"
        }
      ]
    },
    "Output": {
      "fields": [
        {
          "name": "Orders",
          "tags": {},
          "type": "[]Line"
        }
      ]
    },
    "Resource": {
      "fields": [
        {
          "name": "Customer",
          "tags": {
            "json": "customer"
          },
          "type": "string"
        },
        {
          "name": "Orders",
          "tags": {
            "json": "orders"
          },
          "type": "[]Line"
        }
      ]
    }
  }
}
```

### place-order

First failed answer: call 2, stage `declare`, owner `checkout/arms/b/features/place-order#declarations`, kind `go_parse`.

Why it failed: `helpers` contains an English explanation instead of Go declarations. `go/parser` refuses that text; the type data is not installed with a rejected answer.

Recorded error:

```text
contracts.go:2:1: expected declaration, found Functions
```

Why the example still fails: Declarations remain rejected, leaving placeholder State and Input types. An entire multi-function fill answer is accepted initially and again during repairs, but its functions refer to missing State fields such as Customer, SKU, Quantity, Address and Price, and missing Input fields such as SKU, Quantity and Address. The independent final B+ check fails at go build; signature-only answers remain for other slots.

Driver end status: `stalled: two repairs left the same finding for checkout/arms/b/features/place-order#Authorize`. Independent final B+ exit: `1`. Full final-check output: `.build-wayc/whole-functions/place-order/checks.out`.

First failed answer:

```json
{
  "helpers": "Functions in the `helpers` package are intended for utility tasks, like parsing or formatting data. They must not be used to make service calls or access the transaction.",
  "types": {
    "Input": {
      "fields": [
        {
          "name": "SKU",
          "tags": {
            "json": "\"sku\""
          },
          "type": "string"
        },
        {
          "name": "Quantity",
          "tags": {
            "json": "\"quantity\""
          },
          "type": "int"
        },
        {
          "name": "Address",
          "tags": {
            "json": "\"address\""
          },
          "type": "platform.Address"
        }
      ]
    },
    "Output": {
      "fields": [
        {
          "name": "OrderID",
          "tags": {
            "json": "\"orderId\""
          },
          "type": "string"
        },
        {
          "name": "Total",
          "tags": {
            "json": "\"total\""
          },
          "type": "platform.Money"
        },
        {
          "name": "Label",
          "tags": {
            "json": "\"label\""
          },
          "type": "string"
        }
      ]
    },
    "State": {
      "fields": [
        {
          "name": "Customer",
          "tags": {
            "json": "\"customer\""
          },
          "type": "string"
        },
        {
          "name": "SKU",
          "tags": {
            "json": "\"sku\""
          },
          "type": "string"
        },
        {
          "name": "Quantity",
          "tags": {
            "json": "\"quantity\""
          },
          "type": "int"
        },
        {
          "name": "Address",
          "tags": {
            "json": "\"address\""
          },
          "type": "platform.Address"
        },
        {
          "name": "Price",
          "tags": {
            "json": "\"price\""
          },
          "type": "platform.Money"
        },
        {
          "name": "Score",
          "tags": {
            "json": "\"score\""
          },
          "type": "int"
        },
        {
          "name": "Reservation",
          "tags": {
            "json": "\"reservation,omitempty\""
          },
          "type": "string"
        },
        {
          "name": "Authorization",
          "tags": {
            "json": "\"authorization,omitempty\""
          },
          "type": "string"
        },
        {
          "name": "Label",
          "tags": {
            "json": "\"label,omitempty\""
          },
          "type": "string"
        }
      ]
    }
  }
}
```
