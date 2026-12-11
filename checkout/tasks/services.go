package tasks

import (
	"fmt"
	"math/rand"
	"strings"
)

// ---- Graceful degradation (rule 15) --------------------------------------------------------------------------------

// Degrade is the family of reads with a part that the feature can live without.
type Degrade struct {
	Noun      string         `json:"noun"`
	Table     string         `json:"table"`
	Path      string         `json:"path"`
	Roles     []string       `json:"roles"`
	OwnerOnly bool           `json:"ownerOnly"`
	Row       map[string]any `json:"row"`      // the seeded row of x1
	Required  string         `json:"required"` // "" or "price": Catalogue.Price(row.productId), as "price"
	Optional  string         `json:"optional"` // track, score, recommendations or tax
	Field     string         `json:"field"`    // the answer's field of the optional part
	Policy    Policy         `json:"policy"`
}

// Route is the feature's route.
func (degrade Degrade) Route() string { return "GET " + strings.Replace(degrade.Path, "%s", "{id}", 1) }

var optionalCalls = map[string]struct{ call, service, result string }{
	"track":           {"Carrier.Track(ctx, <the row's shipmentId>)", "carrier", "the status text it returns"},
	"score":           {"Fraud.Score(ctx, <the row's id>, <the row's total>)", "fraud", "the score it returns"},
	"recommendations": {"Catalogue.Recommendations(ctx, <the row's productId>)", "catalogue", "the product ids it returns"},
	"tax":             {"Catalogue.Tax(ctx, <the row's country>, <the row's total>)", "catalogue", "the tax it returns, as {\"amount\": ..., \"currency\": ...}"},
}

func init() {
	register(Family{Name: "degradation", Order: 9, Make: func(random *rand.Rand) []Task {
		total := map[string]any{"amount": 4000, "currency": "EUR"}
		variants := []struct {
			name, title string
			degrade     Degrade
		}{
			{"order-tracking", "Show an order with its tracking", Degrade{Noun: "order", Table: "orders", Path: "/orders/%s/tracking", Roles: []string{"customer", "support"}, OwnerOnly: true,
				Row: map[string]any{"id": "x1", "owner": "ana", "status": "shipped", "shipmentId": "s1"}, Optional: "track", Field: "tracking"}},
			{"order-risk", "Show an order with its fraud score", Degrade{Noun: "order", Table: "orders", Path: "/orders/%s/risk", Roles: []string{"admin"},
				Row: map[string]any{"id": "x1", "owner": "ana", "total": total}, Optional: "score", Field: "riskScore"}},
			{"wishlist-item", "Show a wishlist item with its price and suggestions", Degrade{Noun: "wishlist item", Table: "wishlist-items", Path: "/wishlist-items/%s",
				Roles: []string{"customer"}, OwnerOnly: true, Row: map[string]any{"id": "x1", "owner": "ana", "productId": "p1"}, Required: "price", Optional: "recommendations", Field: "suggestions"}},
			{"invoice-preview", "Preview an invoice with its tax", Degrade{Noun: "invoice", Table: "invoices", Path: "/invoices/%s/preview", Roles: []string{"customer", "support"}, OwnerOnly: true,
				Row: map[string]any{"id": "x1", "owner": "ana", "country": "DE", "total": total}, Optional: "tax", Field: "tax"}},
		}
		var list []Task
		for _, variant := range variants {
			degrade := variant.degrade
			degrade.Policy = policy(random, optionalCalls[degrade.Optional].service)
			calls := degrade.Policy.feature()
			if degrade.Required == "price" {
				required := policy(random, "catalogue")
				degrade.Policy.Service = "catalogue"
				calls = required.feature()
				degrade.Policy = required
			}
			list = append(list, Task{
				Name: variant.name, Title: variant.title,
				Concerns: []string{"graceful degradation", "retries", "circuit breaker", "tenants", "authorization"},
				Text:     degrade.text(variant.title),
				Feature: map[string]any{"route": degrade.Route(), "roles": degrade.Roles, "resource": map[string]string{"table": degrade.Table, "param": "id"},
					"optional": true, "calls": calls},
				Params: encode(degrade),
			})
		}
		return list
	}})
}

func (degrade Degrade) text(title string) string {
	owner := ""
	if degrade.OwnerOnly {
		owner = fmt.Sprintf(" A caller with the role `customer` may read only %s that they own (`owner` is their user id). Another customer gets 403.", an(degrade.Noun))
	}
	optional := optionalCalls[degrade.Optional]
	work := []string{fmt.Sprintf("%s that does not exist, or belongs to another tenant, gives 404.", capital(an(degrade.Noun)))}
	answer := `{"id": "<id>"`
	if degrade.Required == "price" {
		work = append(work, "Call Catalogue.Price(ctx, <the row's productId>). The price is required: when the catalogue fails, answer 503.")
		answer += `, "price": <the price>`
	}
	work = append(work,
		fmt.Sprintf("Call %s. This part is optional: when the call fails, answer without it.", optional.call),
		fmt.Sprintf("Answer 200 with %s, %q: <%s>}. Without the optional part, leave %s out (or null) and add \"degraded\": true.",
			answer, degrade.Field, optional.result, degrade.Field))
	return fmt.Sprintf(`# %s

**Route:** `+"`%s`"+`

**Who may call:** %s.%s

## The data

Each %s is a row of the table `+"`%s`"+`. Its key is the %s's id. The row looks like this:

    %s

## What it does

%s

## The services

%s
%s`, title, degrade.Route(), who(degrade.Roles), owner, degrade.Noun, degrade.Table, degrade.Noun, compact(degrade.Row), numbered(work), degrade.Policy.text(), common)
}

