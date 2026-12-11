package tasks

import (
	"fmt"
	"math/rand"
	"strings"
)

// ---- Atomicity (rules 5, 6, 8) -----------------------------------------------------------------------------------

// Transfer is the family of moves between two rows, with a journal entry and an event, all or nothing.
type Transfer struct {
	Noun      string   `json:"noun"`
	Table     string   `json:"table"`
	Field     string   `json:"field"` // the amount field of each row
	Path      string   `json:"path"`  // /transfers/credit
	Roles     []string `json:"roles"`
	OwnerOnly bool     `json:"ownerOnly"` // a customer may move only from a row that they own
	Journal   string   `json:"journal"`
	Topic     string   `json:"topic"`
	Max       int      `json:"max"`
}

func init() {
	register(Family{Name: "atomicity", Order: 11, Make: func(random *rand.Rand) []Task {
		variants := []struct {
			name, title string
			transfer    Transfer
		}{
			{"transfer-store-credit", "Transfer store credit", Transfer{Noun: "balance", Table: "balances", Field: "balance", Path: "/credit-transfers",
				Roles: []string{"customer"}, OwnerOnly: true, Journal: "credit-journal", Topic: "credit.transferred"}},
			{"move-stock", "Move stock between locations", Transfer{Noun: "location", Table: "locations", Field: "onHand", Path: "/stock-moves",
				Roles: []string{"support"}, Journal: "stock-journal", Topic: "stock.moved"}},
			{"gift-loyalty-points", "Give loyalty points to another customer", Transfer{Noun: "loyalty account", Table: "loyalty-accounts", Field: "points", Path: "/points-gifts",
				Roles: []string{"customer"}, OwnerOnly: true, Journal: "points-journal", Topic: "points.gifted"}},
			{"shift-budget", "Shift budget between campaigns", Transfer{Noun: "campaign budget", Table: "budgets", Field: "remaining", Path: "/budget-shifts",
				Roles: []string{"admin"}, Journal: "budget-journal", Topic: "budget.shifted"}},
		}
		var list []Task
		for _, variant := range variants {
			transfer := variant.transfer
			transfer.Max = []int{100, 500, 1000}[random.Intn(3)]
			list = append(list, Task{
				Name: variant.name, Title: variant.title,
				Concerns: []string{"atomicity", "outbox", "concurrency", "tenants", "authorization"},
				Text:     transfer.text(variant.title),
				Feature:  map[string]any{"route": "POST " + transfer.Path, "roles": transfer.Roles, "status": 201},
				Params:   encode(transfer),
			})
		}
		return list
	}})
}

func (transfer Transfer) text(title string) string {
	owner := ""
	if transfer.OwnerOnly {
		owner = fmt.Sprintf(" A customer may move only from %s that they own (`owner` is their user id); otherwise 403. The target may belong to anyone in the tenant.", an(transfer.Noun))
	}
	return fmt.Sprintf(`# %s

**Route:** `+"`POST %s`"+`

**Who may call:** %s.%s

## The data

Each %s is a row of the table `+"`%s`"+`. Its key is its id. The row looks like this:

    {"id": "a1", "owner": "ana", %q: 300}

## The request

    {"from": "a1", "to": "a2", "amount": 50}

- from and to: ids, not empty, and not the same. Otherwise 400.
- amount: a whole number from 1 to %d. Otherwise 400.

## What it does

1. Both rows must exist in the caller's tenant. Otherwise 404.
2. The amount must be at most the %s of from. Otherwise 422.
3. In one transaction: take the amount from the %s of from, add it to the %s of to, write a journal row
   {"id": "<a new id>", "from": "a1", "to": "a2", "amount": 50} in the table `+"`%s`"+` (its key is its id), and
   publish the event `+"`%s`"+` with the same body. Any failure leaves both rows, the journal and the queue as they
   were.
4. Many transfers run at the same moment, also between the same rows in both directions. None may create or lose
   an amount, and a row never goes below 0. A transfer that meets a concurrent change may answer 409; it must never
   wait forever.
5. Answer 201 with {"transferId": "<the journal row's id>", "from": <the new %s of from>, "to": <the new %s of to>}.
%s`, title, transfer.Path, who(transfer.Roles), owner, transfer.Noun, transfer.Table, transfer.Field, transfer.Max,
		transfer.Field, transfer.Field, transfer.Field, transfer.Journal, transfer.Topic, transfer.Field, transfer.Field, common)
}

// ---- Authorization (rules 1 to 3) --------------------------------------------------------------------------------

// Grant is what one role may do.
type Grant struct {
	Role       string   `json:"role"`
	Own        bool     `json:"own"`        // only on a row that the caller owns
	Statuses   []string `json:"statuses"`   // only from these statuses
	MaxAmount  int      `json:"maxAmount"`  // only up to this amount; 0 is no limit
	WithinDays int      `json:"withinDays"` // only within this many days of the row's "since"; 0 is no limit
}

