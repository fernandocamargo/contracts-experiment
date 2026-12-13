# Build report: types as data

Build, vet, and the full driver suite pass. Types built from data compile with all nine examples' own contracts and pass their public tests. The fresh reconstruction dry run passes final B+ checks for 0/9 examples.

Work was confined to the `way-c` worktree. Source changes are under `checkout/arms/c/`; `checkout/arms/c/cmd/perfect/` was left unchanged. No commit was made. No experiment task, hidden-test folder, task-generator source, or existing `runs/` record was read or executed.

## 1. Files changed

- `checkout/arms/c/README.md`
- `checkout/arms/c/driver/checks_test.go`
- `checkout/arms/c/driver/drive.go`
- `checkout/arms/c/driver/model_test.go`
- `checkout/arms/c/driver/schema.go`
- `checkout/arms/c/driver/schema_test.go`
- `checkout/arms/c/driver/schemas/declarations.schema.json`
- `checkout/arms/c/driver/schemas/fill.schema.json`
- `checkout/arms/c/driver/source.go`
- `checkout/arms/c/driver/source_test.go`
- `checkout/arms/c/driver/testdata/types/capture-payment.json`
- `checkout/arms/c/driver/testdata/types/change-address.json`
- `checkout/arms/c/driver/testdata/types/customer-orders.json`
- `checkout/arms/c/driver/testdata/types/hold-seats.json`
- `checkout/arms/c/driver/testdata/types/import-catalogue.json`
- `checkout/arms/c/driver/testdata/types/list-customer-orders.json`
- `checkout/arms/c/driver/testdata/types/payment-events.json`
- `checkout/arms/c/driver/testdata/types/place-order.json`
- `checkout/arms/c/driver/testdata/types/show-product.json`
- `checkout/arms/c/driver/types_test.go`
- `checkout/arms/c/driver/variants_test.go`
- `BUILD-REPORT-types-as-data.md`: this report.

Declarations now use a `types` object closed to the manifest names and a `helpers` string. Struct fields and non-struct underlying expressions become `go/ast` declarations printed by `go/format`; each expression is parsed with `go/parser`. Helper source is checked for reserved slot names and manifest type declarations. Fill and declarations repair use the corresponding new schemas. `C-whole` combines types, helpers, and bodies; `C-text` retains its Go-source interface. The work-order quote field named `declarations` is unchanged.

The nine explicit JSON fixtures describe each example's manifest types. Supporting types outside the manifest (such as `Hold`, `Item`, and `Line`) remain in helper source, preserving the examples' own contracts.

## 2. Test results and commands

All Go commands, including subprocesses launched by the tests and dry-run helper, used:

```sh
export GOCACHE=/Users/fernando.camargo/_dev/contracts-experiment-wayc/.build-wayc/gocache
export TMPDIR=/Users/fernando.camargo/_dev/contracts-experiment-wayc/.build-wayc/tmp
```

Commands below ran from `checkout/arms/c/` unless stated otherwise.

| Command | Result |
|---|---|
| `go build -o /Users/fernando.camargo/_dev/contracts-experiment-wayc/.build-wayc/drive-types-as-data ./cmd/drive` | PASS |
| `go vet ./driver ./cmd/drive ./cmd/interpret` | PASS |
| `go test ./driver ./cmd/drive ./cmd/interpret -v -count=1` | PASS; driver suite 187.495 seconds; both command packages compile |
| `go test ./driver -run 'Test(TypeExpressions\|InvalidType\|DeclarationsClose\|Splice\|TextVariant\|EveryFailed\|FillCloses\|RejectedInitial\|RejectedWhole)' -v -count=1` | PASS; focused checks before the full suite |
| `go test ./driver -run 'TestDataTypesPreserveHelperImports\|TestSplice\|TestTypeExpressions' -v -count=1` | PASS after the import-order fix; the new import test reproduced the parser failure before the fix |
| `git diff --check` (repository root) | PASS |
| `git diff --no-index --check <saved-before-file> <changed-file>` (each changed file, using `/dev/null` for additions) | PASS; all 21 source/documentation/fixture files, including untracked files |

`TestTypesAsDataCompileWithNineExamplesOwnContracts` passes for all nine examples. Each subtest validates its JSON fixture, replaces the example's original type/helper declarations with the driver-built declarations while retaining its original contracts, runs the generator, then runs `go test ./checkout/arms/b/features/<example> -count=1` in an isolated allowlisted workspace. These are compilation and public-test checks of data-built types against the example's own contracts.

