package patterns

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
)

func TestOptimisticPessimisticDegradationAndRateLimit(t *testing.T) {
	world := memory.NewWorld()
	_ = world.Store.Transaction(t.Context(), func(tx platform.Tx) error {
		scoped := platform.Scoped(tx, "acme")
		if _, err := scoped.Put("orders", "o1", Order{ID: "o1"}, platform.Absent); err != nil {
			return err
		}
		_, err := scoped.Put("seats", "e1", SeatInventory{Free: 50}, platform.Absent)
		return err
	})

	svc := NewService(world.Dependencies(), 2, 10)
	defer svc.Stop()

	// 1. Optimistic concurrency: stale If-Match -> 412; valid If-Match -> 200.
	body := []byte(`{"line1":"Main 1","city":"Berlin","postalCode":"10115","country":"DE"}`)
	reqStale := httptest.NewRequest(http.MethodPatch, "/orders/o1/shipping-address", bytes.NewReader(body))
	reqStale.Header.Set("Authorization", "Bearer token-ana")
	reqStale.Header.Set("If-Match", "99")
	recStale := httptest.NewRecorder()
	svc.HTTP.ServeHTTP(recStale, reqStale)
	if recStale.Code != http.StatusPreconditionFailed {
		t.Fatalf("expected 412, got %d", recStale.Code)
	}

	// 2. Pessimistic locking: 200 concurrent buyers for 50 seats -> exactly 50 holds.
	var held atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodPost, "/events/e1/seats/hold", nil)
			req.Header.Set("Authorization", "Bearer token-ana")
			rec := httptest.NewRecorder()
			svc.HTTP.ServeHTTP(rec, req)
			if rec.Code == http.StatusCreated {
				held.Add(1)
			}
		}()
	}
	wg.Wait()
	if held.Load() != 50 {
		t.Fatalf("expected exactly 50 holds, got %d", held.Load())
	}

	// 3. Graceful degradation: recommendations down -> 200 degraded; price down -> 503.
	world.Catalogue.Suggested.Always = platform.ErrUnavailable
	reqProd := httptest.NewRequest(http.MethodGet, "/products/p1", nil)
	reqProd.Header.Set("Authorization", "Bearer token-ana")
	recProd := httptest.NewRecorder()
	svc.HTTP.ServeHTTP(recProd, reqProd)
	if recProd.Code != http.StatusOK {
		t.Fatalf("expected 200 degraded, got %d", recProd.Code)
	}
	var prod map[string]any
	_ = json.Unmarshal(recProd.Body.Bytes(), &prod)
	if prod["degraded"] != true {
		t.Fatalf("expected degraded=true, got %+v", prod)
	}

	world.Catalogue.Prices.Always = platform.ErrUnavailable
	recDown := httptest.NewRecorder()
	svc.HTTP.ServeHTTP(recDown, reqProd)
	if recDown.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when price down, got %d", recDown.Code)
	}

	// 4. Rate limit: 3rd partner request returns 429 with Retry-After.
	for i := 0; i < 3; i++ {
		req := httptest.NewRequest(http.MethodPost, "/partner/imports", bytes.NewReader([]byte(`{"sku":"s1"}`)))
		req.Header.Set("Authorization", "Bearer key-partner-1")
		rec := httptest.NewRecorder()
		svc.HTTP.ServeHTTP(rec, req)
		if i < 2 && rec.Code != http.StatusAccepted {
			t.Fatalf("req %d expected 202, got %d", i, rec.Code)
		}
		if i == 2 && (rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "") {
			t.Fatalf("req 3 expected 429 + Retry-After, got %d %q", rec.Code, rec.Header().Get("Retry-After"))
		}
	}
}
