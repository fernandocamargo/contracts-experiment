# Build report: training-gap round trip

Added `checkout/runner/test_measure_round_trip.py`: one test method with 14 isolated mutation/control subtests and an additional repeated-invocation check. Every subtest copies the root `go.mod`, way B, and `checkout/platform` into a fresh temporary module under the configured `TMPDIR`. The test removes copied `zz_generated.go` files before running the real `go generate ./features` directive. Source files in `checkout/arms/` are untouched.

The 12 diagnostic forms each produce exactly one counted vocabulary error. The nine unbroken examples and an ordinary Go body type error both produce zero. Counts are asserted through `score.measures` for both `b` and `bp`, using completed shell `tool_use` JSONL records written by the existing transcript helpers. Diagnostic text comes directly from combined generator stdout/stderr; only the expected diagnostic fragments are specified in the test. The additional repeated shell execution supplies two real failure blocks and must produce `[1, 1]`.

The nine unbroken examples are capture-payment, change-address, customer-orders, hold-seats, import-catalogue, list-customer-orders, payment-events, place-order, and show-product. The control verifies nine newly generated feature files and a newly generated service file.

## Measure fix

One fix in `checkout/runner/score.py`, in `training_gap.record`: the failure-boundary pattern now accepts `the build stopped:` as well as `the build stopped`. The real generator emits the colon. Before the fix, two real invocations in one shell result produced `counts: [2]`, `first: 2`, `last: 2`, and a null slope. After the fix, they produce `counts: [1, 1]`, `first: 1`, `last: 1`, and slope `0`. Existing fixtures without the colon remain supported. No vocabulary-error matching patterns needed changes.

Before changing the scorer, this command failed on the repeated real-output case, proving the regression:

```bash
python3 -m unittest discover -s checkout/runner -p test_measure_round_trip.py -v
# FAILED (failures=1): [2] instead of [1, 1].
```

## Mutations, real output, and counts

Each count below is the complete `training_gap.counts` sequence and is identical for `b` and `bp`. All single-error generator runs exit 1. The repeated shell command exits 1. The unbroken generator and the generator in the body-error control exit 0; only the control's subsequent compiler command exits 1. Outputs below are captured real text, without diagnostic rewriting.

### unbroken-nine-examples

No mutation. Run all nine public examples; remove checked-in generated files first and verify nine feature outputs plus the service are regenerated.

Command: `go generate ./features`. Count for each way: `[0]`.

The generator emitted no output.

### missing-type

In show-product/contracts.go, rename the Output type declaration to Answer, leaving the contract references alone.

Command: `go generate ./features`. Count for each way: `[1]`.

```text
the build stopped:
../features/show-product (feature show-product):
  - type Output is missing. Output is the answer.
exit status 1
features/doc.go:5: running "go": exit status 1
```

### missing-type (two real invocations)

Keep the single missing-Output mutation in the temporary copy and execute go generate twice in one real shell invocation.

Command: `go generate ./features; go generate ./features`. Count for each way: `[1, 1]`.

```text
the build stopped:
../features/show-product (feature show-product):
  - type Output is missing. Output is the answer.
exit status 1
features/doc.go:5: running "go": exit status 1
the build stopped:
../features/show-product (feature show-product):
  - type Output is missing. Output is the answer.
exit status 1
features/doc.go:5: running "go": exit status 1
```

### type-named-like-contract

In show-product/contracts.go, replace the Validate function with type Validate struct{}.

Command: `go generate ./features`. Count for each way: `[1]`.

```text
the build stopped:
../features/show-product (feature show-product):
  - type Validate has the name of the contract Validate. Give the type another name.
exit status 1
features/doc.go:5: running "go": exit status 1
```

### missing-contract

In show-product/contracts.go, rename the Validate function to ValidateInput.

Command: `go generate ./features`. Count for each way: `[1]`.

```text
the build stopped:
../features/show-product (feature show-product):
  - Validate is missing. Validate returns a platform.FieldError for the first wrong argument. The build answers 400.
      Declare it as: func Validate(input Input) error
exit status 1
features/doc.go:5: running "go": exit status 1
```

### wrong-signature

In show-product/contracts.go, change Validate’s input parameter from Input to *Input.

Command: `go generate ./features`. Count for each way: `[1]`.

```text
the build stopped:
../features/show-product (feature show-product):
  - Validate has the wrong signature.
      Declare it as: func Validate(input Input) error
exit status 1
features/doc.go:5: running "go": exit status 1
```

### input-not-struct

In show-product/contracts.go, replace the Input struct declaration with type Input string.

Command: `go generate ./features`. Count for each way: `[1]`.

```text
the build stopped:
../features/show-product (feature show-product):
  - Input must be a struct
exit status 1
features/doc.go:5: running "go": exit status 1
```