The full suite also passes check-verdict agreement with B+ on all nine original examples, rejection of a deliberately broken example, closed schema and exclusive type-shape validation, invalid Go expressions, invalid field names, escaped tag round trips, helper imports, helper name refusals, declaration-owner repair, bounded stalls, optional defaults, and the diagnostic interfaces. The perfect-order boundary test uses a stub adapter; it does not execute the real adapter or inspect task-generator code.

Test output: `.build-wayc/types-as-data-validation/tests.out`. A repository-wide root-module test traversal was not run because it would inspect prohibited directories. No experiment task was run.

## 3. Public-example dry run

Command from the repository root, with the cache and temporary-directory exports above:

```sh
PYTHONDONTWRITEBYTECODE=1 OLLAMA_HOST=http://127.0.0.1:11434 \
python3 checkout/arms/c/examples-dry-run.py \
  .build-wayc/drive-types-as-data .build-wayc/types-as-data \
  > .build-wayc/types-as-data-validation/dry-run.out 2>&1
```

The unchanged helper uses the brief's required local model, 8,192 output tokens, 250 calls, and 60 minutes per example. All nine run sequentially from fresh public-example workspaces. The implementation and stage instructions remain fixed throughout this batch. The local server required execution outside the command sandbox's local-network restriction.

Each cell retains the other public examples because their service tests share imports. Only the selected example's contracts and generated wiring are removed. Inputs are its feature settings, public type/slot descriptions, and existing public tests, with the prescribed frozen example supplied to the driver. These results concern public-example reconstruction, and do not establish task or hidden-test performance.

Records are under `.build-wayc/types-as-data/<example>/agent/`. `end-check.json` and `checks.out` contain the independent final B+ check verdict and output for every example, including failed driver runs. Table columns match section 3 of `BUILD-REPORT-ways-0-and-c.md`.

An earlier partial batch is preserved under `.build-wayc/types-as-data-validation/superseded-import-order/`, with wrapper output in `superseded-import-order.out`. It was stopped during import-catalogue after finding a splice bug: generated types preceded helper imports, so valid helper source could receive a false Go-parse failure. The driver now appends generated types after the parsed helper declarations, preserving import ordering. A regression test reproduces the failure before the fix and passes after it. The table below includes only the fresh complete batch with the corrected driver; no records from that partial batch are pooled into it.

| Example | Calls | Transport | Output limit | Not JSON | Schema | Go parse | Refused | Checks at end |
|---|---:|---:|---:|---:|---:|---:|---:|---|
| capture-payment | 17 | 0 | 0 | 0 | 0 | 11 | 4 | FAIL |
| change-address | 16 | 0 | 0 | 0 | 0 | 12 | 3 | FAIL |
| hold-seats | 16 | 0 | 0 | 0 | 0 | 12 | 3 | FAIL |
| show-product | 19 | 0 | 0 | 0 | 0 | 14 | 3 | FAIL |
| import-catalogue | 16 | 0 | 0 | 0 | 0 | 12 | 0 | FAIL |
| payment-events | 16 | 0 | 0 | 0 | 0 | 11 | 3 | FAIL |
| customer-orders | 13 | 0 | 0 | 0 | 0 | 9 | 0 | FAIL |
| list-customer-orders | 16 | 0 | 0 | 0 | 0 | 12 | 2 | FAIL |
| place-order | 19 | 0 | 0 | 0 | 0 | 15 | 3 | FAIL |

The complete batch recorded 148 calls: 108 Go-parse failures and 21 refused answers. Transport, output-limit, JSON, and schema failures were zero. Every driver run stopped under the unchanged two-repair stall rule.

## 4. First failed answer for each failing example

Call numbers below are one-based line numbers in each example's `agent/calls.jsonl`. Each first failed answer is reproduced verbatim; its recorded error explains the validation failure. Final-check causes are reported separately because later repairs can change the remaining failure.

### capture-payment

First failed answer: call 2, stage `declare`, owner `checkout/arms/b/features/capture-payment#declarations`, kind `refused`.

Why it failed: `helpers` declares the reserved slots `Validate`, `Authorize`, `Same`, `Steps`, and `Transient`. The driver refuses the entire declarations answer, including its type data.

Recorded error:

```text
declarations must exclude every function or declaration named in slots; remove Validate, Authorize, Same, Steps, Transient
```

Why the example still fails: The final workspace retains a placeholder `Resource` without fields such as `ID`, and unfinished contracts. Vet and public-test compilation fail.

Driver end status: `stalled: two repairs left the same finding for checkout/arms/b/features/capture-payment#Authorize`. Independent B+ check exit: `1`. Full check output: `.build-wayc/types-as-data/capture-payment/checks.out`.

First failed answer:

