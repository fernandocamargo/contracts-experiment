package tasks

import (
	"fmt"
	"math/rand"
	"strings"
)

// ---- Optimistic concurrency (rule 7) ------------------------------------------------------------------------------

// Update is the family of changes to one field of a stored record, with If-Match.
type Update struct {
	Noun      string   `json:"noun"`
	Table     string   `json:"table"`
	Path      string   `json:"path"` // /wishlists/%s/name
	Roles     []string `json:"roles"`
	OwnerOnly bool     `json:"ownerOnly"`
	Field     string   `json:"field"`     // the body's and the record's field
	MaxLength int      `json:"maxLength"` // for text: 1 to MaxLength characters
	Choices   []string `json:"choices"`   // or one of these
	Open      string   `json:"open"`      // when set, the record's status must be this one
	Initial   string   `json:"initial"`   // the field's value in the seeded record
}

// Route is the feature's route.
func (update Update) Route() string { return "PATCH " + strings.Replace(update.Path, "%s", "{id}", 1) }

func init() {
	register(Family{Name: "optimistic", Order: 2, Make: func(random *rand.Rand) []Task {
		variants := []struct {
			name, title string
			update      Update
		}{
			{"rename-wishlist", "Rename a wishlist", Update{Noun: "wishlist", Table: "wishlists", Path: "/wishlists/%s/name", Roles: []string{"customer"}, OwnerOnly: true,
				Field: "name", MaxLength: 30 + random.Intn(20), Initial: "Birthday"}},
			{"edit-cart-note", "Edit a cart's note", Update{Noun: "cart", Table: "carts", Path: "/carts/%s/note", Roles: []string{"customer", "support"}, OwnerOnly: true,
				Field: "note", MaxLength: 120 + random.Intn(100), Open: "open", Initial: "Leave at the door"}},
			{"change-delivery-slot", "Change an order's delivery slot", Update{Noun: "order", Table: "orders", Path: "/orders/%s/delivery-slot", Roles: []string{"customer"}, OwnerOnly: true,
				Field: "slot", Choices: []string{"morning", "afternoon", "evening"}, Open: "placed", Initial: "morning"}},
			{"set-product-badge", "Set a product's badge", Update{Noun: "product", Table: "products", Path: "/products/%s/badge", Roles: []string{"admin"},
				Field: "badge", Choices: []string{"none", "new", "sale", "limited"}, Initial: "none"}},
		}
		var list []Task
		for _, variant := range variants {
			update := variant.update
			list = append(list, Task{
				Name: variant.name, Title: variant.title,
				Concerns: []string{"optimistic concurrency", "tenants", "authorization", "validation", "tracing"},
				Text:     update.text(variant.title),
				Feature:  map[string]any{"route": update.Route(), "roles": update.Roles, "resource": map[string]string{"table": update.Table, "param": "id"}, "work": "apply"},
				Params:   encode(update),
			})
		}
		return list
	}})
}

// Record is the seeded record, as the text shows it.
func (update Update) Record() map[string]any {
	record := map[string]any{"id": "x1", "owner": "ana", update.Field: update.Initial}
	if update.Open != "" {
		record["status"] = update.Open
	}
	return record
}

func (update Update) text(title string) string {
	owner := ""
	if update.OwnerOnly {
		owner = fmt.Sprintf(" A caller with the role `customer` may change only %s that they own (`owner` is their user id). Another customer gets 403.", an(update.Noun))
	}
	rule := fmt.Sprintf("text of 1 to %d characters (count characters, not bytes)", update.MaxLength)
	if len(update.Choices) > 0 {
		rule = "one of " + strings.Join(quote(update.Choices), ", ")
	}
	work := []string{
		fmt.Sprintf("%s that does not exist, or belongs to another tenant, gives 404.", capital(an(update.Noun))),
		"When If-Match is not the row's current version, 412. Two requests with the same version at the same moment:\n   one succeeds, the other gets 412. No update is lost.",
	}
	if update.Open != "" {
		work = append(work, fmt.Sprintf("The %s's status must be %q. Otherwise 409.", update.Noun, update.Open))
	}
	work = append(work, "Set the field, and write the row with the version check.",
		fmt.Sprintf("Answer 200 with {\"id\": \"<id>\", %q: <value>}, and the header ETag with the row's new version in quotes, for\n   example \"2\".", update.Field))
	return fmt.Sprintf(`# %s

**Route:** `+"`%s`"+`

**Who may call:** %s.%s

## The data

Each %s is a row of the table `+"`%s`"+`. Its key is the %s's id. The row looks like this:

    %s

Keep every field of the row that you do not change.

## The request

The path names the %s. The body:

    {%q: <value>}

- %s: %s. Otherwise 400.
- The header If-Match holds the version of the row that the caller read, for example "1". It is the version that
  platform.Tx.Get returns. Without If-Match, 428.

## What it does

%s
%s`, title, update.Route(), who(update.Roles), owner, update.Noun, update.Table, update.Noun, compact(update.Record()),
		update.Noun, update.Field, update.Field, rule, numbered(work), common)
}

func quote(list []string) []string {
	quoted := make([]string, len(list))
	for index, each := range list {
		quoted[index] = fmt.Sprintf("%q", each)
	}
	return quoted
}

