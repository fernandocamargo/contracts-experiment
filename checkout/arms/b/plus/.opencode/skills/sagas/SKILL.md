---
name: sagas
description: Use for a saga (feature.json with "kind": "saga"): Begin, Step<Name>, Undo<Name> and Finish, and the mistakes to avoid with keys, parallel steps and undos.
---

A digest of `checkout/arms/b/REFERENCE.md` Part 3. The full text is there. The example is `checkout/arms/b/features/place-order`.

## Do it in this order

1. Read `feature.json`. Each step needs `Step<Name>`, and `Undo<Name>` when it has `"undo": true`.
2. Open the feature's `contracts.go`. The build wrote every function you must fill in.
3. Write `Validate`, `Authorize` (no resource) and `Same` as for an HTTP feature.
4. Write `Begin`, each step, each undo, and `Finish`. Copy the shape of `place-order`.
5. Run `./checkout/arms/b/plus/scripts/check.sh` until it exits 0.

## What you decide

- **Begin**: what the saga starts with. Copy what the steps need from the caller and the input, such as `caller.UserID`. The steps do not get the caller.
- **Step<Name>**: call one service with `key`, and write what later steps need into `state`.
- **Undo<Name>**: undo the step. It gets the state after the last step that succeeded.
- **Finish**: what the saga writes and answers when every step succeeded. Use `id` as the new resource's id. It runs in one transaction; an error undoes every step.

## Mistakes to avoid

- Always give `key` to the service. A step without it can charge twice after a crash.
- Two steps that run at the same time must write different fields of `State`.
- Do not retry in a step, and do not write a timeout. The build does both.
- An undo must succeed when the thing is already undone, or was never done.
- Do not write to the store in a step. Steps call services; `Finish` writes.
- `Undo` gets the state by value. A change to it is not kept.
