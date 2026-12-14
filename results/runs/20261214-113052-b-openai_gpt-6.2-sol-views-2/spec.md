You work in a Go service. Write this feature.

# Show a shipment's history

This task has two parts: a consumer that keeps a view, and a route that reads it.

## The events

**Consumes:** the topic `shipment.scanned`. Each event:

    {"shipmentId": "o1", "customer": "ana", "sequence": 1, "location": "<text>"}

- shipmentId: the shipment. Not empty.
- customer: the user id of the shipment's customer.
- sequence: the event's place among the events of this shipment: 1, 2, 3 and so on, with no gaps.
- location: what the view lists.

The queue delivers events late, early, and more than once. An event without a shipmentId or with a sequence below 1 can
never succeed: it goes to the dead letter queue at once.

## The view

Keep one view for each shipment, in the table `shipment-histories`, scoped to the message's tenant. The view lists the location of
each event, once, in the order of their sequence:

    {"shipmentId": "o1", "customer": "ana", "entries": ["<text of event 1>", "<text of event 2>"]}

An event that arrives early waits until every event before it has arrived. The view never shows it before them: a
reader never sees event 3 without event 2. A replay of every event gives the same view.

## The route

**Route:** `GET /shipments/{id}/history`

**Who may call:** callers with the role `customer` or `support`. A customer may read only the view of
their own shipment; another customer gets 403.

1. A A shipment with no view yet, or in another tenant, gives 404.
2. Answer 200 with {"entries": [...]}: the entries that the view shows now.

## Where it goes

The feature's service has both parts: the handler of the topic in Consumers, and the route in HTTP. Its package
exports:

    func NewService(deps platform.Dependencies) platform.Service

Follow every rule in checkout/TEAM-RULES.md. A message without a tenant, or whose body is not the event's JSON, goes
to the dead letter queue at once. The reason of a dead letter never holds an internal error text. Each delivery and
each request gives one log line, with its trace id, and its tenant in the field "tenant". An error answer is JSON:
{"error": "<a message for the caller>"}.

## In this repository

The team wrote the feature's feature.json in: checkout/arms/b/features/shipment-history/ checkout/arms/b/features/shipment-history-read/
The build already wrote, in each folder, a contracts.go with every type and function to write, and the wiring in
zz_generated.go. Write the types and the functions in contracts.go. Do not edit feature.json or zz_generated.go.
Read checkout/arms/b/REFERENCE.md first, then the examples in checkout/arms/b/features/.
When no contract in the reference fits what the task needs, follow Part 6 of the reference.
When you finish, run in checkout/arms/b: go generate ./features && go build ./... && go test ./features/...

Work with your tools now: read the files you need, edit the code, and run the build. Do not stop to describe a plan. Do not stop until the build passes.
