// Package capture is a reference HTTP endpoint implementing Rules 1-6, 9, 11-14, and 20-23:
// POST /payments/{id}/capture with AuthN/AuthZ, tenant isolation (404 across tenants),
// Idempotency-Key (concurrent dedup + 422 payload mismatch), timeout/retry/breaker,
// atomic Store.Transaction + tx.Publish outbox, X-Trace-Id, safe errors, and one log line.
package capture

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/httpkit"
	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/idempotency"
	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/resilience"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

const eventName = "payments.capture"

// Payment is the stored payment record.
type Payment struct {
	ID       string         `json:"id"`
	OwnerID  string         `json:"ownerId"`
	Amount   platform.Money `json:"amount"`
	Captured bool           `json:"captured"`
}

// Request is the HTTP body for POST /payments/{id}/capture.
type Request struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

// Response is the JSON body returned on 200 OK.
type Response struct {
	PaymentID string `json:"paymentId"`
	ReceiptID string `json:"receiptId"`
	Status    string `json:"status"`
}

// NewService wires POST /payments/{id}/capture into a platform.Service.
func NewService(deps platform.Dependencies) platform.Service {
	breaker := resilience.NewBreaker(deps.Clock, 3, 30*time.Second)
	retry := resilience.NewRetry(deps.Clock, breaker, 3)

	mux := http.NewServeMux()
	mux.HandleFunc("POST /payments/{id}/capture", func(w http.ResponseWriter, r *http.Request) {
		ctx := httpkit.EnsureTrace(w, r, deps.Clock)

		caller, ok := httpkit.RequireAuth(ctx, w, r, deps.Tokens, deps.Logger, eventName)
		if !ok {
			return
		}
		if !httpkit.RequireRole(ctx, w, caller, deps.Logger, eventName, "customer", "support") {
			return
		}

		paymentID := r.PathValue("id")
		// Rule 9: accept Idempotency-Key (if empty, idempotency.Run runs once without storing a key).
		key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))

		var req Request
		raw, err := httpkit.ReadJSON(r, &req)
		if err != nil {
			status := httpkit.WriteError(w, err)
			httpkit.LogOutcome(ctx, deps.Logger, eventName, caller.Tenant, status, nil)
			return
		}
		if req.Amount <= 0 {
			status := httpkit.WriteError(w, platform.FieldError{Field: "amount", Message: "must be positive"})
			httpkit.LogOutcome(ctx, deps.Logger, eventName, caller.Tenant, status, nil)
			return
		}
		if len(req.Currency) != 3 {
			status := httpkit.WriteError(w, platform.FieldError{Field: "currency", Message: "must be a 3-letter code"})
			httpkit.LogOutcome(ctx, deps.Logger, eventName, caller.Tenant, status, nil)
			return
		}

		bodyHash := idempotency.HashBody(raw)
		status, body, _, err := idempotency.Run(ctx, deps.Store, caller.Tenant, "capture:"+paymentID, key, bodyHash, func(tx platform.Tx) (int, any, error) {
			if err := tx.Lock("payments", paymentID); err != nil {
				return 0, nil, err
			}
			var pay Payment
			version, err := tx.Get("payments", paymentID, &pay)
			if err != nil {
				return 0, nil, err
			}
			if !caller.Has("support") && pay.OwnerID != caller.UserID {
				return 0, nil, platform.ErrNotFound
			}
			if req.Amount != pay.Amount.Amount || req.Currency != pay.Amount.Currency {
				return 0, nil, platform.FieldError{Field: "amount", Message: "must match authorized payment"}
			}

			var receipt platform.Receipt
			err = retry.Do(ctx, func(callCtx context.Context) error {
				var callErr error
				receipt, callErr = deps.Provider.Capture(callCtx, paymentID, pay.Amount)
				return callErr
			})
			if err != nil {
				return 0, nil, err
			}

			pay.Captured = true
			if _, err := tx.Put("payments", paymentID, pay, version); err != nil {
				return 0, nil, err
			}
			payload, _ := json.Marshal(Response{
				PaymentID: paymentID,
				ReceiptID: receipt.ID,
				Status:    receipt.Status,
			})
			tx.Publish("payments.captured", platform.Message{
				ID:      "cap-" + paymentID + "-" + key,
				Body:    payload,
				TraceID: platform.TraceID(ctx),
			})
			return http.StatusOK, Response{
				PaymentID: paymentID,
				ReceiptID: receipt.ID,
				Status:    receipt.Status,
			}, nil
		})
		if err != nil {
			code := httpkit.WriteError(w, err)
			httpkit.LogOutcome(ctx, deps.Logger, eventName, caller.Tenant, code, nil)
			return
		}

		httpkit.WriteRawJSON(w, status, body)
		httpkit.LogOutcome(ctx, deps.Logger, eventName, caller.Tenant, status, map[string]any{"paymentId": paymentID})
	})

	return platform.Service{HTTP: mux}
}
