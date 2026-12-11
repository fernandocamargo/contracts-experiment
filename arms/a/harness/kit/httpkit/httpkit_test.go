package httpkit

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
)

func TestEnsureTracePreservesOrGenerates(t *testing.T) {
	clock := memory.NewClock()

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set(platform.TraceHeader, "tr-incoming")
	rec := httptest.NewRecorder()
	ctx := EnsureTrace(rec, req, clock)
	if platform.TraceID(ctx) != "tr-incoming" || rec.Header().Get(platform.TraceHeader) != "tr-incoming" {
		t.Fatalf("expected incoming trace, got ctx=%q header=%q", platform.TraceID(ctx), rec.Header().Get(platform.TraceHeader))
	}

	req2 := httptest.NewRequest(http.MethodGet, "/test", nil)
	rec2 := httptest.NewRecorder()
	ctx2 := EnsureTrace(rec2, req2, clock)
	if platform.TraceID(ctx2) == "" || rec2.Header().Get(platform.TraceHeader) != platform.TraceID(ctx2) {
		t.Fatalf("expected generated trace, got %q", platform.TraceID(ctx2))
	}
}

func TestAuthAndRoles(t *testing.T) {
	world := memory.NewWorld()
	req := httptest.NewRequest(http.MethodPost, "/orders", nil)
	rec := httptest.NewRecorder()
	ctx := EnsureTrace(rec, req, world.Clock)

	if _, ok := RequireAuth(ctx, rec, req, world.Tokens, world.Logger, "orders.create"); ok {
		t.Fatal("expected unauthenticated request to fail")
	}
	if rec.Code != http.StatusUnauthorized || len(world.Logger.Lines) != 1 {
		t.Fatalf("got code=%d logs=%d", rec.Code, len(world.Logger.Lines))
	}

	req2 := httptest.NewRequest(http.MethodPost, "/orders", nil)
	req2.Header.Set("Authorization", "Bearer token-ana")
	rec2 := httptest.NewRecorder()
	ctx2 := EnsureTrace(rec2, req2, world.Clock)
	caller, ok := RequireAuth(ctx2, rec2, req2, world.Tokens, world.Logger, "orders.create")
	if !ok || caller.Tenant != "acme" {
		t.Fatalf("expected ana/acme, got %+v ok=%v", caller, ok)
	}
	if RequireRole(ctx2, rec2, caller, world.Logger, "orders.create", "admin") {
		t.Fatal("expected customer to fail admin role check")
	}
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", rec2.Code)
	}
}

func TestWriteErrorNeverLeaksInternalMessage(t *testing.T) {
	rec := httptest.NewRecorder()
	status := WriteError(rec, errors.New("db password=supersecret stack trace"))
	if status != http.StatusInternalServerError || rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", status)
	}
	if strings.Contains(rec.Body.String(), "supersecret") {
		t.Fatalf("leaked internal error: %s", rec.Body.String())
	}

	rec400 := httptest.NewRecorder()
	status400 := WriteError(rec400, platform.FieldError{Field: "weightKg", Message: "must be <= 20"})
	if status400 != http.StatusBadRequest || !strings.Contains(rec400.Body.String(), "weightKg") {
		t.Fatalf("expected 400 naming weightKg, got %d %s", status400, rec400.Body.String())
	}

	rec503 := httptest.NewRecorder()
	if st := WriteError(rec503, context.DeadlineExceeded); st != http.StatusServiceUnavailable {
		t.Fatalf("expected context.DeadlineExceeded -> 503, got %d", st)
	}

	recRaw := httptest.NewRecorder()
	WriteRawJSON(recRaw, http.StatusCreated, json.RawMessage(`{"ok":true}`))
	if recRaw.Code != http.StatusCreated || recRaw.Body.String() != `{"ok":true}` {
		t.Fatalf("WriteRawJSON got %d %s", recRaw.Code, recRaw.Body.String())
	}
}

func TestParseIfMatch(t *testing.T) {
	req := httptest.NewRequest(http.MethodPatch, "/orders/1", nil)
	req.Header.Set("If-Match", `W/"42"`)
	v, err := ParseIfMatch(req)
	if err != nil || v != 42 {
		t.Fatalf("got v=%d err=%v", v, err)
	}

	reqZero := httptest.NewRequest(http.MethodPatch, "/orders/1", nil)
	reqZero.Header.Set("If-Match", `"0"`)
	if v0, err := ParseIfMatch(reqZero); err != nil || v0 != 0 {
		t.Fatalf("expected version 0 to parse cleanly for 412 conflict check, got v=%d err=%v", v0, err)
	}

	reqBad := httptest.NewRequest(http.MethodPatch, "/orders/1", nil)
	if _, err := ParseIfMatch(reqBad); err == nil {
		t.Fatal("expected error for missing If-Match")
	}
}

func TestLogOutcomeStripsForbiddenKeys(t *testing.T) {
	world := memory.NewWorld()
	ctx := platform.WithTrace(t.Context(), "tr-1")
	LogOutcome(ctx, world.Logger, "pay", "acme", 200, map[string]any{
		"token":      "Bearer secret",
		"cardNumber": "4111",
		"orderId":    "o1",
	})
	if len(world.Logger.Lines) != 1 {
		t.Fatalf("expected 1 line, got %d", len(world.Logger.Lines))
	}
	fields := world.Logger.Lines[0].Fields
	if _, leaked := fields["token"]; leaked {
		t.Fatal("token leaked into log")
	}
	if _, leaked := fields["cardNumber"]; leaked {
		t.Fatal("cardNumber leaked into log")
	}
	if fields["orderId"] != "o1" || fields["tenant"] != "acme" {
		t.Fatalf("unexpected fields: %+v", fields)
	}
}
