---
name: http-features
description: HTTP features (no kind, or kind http): feature.json, the pipeline order, and Validate, Authorize, Same, Steps, Apply, Claim, Process, Optional and Transient with their mistakes to avoid.
---

*Part 2 of checkout/arms/b/REFERENCE.md, for loading on demand. Read Part 1 of the reference first.*

## Part 2. HTTP features

### 2.1 `feature.json`

```json
{
  "route": "POST /payments/{id}/capture",
  "roles": ["customer", "support"],
  "status": 201,
  "resource": {"table": "payments", "param": "id"},
  "work": "steps",
  "idempotent": true,
  "optional": false,
  "allowance": {"rate": 1, "burst": 5},
  "capacity": {"waiting": 100, "workers": 2},
  "calls": {"provider": {"attempts": 3, "base": "100ms", "max": "1s", "timeout": "2s", "failures": 5, "cooldown": "30s"}}
}
```

| Field | Meaning |
|---|---|
| `route` | the method and the path. `{name}` is a path parameter. |
| `roles` | the roles that may call. Empty: any caller with a valid token. |
| `status` | the status of a success. Default 200. |
| `resource` | the row (`table`) or the view (`view`) that the request acts on. `param` is the path parameter that holds its key. |
| `work` | `steps` (the default), `apply`, `claim` or `process`. It decides the function that does the work. |
| `idempotent` | the request takes an `Idempotency-Key` header. Adds `Same`. |
| `optional` | parts of the answer can be left out. Adds `Optional`. |
| `allowance` | the rate limit of each caller: `burst` requests at once, refilled at `rate` a second. |
| `capacity` | for `process`: how many items may wait, and how many workers do them. |
| `calls` | the policy of each service. A service that is not named gets the default policy. |

### 2.2 The order of the pipeline

For each request, the build does these steps in this order:

1. It reads the trace id from `X-Trace-Id`, or makes a new one. It sends the trace id back.
2. It checks the token (401) and the roles (403).
3. It checks the rate limit (429 with `Retry-After`).
4. It decodes the body (400) and fills the path and query parameters.
5. It calls **`Validate`** (400).
6. Without a resource: it calls **`Authorize`** (403).
7. With `process`: it gives the item to a worker, and answers 202 `{"accepted": true}`, or 503 when the buffer is full. The request stops here.
8. With `idempotent`: it reads the `Idempotency-Key` (400 when missing) and calls **`Same`**. A key that it saw before returns the first answer.
9. It opens one transaction, scoped to the caller's tenant. With a resource: it locks the row (for `claim`), loads it (404 when missing or in another tenant), and calls **`Authorize`** (403).
10. It calls the work: **`Steps`**, **`Apply`** or **`Claim`**. For `apply` and `claim`, it writes the resource that the function returns.
11. It commits. Then it sends the published events.
12. With `optional`: it calls **`Optional`**.
13. It answers with `status` and the `Output` as JSON. With a table resource, it sends the version in `ETag`.
14. It writes one log line.

### 2.3 `Validate`

```go
func Validate(input Input) error
```

**Decide:** which arguments, or combinations of arguments, are wrong.

**The build:** calls it before it reads or writes anything. It answers 400 with the field that you name.

```go
func Validate(input Input) error {
	if input.Amount <= 0 {
		return platform.FieldError{Field: "amount", Message: "must be more than 0"}
	}
	return nil
}
```

**Mistakes to avoid:**
- Do not read the store. `Validate` checks only the request.
- Return the first wrong field. Use the field's JSON name.
- Return `nil` when there is nothing to check. Do not remove the function.

### 2.4 `Authorize`

```go
func Authorize(caller platform.Identity, input Input) error                     // without a resource
func Authorize(caller platform.Identity, resource Resource, input Input) error  // with a resource
```

**Decide:** whether this caller may do this, to this resource.

**The build:** has already checked the token and the roles in `feature.json`. A resource of another tenant is never found: the caller gets 404 before `Authorize` runs.

```go
func Authorize(caller platform.Identity, resource Resource, input Input) error {
	if caller.Has("support") || resource.Owner == caller.UserID {
		return nil
	}
	return factory.Forbidden("only the payment's owner or support may capture it")
}
```

**Mistakes to avoid:**
- Do not check the tenant. The build does it.
- Do not repeat the roles of `feature.json`. Check only what the roles cannot: the owner, the state of the resource.
- Return `factory.Forbidden`, not `factory.NotFound`, for a caller of the same tenant.

### 2.5 `Same` (with `"idempotent": true`)

```go
func Same(input Input) any
```

**Decide:** what makes two requests the same operation.

**The build:** stores the first answer with the key and the value of `Same`, in the same transaction as the work. It returns the stored answer, with its status, for a repeat. The same key with a different value gives 422. Requests with the same key at the same moment wait for each other, so the work runs once.

```go
func Same(input Input) any {
	return input // the same payment and amount is the same capture
}
```

**Mistakes to avoid:**
- Do not include a value that changes between retries of the same operation, such as a time.
- The key is per tenant. Do not add the tenant.

### 2.6 `Steps` (`"work": "steps"`, the default)

```go
func Steps(ctx context.Context, env factory.Env, input Input) (Output, error)                     // without a resource
func Steps(ctx context.Context, env factory.Env, resource Resource, input Input) (Output, error)  // with a resource
```

**Decide:** what the operation reads and writes, and what it answers.

**The build:** runs it in one transaction. Everything that it writes commits together, or nothing does. The events that it publishes go out only after the commit.

