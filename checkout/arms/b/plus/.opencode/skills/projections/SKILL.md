---
name: projections
description: Projections (kind projection): views applied once and in order, and Order and Project with their mistakes to avoid.
---

*Part 5 of checkout/arms/b/REFERENCE.md, for loading on demand. Read Part 1 of the reference first.*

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