```json
{
  "helpers": "package capturepayment\n\nimport (\n\t\"context\"\n\t\"errors\"\n\t\"regexp\"\n\n\t\"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory\"\n\t\"github.com/fernandocamargo/contracts-experiment/checkout/platform\"\n)\n\nvar currency = regexp.MustCompile(`^[A-Z]{3}$`)\n\n// Validate: a positive amount in a three-letter currency.\nfunc Validate(input Input) error {\n\tif input.Amount <= 0 {\n\t\treturn platform.FieldError{Field: \"amount\", Message: \"must be more than 0\"}\n\t}\n\tif !currency.MatchString(input.Currency) {\n\t\treturn platform.FieldError{Field: \"currency\", Message: \"must be three capital letters\"}\n\t}\n\treturn nil\n}\n\n// Authorize: the payment's owner, or support staff.\nfunc Authorize(caller platform.Identity, resource Resource, input Input) error {\n\tif caller.Has(\"support\") || resource.Owner == caller.UserID {\n\t\treturn nil\n\t}\n\treturn factory.Forbidden(\"only the payment's owner or support may capture it\")\n}\n\n// Same: the same payment and amount is the same capture.\nfunc Same(input Input) any {\n\treturn input\n}\n\n// Steps captures the amount at the provider, and records it on the payment.\nfunc Steps(ctx context.Context, env factory.Env, resource Resource, input Input) (Output, error) {\n\tif resource.Status != \"authorized\" {\n\t\treturn Output{}, factory.Conflict(\"the payment is not waiting for a capture\")\n\t}\n\tif input.Currency != resource.Amount.Currency || input.Amount > resource.Amount.Amount {\n\t\treturn Output{}, factory.Unprocessable(\"the amount is more than the authorisation\")\n\t}\n\treceipt, err := env.Provider.Capture(ctx, resource.ID, platform.Money{Amount: input.Amount, Currency: input.Currency})\n\tif err != nil {\n\t\treturn Output{}, err\n\t}\n\tresource.Status, resource.Receipt, resource.Captured = \"captured\", receipt.ID, input.Amount\n\tif _, err := env.Tx.Put(\"payments\", resource.ID, resource, platform.Any); err != nil {\n\t\treturn Output{}, err\n\t}\n\tif err := env.Publish(\"payment.captured\", Output{resource.ID, receipt.ID, \"captured\"}); err != nil {\n\t\treturn Output{}, err\n\t}\n\treturn Output{PaymentID: resource.ID, Receipt: receipt.ID, Status: \"captured\"}, nil\n}\n\n// Transient: the provider's outages and timeouts may pass; a refusal never does.\nfunc Transient(err error) bool {\n\treturn errors.Is(err, platform.ErrUnavailable) || errors.Is(err, platform.ErrTimeout)\n}"
,
  "types": {
    "Input": {
      "fields": [
        {
          "name": "PaymentID",
          "tags": {
            "json": "\"-\"",
            "path": "\"id\""
          },
          "type": "string"
        },
        {
          "name": "Amount",
          "tags": {
            "json": "\"amount\""
          },
          "type": "int64"
        },
        {
          "name": "Currency",
          "tags": {
            "json": "\"currency\""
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
            "json": "\"paymentId\""
          },
          "type": "string"
        },
        {
          "name": "Receipt",
          "tags": {
            "json": "\"receipt\""
          },
          "type": "string"
        },
        {
          "name": "Status",
          "tags": {
            "json": "\"status\""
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
            "json": "\"id\""
          },
          "type": "string"
        },
        {
          "name": "Owner",
          "tags": {
            "json": "\"owner\""
          },
          "type": "string"
        },
        {
          "name": "Amount",
          "tags": {
            "json": "\"amount\""
          },
          "type": "platform.Money"
        },
        {
          "name": "Status",
          "tags": {
            "json": "\"status\""
          },
          "type": "string"
        },
        {
          "name": "Receipt",
          "tags": {
            "json": "\"receipt,omitempty\""
          },
          "type": "string"
        },
        {
          "name": "Captured",
          "tags": {
            "json": "\"captured,omitempty\""
          },
          "type": "int64"
        }
      ]
    }
  }
}
```

### change-address

First failed answer: call 2, stage `declare`, owner `checkout/arms/b/features/change-address#declarations`, kind `refused`.

Why it failed: `helpers` redeclares manifest type `Input`. Manifest types must be supplied through `types`, so the driver refuses the answer.

Recorded error:

```text
helpers must exclude manifest type Input
```

Why the example still fails: The final workspace retains a placeholder `Resource` without fields such as `ID`, `Owner`, and `Status`, and unfinished contracts. Vet and public-test compilation fail.

Driver end status: `stalled: two repairs left the same finding for checkout/arms/b/features/change-address#Apply`. Independent B+ check exit: `1`. Full check output: `.build-wayc/types-as-data/change-address/checks.out`.

