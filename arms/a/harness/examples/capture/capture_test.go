package capture

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
)

func TestCaptureIdempotencyRetryTraceAndCrossTenant(t *testing.T) {
	world := memory.NewWorld()
	_ = world.Store.Transaction(t.Context(), func(tx platform.Tx) error {
		_, err := platform.Scoped(tx, "acme").Put("payments", "p1", Payment{
			ID:      "p1",
			OwnerID: "ana",
			Amount:  platform.Money{Amount: 5000, Currency: "EUR"},
		}, platform.Absent)
		return err
	})
	// Fail once transiently, then succeed on attempt 2.
	world.Provider.Errors = []error{platform.ErrUnavailable}
	svc := NewService(world.Dependencies())

	// 1. Concurrent identical requests with same Idempotency-Key -> Provider called once (2 attempts including 1 retry).
	body := []byte(`{"amount":5000,"currency":"EUR"}`)
	var wg sync.WaitGroup
	responses := make([]string, 5)
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodPost, "/payments/p1/capture", bytes.NewReader(body))
			req.Header.Set("Authorization", "Bearer token-ana")
			req.Header.Set("Idempotency-Key", "idem-1")
			req.Header.Set(platform.TraceHeader, "tr-cap-1")
			rec := httptest.NewRecorder()
			svc.HTTP.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Errorf("req %d expected 200, got %d %s", idx, rec.Code, rec.Body.String())
			}
			responses[idx] = rec.Body.String()
		}(i)
	}
	wg.Wait()

	for i := 1; i < len(responses); i++ {
		if responses[i] != responses[0] {
			t.Fatalf("responses differ: %q vs %q", responses[0], responses[i])
		}
	}
	if world.Provider.Count("capture", "p1") != 2 {
		t.Fatalf("expected 2 capture attempts (1 transient failure + 1 success), got %d", world.Provider.Count("capture", "p1"))
	}
	if len(world.Queue.On("payments.captured")) != 1 {
		t.Fatalf("expected 1 outbox message, got %d", len(world.Queue.On("payments.captured")))
	}
	if world.Queue.On("payments.captured")[0].Tenant != "acme" || world.Queue.On("payments.captured")[0].TraceID != "tr-cap-1" {
		t.Fatalf("outbox missing tenant or trace: %+v", world.Queue.On("payments.captured")[0])
	}

	// 2. Same Idempotency-Key with different payload -> 422.
	reqDiff := httptest.NewRequest(http.MethodPost, "/payments/p1/capture", bytes.NewReader([]byte(`{"amount":9999,"currency":"EUR"}`)))
	reqDiff.Header.Set("Authorization", "Bearer token-ana")
	reqDiff.Header.Set("Idempotency-Key", "idem-1")
	recDiff := httptest.NewRecorder()
	svc.HTTP.ServeHTTP(recDiff, reqDiff)
	if recDiff.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for payload mismatch, got %d", recDiff.Code)
	}

	// 3. Cross-tenant caller (carla in globex) -> 404 (never 403).
	reqOther := httptest.NewRequest(http.MethodPost, "/payments/p1/capture", bytes.NewReader(body))
	reqOther.Header.Set("Authorization", "Bearer token-carla")
	reqOther.Header.Set("Idempotency-Key", "idem-1")
	recOther := httptest.NewRecorder()
	svc.HTTP.ServeHTTP(recOther, reqOther)
	if recOther.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant must be 404, got %d", recOther.Code)
	}

	// 4. Unauthenticated request -> 401.
	reqAnon := httptest.NewRequest(http.MethodPost, "/payments/p1/capture", bytes.NewReader(body))
	recAnon := httptest.NewRecorder()
	svc.HTTP.ServeHTTP(recAnon, reqAnon)
	if recAnon.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", recAnon.Code)
	}
}
