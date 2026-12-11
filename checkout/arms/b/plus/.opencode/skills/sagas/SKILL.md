---
name: sagas
description: Sagas (kind saga): steps, undos, the deadline, crashes, keys, and Begin, Step<Name>, Undo<Name> and Finish with their mistakes to avoid.
---

*Part 3 of checkout/arms/b/REFERENCE.md, for loading on demand. Read Part 1 of the reference first.*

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