First failed answer:

```json
{
  "helpers": "package changeaddress\n\nimport (\n\t\"context\"\n\n\t\"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory\"\n\t\"github.com/fernandocamargo/contracts-experiment/checkout/platform\"\n)\n\n// Input is the order in the path and the new address in the body.\ntype Input struct {\n\tOrderID string           `json:\"-\" path:\"id\"`\n\tAddress platform.Address `json:\"address\"`\n}\n\n// Resource is the stored order.\ntype Resource struct {\n\tID      string           `json:\"id\"`\n\tOwner   string           `json:\"owner\"`\n\tStatus  string           `json:\"status\"` // placed, shipped\n\tAddress platform.Address `json:\"address\"`\n}\n\n// Output is the order's new address.\ntype Output struct {\n\tOrderID string           `json:\"orderId\"`\n\tAddress platform.Address `json:\"address\"`\n}\n\n// Validate: every line of the address.\nfunc Validate(input Input) error {\n\tswitch {\n\tcase input.Address.Line1 == \"\":\n\t\treturn platform.FieldError{Field: \"address.line1\", Message: \"is required\"}\n\tcase input.Address.City == \"\":\n\t\treturn platform.FieldError{Field: \"address.city\", Message: \"is required\"}\n\tcase len(input.Address.Country) != 2:\n\t\treturn platform.FieldError{Field: \"address.country\", Message: \"must be a two-letter country code\"}\n\t}\n\treturn nil\n}\n\n// Authorize: only the order's owner.\nfunc Authorize(caller platform.Identity, resource Resource, input Input) error {\n\tif resource.Owner != caller.UserID {\n\t\treturn factory.Forbidden(\"only the order's owner may change its address\")\n\t}\n\treturn nil\n}\n\n// Apply: a shipped order keeps its address.\nfunc Apply(ctx context.Context, env factory.Env, resource Resource, input Input) (Resource, Output, error) {\n\tif resource.Status == \"shipped\" {\n\t\treturn resource, Output{}, factory.Conflict(\"the order has shipped\")\n\t}\n\tresource.Address = input.Address\n\treturn resource, Output{OrderID: resource.ID, Address: resource.Address}, nil\n}\n",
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

First failed answer: call 2, stage `declare`, owner `checkout/arms/b/features/hold-seats#declarations`, kind `refused`.

Why it failed: `helpers` declares the reserved slots `Validate`, `Authorize`, and `Claim`. The driver refuses the entire answer.

Recorded error:

```text
declarations must exclude every function or declaration named in slots; remove Validate, Authorize, Claim
```

Why the example still fails: The final workspace retains a placeholder `Resource` without fields such as `ID`, `Seats`, and `Holds`, and unfinished contracts. Vet and public-test compilation fail.

Driver end status: `stalled: two repairs left the same finding for checkout/arms/b/features/hold-seats#Authorize`. Independent B+ check exit: `1`. Full check output: `.build-wayc/types-as-data/hold-seats/checks.out`.

First failed answer:

```json
{
  "helpers": "package holdseats\n\nimport (\n\t\"context\"\n\t\"fmt\"\n\n\t\"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory\"\n\t\"github.com/fernandocamargo/contracts-experiment/checkout/platform\"\n)\n\n// Validate: one to four seats.\nfunc Validate(input Input) error {\n\tif input.Quantity < 1 || input.Quantity > 4 {\n\t\treturn platform.FieldError{Field: \"quantity\", Message: \"must be from 1 to 4\"}\n\t}\n\treturn nil\n}\n\n// Authorize: any customer of the event's tenant.\nfunc Authorize(caller platform.Identity, resource Resource, input Input) error {\n\treturn nil\n}\n\n// Claim takes the seats when enough are free.\nfunc Claim(ctx context.Context, env factory.Env, resource Resource, input Input) (Resource, Output, error) {\n\theld := 0\n\tfor _, hold := range resource.Holds {\n\t\theld += hold.Quantity\n\t}\n\tif resource.Seats-held < input.Quantity {\n\t\treturn resource, Output{}, factory.Conflict(fmt.Sprintf(\"only %d seats are free\", resource.Seats-held))\n\t}\n\thold := Hold{ID: env.NewID(), Customer: env.Caller.UserID, Quantity: input.Quantity}\n\tresource.Holds = append(resource.Holds, hold)\n\treturn resource, Output{HoldID: hold.ID, Quantity: hold.Quantity}, nil\n}\n"
  ,
  "types": {
    "Input": {
      "fields": [
        {
          "name": "EventID",
          "tags": {
            "json": "\"-\"",
            "path": "\"id\""
          },
          "type": "string"
        },
        {
          "name": "Quantity",
          "tags": {
            "json": "\"quantity\""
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
            "json": "\"holdId\""
          },
          "type": "string"
        },
        {
          "name": "Quantity",
          "tags": {
            "json": "\"quantity\""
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
            "json": "\"id\""
          },
          "type": "string"
        },
        {
          "name": "Seats",
          "tags": {
            "json": "\"seats\""
          },
          "type": "int"
        },
        {
          "name": "Holds",
          "tags": {
            "json": "\"holds\""
          },
          "type": "[]Hold"
        }
      ]
    }
  }
}
```