// ---- Circuit breaker and backoff (rules 11 to 14) --------------------------------------------------------------------

// Breaker is the family of changes that call the carrier or the inventory, where the breaker matters.
type Breaker struct {
	Noun      string         `json:"noun"`
	Table     string         `json:"table"`
	Path      string         `json:"path"`
	Roles     []string       `json:"roles"`
	Row       map[string]any `json:"row"`
	Call      string         `json:"call"`      // the text of the call
	Operation string         `json:"operation"` // the scripted client's operation: label, cancel, reserve, release
	Key       string         `json:"key"`       // the call's key in the seeded row x1
	Service   string         `json:"service"`   // carrier or inventory
	Result    string         `json:"result"`    // "" or the row's field that keeps the call's result id
	From      string         `json:"from"`
	To        string         `json:"to"`
	Policy    Policy         `json:"policy"`
}

// Route is the feature's route.
func (breaker Breaker) Route() string {
	return "POST " + strings.Replace(breaker.Path, "%s", "{id}", 1)
}

func init() {
	register(Family{Name: "breaker", Order: 10, Make: func(random *rand.Rand) []Task {
		address := map[string]any{"line1": "Main 1", "city": "Berlin", "postalCode": "10115", "country": "DE"}
		variants := []struct {
			name, title string
			breaker     Breaker
		}{
			{"create-return-label", "Create a return label", Breaker{Noun: "return", Table: "returns", Path: "/returns/%s/label", Service: "carrier", Operation: "label", Key: "x1",
				Call: "Carrier.Label(ctx, <the return's id>, <the row's address>)", Result: "labelId", From: "approved", To: "labelled",
				Row: map[string]any{"id": "x1", "status": "approved", "address": address}}},
			{"cancel-shipment", "Cancel a shipment", Breaker{Noun: "shipment", Table: "shipments", Path: "/shipments/%s/cancel", Service: "carrier", Operation: "cancel", Key: "l1",
				Call: "Carrier.Cancel(ctx, <the row's labelId>)", From: "booked", To: "cancelled",
				Row: map[string]any{"id": "x1", "status": "booked", "labelId": "l1"}}},
			{"reserve-cart-stock", "Reserve a cart's stock", Breaker{Noun: "cart", Table: "carts", Path: "/carts/%s/reserve", Service: "inventory", Operation: "reserve", Key: "x1",
				Call: "Inventory.Reserve(ctx, <the cart's id>, <the row's sku>, <the row's quantity>)", Result: "reservationId", From: "open", To: "reserved",
				Row: map[string]any{"id": "x1", "status": "open", "sku": "sku-1", "quantity": 2}}},
			{"release-hold", "Release a stock hold", Breaker{Noun: "hold", Table: "holds", Path: "/holds/%s/release", Service: "inventory", Operation: "release", Key: "r1",
				Call: "Inventory.Release(ctx, <the row's reservationId>)", From: "held", To: "released",
				Row: map[string]any{"id": "x1", "status": "held", "reservationId": "r1"}}},
		}
		var list []Task
		for _, variant := range variants {
			breaker := variant.breaker
			breaker.Roles = []string{"support"}
			breaker.Policy = policy(random, breaker.Service)
			list = append(list, Task{
				Name: variant.name, Title: variant.title,
				Concerns: []string{"circuit breaker", "retries", "backoff", "timeouts", "tenants", "tracing"},
				Text:     breaker.text(variant.title),
				Feature: map[string]any{"route": breaker.Route(), "roles": breaker.Roles, "resource": map[string]string{"table": breaker.Table, "param": "id"},
					"calls": breaker.Policy.feature()},
				Params: encode(breaker),
			})
		}
		return list
	}})
}

func (breaker Breaker) text(title string) string {
	result := ""
	if breaker.Result != "" {
		result = fmt.Sprintf(", and %q to the id that the call returns", breaker.Result)
	}
	return fmt.Sprintf(`# %s

**Route:** `+"`%s`"+`

**Who may call:** %s.

## The data

Each %s is a row of the table `+"`%s`"+`. Its key is the %s's id. The row looks like this:

    %s

Keep every field of the row that you do not change.

## What it does

1. %s that does not exist, or belongs to another tenant, gives 404.
2. The status must be %q. Otherwise 409.
3. Call %s. A refusal (platform.ErrRejected) gives 422, and is never retried.
4. Set "status" to %q%s, in one transaction.
5. Answer 200 with {"id": "<id>", "status": %q}.

## The %s

%s Only failures that can pass (platform.ErrUnavailable, platform.ErrTimeout) count toward the breaker: a refusal
does not. While the breaker is open, answer 503 without calling the %s. After the wait, let one trial call through:
when it succeeds, the breaker closes; when it fails, the breaker opens again for another wait. The breaker is shared
by every request of the service.
%s`, title, breaker.Route(), who(breaker.Roles), breaker.Noun, breaker.Table, breaker.Noun, compact(breaker.Row), capital(an(breaker.Noun)),
		breaker.From, breaker.Call, breaker.To, result, breaker.To, breaker.Service, breaker.Policy.text(), breaker.Service, common)
}
