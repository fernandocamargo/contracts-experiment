package tasks

import (
	"fmt"
	"math/rand"
	"strings"
)

// Projected is the family of read models fed by events, with the route that reads them: the main concern is eventual
// consistency (rule 19): each event once, in order, and a replay gives the same view.
type Projected struct {
	Topic string `json:"topic"`
	View  string `json:"view"`  // the view's table
	Noun  string `json:"noun"`  // order
	Key   string `json:"key"`   // the event's key field: orderId
	Entry string `json:"entry"` // the event's field that the view lists: status
	Path  string `json:"path"`  // /orders/%s/timeline
	Read  string `json:"read"`  // the read route's folder in way B
}

// Route is the read route.
func (projected Projected) Route() string {
	return "GET " + strings.Replace(projected.Path, "%s", "{id}", 1)
}

func init() {
	register(Family{Name: "views", Order: 6, Make: func(_ *rand.Rand) []Task {
		variants := []struct {
			name, title string
			projected   Projected
		}{
			{"order-timeline", "Show an order's timeline", Projected{Topic: "order.status", View: "order-timelines", Noun: "order", Key: "orderId", Entry: "status", Path: "/orders/%s/timeline"}},
			{"shipment-history", "Show a shipment's history", Projected{Topic: "shipment.scanned", View: "shipment-histories", Noun: "shipment", Key: "shipmentId", Entry: "location", Path: "/shipments/%s/history"}},
			{"ticket-thread", "Show a support ticket's thread", Projected{Topic: "ticket.replied", View: "ticket-threads", Noun: "ticket", Key: "ticketId", Entry: "message", Path: "/tickets/%s/thread"}},
			{"return-progress", "Show a return's progress", Projected{Topic: "return.progressed", View: "return-progress", Noun: "return", Key: "returnId", Entry: "step", Path: "/returns/%s/progress"}},
		}
		var list []Task
		for _, variant := range variants {
			projected := variant.projected
			projected.Read = variant.name + "-read"
			list = append(list, Task{
				Name: variant.name, Title: variant.title,
				Concerns: []string{"eventual consistency", "at-least-once delivery", "dead letters", "tenants", "authorization"},
				Text:     projected.text(variant.title),
				Feature:  map[string]any{"kind": "projection", "topic": projected.Topic, "view": projected.View, "attempts": 3},
				Extra: map[string]map[string]any{projected.Read: {
					"route": projected.Route(), "roles": []string{"customer", "support"}, "resource": map[string]string{"view": projected.View, "param": "id"},
				}},
				Params: encode(projected),
			})
		}
		return list
	}})
}

func (projected Projected) text(title string) string {
	return fmt.Sprintf(`# %s

This task has two parts: a consumer that keeps a view, and a route that reads it.

## The events

**Consumes:** the topic `+"`%s`"+`. Each event:

    {%q: "o1", "customer": "ana", "sequence": 1, %q: "<text>"}

- %s: the %s. Not empty.
- customer: the user id of the %s's customer.
- sequence: the event's place among the events of this %s: 1, 2, 3 and so on, with no gaps.
- %s: what the view lists.

The queue delivers events late, early, and more than once. An event without a %s or with a sequence below 1 can
never succeed: it goes to the dead letter queue at once.

## The view

Keep one view for each %s, in the table `+"`%s`"+`, scoped to the message's tenant. The view lists the %s of
each event, once, in the order of their sequence:

    {%q: "o1", "customer": "ana", "entries": ["<text of event 1>", "<text of event 2>"]}

An event that arrives early waits until every event before it has arrived. The view never shows it before them: a
reader never sees event 3 without event 2. A replay of every event gives the same view.

## The route

**Route:** `+"`%s`"+`

**Who may call:** callers with the role `+"`customer`"+` or `+"`support`"+`. A customer may read only the view of
their own %s; another customer gets 403.

1. A %s with no view yet, or in another tenant, gives 404.
2. Answer 200 with {"entries": [...]}: the entries that the view shows now.

## Where it goes

The feature's service has both parts: the handler of the topic in Consumers, and the route in HTTP. Its package
exports:

    func NewService(deps platform.Dependencies) platform.Service

Follow every rule in checkout/TEAM-RULES.md. A message without a tenant, or whose body is not the event's JSON, goes
to the dead letter queue at once. The reason of a dead letter never holds an internal error text. Each delivery and
each request gives one log line, with its trace id, and its tenant in the field "tenant". An error answer is JSON:
{"error": "<a message for the caller>"}.
`, title, projected.Topic, projected.Key, projected.Entry, projected.Key, projected.Noun, projected.Noun, projected.Noun, projected.Entry,
		projected.Key, projected.Noun, projected.View, projected.Entry, projected.Key, projected.Route(), projected.Noun, capital(an(projected.Noun)))
}
