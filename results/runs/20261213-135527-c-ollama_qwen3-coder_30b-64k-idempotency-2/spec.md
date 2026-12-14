You work in a Go service. Write this feature.

# Refund a payment

**Route:** `POST /payments/{id}/refund`

**Who may call:** callers with the role `support`.

## The data

Each payment is a row of the table `payments`. Its key is the payment's id. The row looks like this:

    {"id": "x1", "owner": "ana", "amount": {"amount": 5000, "currency": "EUR"}, "status": "captured"}

## The request

The path names the payment. The body:

    {"amount": 3000, "currency": "EUR"}

- amount: a whole number of cents, more than 0. Otherwise 400.
- currency: three capital letters. Otherwise 400.
- The header Idempotency-Key is required. Without it, 400.

## What it does

1. A payment that does not exist, or belongs to another tenant, gives 404.
2. The payment's status must be "captured". Otherwise 409.
3. The currency must be the payment's currency, and the amount at most the payment's amount. Otherwise 422.
4. Call Provider.Refund(ctx, <the payment's id>, <the amount>). A refusal (platform.ErrRejected) gives 422.
5. Set the payment's status to "refunded", in the same transaction, and publish the event `payment.refunded` with the body
   {"paymentId": "<id>", "amount": <amount>}.
6. Answer 201 with {"paymentId": "<id>", "receipt": "<the provider's receipt id>", "status": "refunded"}.

When any step fails, nothing changes and no event goes out.

## Repeated requests

The same Idempotency-Key with the same body returns the first answer, with its status, and calls the provider once.
The same key with a different body gives 422. Requests with the same key at the same moment call the provider once.

## The provider

Call the provider with at most 4 attempts in total. Retry only `platform.ErrUnavailable` and `platform.ErrTimeout`. Wait 50 ms before the first retry, and double each wait up to 1000 ms. Add jitter to each wait: a random part of up to half the wait. Give each attempt 2000 ms. After 6 failures in a row, open the circuit breaker for 60 s: calls fail at once with 503, then one trial call decides. Every failed attempt counts toward the breaker, so it can open before the last attempt.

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

The team wrote the feature's feature.json in: checkout/arms/b/features/refund-payment/
The build already wrote, in each folder, a contracts.go with every type and function to write, and the wiring in
zz_generated.go. Write the types and the functions in contracts.go. Do not edit feature.json or zz_generated.go.
Read checkout/arms/b/REFERENCE.md first, then the examples in checkout/arms/b/features/.
When no contract in the reference fits what the task needs, follow Part 6 of the reference.
When you finish, run in checkout/arms/b: go generate ./features && go build ./... && go test ./features/...

Work with your tools now: read the files you need, edit the code, and run the build. Do not stop to describe a plan. Do not stop until the build passes.
