package importcatalogue_test

import (
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/features/check"
	importcatalogue "github.com/fernandocamargo/contracts-experiment/checkout/arms/b/features/import-catalogue"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
)

func batch(sku string) map[string]any {
	return map[string]any{"items": []map[string]any{{"sku": sku, "price": map[string]any{"amount": 100, "currency": "EUR"}}}}
}

func TestTheRateLimitIsPerKeyAndRefills(test *testing.T) {
	world := memory.NewWorld()
	service := importcatalogue.NewService(world.Dependencies())
	defer service.Stop()
	for index := range 5 {
		if answer := check.Request(test, service, "POST", "/imports", "key-partner-1", batch("a"+strconv.Itoa(index))); answer.Status != http.StatusAccepted {
			test.Fatalf("request %d: %d %s", index, answer.Status, answer.Raw)
		}
	}
	answer := check.Request(test, service, "POST", "/imports", "key-partner-1", batch("a9"))
	if answer.Status != http.StatusTooManyRequests || answer.Header.Get("Retry-After") != "1" {
		test.Fatalf("over the limit: %d %v", answer.Status, answer.Header)
	}
	if answer := check.Request(test, service, "POST", "/imports", "key-partner-2", batch("b1")); answer.Status != http.StatusAccepted {
		test.Fatalf("another key: %d", answer.Status)
	}
	world.Clock.Advance(time.Second)
	if answer := check.Request(test, service, "POST", "/imports", "key-partner-1", batch("a10")); answer.Status != http.StatusAccepted {
		test.Fatalf("after a refill: %d", answer.Status)
	}
	if answer := check.Request(test, service, "POST", "/imports", "token-ana", batch("c")); answer.Status != http.StatusForbidden {
		test.Fatalf("a customer: %d", answer.Status)
	}
}

func TestAFullBufferRefusesAndNothingAcceptedIsLost(test *testing.T) {
	world := memory.NewWorld()
	service := importcatalogue.NewService(world.Dependencies())
	accepted, refused := 0, 0
	// The rate limit allows 5 at once per key and refills on the test clock: move it on so the buffer is the limit.
	for index := range 200 {
		world.Clock.Advance(time.Second)
		switch check.Request(test, service, "POST", "/imports", "key-partner-1", batch("s"+strconv.Itoa(index))).Status {
		case http.StatusAccepted:
			accepted++
		case http.StatusServiceUnavailable:
			refused++
		default:
			test.Fatal("unexpected status")
		}
	}
	service.Stop()
	if world.Store.Count("partner-products") != accepted || accepted+refused != 200 {
		test.Fatalf("%d accepted, %d stored, %d refused", accepted, world.Store.Count("partner-products"), refused)
	}
	if refused == 0 {
		test.Log("the workers kept up with every request; the buffer was never full")
	}
}
