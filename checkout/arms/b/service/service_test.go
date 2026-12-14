package service_test

import (
	"net/http"
	"testing"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/features/check"
	customerorders "github.com/fernandocamargo/contracts-experiment/checkout/arms/b/features/customer-orders"
	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/service"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
)

// TestTheViewAppliesEventsOnceAndInOrder checks how the full service handles repeated and out-of-order events.
func TestTheViewAppliesEventsOnceAndInOrder(test *testing.T) {
	world := memory.NewWorld()
	whole := service.NewService(world.Dependencies())
	events := []customerorders.Event{
		{Customer: "ana", Sequence: 2, OrderID: "o1", Status: "paid", Total: 50},
		{Customer: "ana", Sequence: 1, OrderID: "o1", Status: "placed", Total: 50},
		{Customer: "ana", Sequence: 2, OrderID: "o1", Status: "paid", Total: 50},
		{Customer: "ana", Sequence: 4, OrderID: "o2", Status: "placed", Total: 20},
	}
	for index, event := range events {
		if err := check.Deliver(test, whole, "order.events", platform.Message{ID: "m" + string(rune('a'+index)), Tenant: "acme", Body: check.Body(test, event)}); err != nil {
			test.Fatal(err)
		}
	}
	answer := check.Request(test, whole, "GET", "/customers/ana/orders", "token-ana", nil)
	orders := answer.Body["orders"].([]any)
	if answer.Status != http.StatusOK || len(orders) != 1 || orders[0].(map[string]any)["status"] != "paid" {
		test.Fatalf("the view before event 3: %d %s", answer.Status, answer.Raw)
	}
	if err := check.Deliver(test, whole, "order.events", platform.Message{ID: "m9", Tenant: "acme", Body: check.Body(test, customerorders.Event{Customer: "ana", Sequence: 3, OrderID: "o1", Status: "shipped", Total: 50})}); err != nil {
		test.Fatal(err)
	}
	answer = check.Request(test, whole, "GET", "/customers/ana/orders", "token-ana", nil)
	if orders = answer.Body["orders"].([]any); len(orders) != 2 || orders[0].(map[string]any)["status"] != "shipped" {
		test.Fatalf("the view after event 3: %s", answer.Raw)
	}
	if answer := check.Request(test, whole, "GET", "/customers/ana/orders", "token-bruno", nil); answer.Status != http.StatusForbidden {
		test.Fatalf("another customer: %d", answer.Status)
	}
	if answer := check.Request(test, whole, "GET", "/customers/ana/orders", "token-carla", nil); answer.Status != http.StatusNotFound {
		test.Fatalf("another tenant: %d", answer.Status)
	}
}
