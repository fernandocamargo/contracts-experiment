package changeaddress_test

import (
	"net/http"
	"sync"
	"testing"

	changeaddress "github.com/fernandocamargo/contracts-experiment/checkout/arms/b/features/change-address"
	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/features/check"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
)

func address(city string) map[string]any {
	return map[string]any{"address": map[string]string{"line1": "Main 1", "city": city, "country": "DE"}}
}

func TestAStaleVersionIsRefusedAndNoUpdateIsLost(test *testing.T) {
	world := memory.NewWorld()
	world.Store.Write("orders", "acme|o1", changeaddress.Resource{ID: "o1", Owner: "ana", Status: "placed"})
	service := changeaddress.NewService(world.Dependencies())
	if answer := check.Request(test, service, "PATCH", "/orders/o1/shipping-address", "token-ana", address("Berlin")); answer.Status != http.StatusPreconditionRequired {
		test.Fatalf("without If-Match: %d", answer.Status)
	}
	first := check.Request(test, service, "PATCH", "/orders/o1/shipping-address", "token-ana", address("Berlin"), "If-Match", `"1"`)
	if first.Status != http.StatusOK || first.Header.Get("ETag") != `"2"` {
		test.Fatalf("got %d %s %v", first.Status, first.Raw, first.Header)
	}
	if answer := check.Request(test, service, "PATCH", "/orders/o1/shipping-address", "token-ana", address("Hamburg"), "If-Match", `"1"`); answer.Status != http.StatusPreconditionFailed {
		test.Fatalf("a stale version: %d", answer.Status)
	}
	// Ten updates with the same version at once: exactly one wins, the rest get 412.
	var group sync.WaitGroup
	statuses := make([]int, 10)
	for index := range statuses {
		group.Add(1)
		go func() {
			defer group.Done()
			statuses[index] = check.Request(test, service, "PATCH", "/orders/o1/shipping-address", "token-ana", address("Köln"), "If-Match", `"2"`).Status
		}()
	}
	group.Wait()
	won := 0
	for _, status := range statuses {
		if status == http.StatusOK {
			won++
		} else if status != http.StatusPreconditionFailed {
			test.Fatalf("got %d", status)
		}
	}
	if won != 1 {
		test.Fatalf("%d updates won", won)
	}
	if answer := check.Request(test, service, "PATCH", "/orders/o1/shipping-address", "token-carla", address("Paris"), "If-Match", `"3"`); answer.Status != http.StatusNotFound {
		test.Fatalf("cross-tenant: %d", answer.Status)
	}
	var order changeaddress.Resource
	if world.Store.Read("orders", "acme|o1", &order); order.Address.City != "Köln" {
		test.Fatalf("stored %+v", order)
	}
	_ = platform.Address{}
}
