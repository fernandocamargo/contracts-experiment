package capturepayment_test

import (
	"net/http"
	"sync"
	"testing"

	capturepayment "github.com/fernandocamargo/contracts-experiment/checkout/arms/b/features/capture-payment"
	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/features/check"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
)

func setup() (*memory.World, platform.Service) {
	world := memory.NewWorld()
	world.Store.Write("payments", "acme|p1", capturepayment.Resource{ID: "p1", Owner: "ana", Amount: platform.Money{Amount: 5000, Currency: "EUR"}, Status: "authorized"})
	return world, capturepayment.NewService(world.Dependencies())
}

var body = map[string]any{"amount": 5000, "currency": "EUR"}

func TestTheRequestPipeline(test *testing.T) {
	_, service := setup()
	cases := []struct {
		name   string
		token  string
		body   any
		header []string
		want   int
	}{
		{"no token", "", body, []string{"Idempotency-Key", "k"}, http.StatusUnauthorized},
		{"wrong role", "token-admin", body, []string{"Idempotency-Key", "k"}, http.StatusForbidden},
		{"not the owner", "token-bruno", body, []string{"Idempotency-Key", "k"}, http.StatusForbidden},
		{"wrong type", "token-ana", map[string]any{"amount": "lots"}, []string{"Idempotency-Key", "k"}, http.StatusBadRequest},
		{"invalid", "token-ana", map[string]any{"amount": 0, "currency": "EUR"}, []string{"Idempotency-Key", "k"}, http.StatusBadRequest},
		{"no key", "token-ana", body, nil, http.StatusBadRequest},
	}
	for _, each := range cases {
		if answer := check.Request(test, service, "POST", "/payments/p1/capture", each.token, each.body, each.header...); answer.Status != each.want {
			test.Errorf("%s: got %d %s", each.name, answer.Status, answer.Raw)
		}
	}
	// Another tenant's payment is not found, not forbidden.
	if answer := check.Request(test, service, "POST", "/payments/p1/capture", "token-carla", body, "Idempotency-Key", "k"); answer.Status != http.StatusNotFound {
		test.Errorf("cross-tenant: got %d", answer.Status)
	}
}

func TestTheSameKeyCapturesOnce(test *testing.T) {
	world, service := setup()
	var group sync.WaitGroup
	answers := make([]check.Answer, 10)
	for index := range answers {
		group.Add(1)
		go func() {
			defer group.Done()
			answers[index] = check.Request(test, service, "POST", "/payments/p1/capture", "token-ana", body, "Idempotency-Key", "k1", "X-Trace-Id", "trace-7")
		}()
	}
	group.Wait()
	for _, answer := range answers {
		if answer.Status != http.StatusCreated || answer.Raw != answers[0].Raw {
			test.Fatalf("got %d %s", answer.Status, answer.Raw)
		}
	}
	if count := world.Provider.Count("capture", "p1"); count != 1 {
		test.Fatalf("captured %d times", count)
	}
	if world.Provider.Calls[0].TraceID != "trace-7" || world.Queue.On("payment.captured")[0].TraceID != "trace-7" {
		test.Fatal("the trace id did not reach the provider and the event")
	}
	if answer := check.Request(test, service, "POST", "/payments/p1/capture", "token-ana", map[string]any{"amount": 10, "currency": "EUR"}, "Idempotency-Key", "k1"); answer.Status != http.StatusUnprocessableEntity {
		test.Fatalf("a different request with the same key: %d", answer.Status)
	}
}

func TestAProviderOutageIsRetriedAndAFailureLeavesNoTrace(test *testing.T) {
	world, service := setup()
	world.Provider.Errors = []error{platform.ErrUnavailable}
	if answer := check.Request(test, service, "POST", "/payments/p1/capture", "token-ana", body, "Idempotency-Key", "k1"); answer.Status != http.StatusCreated {
		test.Fatalf("got %d %s", answer.Status, answer.Raw)
	}
	world, service = setup()
	world.Provider.Always = platform.ErrRejected
	answer := check.Request(test, service, "POST", "/payments/p1/capture", "token-ana", body, "Idempotency-Key", "k2")
	var payment capturepayment.Resource
	world.Store.Read("payments", "acme|p1", &payment)
	if answer.Status != http.StatusUnprocessableEntity || payment.Status != "authorized" || len(world.Queue.On("payment.captured")) != 0 || world.Provider.Count("capture", "") != 1 {
		test.Fatalf("got %d, payment %s", answer.Status, payment.Status)
	}
}
