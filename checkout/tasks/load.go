package tasks

import (
	"fmt"
	"math/rand"
	"strings"
)

// ---- Rate limiting (rule 16) -------------------------------------------------------------------------------------

// Limit is the family of partner reads with a rate limit per API key.
type Limit struct {
	Noun  string  `json:"noun"`
	Table string  `json:"table"`
	Path  string  `json:"path"` // /partner/orders/%s
	Rate  float64 `json:"rate"` // requests a second
	Burst int     `json:"burst"`
}

// Route is the feature's route.
func (limit Limit) Route() string { return "GET " + strings.Replace(limit.Path, "%s", "{id}", 1) }

func init() {
	register(Family{Name: "limits", Order: 7, Make: func(random *rand.Rand) []Task {
		variants := []struct {
			name, title string
			limit       Limit
		}{
			{"partner-order-status", "Show an order's status to a partner", Limit{Noun: "order", Table: "orders", Path: "/partner/orders/%s"}},
			{"partner-stock-level", "Show a stock level to a partner", Limit{Noun: "stock item", Table: "stock", Path: "/partner/stock/%s"}},
			{"partner-price", "Show a price to a partner", Limit{Noun: "price", Table: "prices", Path: "/partner/prices/%s"}},
			{"partner-shipment", "Show a shipment to a partner", Limit{Noun: "shipment", Table: "shipments", Path: "/partner/shipments/%s"}},
		}
		var list []Task
		for _, variant := range variants {
			limit := variant.limit
			limit.Rate = []float64{0.5, 1, 2, 4}[random.Intn(4)]
			limit.Burst = 3 + random.Intn(6)
			list = append(list, Task{
				Name: variant.name, Title: variant.title,
				Concerns: []string{"rate limiting", "tenants", "authorization", "tracing"},
				Text:     limit.text(variant.title),
				Feature: map[string]any{"route": limit.Route(), "roles": []string{"partner"}, "resource": map[string]string{"table": limit.Table, "param": "id"},
					"allowance": map[string]any{"rate": limit.Rate, "burst": limit.Burst}},
				Params: encode(limit),
			})
		}
		return list
	}})
}

func (limit Limit) text(title string) string {
	return fmt.Sprintf(`# %s

**Route:** `+"`%s`"+`

**Who may call:** callers with the role `+"`partner`"+`. A partner signs each request with its API key as the bearer
token.

## The data

Each %s is a row of the table `+"`%s`"+`. Its key is the id in the path. The row is any JSON object, for example:

    {"id": "x1", "status": "shipped"}

## What it does

1. %s that does not exist, or belongs to another tenant, gives 404.
2. Answer 200 with the row as it is stored.

## The rate limit

Each partner API key may send %d requests at once. Its allowance then refills at %v requests a second, up to %d
again. Use the Clock for time. Each key has its own allowance: one partner never uses another's, also in another
tenant. A request over the limit gets 429, with the header Retry-After: the whole seconds until the key's next
request is allowed, rounded up.
%s`, title, limit.Route(), limit.Noun, limit.Table, capital(an(limit.Noun)), limit.Burst, limit.Rate, limit.Burst, common)
}

// ---- Backpressure (rule 17) --------------------------------------------------------------------------------------

// Backlog is the family of uploads that a worker does in the background, with a bounded buffer.
type Backlog struct {
	Path     string `json:"path"`  // /imports/prices
	Table    string `json:"table"` // where each item goes
	Item     string `json:"item"`  // the item's value field: price
	Max      int    `json:"max"`   // items in one request
	Waiting  int    `json:"waiting"`
	Workers  int    `json:"workers"`
	Describe string `json:"describe"`
}

func init() {
	register(Family{Name: "backpressure", Order: 8, Make: func(random *rand.Rand) []Task {
		variants := []struct {
			name, title string
			backlog     Backlog
		}{
			{"import-price-list", "Import a partner's price list", Backlog{Path: "/imports/prices", Table: "partner-prices", Item: "price", Describe: "a price in cents"}},
			{"import-stock-counts", "Import a partner's stock counts", Backlog{Path: "/imports/stock", Table: "partner-stock", Item: "count", Describe: "a count of items"}},
			{"import-delivery-times", "Import a partner's delivery times", Backlog{Path: "/imports/delivery-times", Table: "partner-delivery-times", Item: "days", Describe: "a number of days"}},
			{"import-shelf-places", "Import a partner's shelf places", Backlog{Path: "/imports/shelves", Table: "partner-shelves", Item: "shelf", Describe: "a shelf number"}},
		}
		var list []Task
		for _, variant := range variants {
			backlog := variant.backlog
			backlog.Max = 20 + random.Intn(31)
			backlog.Waiting = 5 + random.Intn(11)
			backlog.Workers = 1 + random.Intn(3)
			list = append(list, Task{
				Name: variant.name, Title: variant.title,
				Concerns: []string{"backpressure", "tenants", "validation", "tracing"},
				Text:     backlog.text(variant.title),
				Feature: map[string]any{"route": "POST " + backlog.Path, "roles": []string{"partner"}, "work": "process",
					"capacity": map[string]int{"waiting": backlog.Waiting, "workers": backlog.Workers}},
				Params: encode(backlog),
			})
		}
		return list
	}})
}

func (backlog Backlog) text(title string) string {
	return fmt.Sprintf(`# %s

**Route:** `+"`POST %s`"+`

**Who may call:** callers with the role `+"`partner`"+`.

## The request

    {"items": [{"sku": "a1", %q: 120}]}

- items: from 1 to %d items. Otherwise 400.
- sku: not empty. %s: %s, 0 or more. Otherwise 400, naming the item, for example "items[3]".

## What it does

1. Check the request, then accept it for background work, and answer 202 with {"accepted": true}.
2. In the background, write each item as a row of the table `+"`%s`"+`, in the caller's tenant. The key is
   "<the partner's API key>/<sku>". The row is the item as it came, for example {"sku": "a1", %q: 120}.
3. At most %d accepted requests may wait for the background work, and %d workers do it. When %d requests already
   wait, answer 503 at once, and accept nothing. Never wait for room, and never let the waiting grow.
4. Nothing accepted is lost: when the service stops (Service.Stop), it finishes every accepted request first.
%s`, title, backlog.Path, backlog.Item, backlog.Max, backlog.Item, backlog.Describe, backlog.Table, backlog.Item,
		backlog.Waiting, backlog.Workers, backlog.Waiting, common)
}
