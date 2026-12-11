package tasks

import (
	"fmt"
	"math/rand"
)

func sprintf(format string, args ...any) string { return fmt.Sprintf(format, args...) }

// Growth is the family of features outside the fourteen concerns (scenario decision 7). On way B, the first feature
// of each pair needs a contract that does not exist yet: its run measures whether the agent asks for it (REQUEST.md)
// instead of writing plumbing. A human then adds the contract, and the second feature uses it. On way A, all four are
// ordinary features.
type Growth struct {
	Variant  string `json:"variant"`  // webhook or expiry
	First    bool   `json:"first"`    // the first of its pair
	Topic    string `json:"topic"`    // webhook: the consumed topic
	Event    string `json:"event"`    // webhook: the event name in the body
	Key      string `json:"key"`      // webhook: the event's id field besides eventId: orderId, refundId
	Extra    string `json:"extra"`    // webhook: one more field: trackingId, amount
	Attempts int    `json:"attempts"` // webhook: deliveries before the dead letter queue
	Table    string `json:"table"`    // expiry: the table
	Since    string `json:"since"`    // expiry: the time field: createdAt, placedAt
	From     string `json:"from"`     // expiry: the status that expires
	To       string `json:"to"`       // expiry: the status after
	AfterMin int    `json:"afterMin"` // expiry: minutes after since
	EveryMin int    `json:"everyMin"` // expiry: the job's interval in minutes
	Signal   string `json:"signal"`   // expiry: the event
	Release  bool   `json:"release"`  // expiry: release the order's reservation first
}

// Request reports whether way B's run of the task measures a request for a contract.
func (task Task) Request() bool {
	return task.Family == "growth" && Decode[Growth](task).First
}

const webhookRule = `
## Signing

Partners.Secret(<partner>) returns the secret that the partner and the team share. A partner that the platform
does not know can never receive the event: the message goes to the dead letter queue at once.

Each request carries three headers:

- X-Signature: "sha256=" followed by the lower-case hex of HMAC-SHA256(<the secret>, <the exact body bytes>).
- X-Event-Id: the eventId.
- X-Trace-Id: the message's trace id.

## Delivery

1. Call Partners.Send(ctx, <partner>, <the webhook>). Inside one delivery, you may retry by the team rules.
2. When a failure that can pass (platform.ErrUnavailable, platform.ErrTimeout) remains at the end of a delivery,
   ask for a redelivery. After %d deliveries in total, the message goes to the dead letter queue.
3. A refusal (platform.ErrRejected) is never retried: the message goes to the dead letter queue at once.
4. Keep a delivery log in the table ` + "`partner-deliveries`" + `, keyed by the eventId:
   {"eventId": "e1", "partner": "partner-1", "status": "delivered", "attempts": 1}. status is "delivered" when the
   partner received the event, and "failed" when the message went to the dead letter queue. attempts is the number
   of deliveries the message used.
5. The partner receives each event once in a tenant: a delivered event is never sent again, however many times the
   message arrives. The same eventId in another tenant is another event.
`

