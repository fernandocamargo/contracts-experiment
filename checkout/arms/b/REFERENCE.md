# The reference of the contracts

This reference is for the agent that writes a feature. Read Part 1 completely. Then read only the part for the `kind` in your `feature.json`.

| Your `feature.json` has | Read |
|---|---|
| no `kind`, or `"kind": "http"` | Part 1, then Part 2 |
| `"kind": "saga"` | Part 1, then Part 3 |
| `"kind": "consumer"` | Part 1, then Part 4 |
| `"kind": "projection"` | Part 1, then Part 5 |
| a need that no contract covers | Part 6 |

---

## Part 1. What everyone must know

### 1.1 The deal

You write **decisions**. The build writes the **plumbing**.

Each feature is a folder in `features/`. The folder holds:

| File | Who writes it | What it holds |
|---|---|---|
| `feature.json` | the team | what the feature is: its route or topic, its roles, its settings |
| `contracts.go` | **you** | the types and the functions of the feature: one decision in each function |
| `zz_generated.go` | the build | the wiring. **Never edit it.** |
| `feature_test.go` | you, when the task asks | the feature's tests |

The build does these things for every feature. **Do not write them yourself:**

- HTTP: the route, the JSON decoding, the status codes, the answer.
- The token (401), the roles (403), the tenant (404 for another tenant's data).
- The rate limit (429 with `Retry-After`) and the buffer (503).
- The transaction, the version check (412), the lock, the idempotency (the stored answer, 422).
- Retries, backoff with jitter, timeouts, the circuit breaker (503).
- Queue acknowledgements, deduplication, dead letters.
- The saga's order, its parallel steps, its undos, its deadline, its recovery.
- Trace ids and the log line.

**Never do these things in `contracts.go`:**

- Do not call `platform.Scoped`. Every transaction that you get is already scoped to the tenant.
- Do not call `time.Now` or `time.Sleep`. Use `env.Clock.Now()`.
- Do not write a retry loop. Do not write a circuit breaker.
- Do not call `Queue.Publish`. Use `env.Publish`.
- Do not call `tx.Lock`. Use `"work": "claim"`.
- Do not log. Do not use `fmt.Print`, `log` or `slog`.
- Do not put an internal error text, a token or a card number into an error message.
- Do not change a function's signature. Do not edit `feature.json` or `zz_generated.go`.

### 1.2 How to do a task

1. Read `feature.json` and the task.
2. If the folder has no `contracts.go`, run the build once. It writes a `contracts.go` with every type and every function that you must write. Each function has a comment that says its decision.
3. Write the types and the functions.
4. Run the build and the tests:

   ```
   go generate ./features && go build ./... && go test ./features/<your-feature>/
   ```

5. If the build stops, read its message. It names the function, the decision, and the exact signature to declare. Correct the function and run the build again.

Look at the examples in `features/`. There is one for each kind of work:

| Example | It shows |
|---|---|
| `capture-payment` | `Same` (idempotency), a resource, a call to the payment provider, `Transient` |
| `change-address` | `Apply` (a version check) |
| `hold-seats` | `Claim` (a lock on a shared resource) |
| `show-product` | `Optional` (degradation), the circuit breaker |
| `import-catalogue` | `Process` (background work), the rate limit |
| `payment-events` | a consumer: `Identify`, `Handle`, dead letters |
| `customer-orders` | a projection: `Order`, `Project` |
| `list-customer-orders` | a route that reads a projection's view |
| `place-order` | a saga: `Begin`, steps, undos, `Finish` |

### 1.3 Errors, and the answers that they give

Return these errors from your functions. The build turns each error into its answer.

| You return | The caller gets |
|---|---|
| `platform.FieldError{Field: "amount", Message: "must be more than 0"}` | 400, with the field |
| `factory.Forbidden("message")` | 403 |
| `factory.NotFound("message")` | 404 |
| `factory.Conflict("message")` | 409 |
| `factory.Unprocessable("message")` | 422 |
| an error of a service (`platform.ErrUnavailable`, `platform.ErrTimeout`) | 503 |
| `platform.ErrRejected` from a service | 422 |
| `platform.ErrNotFound` from `Tx.Get` | 404 |
| `platform.ErrConflict` from `Tx.Put` | 409 |
| any other error | 500, with the text "internal error" |

The message of a `factory` error goes to the caller. Write it for the caller. Do not put internal details in it.

When a function returns an error, the transaction rolls back. Nothing that it wrote stays. The build sends no message that it published.

### 1.4 What your functions receive

**`factory.Env`** is for functions that change data:

| Field or method | What it is |
|---|---|
| `env.Tx` | the transaction, scoped to the tenant. See below. |
| `env.Caller` | the caller: `UserID`, `Tenant`, `Roles`, `APIKey`. `env.Caller.Has("support")` checks a role. |
| `env.Clock` | the only clock. `env.Clock.Now()`. |
| `env.Provider`, `env.Carrier`, `env.Catalogue`, `env.Fraud`, `env.Inventory` | the other services. Every call already has its timeout, its retries and its circuit breaker. |
| `env.NewID()` | a new id |
| `env.Publish(topic, body)` | sends an event when the transaction commits. The build adds the id, the trace id and the tenant. |

**`factory.Services`** holds the clock and the five services, without the transaction. `Optional` and the saga's steps get it.

**`platform.Tx`** (the type of `env.Tx`):

| Method | What it does |
|---|---|
| `Get(table, key, &value) (version, error)` | reads a row. `platform.ErrNotFound` when there is no row. |
| `Put(table, key, value, expected) (version, error)` | writes a row. `expected` is the version that the row must have: `platform.Any` (no check), `platform.Absent` (the row must not exist), or a version from `Get`. Otherwise `platform.ErrConflict`. |
| `Delete(table, key)` | removes a row |
| `Scan(table, prefix, each)` | reads every row whose key starts with `prefix`, in key order, until `each` returns false |

Keys are only the feature's own keys, such as `"o1"`. The build adds the tenant.

### 1.5 The types that you declare

Declare the types that the build names, with these exact names. Their fields are yours.

| Type | For | What it is |
|---|---|---|
| `Input` | HTTP, saga | the request: the JSON body, and the path and query parameters |
| `Output` | HTTP (not `process`), saga | the answer, as JSON |
| `Resource` | HTTP with a `resource` | the stored row or view that the request acts on |
| `State` | saga | what the steps know and remember |
| `Event` | consumer, projection | the body of one message |
| `View` | projection | the read model of one key |

**Path and query parameters.** Tag a field of `Input` with `path:"name"` or `query:"name"`. The build fills it. Its type must be `string`, `int` or `int64`. A path name must be a parameter of the route. Add `json:"-"`, so the body cannot set the field:

```go
type Input struct {
	PaymentID string `json:"-" path:"id"`
	Page      int    `json:"-" query:"page"`
	Amount    int64  `json:"amount"`
}
```

A body field with the wrong JSON type gives 400 with the field's name. You do not check types in `Validate`.

---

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

---

## Part 3. Sagas (`"kind": "saga"`)

A saga is a change across services: reserve the stock, authorise the payment, create the shipment. Each step that succeeds has an undo.

### 3.1 `feature.json`

```json
{
  "kind": "saga",
  "route": "POST /orders",
  "roles": ["customer"],
  "status": 201,
  "deadline": "10s",
  "steps": [
    {"name": "price", "calls": "catalogue"},
    {"name": "fraud", "calls": "fraud"},
    {"name": "reserve", "calls": "inventory", "undo": true},
    {"name": "authorize", "after": ["price", "fraud", "reserve"], "calls": "provider", "undo": true},
    {"name": "ship", "after": ["authorize"], "calls": "carrier", "undo": true}
  ],
  "calls": {"provider": {"attempts": 3, "base": "100ms", "max": "1s", "timeout": "2s", "failures": 5, "cooldown": "30s"}}
}
```

| Field | Meaning |
|---|---|
| `deadline` | one deadline for the whole saga |
| `steps[].name` | the step's name. The step `reserve` needs the functions `StepReserve` and, with `undo`, `UndoReserve`. |
| `steps[].after` | the steps that must finish first. Steps that wait for nothing start together. |
| `steps[].calls` | the service that the step calls. Its policy (and its breaker) applies to the step. |
| `steps[].undo` | the step has an undo |

### 3.2 What the build guarantees

- A saga always takes an `Idempotency-Key` (400 when missing). The same key returns the first answer. The same key with a different `Same` gives 422.
- A step starts when the steps in its `after` finish. Independent steps run in parallel.
- When a step fails, no new step starts. Every finished step is undone in the reverse order of finishing, once each. The caller gets the failure's answer.
- The deadline covers the whole saga. Each call gets only the time that is left. After the deadline, no step starts, and the build undoes the finished steps. The undos run even after the deadline.
- The build stores the state after each step and each undo. After a crash, the service finishes or undoes every saga that it did not complete when it starts again.
- The build retries a step that fails with a transient error, with its service's policy.
- A step can run again after a retry or a crash. **So each step must give `key` to the service, as the call's idempotency key.**

### 3.3 The functions

```go
func Validate(input Input) error
func Authorize(caller platform.Identity, input Input) error
func Same(input Input) any
func Begin(caller platform.Identity, input Input) State
func StepReserve(ctx context.Context, services factory.Services, key string, state *State) error
func UndoReserve(ctx context.Context, services factory.Services, key string, state State) error
func Finish(ctx context.Context, env factory.Env, id string, state State) (Output, error)
func Transient(err error) bool // optional
```

`Validate`, `Authorize`, `Same` and `Transient` are as in Part 2. `Authorize` gets no resource.

**`Begin`.** Decide what the saga starts with. Copy what the steps need from the caller and the input, such as `caller.UserID`. The steps do not get the caller.

**`Step<Name>`.** Decide what the step does. Call one service, with `key`. Write what later steps need into `state`.

```go
func StepAuthorize(ctx context.Context, services factory.Services, key string, state *State) error {
	receipt, err := services.Provider.Authorize(ctx, key, state.Price)
	state.Authorization = receipt.ID
	return err
}
```

**`Undo<Name>`.** Decide how to undo the step. It gets the state after the last step that succeeded.

```go
func UndoAuthorize(ctx context.Context, services factory.Services, key string, state State) error {
	return services.Provider.Void(ctx, state.Authorization)
}
```

**`Finish`.** Decide what the saga writes when every step succeeded, and what it answers. `id` is the saga's id: use it as the new resource's id. It runs in one transaction, like `Steps`. An error undoes every step.

```go
func Finish(ctx context.Context, env factory.Env, id string, state State) (Output, error) {
	if _, err := env.Tx.Put("orders", id, state, platform.Absent); err != nil {
		return Output{}, err
	}
	if err := env.Publish("order.placed", map[string]string{"orderId": id}); err != nil {
		return Output{}, err
	}
	return Output{OrderID: id, Total: state.Price}, nil
}
```

**Mistakes to avoid:**
- Always give `key` to the service. A step without it can charge twice after a crash.
- Two steps that run at the same time must write **different fields** of `State`. When both write the same field, the saga fails with an error.
- Do not retry in a step. Do not write a timeout. The build does both.
- An undo must succeed when the thing is already undone, or was never done.
- Do not write to the store in a step. Steps call services. `Finish` writes.
- `Undo` gets the state by value. A change to it is not kept.

---

## Part 4. Consumers (`"kind": "consumer"`)

A consumer handles the messages of one topic. The queue delivers each message **at least once**: the same message can arrive again.

### 4.1 `feature.json`

```json
{"kind": "consumer", "topic": "provider.events", "attempts": 3, "calls": {}}
```

| Field | Meaning |
|---|---|
| `topic` | the topic. One consumer for each topic. |
| `attempts` | the deliveries before a message that keeps failing goes to the dead letter queue |
| `calls` | the policy of each service, as in Part 2 |

### 4.2 What the build guarantees

For each delivery, in this order:

1. It takes the trace id from the message, or makes one.
2. A message without a tenant goes to the dead letter queue at once.
3. It decodes the body into `Event`. A body that does not decode goes to the dead letter queue at once.
4. It calls **`Identify`**. It acknowledges and skips a message with an id that it already handled.
5. It calls **`Handle`** in one transaction, scoped to the message's tenant. It marks the message as handled in the same transaction. A crash cannot mark it without the change.
6. On success, it acknowledges the message.
7. On an error that **`Poison`** names, it moves the message to the dead letter queue at once, with a safe reason. On another error, it asks for a redelivery, until `attempts`. Then the message goes to the dead letter queue. A dead letter never blocks the next messages.
8. It writes one log line.

### 4.3 The functions

```go
func Identify(event Event) string
func Handle(ctx context.Context, env factory.Env, event Event) error
func Poison(err error) bool      // optional
func Transient(err error) bool   // optional
```

**`Identify`.** Decide the id that recognises a message that arrives again. Use the id that the sender gives the event, not a value that changes between deliveries.

**`Handle`.** Decide what one message changes. `env.Caller` holds only the tenant.

```go
func Handle(ctx context.Context, env factory.Env, event Event) error {
	status := map[string]string{"payment.captured": "captured", "payment.refunded": "refunded"}[event.Type]
	if status == "" {
		return platform.FieldError{Field: "type", Message: "is not an event this service knows"}
	}
	var stored payment
	if _, err := env.Tx.Get("payments", event.PaymentID, &stored); err != nil {
		return err
	}
	stored.Status = status
	_, err := env.Tx.Put("payments", event.PaymentID, stored, platform.Any)
	return err
}
```

**`Poison`.** Decide which failures will never succeed. Without `Poison`, these go to the dead letter queue at once: a `platform.FieldError`, `platform.ErrRejected`, and a `factory` error with a 4xx status (`factory.NotFound` included).

**Mistakes to avoid:**
- Return every error. Do not acknowledge a message that failed.
- Do not deduplicate yourself. `Identify` is enough.
- A row that is missing now can arrive later. Return `platform.ErrNotFound` as it is: the build retries it. Return `factory.NotFound` only when the row can never arrive.

---

## Part 5. Projections (`"kind": "projection"`)

A projection keeps a read model (a **view**) from the events of one topic. A route reads the view with `"resource": {"view": ..., "param": ...}`.

### 5.1 `feature.json`

```json
{"kind": "projection", "topic": "order.events", "view": "customer-orders", "attempts": 3}
```

`view` is the view's table. `topic` and `attempts` are as in Part 4.

### 5.2 What the build guarantees

The build applies each event to the view of its key **once, and in the order of its sequence**. An event that arrives early waits in the view until the events before it arrive. The build skips an event that it already applied. A replay of every event gives the same view. Dead letters work as in Part 4.

### 5.3 The functions

```go
func Order(event Event) (string, int64)
func Project(view View, event Event) (View, error)
func Poison(err error) bool // optional
```

**`Order`.** Return the key of the view that the event changes, and the event's sequence for that key. Sequences start at 1 and have no gaps. An event without a key or a sequence goes to the dead letter queue.

**`Project`.** Return the view after one event. The first event gets an empty view.

```go
func Project(view View, event Event) (View, error) {
	view.Customer = event.Customer
	for index := range view.Orders {
		if view.Orders[index].OrderID == event.OrderID {
			view.Orders[index].Status = event.Status
			return view, nil
		}
	}
	view.Orders = append(view.Orders, Line{OrderID: event.OrderID, Status: event.Status, Total: event.Total})
	return view, nil
}
```

**Mistakes to avoid:**
- `Project` reads nothing and calls nothing. It uses only the view and the event. Otherwise a replay can give a different view.
- Do not use the clock in `Project`. Put the time in the event.

**The route that reads the view.** The route's `Resource` type has the fields of the `View`. Its `Steps` answers from the resource. See `list-customer-orders`.

---

## Part 6. When no contract fits

The contracts are a closed vocabulary. The team adds a contract when a need is new. **You do not add contracts, and you do not write plumbing.**

When the task needs something that no contract in this reference covers, do these steps:

1. Stop. Do not write the plumbing in `contracts.go`. Examples: a goroutine, a timer, an HTTP client, a signature, a loop that retries.
2. Write `REQUEST.md` in the feature's folder, with these sections:

   ```markdown
   # Request for a contract

   ## The need
   What the feature must do that no contract covers. Quote the task.

   ## Why no contract fits
   The contracts you checked, and why each one does not fit.

   ## The decision the contract asks for
   The one decision that the feature makes. The build does everything else.

   ## The proposed signature
   func Name(...) ...

   ## What the build must guarantee around it
   The plumbing that the team writes once: timing, retries, storage, order.
   ```

3. Write the parts of the feature that the contracts already cover.
4. Stop and report that the feature waits for the contract.

A human reads the request, adds the contract to the build and to this reference, and gives the task back to you.
