You work in a Go service. Write this feature.

# Send a replacement item

**Route:** `POST /replacements`

**Who may call:** callers with the role `customer`.

## The request

    {"sku": "sku-1", "quantity": 2, "address": {"line1": "Main 1", "city": "Berlin", "postalCode": "10115", "country": "DE"}}

- sku: not empty. quantity: from 1 to 9. Otherwise 400.
- address: a postal address {"line1", "city", "postalCode", "country"}; line1 and country not empty. Otherwise 400.
- The header Idempotency-Key is required (400 without it). The same key with the same body returns the first
  answer and runs the replacement once, also at the same moment. The same key with a different body gives 422.

## The steps

This is a saga: a change across services. Its steps:

- **reserve**: Call Inventory.Reserve(ctx, <the step's key>, <sku>, <quantity>). Its undo: Inventory.Release(ctx, <the reservation's id>).
- **label**: Call Carrier.Label(ctx, <the step's key>, <address>). Its undo: Carrier.Cancel(ctx, <the label's id>).
- **price**: Call Catalogue.Price(ctx, <sku>). The total is the price times the quantity.
- **capture** (after price and reserve and label): Call Provider.Capture(ctx, <the step's key>, <the total>). Its undo: Provider.Refund(ctx, <the step's key>, <the total>).

A step starts as soon as the steps it comes after are done. Steps that wait for nothing, or for the same steps, run
in parallel.

Each step has a key: give it to the service as the call's idempotency key. A step's key is the same every time the
step runs again (after a retry, a crash or a recovery), and differs between sagas, also between two tenants that use
the same Idempotency-Key.

## When a step fails

No new step starts. Every step that finished is undone, once, in the reverse order of finishing. Then answer with
the failure: a refusal (platform.ErrRejected) gives 422, an outage or a timeout gives 503. Nothing else changes and no
event goes out.

## The deadline

The whole replacement has one deadline: 5 s from its start, by the Clock. Each call gets only the time that is left. After
the deadline, no step starts, the finished steps are undone, and the answer is 503. The undos run even after the
deadline.

## When every step succeeded

In one transaction, write the row {"id": "<the replacement's id>", "sku": ..., "quantity": ...} in the table `replacements`
(its key is the id; keep any other fields you like), and publish the event `replacement.sent` with {"id": "<id>"}. Answer
201 with {"id": "<id>"}. When this final write fails, undo every finished step, as when a step fails, and answer
500 or more.

## Crashes

Store the replacement's state after each step and each undo. The service can crash at any moment. When it starts again,
Service.Recover(ctx) runs once: it finishes every replacement that was running, or undoes it when its deadline has passed,
in every tenant. A step that ran before the crash may run again, with the same key, so the service never charges
twice. After the recovery, the client's repeat with the same Idempotency-Key gets the saga's answer.

## The services

Call each service with at most 2 attempts in total. Retry only `platform.ErrUnavailable` and `platform.ErrTimeout`. Wait 200 ms before the first retry, and double each wait up to 1000 ms. Add jitter to each wait: a random part of up to half the wait. Give each attempt 2000 ms. After 4 failures in a row, open the circuit breaker for 60 s: calls fail at once with 503, then one trial call decides. Every failed attempt counts toward the breaker, so it can open before the last attempt.

## Where it goes

Write the feature as one Go package in the feature's folder. The package exports:

    func NewService(deps platform.Dependencies) platform.Service

Follow every rule in checkout/TEAM-RULES.md. The rules about identity, tenants, errors, traces and logs apply to
every feature, also when this text does not repeat them. In particular:

- An error answer is JSON: {"error": "<a message for the caller>"}.
- A body that is not valid JSON, or a field of the wrong type, gets 400.
- A failure of the store gets an answer of 500 or more, and changes nothing.
- The one log line of a request has the trace id, and the tenant in the field "tenant".

## In this repository

The team wrote the feature's feature.json in: checkout/arms/b/features/send-replacement/
The build already wrote, in each folder, a contracts.go with every type and function to write, and the wiring in
zz_generated.go. Write the types and the functions in contracts.go. Do not edit feature.json or zz_generated.go.
Read checkout/arms/b/REFERENCE.md first, then the examples in checkout/arms/b/features/.
When no contract in the reference fits what the task needs, follow Part 6 of the reference.
When you finish, run in checkout/arms/b: go generate ./features && go build ./... && go test ./features/...

Work with your tools now: read the files you need, edit the code, and run the build. Do not stop to describe a plan. Do not stop until the build passes.