### show-product

First failed answer: call 2, stage `declare`, owner `checkout/arms/b/features/show-product#declarations`, kind `refused`.

Why it failed: `helpers` declares the reserved slots `Validate`, `Authorize`, `Steps`, `Optional`, and `Transient`. The driver refuses the entire answer.

Recorded error:

```text
declarations must exclude every function or declaration named in slots; remove Validate, Authorize, Steps, Optional, Transient
```

Why the example still fails: Contracts remain unfinished. The public tests receive HTTP 500 and report that the catalogue was never called, so optional recommendations and breaker behavior fail.

Driver end status: `stalled: two repairs left the same finding for checkout/arms/b/features/show-product#Authorize`. Independent B+ check exit: `1`. Full check output: `.build-wayc/types-as-data/show-product/checks.out`.

First failed answer:

```json
{
  "helpers": "func Validate(input Input) error {\n\treturn nil\n}\n\nfunc Authorize(caller platform.Identity, input Input) error {\n\treturn nil\n}\n\nfunc Steps(ctx context.Context, env factory.Env, input Input) (Output, error) {\n\tprice, err := env.Catalogue.Price(ctx, input.ProductID)\n\tif err != nil {\n\t\treturn Output{}, err\n\t}\n\treturn Output{ProductID: input.ProductID, Price: price, Recommendations: []string{}}, nil\n}\n\nfunc Optional(ctx context.Context, services factory.Services, input Input, output *Output) error {\n\tsuggested, err := services.Catalogue.Recommendations(ctx, input.ProductID)\n\tif err != nil {\n\t\treturn err\n\t}\n\toutput.Recommendations = suggested\n\treturn nil\n}\n\nfunc Transient(err error) bool {\n\treturn errors.Is(err, platform.ErrUnavailable) || errors.Is(err, platform.ErrTimeout)\n}"
  ,"types": {
    "Input": {
      "fields": [
        {
          "name": "ProductID",
          "tags": {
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

First failed answer: call 3, stage `fill`, owner `checkout/arms/b/features/import-catalogue#Validate`, kind `go_parse`.

Why it failed: `bodies.Validate` contains complete function declarations, starting with `func Validate(input Input) error`, followed by more functions. A body value must contain statements; nesting those declarations inside the supplied signature does not parse.

Recorded error:

```text
contracts.go:3:6: expected '(', found Validate (and 21 more errors)
```

Why the example still fails: The accepted type data uses `[]Item`, but supporting type `Item` is absent from helper declarations. The final build fails with `undefined: Item`; body-format failures also remain.

Driver end status: `stalled: two repairs left the same finding for checkout/arms/b/features/import-catalogue#Authorize`. Independent B+ check exit: `1`. Full check output: `.build-wayc/types-as-data/import-catalogue/checks.out`.

First failed answer:

```json
{
  "bodies": {
    "Validate": "func Validate(input Input) error {\n\treturn nil\n}\n\n// ValidateInput checks that the input contains from 1 to 100 items, each with a SKU and a price.\nfunc ValidateInput(input Input) error {\n\tif len(input.Items) < 1 || len(input.Items) > 100 {\n\t\treturn platform.FieldError{Field: \"items\", Message: \"must hold from 1 to 100 items\"}\n\t}\n\tfor index, item := range input.Items {\n\t\tif item.SKU == \"\" || item.Price.Amount <= 0 {\n\t\t\treturn platform.FieldError{Field: fmt.Sprintf(\"items[%d]\", index), Message: \"needs a SKU and a price\"}\n\t\t}\n\t}\n\treturn nil\n}\n\n// Authorize returns factory.Forbidden when the caller may not do this. The build answers 403.\nfunc Authorize(caller platform.Identity, input Input) error {\n\treturn nil\n}\n\n// AuthorizePartner checks that the caller has the partner role.\nfunc AuthorizePartner(caller platform.Identity, input Input) error {\n\tif !caller.Has(\"partner\") {\n\t\treturn factory.Forbidden(\"only partners can import catalogues\")\n\t}\n\treturn nil\n}\n\n// Process does one accepted item of work, in the background, in one transaction. The build answers 202 when it accepts the item, and 503 when the buffer is full.\nfunc Process(ctx context.Context, env factory.Env, input Input) error {\n\treturn errors.New(\"not decided yet\")\n}\n\n// ProcessImport writes the batch's products into the store, keyed by partner and SKU.\nfunc ProcessImport(ctx context.Context, env factory.Env, input Input) error {\n\tfor _, item := range input.Items {\n\t\tif _, err := env.Tx.Put(\"partner-products\", env.Caller.APIKey+\"/\"+item.SKU, item, platform.Any); err != nil {\n\t\t\treturn err\n\t\t}\n\t}\n\treturn nil\n}\n\n// IsTransientError determines whether an error is transient and retryable.\nfunc IsTransientError(err error) bool {\n\treturn err == nil ||\n\t\terr == platform.ErrUnavailable ||\n\t\terr == platform.ErrTimeout\n}\n"
  },
  "helpers": "func ValidateInput(input Input) error {\n\tif len(input.Items) < 1 || len(input.Items) > 100 {\n\t\treturn platform.FieldError{Field: \"items\", Message: \"must hold from 1 to 100 items\"}\n\t}\n\tfor index, item := range input.Items {\n\t\tif item.SKU == \"\" || item.Price.Amount <= 0 {\n\t\t\treturn platform.FieldError{Field: fmt.Sprintf(\"items[%d]\", index), Message: \"needs a SKU and a price\"}\n\t\t}\n\t}\n\treturn nil\n}\n\nfunc AuthorizePartner(caller platform.Identity, input Input) error {\n\tif !caller.Has(\"partner\") {\n\t\treturn factory.Forbidden(\"only partners can import catalogues\")\n\t}\n\treturn nil\n}\n\nfunc ProcessImport(ctx context.Context, env factory.Env, input Input) error {\n\tfor _, item := range input.Items {\n\t\tif _, err := env.Tx.Put(\"partner-products\", env.Caller.APIKey+\"/\"+item.SKU, item, platform.Any); err != nil {\n\t\t\treturn err\n\t\t}\n\t}\n\treturn nil\n}\n\nfunc IsTransientError(err error) bool {\n\treturn err == nil ||\n\t\terr == platform.ErrUnavailable ||\n\t\terr == platform.ErrTimeout\n}\n"
}
```

### payment-events

First failed answer: call 2, stage `declare`, owner `checkout/arms/b/features/payment-events#declarations`, kind `refused`.

Why it failed: `helpers` redeclares manifest type `Event`. That type must be supplied through `types`, so the driver refuses the answer.

Recorded error:

```text
helpers must exclude manifest type Event
```

Why the example still fails: An accepted `Identify` body reads `event.ID`, while the remaining `Event` declaration lacks that field. The final build fails, and the `Handle` owner stalls.

Driver end status: `stalled: two repairs left the same finding for checkout/arms/b/features/payment-events#Handle`. Independent B+ check exit: `1`. Full check output: `.build-wayc/types-as-data/payment-events/checks.out`.

First failed answer:

```json
{
  "helpers": "package paymentevents\n\nimport (\n\t\"context\"\n\t\"strings\"\n\n\t\"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory\"\n\t\"github.com/fernandocamargo/contracts-experiment/checkout/platform\"\n)\n\n// Event is one webhook event of the payment provider.\ntype Event struct {\n\tID        string `json:\"id\"`\n\tType      string `json:\"type\"` // payment.captured, payment.refunded\n\tPaymentID string `json:\"paymentId\"`\n}\n\ntype payment struct {\n\tID     string `json:\"id\"`\n\tStatus string `json:\"status\"`\n}\n\n// Identify: the provider's event id.\nfunc Identify(event Event) string {\n\treturn event.ID\n}\n\n// Handle records the payment's new status.\nfunc Handle(ctx context.Context, env factory.Env, event Event) error {\n\tstatus := map[string]string{\"payment.captured\": \"captured\", \"payment.refunded\": \"refunded\"}[event.Type]\n\tif status == \"\" {\n\t\treturn platform.FieldError{Field: \"type\", Message: \"is not an event this service knows\"}\n\t}\n\tvar stored payment\n\tif _, err := env.Tx.Get(\"payments\", event.PaymentID, &stored); err != nil {\n\t\treturn err\n\t}\n\tstored.Status = status\n\t_, err := env.Tx.Put(\"payments\", event.PaymentID, stored, platform.Any)\n\treturn err\n}\n\n// Poison decides which failures will never succeed.\nfunc Poison(err error) bool {\n\tif strings.Contains(err.Error(), \"is not an event this service knows\") {\n\t\treturn true\n\t}\n\treturn false\n}\n\n// Transient decides which failures of another service may be retried.\nfunc Transient(err error) bool {\n\treturn platform.IsTransient(err)\n}"
