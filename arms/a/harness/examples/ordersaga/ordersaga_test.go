package ordersaga

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/saga"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
)

const sampleOrderBody = `{"productId":"sku-1","quantity":2,"estimatedAmount":{"amount":3998,"currency":"EUR"},"address":{"line1":"10 Main","city":"Berlin","postalCode":"10115","country":"DE"}}`

func TestPlaceOrderHappyPathIdempotencyAndCrossTenant(t *testing.T) {
	world := memory.NewWorld()
	svc := NewService(world.Dependencies(), 5*time.Second)

	// 1. Concurrent identical Idempotency-Key -> 1 authorize, 1 reserve, 1 label, identical 201 bodies.
	var wg sync.WaitGroup
	bodies := make([]string, 5)
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodPost, "/orders", bytes.NewBufferString(sampleOrderBody))
			req.Header.Set("Authorization", "Bearer token-ana")
			req.Header.Set("Idempotency-Key", "order-key-1")
			req.Header.Set(platform.TraceHeader, "tr-ord-1")
			rec := httptest.NewRecorder()
			svc.HTTP.ServeHTTP(rec, req)
			if rec.Code != http.StatusCreated {
				t.Errorf("req %d expected 201, got %d %s", idx, rec.Code, rec.Body.String())
			}
			bodies[idx] = rec.Body.String()
		}(i)
	}
	wg.Wait()

	for i := 1; i < len(bodies); i++ {
		if bodies[i] != bodies[0] {
			t.Fatalf("concurrent replay mismatch: %s vs %s", bodies[0], bodies[i])
		}
	}
	if world.Inventory.Count("reserve", "") != 1 || world.Provider.Count("authorize", "") != 1 || world.Carrier.Count("label", "") != 1 {
		t.Fatalf("expected 1 reserve/authorize/label, got inv=%d pay=%d car=%d",
			world.Inventory.Count("reserve", ""), world.Provider.Count("authorize", ""), world.Carrier.Count("label", ""))
	}
	if len(world.Queue.On("orders.confirmed")) != 1 {
		t.Fatalf("expected 1 orders.confirmed outbox event, got %d", len(world.Queue.On("orders.confirmed")))
	}
	if world.Queue.On("orders.confirmed")[0].Tenant != "acme" || world.Queue.On("orders.confirmed")[0].TraceID != "tr-ord-1" {
		t.Fatalf("outbox missing tenant or trace: %+v", world.Queue.On("orders.confirmed")[0])
	}

	var created Order
	_ = json.Unmarshal([]byte(bodies[0]), &created)

	// 2. Same Idempotency-Key with different payload -> 422.
	diffBody := `{"productId":"sku-2","quantity":1,"estimatedAmount":{"amount":1999,"currency":"EUR"},"address":{"line1":"10 Main","city":"Berlin","postalCode":"10115","country":"DE"}}`
	reqDiff := httptest.NewRequest(http.MethodPost, "/orders", bytes.NewBufferString(diffBody))
	reqDiff.Header.Set("Authorization", "Bearer token-ana")
	reqDiff.Header.Set("Idempotency-Key", "order-key-1")
	recDiff := httptest.NewRecorder()
	svc.HTTP.ServeHTTP(recDiff, reqDiff)
	if recDiff.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on payload mismatch, got %d", recDiff.Code)
	}

	// 3. Cross-tenant GET -> 404 (never 403).
	reqOther := httptest.NewRequest(http.MethodGet, "/orders/"+created.ID, nil)
	reqOther.Header.Set("Authorization", "Bearer token-carla")
	recOther := httptest.NewRecorder()
	svc.HTTP.ServeHTTP(recOther, reqOther)
	if recOther.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant GET must be 404, got %d", recOther.Code)
	}
}

