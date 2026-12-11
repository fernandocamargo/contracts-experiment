package tasks

import (
	"fmt"
	"math/rand"
	"strings"
)

// Money is the family of operations that move money on a stored record, through the payment provider: the main
// concern is idempotency (rule 9), with tenants, a state check, a limit, the outbox and the provider's policy.
type Money struct {
	Noun      string   `json:"noun"`      // payment
	Table     string   `json:"table"`     // payments
	Path      string   `json:"path"`      // /payments/%s/capture
	Roles     []string `json:"roles"`     // who may call
	OwnerOnly bool     `json:"ownerOnly"` // a customer may act only on a record that they own
	Operation string   `json:"operation"` // the provider's operation: capture or refund
	From      string   `json:"from"`      // the status the record must have
	To        string   `json:"to"`        // the status after
	Status    int      `json:"status"`    // the success status
	Topic     string   `json:"topic"`     // the event
	Policy    Policy   `json:"policy"`
}

// IDField is the answer's and the event's field that names the record.
func (money Money) IDField() string { return money.Noun + "Id" }

// Route is the feature's route.
func (money Money) Route() string {
	return "POST " + strings.Replace(money.Path, "%s", "{id}", 1)
}

func init() {
	register(Family{Name: "idempotency", Order: 1, Make: func(random *rand.Rand) []Task {
		variants := []struct {
			name, title string
			money       Money
		}{
			{"pay-installment", "Pay an installment", Money{Noun: "installment", Table: "installments", Path: "/installments/%s/pay",
				Roles: []string{"customer", "support"}, OwnerOnly: true, Operation: "capture", From: "due", To: "paid", Status: 201, Topic: "installment.paid"}},
			{"refund-payment", "Refund a payment", Money{Noun: "payment", Table: "payments", Path: "/payments/%s/refund",
				Roles: []string{"support"}, Operation: "refund", From: "captured", To: "refunded", Status: 201, Topic: "payment.refunded"}},
			{"pay-invoice", "Pay an invoice", Money{Noun: "invoice", Table: "invoices", Path: "/invoices/%s/pay",
				Roles: []string{"customer"}, OwnerOnly: true, Operation: "capture", From: "open", To: "paid", Status: 200, Topic: "invoice.paid"}},
			{"settle-deposit", "Settle a deposit", Money{Noun: "deposit", Table: "deposits", Path: "/deposits/%s/settle",
				Roles: []string{"admin"}, Operation: "capture", From: "held", To: "settled", Status: 200, Topic: "deposit.settled"}},
		}
		var list []Task
		for _, variant := range variants {
			money := variant.money
			money.Policy = policy(random, "provider")
			list = append(list, Task{
				Name: variant.name, Title: variant.title,
				Concerns: []string{"idempotency", "tenants", "atomicity", "retries", "circuit breaker", "tracing", "authorization"},
				Text:     money.text(variant.title),
				Feature: map[string]any{
					"route": money.Route(), "roles": money.Roles, "status": money.Status,
					"resource": map[string]string{"table": money.Table, "param": "id"}, "idempotent": true,
					"calls": money.Policy.feature(),
				},
				Params: encode(money),
			})
		}
		return list
	}})
}

func (money Money) text(title string) string {
	owner := ""
	if money.OwnerOnly {
		owner = fmt.Sprintf(" A caller with the role `customer` may act only on %s that they own (`owner` is their user id). Another customer gets 403.", an(money.Noun))
	}
	record := fmt.Sprintf(`{"id": "x1", "owner": "ana", "amount": {"amount": 5000, "currency": "EUR"}, "status": %q}`, money.From)
	operation := map[string]string{"capture": "Capture", "refund": "Refund"}[money.Operation]
	return fmt.Sprintf(`# %s

**Route:** %s

**Who may call:** %s.%s

## The data

Each %s is a row of the table %s. Its key is the %s's id. The row looks like this:

    %s

## The request

The path names the %s. The body:

    {"amount": 3000, "currency": "EUR"}

- amount: a whole number of cents, more than 0. Otherwise 400.
- currency: three capital letters. Otherwise 400.
- The header Idempotency-Key is required. Without it, 400.

## What it does

1. %s that does not exist, or belongs to another tenant, gives 404.
2. The %s's status must be %q. Otherwise 409.
3. The currency must be the %s's currency, and the amount at most the %s's amount. Otherwise 422.
4. Call Provider.%s(ctx, <the %s's id>, <the amount>). A refusal (platform.ErrRejected) gives 422.
5. Set the %s's status to %q, in the same transaction, and publish the event %s with the body
   {"%s": "<id>", "amount": <amount>}.
6. Answer %d with {"%s": "<id>", "receipt": "<the provider's receipt id>", "status": %q}.

When any step fails, nothing changes and no event goes out.

## Repeated requests

The same Idempotency-Key with the same body returns the first answer, with its status, and calls the provider once.
The same key with a different body gives 422. Requests with the same key at the same moment call the provider once.

## The provider

%s
%s`, title, "`"+money.Route()+"`", who(money.Roles), owner, money.Noun, "`"+money.Table+"`", money.Noun, record,
		money.Noun, capital(an(money.Noun)), money.Noun, money.From, money.Noun, money.Noun, operation, money.Noun, money.Noun, money.To,
		"`"+money.Topic+"`", money.IDField(), money.Status, money.IDField(), money.To, money.Policy.text(), common)
}
