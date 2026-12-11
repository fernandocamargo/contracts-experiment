package tasks

import (
	"fmt"
	"math/rand"
	"strings"
)

// SagaStep is one node of a saga's graph.
type SagaStep struct {
	Name  string   `json:"name"` // price, fraud, reserve, authorize, label, capture
	After []string `json:"after"`
}

// Flow is the family of changes across services (rules 24 to 28).
type Flow struct {
	Noun        string     `json:"noun"`
	Table       string     `json:"table"`
	Path        string     `json:"path"`
	Topic       string     `json:"topic"`
	Steps       []SagaStep `json:"steps"`
	DeadlineS   int        `json:"deadlineS"`
	Policy      Policy     `json:"policy"`
	MaxQuantity int        `json:"maxQuantity"`
}

// Has reports whether the saga has a step.
func (flow Flow) Has(name string) bool {
	for _, step := range flow.Steps {
		if step.Name == name {
			return true
		}
	}
	return false
}

// Undoes reports whether a step has an undo.
func Undoes(name string) bool {
	return name == "reserve" || name == "authorize" || name == "label" || name == "capture"
}

// Services returns the dependency of a step.
func Service(step string) string {
	return map[string]string{"price": "catalogue", "fraud": "fraud", "reserve": "inventory", "authorize": "provider", "label": "carrier", "capture": "provider"}[step]
}

var stepTexts = map[string]struct{ do, undo string }{
	"price":     {"Call Catalogue.Price(ctx, <sku>). The total is the price times the quantity.", ""},
	"fraud":     {"Call Fraud.Score(ctx, <the step's key>, <the total>). A score above 80 refuses the order: 422.", ""},
	"reserve":   {"Call Inventory.Reserve(ctx, <the step's key>, <sku>, <quantity>).", "Inventory.Release(ctx, <the reservation's id>)"},
	"authorize": {"Call Provider.Authorize(ctx, <the step's key>, <the total>).", "Provider.Void(ctx, <the authorisation's id>)"},
	"label":     {"Call Carrier.Label(ctx, <the step's key>, <address>).", "Carrier.Cancel(ctx, <the label's id>)"},
	"capture":   {"Call Provider.Capture(ctx, <the step's key>, <the total>).", "Provider.Refund(ctx, <the step's key>, <the total>)"},
}

func init() {
	register(Family{Name: "sagas", Order: 14, Make: func(random *rand.Rand) []Task {
		variants := []struct {
			name, title string
			flow        Flow
		}{
			{"place-preorder", "Place a preorder", Flow{Noun: "preorder", Table: "preorders", Path: "/preorders", Topic: "preorder.placed", Steps: []SagaStep{
				{Name: "price"}, {Name: "reserve"}, {Name: "authorize", After: []string{"price", "reserve"}}}}},
			{"send-replacement", "Send a replacement item", Flow{Noun: "replacement", Table: "replacements", Path: "/replacements", Topic: "replacement.sent", Steps: []SagaStep{
				{Name: "reserve"}, {Name: "label"}, {Name: "price"}, {Name: "capture", After: []string{"price", "reserve", "label"}}}}},
			{"place-gift-order", "Place a gift order", Flow{Noun: "gift order", Table: "gift-orders", Path: "/gift-orders", Topic: "gift-order.placed", Steps: []SagaStep{
				{Name: "price"}, {Name: "fraud", After: []string{"price"}}, {Name: "authorize", After: []string{"fraud"}}, {Name: "label", After: []string{"authorize"}}}}},
			{"start-subscription", "Start a product subscription", Flow{Noun: "subscription", Table: "subscriptions", Path: "/subscriptions", Topic: "subscription.started", Steps: []SagaStep{
				{Name: "price"}, {Name: "authorize", After: []string{"price"}}, {Name: "reserve", After: []string{"price"}}, {Name: "capture", After: []string{"authorize", "reserve"}}}}},
		}
		var list []Task
		for _, variant := range variants {
			flow := variant.flow
			flow.DeadlineS = 5 + random.Intn(11)
			flow.Policy = policy(random, "services")
			flow.MaxQuantity = 5 + random.Intn(6)
			steps := []map[string]any{}
			calls := map[string]any{}
			for _, step := range flow.Steps {
				entry := map[string]any{"name": step.Name, "calls": Service(step.Name), "undo": Undoes(step.Name)}
				if len(step.After) > 0 {
					entry["after"] = step.After
				}
				steps = append(steps, entry)
				for name, value := range (Policy{Service: Service(step.Name), Attempts: flow.Policy.Attempts, BaseMS: flow.Policy.BaseMS, MaxMS: flow.Policy.MaxMS,
					Timeout: flow.Policy.Timeout, Failures: flow.Policy.Failures, Cooldown: flow.Policy.Cooldown}).feature() {
					calls[name] = value
				}
			}
			list = append(list, Task{
				Name: variant.name, Title: variant.title,
				Concerns: []string{"sagas", "compensation", "deadlines", "crash recovery", "idempotency", "parallel steps", "tenants", "tracing"},
				Text:     flow.text(variant.title),
				Feature: map[string]any{"kind": "saga", "route": "POST " + flow.Path, "roles": []string{"customer"}, "status": 201,
					"deadline": fmt.Sprintf("%ds", flow.DeadlineS), "steps": steps, "calls": calls},
				Params: encode(flow),
			})
		}
		return list
	}})
}