func init() {
	register(Family{Name: "growth", Order: 15, Make: func(random *rand.Rand) []Task {
		attempts := 4 + random.Intn(3)
		shipped := Growth{Variant: "webhook", First: true, Topic: "order.shipped", Event: "order.shipped", Key: "orderId", Extra: "trackingId", Attempts: attempts}
		refund := Growth{Variant: "webhook", Topic: "refund.sent", Event: "refund.sent", Key: "refundId", Extra: "amount", Attempts: attempts}
		holds := Growth{Variant: "expiry", First: true, Table: "seat-holds", Since: "createdAt", From: "held", To: "expired", AfterMin: 10, EveryMin: 1, Signal: "hold.expired"}
		unpaid := Growth{Variant: "expiry", Table: "orders", Since: "placedAt", From: "unpaid", To: "cancelled", AfterMin: 24 * 60, EveryMin: 10, Signal: "order.cancelled", Release: true}
		return []Task{
			{Name: "notify-partner-shipped", Title: "Tell a partner that its order shipped", Concerns: []string{"signed webhooks", "retries", "dead letters", "tenants", "tracing"},
				Feature: map[string]any{"kind": "consumer", "topic": shipped.Topic, "attempts": attempts}, Params: encode(shipped), Text: shipped.webhookText(
					"Tell a partner that its order shipped", `{"eventId": "e1", "orderId": "o1", "partner": "partner-1", "trackingId": "t-77"}`,
					"eventId, orderId, partner and trackingId: not empty.",
					`{"event": "order.shipped", "eventId": "e1", "orderId": "o1", "trackingId": "t-77"}`)},
			{Name: "notify-partner-refund", Title: "Tell a partner about a refund", Concerns: []string{"signed webhooks", "retries", "dead letters", "tenants", "tracing"},
				Feature: map[string]any{"kind": "consumer", "topic": refund.Topic, "attempts": attempts}, Params: encode(refund), Text: refund.webhookText(
					"Tell a partner about a refund", `{"eventId": "e1", "refundId": "r1", "partner": "partner-1", "amount": {"amount": 1500, "currency": "EUR"}}`,
					"eventId, refundId and partner: not empty. amount: more than 0 cents, in a three-letter currency.",
					`{"event": "refund.sent", "eventId": "e1", "refundId": "r1", "amount": {"amount": 1500, "currency": "EUR"}}`)},
			{Name: "expire-seat-holds", Title: "Expire seat holds", Concerns: []string{"time-based work", "idempotency", "tenants", "outbox"},
				Params: encode(holds), Text: holds.expiryText("Expire seat holds",
					`{"id": "h1", "eventId": "ev1", "customer": "ana", "quantity": 2, "status": "held", "createdAt": "2026-12-10T12:00:00Z"}`,
					"10 minutes", `{"holdId": "<id>", "eventId": "<the row's eventId>"}`, "")},
			{Name: "cancel-unpaid-orders", Title: "Cancel unpaid orders", Concerns: []string{"time-based work", "idempotency", "tenants", "outbox", "retries"},
				Params: encode(unpaid), Text: unpaid.expiryText("Cancel unpaid orders",
					`{"id": "o1", "customer": "ana", "status": "unpaid", "placedAt": "2026-12-10T12:00:00Z", "reservationId": "r1"}`,
					"24 hours", `{"orderId": "<id>"}`,
					"Before you cancel an order, call Inventory.Release(ctx, <the row's reservationId>). Retries inside a run follow the team rules. When the release still fails, leave the order as it is: the next run tries again.")},
		}
	}})
}

func (growth Growth) webhookText(title string, event string, rules string, body string) string {
	return "# " + title + `

**Consumes:** the topic ` + "`" + growth.Topic + "`" + `. Each event names the partner to tell.

## The event

    ` + event + `

- ` + rules + ` An event that breaks these rules goes to the dead letter queue at once.

## The request to the partner

Send the partner a webhook whose body is this JSON:

    ` + body + `
` + sprintf(webhookRule, growth.Attempts) + commonConsumer
}

func (growth Growth) expiryText(title string, row string, after string, event string, release string) string {
	if release != "" {
		release = "\n" + release + "\n"
	}
	return "# " + title + `

This work runs on time, not on a request.

## The data

Each row of the table ` + "`" + growth.Table + "`" + ` looks like this (` + growth.Since + ` is an RFC 3339 time):

    ` + row + `

## What it does

Register a job with Scheduler.Every, to run every ` + sprintf("%d", growth.EveryMin) + ` minute(s). The platform runs it for each tenant.
In each run, for the tenant it gets:

1. Every row whose status is "` + growth.From + `" and whose ` + growth.Since + ` is ` + after + ` or more before now, by the Clock,
   gets the status "` + growth.To + `". Keep every other field.` + release + `
2. In the same transaction, publish the event ` + "`" + growth.Signal + "`" + ` with ` + event + `.
3. A row changes once, with one event, also when the job runs again.
4. Rows of other tenants are not this run's.

## Where it goes

Write the feature as one Go package in the feature's folder. The package exports:

    func NewService(deps platform.Dependencies) platform.Service

Register the job in NewService. Follow every rule in checkout/TEAM-RULES.md: time comes from the Clock, every read
and write of the tenant's rows goes through platform.Scoped, and each run of the job for a tenant gives one log line.
`
}
