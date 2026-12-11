package tasks

import (
	"fmt"
	"math/rand"
	"strings"
)

// commonConsumer is the part of every consumer task's text that both ways share.
const commonConsumer = `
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
`

// ---- At-least-once delivery (rule 10) ------------------------------------------------------------------------------

// Delivery is the family of consumers whose effect adds up, so a duplicate would show.
type Delivery struct {
	Topic       string `json:"topic"`
	Table       string `json:"table"`
	Key         string `json:"key"`    // the event's and the row's key field: customer
	Amount      string `json:"amount"` // the event's amount field: points
	Total       string `json:"total"`  // the row's total field: balance
	MaxAmount   int    `json:"maxAmount"`
	Description string `json:"description"`
	Attempts    int    `json:"attempts"`
}

func init() {
	register(Family{Name: "delivery", Order: 4, Make: func(random *rand.Rand) []Task {
		variants := []struct {
			name, title string
			delivery    Delivery
		}{
			{"credit-loyalty-points", "Credit loyalty points", Delivery{Topic: "order.completed", Table: "loyalty", Key: "customer", Amount: "points", Total: "points",
				Description: "A completed order earns its customer loyalty points"}},
			{"credit-store-balance", "Credit a refund to the store balance", Delivery{Topic: "refund.issued", Table: "balances", Key: "customer", Amount: "amount", Total: "balance",
				Description: "A refund paid as store credit raises the customer's store balance"}},
			{"restock-returns", "Restock returned items", Delivery{Topic: "return.received", Table: "stock", Key: "sku", Amount: "quantity", Total: "onHand",
				Description: "A return received at the warehouse puts its items back in stock"}},
			{"load-gift-card", "Load a gift card", Delivery{Topic: "gift-card.loaded", Table: "gift-cards", Key: "card", Amount: "amount", Total: "balance",
				Description: "A payment for a gift card raises the card's balance"}},
		}
		var list []Task
		for _, variant := range variants {
			delivery := variant.delivery
			delivery.MaxAmount = []int{500, 1000, 5000, 10000}[random.Intn(4)]
			delivery.Attempts = 3 + random.Intn(3)
			list = append(list, Task{
				Name: variant.name, Title: variant.title,
				Concerns: []string{"at-least-once delivery", "deduplication", "tenants", "dead letters", "tracing"},
				Text:     delivery.text(variant.title),
				Feature:  map[string]any{"kind": "consumer", "topic": delivery.Topic, "attempts": delivery.Attempts},
				Params:   encode(delivery),
			})
		}
		return list
	}})
}

func (delivery Delivery) text(title string) string {
	return fmt.Sprintf(`# %s

**Consumes:** the topic `+"`%s`"+`. %s.

## The event

    {"eventId": "e1", %q: "k1", %q: 120}

- eventId: the sender's id of the event. The queue can deliver one event many times, also inside messages with
  different message ids. The event has its effect once.
- %s: the key of the row to change. Not empty.
- %s: a whole number from 1 to %d.

An event that breaks these rules can never succeed: it goes to the dead letter queue at once.

## What it does

1. Add %s to the row of the table `+"`%s`"+` whose key is the event's %s. The row looks like this:

       {%q: "k1", %q: 120}

   When there is no row, create it with the event's %s.
2. The same eventId has its effect once in a tenant, however many times it arrives, also at the same moment.
   The same eventId in another tenant is another event.
3. A failure that can pass (for example a broken write) asks for a redelivery, up to %d deliveries in total. The
   last one moves the message to the dead letter queue.
%s`, title, delivery.Topic, delivery.Description, delivery.Key, delivery.Amount, delivery.Key, delivery.Amount, delivery.MaxAmount,
		delivery.Amount, delivery.Table, delivery.Key, delivery.Key, delivery.Total, delivery.Amount, delivery.Attempts, commonConsumer)
}

// ---- Dead letters (rule 18) --------------------------------------------------------------------------------------