// ---- Pessimistic locking (rule 8) ---------------------------------------------------------------------------------

// Claim is the family of requests that take part of a shared, limited resource.
type Claim struct {
	Noun        string   `json:"noun"`
	Table       string   `json:"table"`
	Path        string   `json:"path"` // /restaurants/%s/bookings
	Roles       []string `json:"roles"`
	Unit        string   `json:"unit"`        // what the quantity counts: people, parcels
	MaxQuantity int      `json:"maxQuantity"` // per request
	PerCustomer int      `json:"perCustomer"` // the most one customer may hold in total; 0 is no limit
	Capacity    int      `json:"capacity"`    // in the seeded record
}

// Route is the feature's route.
func (claim Claim) Route() string { return "POST " + strings.Replace(claim.Path, "%s", "{id}", 1) }

func init() {
	register(Family{Name: "pessimistic", Order: 3, Make: func(random *rand.Rand) []Task {
		variants := []struct {
			name, title string
			claim       Claim
		}{
			{"book-table", "Book a restaurant table", Claim{Noun: "restaurant", Table: "restaurants", Path: "/restaurants/%s/bookings", Unit: "people",
				MaxQuantity: 6 + random.Intn(3), PerCustomer: 0}},
			{"claim-coupon", "Claim a coupon of a campaign", Claim{Noun: "campaign", Table: "campaigns", Path: "/campaigns/%s/claims", Unit: "coupons",
				MaxQuantity: 1, PerCustomer: 1}},
			{"book-delivery-window", "Book a delivery window", Claim{Noun: "window", Table: "windows", Path: "/windows/%s/bookings", Unit: "parcels",
				MaxQuantity: 3, PerCustomer: 3 + random.Intn(3)}},
			{"allocate-stock", "Allocate stock from a warehouse", Claim{Noun: "warehouse", Table: "warehouses", Path: "/warehouses/%s/allocations", Unit: "units",
				MaxQuantity: 5 + random.Intn(6), PerCustomer: 0}},
		}
		var list []Task
		for _, variant := range variants {
			claim := variant.claim
			claim.Roles = []string{"customer"}
			claim.Capacity = 40 + random.Intn(21)
			list = append(list, Task{
				Name: variant.name, Title: variant.title,
				Concerns: []string{"pessimistic locking", "tenants", "validation", "tracing"},
				Text:     claim.text(variant.title),
				Feature:  map[string]any{"route": claim.Route(), "roles": claim.Roles, "status": 201, "resource": map[string]string{"table": claim.Table, "param": "id"}, "work": "claim"},
				Params:   encode(claim),
			})
		}
		return list
	}})
}

func (claim Claim) text(title string) string {
	work := []string{
		fmt.Sprintf("%s that does not exist, or belongs to another tenant, gives 404.", capital(an(claim.Noun))),
		fmt.Sprintf("Many customers claim at the same moment. Lock the row before you read it, so two claims never take the same %s.", claim.Unit),
		fmt.Sprintf("When fewer %s are free than the quantity, 409.", claim.Unit),
	}
	if claim.PerCustomer > 0 {
		work = append(work, fmt.Sprintf("One customer may hold at most %s of one %s in total, across all their claims. Over that, 409.", count(claim.PerCustomer, claim.Unit), claim.Noun))
	}
	work = append(work, `Add the claim {"id": "<a new id>", "customer": "<the caller's user id>", "quantity": <quantity>} to the row.`,
		fmt.Sprintf(`Answer 201 with {"claimId": "<id>", "quantity": <quantity>, "left": <the free %s after this claim>}.`, claim.Unit))
	return fmt.Sprintf(`# %s

**Route:** `+"`%s`"+`

**Who may call:** %s.

## The data

Each %s is a row of the table `+"`%s`"+`. Its key is the %s's id. The row holds its capacity and every claim on it:

    {"id": "x1", "capacity": 50, "claims": [{"id": "c1", "customer": "bruno", "quantity": 2}]}

Keep every claim in the row. The %s's free %s are its capacity minus the quantities of its claims.

## The request

The path names the %s. The body:

    {"quantity": 2}

- quantity: %s. Otherwise 400.

## What it does

%s
%s`, title, claim.Route(), who(claim.Roles), claim.Noun, claim.Table, claim.Noun, claim.Noun, claim.Unit, claim.Noun, quantities(claim.MaxQuantity),
		numbered(work), common)
}

func compact(value any) string {
	return strings.Join(strings.Fields(pretty(value)), " ")
}

// numbered writes a numbered list.
func numbered(steps []string) string {
	lines := make([]string, len(steps))
	for index, step := range steps {
		lines[index] = fmt.Sprintf("%d. %s", index+1, step)
	}
	return strings.Join(lines, "\n")
}

// count writes a number and its unit: 1 coupon, 3 coupons.
func count(number int, unit string) string {
	if number == 1 {
		return "1 " + strings.TrimSuffix(unit, "s")
	}
	return fmt.Sprintf("%d %s", number, unit)
}

func quantities(most int) string {
	if most == 1 {
		return "exactly 1"
	}
	return fmt.Sprintf("a whole number from 1 to %d", most)
}