```go
func Steps(ctx context.Context, env factory.Env, resource Resource, input Input) (Output, error) {
	if resource.Status != "authorized" {
		return Output{}, factory.Conflict("the payment is not waiting for a capture")
	}
	receipt, err := env.Provider.Capture(ctx, resource.ID, platform.Money{Amount: input.Amount, Currency: input.Currency})
	if err != nil {
		return Output{}, err
	}
	resource.Status = "captured"
	if _, err := env.Tx.Put("payments", resource.ID, resource, platform.Any); err != nil {
		return Output{}, err
	}
	if err := env.Publish("payment.captured", Output{resource.ID, receipt.ID, "captured"}); err != nil {
		return Output{}, err
	}
	return Output{PaymentID: resource.ID, Receipt: receipt.ID, Status: "captured"}, nil
}
```

**Mistakes to avoid:**
- Return the error of a service as it is. The build gives the right answer (503 or 422).
- Do not catch an error and continue. An error must roll back the transaction.
- A read-only route (`GET`) also uses `Steps`. It reads and answers.

### 2.7 `Apply` (`"work": "apply"`)

```go
func Apply(ctx context.Context, env factory.Env, resource Resource, input Input) (Resource, Output, error)
```

**Decide:** how the change turns the current resource into the next one.

**The build:** reads `If-Match` (428 when missing). It answers 412 when the version is not the current one, also when another request changes the resource at the same moment. It writes the resource that you return, with the version check. It sends the new version in `ETag`.

```go
func Apply(ctx context.Context, env factory.Env, resource Resource, input Input) (Resource, Output, error) {
	if resource.Status == "shipped" {
		return resource, Output{}, factory.Conflict("the order has shipped")
	}
	resource.Address = input.Address
	return resource, Output{OrderID: resource.ID, Address: resource.Address}, nil
}
```

**Mistakes to avoid:**
- Do not write the resource with `env.Tx.Put`. Return it. The build writes it.
- Do not compare versions. The build does it.

### 2.8 `Claim` (`"work": "claim"`)

```go
func Claim(ctx context.Context, env factory.Env, resource Resource, input Input) (Resource, Output, error)
```

**Decide:** what one request takes from a shared, limited resource (seats, stock).

**The build:** locks the resource's row before it reads it. Two requests never see the same free seats. It writes the resource that you return.

```go
func Claim(ctx context.Context, env factory.Env, resource Resource, input Input) (Resource, Output, error) {
	held := 0
	for _, hold := range resource.Holds {
		held += hold.Quantity
	}
	if resource.Seats-held < input.Quantity {
		return resource, Output{}, factory.Conflict("not enough seats are free")
	}
	hold := Hold{ID: env.NewID(), Customer: env.Caller.UserID, Quantity: input.Quantity}
	resource.Holds = append(resource.Holds, hold)
	return resource, Output{HoldID: hold.ID, Quantity: hold.Quantity}, nil
}
```

**Mistakes to avoid:**
- Do not call `tx.Lock`. Do not write the resource with `env.Tx.Put`.
- Keep everything that is limited in the resource. The build locks only the resource's row, not a count in another row.

### 2.9 `Process` (`"work": "process"`)

```go
func Process(ctx context.Context, env factory.Env, input Input) error
```

**Decide:** what one accepted item of work does.

**The build:** answers 202 `{"accepted": true}` when it accepts the item, and 503 when the buffer is full. A worker runs `Process` later, in one transaction, with the caller and the trace id of the request. When the service stops, it does every accepted item first. Nothing accepted is lost.

```go
func Process(ctx context.Context, env factory.Env, input Input) error {
	for _, item := range input.Items {
		if _, err := env.Tx.Put("partner-products", env.Caller.APIKey+"/"+item.SKU, item, platform.Any); err != nil {
			return err
		}
	}
	return nil
}
```

**Mistakes to avoid:**
- The caller does not get the result. Check everything that you can in `Validate` and `Authorize`.
- Do not start a goroutine. The workers are the build's.

### 2.10 `Optional` (`"optional": true`)

```go
func Optional(ctx context.Context, services factory.Services, input Input, output *Output) error                     // without a resource
func Optional(ctx context.Context, services factory.Services, resource Resource, input Input, output *Output) error  // with a resource
```

**Decide:** which parts of the answer the feature can live without, and how to get them.

**The build:** calls it after the commit. When it returns an error, the build answers without those parts, with `"degraded": true` in the JSON. A failure in `Steps` still fails the request: the feature needs what `Steps` gets.

```go
func Optional(ctx context.Context, services factory.Services, input Input, output *Output) error {
	suggested, err := services.Catalogue.Recommendations(ctx, input.ProductID)
	if err != nil {
		return err
	}
	output.Recommendations = suggested
	return nil
}
```

**Mistakes to avoid:**
- Get the required parts in `Steps`, and only the optional parts here.
- Change `output` only when everything succeeded.
- `Output` must be a struct. An idempotent feature cannot be optional: the build stores its answer.

### 2.11 `Transient` (optional)

```go
func Transient(err error) bool
```

**Decide:** which failures of another service may be retried.

**The build:** without `Transient`, it retries only `platform.ErrUnavailable` and `platform.ErrTimeout`. It never retries `platform.ErrRejected` by default. Each retry waits longer, with jitter. After `failures` failures in a row, the circuit breaker opens: calls fail at once with 503, until a test call after `cooldown` succeeds. The whole service shares the breaker.

```go
func Transient(err error) bool {
	return errors.Is(err, platform.ErrUnavailable) || errors.Is(err, platform.ErrTimeout)
}
```

**Mistakes to avoid:**
- Never return true for `platform.ErrRejected`: a refusal does not pass.
- Write `Transient` only when the default does not fit.
