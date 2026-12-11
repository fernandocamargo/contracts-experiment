package showproduct_test

import (
	"net/http"
	"testing"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/features/check"
	showproduct "github.com/fernandocamargo/contracts-experiment/checkout/arms/b/features/show-product"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
)

func TestRecommendationsAreOptionalAndThePriceIsNot(test *testing.T) {
	world := memory.NewWorld()
	service := showproduct.NewService(world.Dependencies())
	answer := check.Request(test, service, "GET", "/products/x1", "token-ana", nil)
	if answer.Status != http.StatusOK || answer.Body["degraded"] != nil || len(answer.Body["recommendations"].([]any)) != 2 {
		test.Fatalf("got %d %s", answer.Status, answer.Raw)
	}
	world.Catalogue.Suggested.Always = platform.ErrUnavailable
	answer = check.Request(test, service, "GET", "/products/x1", "token-ana", nil)
	if answer.Status != http.StatusOK || answer.Body["degraded"] != true || answer.Body["price"] == nil {
		test.Fatalf("without recommendations: %d %s", answer.Status, answer.Raw)
	}
	world.Catalogue.Prices.Always = platform.ErrUnavailable
	if answer = check.Request(test, service, "GET", "/products/x1", "token-ana", nil); answer.Status != http.StatusServiceUnavailable {
		test.Fatalf("without a price: %d", answer.Status)
	}
}

func TestTheBreakerOpensAndFailsFast(test *testing.T) {
	world := memory.NewWorld()
	service := showproduct.NewService(world.Dependencies())
	world.Catalogue.Prices.Always = platform.ErrUnavailable
	for range 3 {
		check.Request(test, service, "GET", "/products/x1", "token-ana", nil)
	}
	calls := world.Catalogue.Prices.Count("price", "")
	if answer := check.Request(test, service, "GET", "/products/x1", "token-ana", nil); answer.Status != http.StatusServiceUnavailable || world.Catalogue.Prices.Count("price", "") != calls {
		test.Fatalf("the open breaker still called the catalogue: %d calls before, %d after", calls, world.Catalogue.Prices.Count("price", ""))
	}
}