func (flow Flow) text(title string) string {
	var steps []string
	for _, step := range flow.Steps {
		line := fmt.Sprintf("**%s**", step.Name)
		if len(step.After) > 0 {
			line += " (after " + strings.Join(step.After, " and ") + ")"
		}
		line += ": " + stepTexts[step.Name].do
		if undo := stepTexts[step.Name].undo; undo != "" {
			line += " Its undo: " + undo + "."
		}
		steps = append(steps, "- "+line)
	}
	address := ""
	if flow.Has("label") {
		address = "\n- address: a postal address {\"line1\", \"city\", \"postalCode\", \"country\"}; line1 and country not empty. Otherwise 400."
	}
	return fmt.Sprintf(`# %s

**Route:** `+"`POST %s`"+`

**Who may call:** callers with the role `+"`customer`"+`.

## The request

    {"sku": "sku-1", "quantity": 2, "address": {"line1": "Main 1", "city": "Berlin", "postalCode": "10115", "country": "DE"}}

- sku: not empty. quantity: from 1 to %d. Otherwise 400.%s
- The header Idempotency-Key is required (400 without it). The same key with the same body returns the first
  answer and runs the %s once, also at the same moment. The same key with a different body gives 422.

## The steps

This is a saga: a change across services. Its steps:

%s

A step starts as soon as the steps it comes after are done. Steps that wait for nothing, or for the same steps, run
in parallel.

Each step has a key: give it to the service as the call's idempotency key. A step's key is the same every time the
step runs again (after a retry, a crash or a recovery), and differs between sagas, also between two tenants that use
the same Idempotency-Key.

## When a step fails

No new step starts. Every step that finished is undone, once, in the reverse order of finishing. Then answer with
the failure: a refusal (platform.ErrRejected) gives 422, an outage or a timeout gives 503. Nothing else changes and no
event goes out.

## The deadline

The whole %s has one deadline: %d s from its start, by the Clock. Each call gets only the time that is left. After
the deadline, no step starts, the finished steps are undone, and the answer is 503. The undos run even after the
deadline.

## When every step succeeded

In one transaction, write the row {"id": "<the %s's id>", "sku": ..., "quantity": ...} in the table `+"`%s`"+`
(its key is the id; keep any other fields you like), and publish the event `+"`%s`"+` with {"id": "<id>"}. Answer
201 with {"id": "<id>"}. When this final write fails, undo every finished step, as when a step fails, and answer
500 or more.

## Crashes

Store the %s's state after each step and each undo. The service can crash at any moment. When it starts again,
Service.Recover(ctx) runs once: it finishes every %s that was running, or undoes it when its deadline has passed,
in every tenant. A step that ran before the crash may run again, with the same key, so the service never charges
twice. After the recovery, the client's repeat with the same Idempotency-Key gets the saga's answer.

## The services

%s
%s`, title, flow.Path, flow.MaxQuantity, address, flow.Noun, strings.Join(steps, "\n"), flow.Noun, flow.DeadlineS, flow.Noun, flow.Table,
		flow.Topic, flow.Noun, flow.Noun, strings.Replace(flow.Policy.text(), "Call the services", "Call each service", 1), common)
}
