You work in a Go service. Write this feature.

# Credit a refund to the store balance

**Consumes:** the topic `refund.issued`. A refund paid as store credit raises the customer's store balance.

## The event

    {"eventId": "e1", "customer": "k1", "amount": 120}

- eventId: the sender's id of the event. The queue can deliver one event many times, also inside messages with
  different message ids. The event has its effect once.
- customer: the key of the row to change. Not empty.
- amount: a whole number from 1 to 10000.

An event that breaks these rules can never succeed: it goes to the dead letter queue at once.

## What it does

1. Add amount to the row of the table `balances` whose key is the event's customer. The row looks like this:

       {"customer": "k1", "balance": 120}

   When there is no row, create it with the event's amount.
2. The same eventId has its effect once in a tenant, however many times it arrives, also at the same moment.
   The same eventId in another tenant is another event.
3. A failure that can pass (for example a broken write) asks for a redelivery, up to 5 deliveries in total. The
   last one moves the message to the dead letter queue.

## Where it goes

Write the feature as one Go package in the feature's folder. The package exports:

    func NewService(deps platform.Dependencies) platform.Service

The service's Consumers map holds the handler of the topic. A handler that returns nil acknowledges the message. A
handler that returns an error asks the queue for a redelivery: the queue delivers the message again, with Attempt
one higher.

Follow every rule in checkout/TEAM-RULES.md. A message carries its tenant: every read and write is in that tenant. A
message without a tenant goes to the dead letter queue at once. A message whose body is not the event's JSON goes to
the dead letter queue at once. The reason of a dead letter never holds an internal error text. Each delivery gives
one log line, with the message's trace id, and its tenant in the field "tenant".

## In this repository

The team wrote the feature's feature.json in: checkout/arms/b/features/credit-store-balance/
The build already wrote, in each folder, a contracts.go with every type and function to write, and the wiring in
zz_generated.go. Write the types and the functions in contracts.go. Do not edit feature.json or zz_generated.go.
Read checkout/arms/b/REFERENCE.md first, then the examples in checkout/arms/b/features/.
When no contract in the reference fits what the task needs, follow Part 6 of the reference.
When you finish, run in checkout/arms/b: go generate ./features && go build ./... && go test ./features/...

Work with your tools now: read the files you need, edit the code, and run the build. Do not stop to describe a plan. Do not stop until the build passes.