, "types": {
    "Event": {
      "fields": [
        {
          "name": "ID",
          "tags": {
            "json": "id"
          },
          "type": "string"
        },
        {
          "name": "Type",
          "tags": {
            "json": "type"
          },
          "type": "string"
        },
        {
          "name": "PaymentID",
          "tags": {
            "json": "paymentId"
          },
          "type": "string"
        }
      ]
    }
  }
}
```

### customer-orders

First failed answer: call 3, stage `fill`, owner `checkout/arms/b/features/customer-orders#Order`, kind `go_parse`.

Why it failed: `bodies.Order` contains the complete `func Order(event Event) (string, int64)` declaration. The driver supplies that signature and braces, so this value produces an invalid nested function declaration.

Recorded error:

```text
contracts.go:3:6: expected '(', found Order (and 1 more errors)
```

Why the example still fails: Helper source imports `go.solo.io/featurefactory/platform`, which is not provided by a required module in this workspace. The final build fails on that import; body-format failures also remain.

Driver end status: `stalled: two repairs left the same finding for checkout/arms/b/features/customer-orders#Order`. Independent B+ check exit: `1`. Full check output: `.build-wayc/types-as-data/customer-orders/checks.out`.

First failed answer:

```json
{
  "bodies": {
    "Order": "func Order(event Event) (string, int64) {\n\treturn event.Customer, event.Sequence\n}\n"
  },
  "helpers": ""
}
```

### list-customer-orders

First failed answer: call 2, stage `declare`, owner `checkout/arms/b/features/list-customer-orders#declarations`, kind `refused`.

Why it failed: `helpers` declares the reserved slots `Validate`, `Authorize`, and `Steps`. The driver refuses the entire answer.

Recorded error:

```text
declarations must exclude every function or declaration named in slots; remove Validate, Authorize, Steps
```

Why the example still fails: The accepted type data uses `Line`, but supporting type `Line` is absent from helper declarations. The final build fails with `undefined: Line`; body-format failures also remain.

Driver end status: `stalled: two repairs left the same finding for checkout/arms/b/features/list-customer-orders#Authorize`. Independent B+ check exit: `1`. Full check output: `.build-wayc/types-as-data/list-customer-orders/checks.out`.

First failed answer:

```json
{
  "helpers": "func Validate(input Input) error {\n\treturn nil\n}\n\nfunc Authorize(caller platform.Identity, resource Resource, input Input) error {\n\tif caller.Has(\"support\") || caller.UserID == resource.Customer {\n\t\treturn nil\n\t}\n\treturn factory.Forbidden(\"only the customer or support may see these orders\")\n}\n\nfunc Steps(ctx context.Context, env factory.Env, resource Resource, input Input) (Output, error) {\n\treturn Output{Orders: resource.Orders}, nil\n}"
,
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

First failed answer: call 2, stage `declare`, owner `checkout/arms/b/features/place-order#declarations`, kind `refused`.

Why it failed: `helpers` redeclares manifest type `Input`. That type must be supplied through `types`, so the driver refuses the answer.

Recorded error:

```text
helpers must exclude manifest type Input
```

Why the example still fails: Saga contracts remain unfinished. The public tests receive HTTP 500; the failed-shipment test records zero payment voids and zero stock releases.

Driver end status: `stalled: two repairs left the same finding for checkout/arms/b/features/place-order#Authorize`. Independent B+ check exit: `1`. Full check output: `.build-wayc/types-as-data/place-order/checks.out`.

First failed answer:

```json
{
  "helpers": "package placeorder\n\nimport (\n\t\"context\"\n\n\t\"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory\"\n\t\"github.com/fernandocamargo/contracts-experiment/checkout/platform\"\n)\n\n// Input is the order.\ntype Input struct {\n\tSKU      string           `json:\"sku\"`\n\tQuantity int              `json:\"quantity\"`\n\tAddress  platform.Address `json:\"address\"`\n}\n\n// State is what the steps know and remember.\ntype State struct {\n\tCustomer      string           `json:\"customer\"`\n\tSKU           string           `json:\"sku\"`\n\tQuantity      int              `json:\"quantity\"`\n\tAddress       platform.Address `json:\"address\"`\n\tPrice         platform.Money   `json:\"price\"`\n\tScore         int              `json:\"score\"`\n\tReservation   string           `json:\"reservation,omitempty\"`\n\tAuthorization string           `json:\"authorization,omitempty\"`\n\tLabel         string           `json:\"label,omitempty\"`\n}\n\n// Output is the placed order.\ntype Output struct {\n\tOrderID string         `json:\"orderId\"`\n\tTotal   platform.Money `json:\"total\"`\n\tLabel   string         `json:\"label\"`\n}\n\n// Validate: a SKU, one to ten items, and a country.\nfunc Validate(input Input) error {\n\tswitch {\n\tcase input.SKU == \"\":\n\t\treturn platform.FieldError{Field: \"sku\", Message: \"is required\"}\n\tcase input.Quantity < 1 || input.Quantity > 10:\n\t\treturn platform.FieldError{Field: \"quantity\", Message: \"must be from 1 to 10\"}\n\tcase len(input.Address.Country) != 2:\n\t\treturn platform.FieldError{Field: \"address.country\", Message: \"must be a two-letter country code\"}\n\t}\n\treturn nil\n}\n\n// Authorize: any customer, which the route's roles already check.\nfunc Authorize(caller platform.Identity, input Input) error {\n\treturn nil\n}\n\n// Same: the same items to the same address.\nfunc Same(input Input) any {\n\treturn input\n}\n\n// Begin keeps the order and its customer.\nfunc Begin(caller platform.Identity, input Input) State {\n\treturn State{Customer: caller.UserID, SKU: input.SKU, Quantity: input.Quantity, Address: input.Address}\n}\n\n// StepPrice reads the unit price.\nfunc StepPrice(ctx context.Context, services factory.Services, key string, state *State) error {\n\tprice, err := services.Catalogue.Price(ctx, state.SKU)\n\tstate.Price = platform.Money{Amount: price.Amount * int64(state.Quantity), Currency: price.Currency}\n\treturn err\n}\n\n// StepFraud refuses a risky order.\nfunc StepFraud(ctx context.Context, services factory.Services, key string, state *State) error {\n\tscore, err := services.Fraud.Score(ctx, key, state.Price)\n\tif err != nil {\n\t\treturn err\n\t}\n\tif score > 80 {\n\t\treturn factory.Unprocessable(\"the order was refused\")\n\t}\n\tstate.Score = score\n\treturn nil\n}\n\n// StepReserve holds the stock.\nfunc StepReserve(ctx context.Context, services factory.Services, key string, state *State) error {\n\treservation, err := services.Inventory.Reserve(ctx, key, state.SKU, state.Quantity)\n\tstate.Reservation = reservation.ID\n\treturn err\n}\n\n// UndoReserve releases the stock.\nfunc UndoReserve(ctx context.Context, services factory.Services, key string, state State) error {\n\treturn services.Inventory.Release(ctx, state.Reservation)\n}\n\n// StepAuthorize holds the money.\nfunc StepAuthorize(ctx context.Context, services factory.Services, key string, state *State) error {\n\treceipt, err := services.Provider.Authorize(ctx, key, state.Price)\n\tstate.Authorization = receipt.ID\n\treturn err\n}\n\n// UndoAuthorize releases the money.\nfunc UndoAuthorize(ctx context.Context, services factory.Services, key string, state State) error {\n\treturn services.Provider.Void(ctx, state.Authorization)\n}\n\n// StepShip creates the shipment.\nfunc StepShip(ctx context.Context, services factory.Services, key string, state *State) error {\n\tlabel, err := services.Carrier.Label(ctx, key, state.Address)\n\tstate.Label = label.ID\n\treturn err\n}\n\n// UndoShip cancels the shipment.\nfunc UndoShip(ctx context.Context, services factory.Services, key string, state State) error {\n\treturn services.Carrier.Cancel(ctx, state.Label)\n}\n\ntype sequence struct {\n\tNext int64 `json:\"next\"`\n}\n\n// Finish writes the order and tells the customer's order list, in the customer's sequence.\nfunc Finish(ctx context.Context, env factory.Env, id string, state State) (Output, error) {\n\tif _, err := env.Tx.Put(\"orders\", id, state, platform.Absent); err != nil {\n\t\treturn Output{}, err\n\t}\n\tvar counter sequence\n\tversion, err := env.Tx.Get(\"customer-sequences\", state.Customer, &counter)\n\tif err != nil && err != platform.ErrNotFound {\n\t\treturn Output{}, err\n\t}\n\tcounter.Next++\n\tif _, err := env.Tx.Put(\"customer-sequences\", state.Customer, counter, version); err != nil {\n\t\treturn Output{}, err\n\t}\n\tevent := map[string]any{\"customer\": state.Customer, \"sequence\": counter.Next, \"orderId\": id, \"status\": \"placed\", \"total\": state.Price.Amount}\n\tif err := env.Publish(\"order.events\", event); err != nil {\n\t\treturn Output{}, err\n\t}\n\treturn Output{OrderID: id, Total: state.Price, Label: state.Label}, nil\n}"
  ,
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