### binding-type

In show-product/contracts.go, change the path-bound ProductID field from string to bool.

Command: `go generate ./features`. Count for each way: `[1]`.

```text
the build stopped:
../features/show-product (feature show-product):
  - Input.ProductID: a path or query parameter must be a string, an int or an int64
exit status 1
features/doc.go:5: running "go": exit status 1
```

### binding-route-parameter

In show-product/contracts.go, change ProductID’s path tag from id to other.

Command: `go generate ./features`. Count for each way: `[1]`.

```text
the build stopped:
../features/show-product (feature show-product):
  - Input.ProductID: "other" is not a parameter of the route
exit status 1
features/doc.go:5: running "go": exit status 1
```

### feature-setting

In payment-events/feature.json, change kind from consumer to invented.

Command: `go generate ./features`. Count for each way: `[1]`.

```text
the build stopped:
../features/payment-events/feature.json:
  - kind must be http, saga, consumer or projection, not "invented"
exit status 1
features/doc.go:5: running "go": exit status 1
```

### unknown-field

In show-product/feature.json, add the unknown field retries with value 3.

Command: `go generate ./features`. Count for each way: `[1]`.

```text
the build stopped:
../features/show-product/feature.json: json: unknown field "retries"
exit status 1
features/doc.go:5: running "go": exit status 1
```

### field-type-decoding

In capture-payment/feature.json, change status from the integer 201 to the string created.

Command: `go generate ./features`. Count for each way: `[1]`.

```text
the build stopped:
../features/capture-payment/feature.json: json: cannot unmarshal string into Go struct field Feature.status of type int
exit status 1
features/doc.go:5: running "go": exit status 1
```

### duplicate-route

In show-product/feature.json, change the route to GET /customers/{id}/orders, already answered by list-customer-orders. Both routes use the same id parameter, so no binding error is introduced.

Command: `go generate ./features`. Count for each way: `[1]`.

```text
the build stopped:
../features/show-product/feature.json: list-customer-orders already answers GET /customers/{id}/orders
exit status 1
features/doc.go:5: running "go": exit status 1
```

### duplicate-topic

In payment-events/feature.json, change the topic to order.events, already consumed by customer-orders.

Command: `go generate ./features`. Count for each way: `[1]`.

```text
the build stopped:
../features/payment-events/feature.json: customer-orders already consumes order.events
exit status 1
features/doc.go:5: running "go": exit status 1
```

### body-type-error

In show-product/contracts.go, make Validate return the string "body-type-error" instead of nil. Generation succeeds; a real go build then fails on the body type error.

Command: `go generate ./features && go build ./...`. Count for each way: `[0]`.

```text
# github.com/fernandocamargo/contracts-experiment/checkout/arms/b/features/show-product
features/show-product/contracts.go:25:9: cannot use "body-type-error" (constant of type string) as error value in return statement: string does not implement error (missing method Error)
```

## Validation

Final validation ran from `/Users/fernando.camargo/_dev/contracts-experiment-measures` with:

```bash
export GOCACHE=/Users/fernando.camargo/_dev/contracts-experiment-measures/.build-measures/gocache
export TMPDIR=/Users/fernando.camargo/_dev/contracts-experiment-measures/.build-measures/tmp
export PYTHONPATH=/Users/fernando.camargo/_dev/contracts-experiment-measures/.build-measures/python
export GOMODCACHE=/Users/fernando.camargo/_dev/contracts-experiment-measures/.build-measures/gomodcache
export PYTHONDONTWRITEBYTECODE=1
export GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local

QUALIFY_GO_CHECK=1 python3 -m unittest discover -s checkout/runner -p 'test_*.py' -v
# Ran 41 tests in 21.607s: OK; no skips.
# Includes the new round-trip test and offline compilation of all 20 qualification exercise packages.

go test ./checkout/runner/rules
# Passed compilation; this package has no test files.

git diff --check
# Passed.

git diff --name-only -- checkout/arms
# Empty.
```

The new test also enforces `GOPROXY=off`, `GOSUMDB=off`, `GOTOOLCHAIN=local`, and `GOWORK=off` on every generator/compiler subprocess. It requires the local Go toolchain; the tested version was `go1.27.5 darwin/arm64`. It adds no dependencies. An initial compiler run attempted a denied write to the default module cache; final validation additionally redirects `GOMODCACHE` inside this checkout. The clean captured evidence is retained locally in the ignored `.build-measures/round-trip-evidence.json`.

Changed review files: `checkout/runner/test_measure_round_trip.py`, `checkout/runner/score.py`, and this report. Nothing was committed. No model or live service was started. The excluded source/run directories were not inspected, and recorded runs were not rescored.
