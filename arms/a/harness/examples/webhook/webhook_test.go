package webhook

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
)

func TestWebhookDedupDLQReplayAndTenantIsolation(t *testing.T) {
	world := memory.NewWorld()
	svc := NewService(world.Dependencies())
	handler := svc.Consumers[Topic]

	// 1. Out-of-order, redelivered message, and resent event in a new message converge to seq=2 (Rules 10, 19).
	body2, _ := json.Marshal(PaymentEvent{EventID: "ev-2", OrderID: "o1", CustomerID: "ana", Status: "captured", Seq: 2})
	body2Resent, _ := json.Marshal(PaymentEvent{EventID: "ev-2", OrderID: "o1", CustomerID: "ana", Status: "refunded", Seq: 99})
	body1, _ := json.Marshal(PaymentEvent{EventID: "ev-1", OrderID: "o1", CustomerID: "ana", Status: "authorized", Seq: 1})
	msg2 := platform.Message{ID: "m2", Tenant: "acme", TraceID: "tr-2", Attempt: 1, Body: body2}
	msg2NewMessage := platform.Message{ID: "m2-new", Tenant: "acme", TraceID: "tr-2b", Attempt: 1, Body: body2Resent}
	msg1 := platform.Message{ID: "m1", Tenant: "acme", TraceID: "tr-1", Attempt: 1, Body: body1}

	for _, m := range []platform.Message{msg2, msg2, msg2NewMessage, msg1} {
		if err := handler(t.Context(), m); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	}

	// 2. Poison message goes to DLQ immediately and does not block subsequent events.
	bad := platform.Message{ID: "m-bad", Tenant: "acme", TraceID: "tr-bad", Attempt: 1, Body: []byte(`{not-json`)}
	if err := handler(t.Context(), bad); err != nil {
		t.Fatalf("poison message must return nil after DLQ, got %v", err)
	}
	if len(world.Queue.Dead) != 1 {
		t.Fatalf("expected 1 DLQ message, got %d", len(world.Queue.Dead))
	}

	// 3. Tenant acme (ana) sees captured order; tenant globex (carla) sees nothing.
	req := httptest.NewRequest(http.MethodGet, "/customers/ana/orders", nil)
	req.Header.Set("Authorization", "Bearer token-ana")
	rec := httptest.NewRecorder()
	svc.HTTP.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", rec.Code, rec.Body.String())
	}
	var res struct {
		Orders []OrderSummary `json:"orders"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || len(res.Orders) != 1 || res.Orders[0].Status != "captured" {
		t.Fatalf("unexpected view: %+v err=%v", res, err)
	}

	reqOther := httptest.NewRequest(http.MethodGet, "/customers/ana/orders", nil)
	reqOther.Header.Set("Authorization", "Bearer token-carla")
	recOther := httptest.NewRecorder()
	svc.HTTP.ServeHTTP(recOther, reqOther)
	if recOther.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant must be 404, got %d", recOther.Code)
	}
}
