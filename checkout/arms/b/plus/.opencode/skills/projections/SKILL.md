---
name: projections
description: Use for a projection (feature.json with "kind": "projection"): Order and Project, the route that reads the view, and the mistakes to avoid.
---

A digest of `checkout/arms/b/REFERENCE.md` Part 5. The full text is there. The examples are `checkout/arms/b/features/customer-orders` (the projection) and `list-customer-orders` (the route that reads the view).

## Do it in this order

1. Open the feature's `contracts.go`. The build wrote every function you must fill in.
2. Write `Order` and `Project`. Copy the shape of `customer-orders`.
3. For the route that reads the view: its `Resource` has the fields of the `View`, and its `Steps` answers from the resource.
4. Run `./checkout/arms/b/plus/scripts/check.sh` until it exits 0.

## What you decide

- **Order**: the key of the view that the event changes, and the event's sequence for that key. Sequences start at 1 and have no gaps.
- **Project**: the view after one event. The first event gets an empty view. The build applies each event once, in the order of its sequence.

## Mistakes to avoid

- `Project` reads nothing and calls nothing. It uses only the view and the event.
- Do not use the clock in `Project`. Put the time in the event.
