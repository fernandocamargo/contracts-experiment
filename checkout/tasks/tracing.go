package tasks

import (
	"math/rand"
)

// Trace is the family of features that fan out to other services and the queue: the main concern is tracing
// (rule 21). Its variants differ in their work, so each has its own text.
type Trace struct {
	Variant string `json:"variant"` // quote, pickup, fulfil, refund
	Topic   string `json:"topic"`   // the consumed topic, for consumers
}

const traceRule = `
## Traces

Every request and every message has a trace id: from the X-Trace-Id header, or from the message, when it has one;
otherwise a new one. The trace id goes to every call to another service (through the context), to every event that
the feature publishes, and to its one log line. Many requests run at the same moment: each call carries the trace id
of the request or the message that caused it, never another's.
`

func init() {
	register(Family{Name: "tracing", Order: 13, Make: func(_ *rand.Rand) []Task {
		return []Task{
			{Name: "quote-price", Title: "Quote a price with tax", Concerns: []string{"tracing", "validation", "retries"},
				Feature: map[string]any{"route": "GET /quotes"}, Params: encode(Trace{Variant: "quote"}),
				Text: `# Quote a price with tax

**Route:** ` + "`GET /quotes?sku=<sku>&country=<country>`" + `

**Who may call:** any signed-in caller.

## The request

- sku (query): not empty. Otherwise 400.
- country (query): two capital letters. Otherwise 400.

## What it does

1. Call Catalogue.Price(ctx, <sku>).
2. Call Catalogue.Tax(ctx, <country>, <the price>).
3. Answer 200 with {"sku": "<sku>", "price": <price>, "tax": <tax>, "total": <price plus tax>}. Each money value is
   {"amount": <cents>, "currency": "<code>"}.
4. When either call fails, answer 503.
` + traceRule + common},
			{Name: "confirm-pickup", Title: "Confirm a pickup with the carrier", Concerns: []string{"tracing", "outbox", "tenants"},
				Feature: map[string]any{"route": "POST /pickups/{id}/confirm", "roles": []string{"support"}, "resource": map[string]string{"table": "pickups", "param": "id"}},
				Params:  encode(Trace{Variant: "pickup"}),
				Text: `# Confirm a pickup with the carrier

**Route:** ` + "`POST /pickups/{id}/confirm`" + `

**Who may call:** callers with the role ` + "`support`" + `.

## The data

Each pickup is a row of the table ` + "`pickups`" + `. Its key is its id:

    {"id": "x1", "status": "ready", "address": {"line1": "Main 1", "city": "Berlin", "postalCode": "10115", "country": "DE"}}

## What it does

1. A pickup that does not exist, or belongs to another tenant, gives 404.
2. The status must be "ready". Otherwise 409.
3. Call Carrier.Label(ctx, <the pickup's id>, <its address>).
4. In one transaction: set "status" to "confirmed" and "labelId" to the label's id, keeping every other field, and
   publish the event ` + "`pickup.confirmed`" + ` with {"pickupId": "<id>", "labelId": "<label id>"}.
5. Answer 200 with {"pickupId": "<id>", "labelId": "<label id>"}.
` + traceRule + common},
			{Name: "fulfil-paid-order", Title: "Request fulfilment of a paid order", Concerns: []string{"tracing", "at-least-once delivery", "outbox"},
				Feature: map[string]any{"kind": "consumer", "topic": "order.paid", "attempts": 3}, Params: encode(Trace{Variant: "fulfil", Topic: "order.paid"}),
				Text: `# Request fulfilment of a paid order

**Consumes:** the topic ` + "`order.paid`" + `.

## The event

    {"eventId": "e1", "orderId": "o1", "sku": "sku-1", "quantity": 2}

- eventId: the sender's id of the event. The event has its effect once in a tenant.
- orderId and sku: not empty. quantity: from 1 to 50. An event that breaks these rules goes to the dead letter
  queue at once.

## What it does

1. Call Inventory.Reserve(ctx, <orderId>, <sku>, <quantity>).
2. In one transaction: write the row {"orderId": "o1", "reservationId": "<the reservation's id>"} in the table
   ` + "`fulfilments`" + ` (its key is the order's id), and publish the event ` + "`fulfilment.requested`" + ` with the same body.
3. A failure of the inventory asks for a redelivery; after 3 deliveries the message goes to the dead letter queue.
` + traceRule + commonConsumer},
			{Name: "refund-approved-return", Title: "Refund an approved return", Concerns: []string{"tracing", "at-least-once delivery", "outbox"},
				Feature: map[string]any{"kind": "consumer", "topic": "return.approved", "attempts": 3}, Params: encode(Trace{Variant: "refund", Topic: "return.approved"}),
				Text: `# Refund an approved return

**Consumes:** the topic ` + "`return.approved`" + `.

## The event

    {"eventId": "e1", "returnId": "r1", "paymentId": "p1", "amount": {"amount": 1500, "currency": "EUR"}}

- eventId: the sender's id of the event. The event has its effect once in a tenant.
- returnId and paymentId: not empty. amount: more than 0 cents, in a three-letter currency. An event that breaks
  these rules goes to the dead letter queue at once.

## What it does

1. Call Provider.Refund(ctx, <paymentId>, <amount>).
2. In one transaction: write the row {"returnId": "r1", "refundId": "<the receipt's id>"} in the table ` + "`refunds`" + `
   (its key is the return's id), and publish the event ` + "`refund.sent`" + ` with the same body.
3. A failure of the provider asks for a redelivery; after 3 deliveries the message goes to the dead letter queue.
` + traceRule + commonConsumer},
		}
	}})
}
