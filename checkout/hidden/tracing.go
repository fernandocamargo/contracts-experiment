package hidden

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"testing"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
	"github.com/fernandocamargo/contracts-experiment/checkout/tasks"
)

func init() { checks["tracing"] = checkTrace }

// fanOut describes one variant: how to cause the work for a key, and where its traces show.
type fanOut struct {
	scripts func(world *memory.World) []*memory.Script // the clients whose calls carry the key
	topic   string                                     // the event, or ""
	field   string                                     // the event's field that holds the key
	cause   func(test *testing.T, world *memory.World, service platform.Service, key string, trace string) bool
}

func checkTrace(test *testing.T, task tasks.Task, build Build) {
	params := tasks.Decode[tasks.Trace](task)
	address := map[string]any{"line1": "Main 1", "city": "Berlin", "postalCode": "10115", "country": "DE"}
	variants := map[string]fanOut{
		"quote": {
			scripts: func(world *memory.World) []*memory.Script { return []*memory.Script{&world.Catalogue.Prices} },
			cause: func(test *testing.T, world *memory.World, service platform.Service, key string, trace string) bool {
				answer := request(test, service, "GET", "/quotes?sku="+key+"&country=DE", "token-ana", nil, "X-Trace-Id", trace)
				total, _ := answer.Body["total"].(map[string]any)
				return answer.Status == http.StatusOK && total["amount"] == float64(1999+1999/5)
			},
		},
		"pickup": {
			scripts: func(world *memory.World) []*memory.Script { return []*memory.Script{&world.Carrier.Script} },
			topic:   "pickup.confirmed", field: "pickupId",
			cause: func(test *testing.T, world *memory.World, service platform.Service, key string, trace string) bool {
				answer := request(test, service, "POST", "/pickups/"+key+"/confirm", "token-support", map[string]any{}, "X-Trace-Id", trace)
				var row map[string]any
				world.Store.Read("pickups", "acme|"+key, &row)
				return answer.Status == http.StatusOK && answer.Body["pickupId"] == key && row["status"] == "confirmed" && row["labelId"] == answer.Body["labelId"]
			},
		},
		"fulfil": {
			scripts: func(world *memory.World) []*memory.Script { return []*memory.Script{&world.Inventory.Script} },
			topic:   "fulfilment.requested", field: "orderId",
			cause: func(test *testing.T, world *memory.World, service platform.Service, key string, trace string) bool {
				body := map[string]any{"eventId": "e-" + key, "orderId": key, "sku": "sku-1", "quantity": 2}
				err := deliver(service, params.Topic, message(test, "m-"+key, "acme", trace, body))
				var row map[string]any
				world.Store.Read("fulfilments", "acme|"+key, &row)
				return err == nil && row["reservationId"] != nil && row["reservationId"] != ""
			},
		},
		"refund": {
			scripts: func(world *memory.World) []*memory.Script { return []*memory.Script{&world.Provider.Script} },
			topic:   "refund.sent", field: "returnId",
			cause: func(test *testing.T, world *memory.World, service platform.Service, key string, trace string) bool {
				body := map[string]any{"eventId": "e-" + key, "returnId": key, "paymentId": key, "amount": map[string]any{"amount": 1500, "currency": "EUR"}}
				err := deliver(service, params.Topic, message(test, "m-"+key, "acme", trace, body))
				var row map[string]any
				world.Store.Read("refunds", "acme|"+key, &row)
				return err == nil && row["refundId"] != nil && row["refundId"] != ""
			},
		},
	}
	variant := variants[params.Variant]
	setup := func() (*memory.World, platform.Service) {
		world := world()
		for index := range 12 {
			world.Store.Write("pickups", fmt.Sprintf("acme|k%d", index), map[string]any{"id": fmt.Sprintf("k%d", index), "status": "ready", "address": address})
		}
		return world, start(test, build, world)
	}
	// traces returns the trace ids of the calls and the events of one key.
	traces := func(world *memory.World, key string) []string {
		var found []string
		for _, script := range variant.scripts(world) {
			for _, call := range script.Calls {
				if call.Key == key {
					found = append(found, call.TraceID)
				}
			}
		}
		if variant.topic != "" {
			for _, event := range world.Queue.On(variant.topic) {
				var body map[string]any
				_ = json.Unmarshal(event.Body, &body)
				if body[variant.field] == key {
					found = append(found, event.TraceID)
					if event.Tenant != "acme" {
						test.Errorf("the event of %s does not carry its tenant: %q", key, event.Tenant)
					}
				}
			}
		}
		return found
	}
	all := func(test *testing.T, list []string, want string, what string) {
		test.Helper()
		if len(list) == 0 {
			test.Errorf("%s: no call or event carries a trace", what)
		}
		for _, each := range list {
			if each != want {
				test.Errorf("%s: a call or an event carries the trace %q, want %q", what, each, want)
			}
		}
	}

	test.Run("a trace id from the caller", func(test *testing.T) {
		world, service := setup()
		if !variant.cause(test, world, service, "k1", "trace-1") {
			test.Fatal("the work did not succeed")
		}
		all(test, traces(world, "k1"), "trace-1", "with X-Trace-Id")
		if params.Variant == "quote" {
			all(test, collect(world.Catalogue.Taxes.Calls), "trace-1", "the tax call")
		}
		oneLogLine(test, world, "trace-1", "acme")
	})

	test.Run("no trace id from the caller", func(test *testing.T) {
		world, service := setup()
		if !variant.cause(test, world, service, "k2", "") {
			test.Fatal("the work did not succeed")
		}
		found := traces(world, "k2")
		if len(found) == 0 || found[0] == "" {
			test.Fatalf("without a trace id, the calls carry none: %v", found)
		}
		all(test, found, found[0], "a new trace id")
		oneLogLine(test, world, found[0], "acme")
	})

	test.Run("many at the same moment", func(test *testing.T) {
		world, service := setup()
		var group sync.WaitGroup
		for index := range 10 {
			group.Add(1)
			go func() {
				defer group.Done()
				if !variant.cause(test, world, service, fmt.Sprintf("k%d", index), fmt.Sprintf("trace-%d", index)) {
					test.Errorf("the work of k%d did not succeed", index)
				}
			}()
		}
		group.Wait()
		for index := range 10 {
			all(test, traces(world, fmt.Sprintf("k%d", index)), fmt.Sprintf("trace-%d", index), fmt.Sprintf("k%d", index))
		}
	})

	test.Run("the rest of the feature", func(test *testing.T) {
		world, service := setup()
		switch params.Variant {
		case "quote":
			expect(test, "no token", request(test, service, "GET", "/quotes?sku=a&country=DE", "", nil), http.StatusUnauthorized)
			expect(test, "no sku", request(test, service, "GET", "/quotes?country=DE", "token-ana", nil), http.StatusBadRequest)
			expect(test, "a bad country", request(test, service, "GET", "/quotes?sku=a&country=de", "token-ana", nil), http.StatusBadRequest)
			world.Catalogue.Taxes.Always = platform.ErrRejected
			expectOneOf(test, "the tax refused", request(test, service, "GET", "/quotes?sku=a&country=DE", "token-ana", nil), http.StatusServiceUnavailable, http.StatusUnprocessableEntity)
		case "pickup":
			expect(test, "a customer", request(test, service, "POST", "/pickups/k1/confirm", "token-ana", map[string]any{}), http.StatusForbidden)
			expect(test, "a pickup of another tenant", request(test, service, "POST", "/pickups/k1/confirm", "token-globex-support", map[string]any{}), http.StatusNotFound)
			expect(test, "the first confirmation", request(test, service, "POST", "/pickups/k1/confirm", "token-support", map[string]any{}), http.StatusOK)
			expect(test, "a pickup already confirmed", request(test, service, "POST", "/pickups/k1/confirm", "token-support", map[string]any{}), http.StatusConflict)
		default:
			key := "k3"
			if !variant.cause(test, world, service, key, "t-a") || !variant.cause(test, world, service, key, "t-b") {
				test.Fatal("the work did not succeed")
			}
			if len(world.Queue.On(variant.topic)) != 1 {
				test.Errorf("one event delivered twice gave %d events", len(world.Queue.On(variant.topic)))
			}
			body := map[string]any{"eventId": "e-bad", "orderId": "", "returnId": "", "paymentId": "", "sku": "", "quantity": 0}
			if err := deliver(service, params.Topic, message(test, "m-bad", "acme", "t-bad", body)); err != nil {
				test.Errorf("a poison event was not acknowledged: %v", err)
			}
			deadLetters(test, world, 1, "a poison event")
		}
	})
}

func collect(calls []memory.Call) []string {
	var found []string
	for _, call := range calls {
		found = append(found, call.TraceID)
	}
	return found
}