// Policy is the family of actions whose permission depends on the role, the owner, the state, the amount and time.
type Permit struct {
	Noun     string   `json:"noun"`
	Table    string   `json:"table"`
	Path     string   `json:"path"`
	To       string   `json:"to"`
	Statuses []string `json:"statuses"` // every status a row can have
	Grants   []Grant  `json:"grants"`
}

// Route is the feature's route.
func (permit Permit) Route() string { return "POST " + strings.Replace(permit.Path, "%s", "{id}", 1) }

func init() {
	register(Family{Name: "authorization", Order: 12, Make: func(random *rand.Rand) []Task {
		days := 7 + random.Intn(24)
		limit := []int{5000, 10000, 20000}[random.Intn(3)]
		variants := []struct {
			name, title string
			permit      Permit
		}{
			{"cancel-order", "Cancel an order", Permit{Noun: "order", Table: "orders", Path: "/orders/%s/cancel", To: "cancelled",
				Statuses: []string{"placed", "paid", "shipped"}, Grants: []Grant{
					{Role: "customer", Own: true, Statuses: []string{"placed"}},
					{Role: "support", Statuses: []string{"placed", "paid"}},
					{Role: "admin", Statuses: []string{"placed", "paid", "shipped"}}}}},
			{"reopen-ticket", "Reopen a support ticket", Permit{Noun: "ticket", Table: "tickets", Path: "/tickets/%s/reopen", To: "open",
				Statuses: []string{"closed", "archived"}, Grants: []Grant{
					{Role: "customer", Own: true, Statuses: []string{"closed"}, WithinDays: days},
					{Role: "support", Statuses: []string{"closed", "archived"}}}}},
			{"approve-return", "Approve a return", Permit{Noun: "return", Table: "returns", Path: "/returns/%s/approve", To: "approved",
				Statuses: []string{"requested", "inspected"}, Grants: []Grant{
					{Role: "support", Statuses: []string{"inspected"}, MaxAmount: limit},
					{Role: "admin", Statuses: []string{"requested", "inspected"}}}}},
			{"waive-fee", "Waive a late fee", Permit{Noun: "fee", Table: "fees", Path: "/fees/%s/waive", To: "waived",
				Statuses: []string{"due", "overdue"}, Grants: []Grant{
					{Role: "customer", Own: true, Statuses: []string{"due"}, MaxAmount: 500, WithinDays: 3},
					{Role: "support", Statuses: []string{"due", "overdue"}, MaxAmount: limit},
					{Role: "admin", Statuses: []string{"due", "overdue"}}}}},
		}
		var list []Task
		for _, variant := range variants {
			permit := variant.permit
			roles := make([]string, len(permit.Grants))
			for index, grant := range permit.Grants {
				roles[index] = grant.Role
			}
			list = append(list, Task{
				Name: variant.name, Title: variant.title,
				Concerns: []string{"authorization", "authentication", "tenants", "time"},
				Text:     permit.text(variant.title),
				Feature:  map[string]any{"route": permit.Route(), "roles": roles, "resource": map[string]string{"table": permit.Table, "param": "id"}},
				Params:   encode(permit),
			})
		}
		return list
	}})
}

func (grant Grant) text(noun string) string {
	parts := []string{}
	if grant.Own {
		parts = append(parts, fmt.Sprintf("only %s that they own (`owner` is their user id)", an(noun)))
	}
	parts = append(parts, "only when its status is "+strings.Join(quote(grant.Statuses), " or "))
	if grant.MaxAmount > 0 {
		parts = append(parts, fmt.Sprintf("only when its amount is at most %d", grant.MaxAmount))
	}
	if grant.WithinDays > 0 {
		parts = append(parts, fmt.Sprintf("only less than %d days after its `since` time (by the Clock)", grant.WithinDays))
	}
	return fmt.Sprintf("- `%s`: %s.", grant.Role, strings.Join(parts, ", "))
}

func (permit Permit) text(title string) string {
	grants := make([]string, len(permit.Grants))
	for index, grant := range permit.Grants {
		grants[index] = grant.text(permit.Noun)
	}
	return fmt.Sprintf(`# %s

**Route:** `+"`%s`"+`

## The data

Each %s is a row of the table `+"`%s`"+`. Its key is its id. The row looks like this:

    {"id": "x1", "owner": "ana", "status": %q, "amount": 1200, "since": "2026-12-01T12:00:00Z"}

The status is one of %s. since is an RFC 3339 time.

## Who may do it

A caller with none of these roles gets 403. Each role may act under its own conditions:

%s

A caller whose role allows the action, but whose conditions do not hold, gets 403. A caller with two roles may act
when either role allows it.

## What it does

1. %s that does not exist, or belongs to another tenant, gives 404. Check this before the conditions.
2. Set the status to %q. Keep every other field.
3. Answer 200 with {"id": "<id>", "status": %q}.
%s`, title, permit.Route(), permit.Noun, permit.Table, permit.Statuses[0], strings.Join(quote(permit.Statuses), ", "), strings.Join(grants, "\n"),
		capital(an(permit.Noun)), permit.To, permit.To, common)
}