func TestPlaceOrderFailureCompensatesInReverseOrder(t *testing.T) {
	// Failure at shipment -> must Void payment and Release stock (no order saved, no outbox event).
	world := memory.NewWorld()
	world.Carrier.Always = platform.ErrUnavailable
	svc := NewService(world.Dependencies(), 5*time.Second)

	req := httptest.NewRequest(http.MethodPost, "/orders", bytes.NewBufferString(sampleOrderBody))
	req.Header.Set("Authorization", "Bearer token-ana")
	req.Header.Set(platform.TraceHeader, "tr-comp-1")
	rec := httptest.NewRecorder()
	svc.HTTP.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 on carrier failure, got %d %s", rec.Code, rec.Body.String())
	}
	if world.Provider.Count("void", "") != 1 || world.Inventory.Count("release", "") != 1 {
		t.Fatalf("expected void=1 release=1, got void=%d release=%d", world.Provider.Count("void", ""), world.Inventory.Count("release", ""))
	}
	if world.Store.Count("orders") != 0 || len(world.Queue.On("orders.confirmed")) != 0 {
		t.Fatalf("expected no confirmed order or outbox on failure")
	}

	// Failure at final DB write ("orders" table failing) -> must Cancel label, Void payment, Release stock!
	world2 := memory.NewWorld()
	world2.Store.FailWrites("orders", true)
	svc2 := NewService(world2.Dependencies(), 5*time.Second)

	req2 := httptest.NewRequest(http.MethodPost, "/orders", bytes.NewBufferString(sampleOrderBody))
	req2.Header.Set("Authorization", "Bearer token-ana")
	rec2 := httptest.NewRecorder()
	svc2.HTTP.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on orders store failure, got %d", rec2.Code)
	}
	if world2.Carrier.Count("cancel", "") != 1 || world2.Provider.Count("void", "") != 1 || world2.Inventory.Count("release", "") != 1 {
		t.Fatalf("expected cancel=1 void=1 release=1, got cancel=%d void=%d release=%d",
			world2.Carrier.Count("cancel", ""), world2.Provider.Count("void", ""), world2.Inventory.Count("release", ""))
	}
}

func TestPlaceOrderCrashRecoveryFinishesOrCompensatesOnRestart(t *testing.T) {
	world := memory.NewWorld()
	// Simulate crash after reserve + authorize committed, before shipment ran.
	crashed := saga.Record{
		ID:             "ord-crashed",
		RunnerName:     "place_order",
		Tenant:         "acme",
		TraceID:        "tr-crashed",
		Status:         saga.StatusRunning,
		Deadline:       world.Clock.Now().Add(5 * time.Second),
		CompletedOrder: []string{"price", "tax", "fraud", "reserve", "authorize"},
		CompletedSteps: map[string]bool{"price": true, "tax": true, "fraud": true, "reserve": true, "authorize": true},
		Data: map[string]json.RawMessage{
			"input":         json.RawMessage(sampleOrderBody),
			"ownerId":       json.RawMessage(`"ana"`),
			"price":         json.RawMessage(`{"amount":1999,"currency":"EUR"}`),
			"tax":           json.RawMessage(`{"amount":799,"currency":"EUR"}`),
			"total":         json.RawMessage(`{"amount":4797,"currency":"EUR"}`),
			"reservation":   json.RawMessage(`{"id":"res-1","sku":"sku-1","quantity":2}`),
			"authorization": json.RawMessage(`{"id":"auth-1","status":"authorized"}`),
		},
	}
	_ = world.Store.Transaction(t.Context(), func(rawTx platform.Tx) error {
		_, err := platform.Scoped(rawTx, "acme").Put("sagas", crashed.ID, crashed, platform.Absent)
		return err
	})

	svc := NewService(world.Dependencies(), 5*time.Second)
	if err := svc.Recover(t.Context()); err != nil {
		t.Fatalf("Recover failed: %v", err)
	}
	// Must NOT double-reserve or double-authorize; must finish shipment + confirm order!
	if world.Inventory.Count("reserve", "") != 0 || world.Provider.Count("authorize", "") != 0 {
		t.Fatalf("Recover re-ran already completed steps: reserve=%d authorize=%d",
			world.Inventory.Count("reserve", ""), world.Provider.Count("authorize", ""))
	}
	if world.Carrier.Count("label", "ord-crashed") != 1 {
		t.Fatalf("expected shipment label on recovery, got %d", world.Carrier.Count("label", "ord-crashed"))
	}
	if len(world.Queue.On("orders.confirmed")) != 1 || world.Queue.On("orders.confirmed")[0].TraceID != "tr-crashed" {
		t.Fatalf("expected orders.confirmed with tr-crashed, got %+v", world.Queue.On("orders.confirmed"))
	}

	// Second crashed saga whose deadline already expired -> Recover compensates in reverse order (Void -> Release)!
	expired := crashed
	expired.ID = "ord-expired"
	expired.TraceID = "tr-expired"
	expired.Deadline = world.Clock.Now().Add(-1 * time.Second)
	_ = world.Store.Transaction(t.Context(), func(rawTx platform.Tx) error {
		_, err := platform.Scoped(rawTx, "acme").Put("sagas", expired.ID, expired, platform.Absent)
		return err
	})
	if err := svc.Recover(t.Context()); err != nil {
		t.Fatalf("Recover on expired saga failed: %v", err)
	}
	if world.Provider.Count("void", "auth-1") != 1 || world.Inventory.Count("release", "res-1") != 1 {
		t.Fatalf("expected expired crashed saga to Void + Release, got void=%d release=%d",
			world.Provider.Count("void", "auth-1"), world.Inventory.Count("release", "res-1"))
	}
}