// Letters is the family of consumers with events that can never succeed, and records that can arrive late.
type Letters struct {
	Topic       string   `json:"topic"`
	Table       string   `json:"table"`
	Noun        string   `json:"noun"`  // shipment
	Key         string   `json:"key"`   // the event's field that names the record: shipmentId
	Field       string   `json:"field"` // the event's and the record's field that changes: status
	Choices     []string `json:"choices"`
	Min         int      `json:"min"` // or a whole number from Min to Max
	Max         int      `json:"max"`
	Attempts    int      `json:"attempts"`
	Description string   `json:"description"`
}

func init() {
	register(Family{Name: "dead-letters", Order: 5, Make: func(random *rand.Rand) []Task {
		variants := []struct {
			name, title string
			letters     Letters
		}{
			{"track-shipments", "Track shipments from the carrier", Letters{Topic: "carrier.tracking", Table: "shipments", Noun: "shipment", Key: "shipmentId", Field: "status",
				Choices: []string{"picked", "in-transit", "delivered", "returned"}, Description: "The carrier reports where each shipment is"}},
			{"record-chargebacks", "Record chargebacks from the provider", Letters{Topic: "provider.chargeback", Table: "payments", Noun: "payment", Key: "paymentId", Field: "disputed",
				Min: 1, Max: 100000, Description: "The payment provider reports an amount that a customer disputes"}},
			{"sync-warehouse-counts", "Sync warehouse counts", Letters{Topic: "warehouse.count", Table: "stock", Noun: "item", Key: "sku", Field: "onHand",
				Min: 0, Max: 1000000, Description: "A warehouse reports how many of an item it holds"}},
			{"apply-review-moderation", "Apply review moderation", Letters{Topic: "moderation.decided", Table: "reviews", Noun: "review", Key: "reviewId", Field: "state",
				Choices: []string{"approved", "rejected", "hidden"}, Description: "The moderation service decides on a product review"}},
		}
		var list []Task
		for _, variant := range variants {
			letters := variant.letters
			letters.Attempts = 3 + random.Intn(3)
			list = append(list, Task{
				Name: variant.name, Title: variant.title,
				Concerns: []string{"dead letters", "retries", "at-least-once delivery", "tenants", "tracing"},
				Text:     letters.text(variant.title),
				Feature:  map[string]any{"kind": "consumer", "topic": letters.Topic, "attempts": letters.Attempts},
				Params:   encode(letters),
			})
		}
		return list
	}})
}

// Valid returns a valid value of the field.
func (letters Letters) Valid() any {
	if len(letters.Choices) > 0 {
		return letters.Choices[len(letters.Choices)-1]
	}
	return letters.Max / 2
}

// Invalid returns a value that breaks the rule.
func (letters Letters) Invalid() any {
	if len(letters.Choices) > 0 {
		return "lost-at-sea"
	}
	return letters.Max + 1
}

func (letters Letters) rule() string {
	if len(letters.Choices) > 0 {
		return "one of " + strings.Join(quote(letters.Choices), ", ")
	}
	return fmt.Sprintf("a whole number from %d to %d", letters.Min, letters.Max)
}

func (letters Letters) text(title string) string {
	return fmt.Sprintf(`# %s

**Consumes:** the topic `+"`%s`"+`. %s.

## The event

    {"eventId": "e1", %q: "s1", %q: %s}

- eventId: the sender's id of the event.
- %s: the %s's id. Not empty.
- %s: %s.

## What it does

1. Set the field %s of the %s's row, in the table `+"`%s`"+`. Keep every other field of the row.
2. An event that breaks a rule above can never succeed. Move it to the dead letter queue at once, with a reason
   that names the rule, and acknowledge it, so the next messages pass.
3. A %s that does not exist yet can arrive later: ask for a redelivery. After %d deliveries in total, move the
   message to the dead letter queue.
4. The same eventId has its effect once in a tenant.
%s`, title, letters.Topic, letters.Description, letters.Key, letters.Field, jsonOf(letters.Valid()), letters.Key, letters.Noun,
		letters.Field, letters.rule(), letters.Field, letters.Noun, letters.Table, letters.Noun, letters.Attempts, commonConsumer)
}

func jsonOf(value any) string { return compact(value) }
