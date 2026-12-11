package placeorder_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/features/check"
	placeorder "github.com/fernandocamargo/contracts-experiment/checkout/arms/b/features/place-order"
	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/service"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
)

var order = map[string]any{"sku": "sku-1", "quantity": 2, "address": map[string]string{"line1": "Main 1", "city": "Berlin", "country": "DE"}}

func TestAnOrderIsPlacedOnceAndReachesTheCustomersList(test *testing.T) {
	world := memory.NewWorld()
	whole := service.NewService(world.Dependencies())
	first := check.Request(test, whole, "POST", "/orders", "token-ana", order, "Idempotency-Key", "k1", "X-Trace-Id", "trace-9")
	again := check.Request(test, whole, "POST", "/orders", "token-ana", order, "Idempotency-Key", "k1")
	if first.Status != http.StatusCreated || again.Raw != first.Raw || world.Provider.Count("authorize", "") != 1 {
		test.Fatalf("got %d %s, then %s", first.Status, first.Raw, again.Raw)
	}
	if total := first.Body["total"].(map[string]any)["amount"]; total != float64(3998) {
		test.Fatalf("total %v", total)
	}
	placed := world.Queue.On("order.events")
	if len(placed) != 1 || placed[0].TraceID != "trace-9" || placed[0].Tenant != "acme" {
		test.Fatalf("the event: %+v", placed)
	}
	// The queue delivers the outbox's event to the read model.
	if err := whole.Consumers["order.events"](context.Background(), placed[0]); err != nil {
		test.Fatal(err)
	}
	list := check.Request(test, whole, "GET", "/customers/ana/orders", "token-ana", nil)
	if orders := list.Body["orders"].([]any); len(orders) != 1 || orders[0].(map[string]any)["orderId"] != first.Body["orderId"] {
		test.Fatalf("the list: %s", list.Raw)
	}
}

func TestAFailedShipmentUndoesThePaymentAndTheStock(test *testing.T) {
	world := memory.NewWorld()
	single := placeorder.NewService(world.Dependencies())
	world.Carrier.Always = platform.ErrRejected
	answer := check.Request(test, single, "POST", "/orders", "token-ana", order, "Idempotency-Key", "k1")
	if answer.Status != http.StatusUnprocessableEntity || world.Provider.Count("void", "") != 1 || world.Inventory.Count("release", "") != 1 {
		test.Fatalf("got %d %s; voids %d, releases %d", answer.Status, answer.Raw, world.Provider.Count("void", ""), world.Inventory.Count("release", ""))
	}
	if world.Store.Count("orders") != 0 || len(world.Queue.On("order.events")) != 0 {
		test.Fatal("a failed order left a trace")
	}
	if answer := check.Request(test, single, "POST", "/orders", "token-ana", order); answer.Status != http.StatusBadRequest {
		test.Fatalf("without an Idempotency-Key: %d", answer.Status)
	}
}
