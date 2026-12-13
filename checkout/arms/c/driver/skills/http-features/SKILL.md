---
name: http-features
description: Use for an HTTP feature (feature.json with no kind): which functions to write for its work, and the mistakes to avoid in Validate, Authorize, Same, Steps, Apply, Claim, Process, Optional and Transient.
---

A digest of `checkout/arms/b/REFERENCE.md` Part 2. The full text, with the order of the pipeline, is there.

## Do it in this order

1. Read the feature's `feature.json`. `work`, `idempotent`, `optional` and `resource` decide the functions.
2. Open the feature's `contracts.go`. The build wrote every type and function you must fill in.
3. Copy the shape of the closest example in `checkout/arms/b/features/`:

| feature.json | Example |
|---|---|
| `"work": "steps"` (the default) | `capture-payment` |
| `"work": "apply"` | `change-address` |
| `"work": "claim"` | `hold-seats` |
| `"work": "process"` | `import-catalogue` |
| `"optional": true` | `show-product` |
| a route that reads a view | `list-customer-orders` |

4. Run `./checkout/arms/b/plus/scripts/check.sh` until it exits 0.

## Each function: what you decide, and the mistakes to avoid

- **Validate**: which arguments are wrong. Do not read the store. Return the first wrong field as `platform.FieldError` with its JSON name. Return `nil` when there is nothing to check.
- **Authorize**: whether this caller may do this. Do not check the tenant, and do not repeat the roles of `feature.json`. Check the owner and the state. Return `factory.Forbidden`, not `factory.NotFound`.
- **Same** (`idempotent`): what makes two requests the same operation. Leave out values that change between retries, such as a time. Do not add the tenant.
- **Steps**: what the operation reads, writes and answers, in one transaction. Return a service's error as it is. Do not catch an error and continue. A `GET` also uses `Steps`.
- **Apply**: the next resource from the current one. Return it. Do not call `env.Tx.Put`, and do not compare versions: the build does both.
- **Claim**: what one request takes from a limited resource. Do not call `tx.Lock` or `env.Tx.Put`. Keep everything that is limited in the resource's own row.
- **Process**: what one accepted item does. The caller never sees the result, so check all you can in `Validate` and `Authorize`. Do not start a goroutine.
- **Optional**: the parts of the answer the feature can live without. Get the required parts in `Steps`. Change `output` only when everything succeeded. An idempotent feature cannot be optional.
- **Transient** (rarely needed): which failures may be retried. Never return true for `platform.ErrRejected`.
