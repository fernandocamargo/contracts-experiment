// Package patterns demonstrates the remaining checkout concerns:
// - Optimistic concurrency via If-Match -> 412 (Rule 7)
// - Pessimistic row locking via tx.Lock before tx.Get (Rule 8)
// - Graceful degradation for optional vs required downstream services (Rule 15)
// - Per-(tenant, apiKey) rate limiting with 429 + Retry-After (Rule 16)
// - Bounded background backpressure pool with 503 + clean Service.Stop (Rule 17)
package patterns

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/backpressure"
	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/httpkit"
	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/ratelimit"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

// Order is used for optimistic concurrency updates.
type Order struct {
	ID      string           `json:"id"`
	Address platform.Address `json:"address"`
}

// SeatInventory is used for pessimistic seat holds.
type SeatInventory struct {
	Free int `json:"free"`
}

type importJob struct {
	ctx    context.Context
	tenant string
	sku    string
}

// NewService wires four focused reference endpoints demonstrating Rules 7, 8, 15, 16, and 17.
func NewService(deps platform.Dependencies, rateLimit int, importCap int) platform.Service {
	limiter := ratelimit.New(deps.Clock, rateLimit, time.Minute)
	pool := backpressure.New[importJob](importCap, 2, func(job importJob) {
		_ = deps.Store.Transaction(job.ctx, func(rawTx platform.Tx) error {
			tx := platform.Scoped(rawTx, job.tenant)
			_, err := tx.Put("imports", job.sku, map[string]string{"status": "done"}, platform.Any)
			return err
		})
	})

	mux := http.NewServeMux()

	// Rule 7: Optimistic concurrency (PATCH /orders/{id}/shipping-address with If-Match -> 412 on conflict).
	mux.HandleFunc("PATCH /orders/{id}/shipping-address", func(w http.ResponseWriter, r *http.Request) {
		ctx := httpkit.EnsureTrace(w, r, deps.Clock)
		caller, ok := httpkit.RequireAuth(ctx, w, r, deps.Tokens, deps.Logger, "orders.address")
		if !ok {
			return
		}
		expected, err := httpkit.ParseIfMatch(r)
		if err != nil {
			status := httpkit.WriteError(w, err)
			httpkit.LogOutcome(ctx, deps.Logger, "orders.address", caller.Tenant, status, nil)
			return
		}
		var addr platform.Address
		if _, err := httpkit.ReadJSON(r, &addr); err != nil {
			status := httpkit.WriteError(w, err)
			httpkit.LogOutcome(ctx, deps.Logger, "orders.address", caller.Tenant, status, nil)
			return
		}
		orderID := r.PathValue("id")
		var nextVersion int64
		err = deps.Store.Transaction(ctx, func(rawTx platform.Tx) error {
			tx := platform.Scoped(rawTx, caller.Tenant)
			var order Order
			if _, err := tx.Get("orders", orderID, &order); err != nil {
				return err
			}
			order.Address = addr
			v, err := tx.Put("orders", orderID, order, expected)
			if err != nil {
				return err
			}
			nextVersion = v
			return nil
		})
		if err != nil {
			status := httpkit.WriteError(w, err)
			httpkit.LogOutcome(ctx, deps.Logger, "orders.address", caller.Tenant, status, nil)
			return
		}
		w.Header().Set("ETag", `"`+strconv.FormatInt(nextVersion, 10)+`"`)
		platform.WriteJSON(w, http.StatusOK, map[string]any{"id": orderID, "version": nextVersion})
		httpkit.LogOutcome(ctx, deps.Logger, "orders.address", caller.Tenant, http.StatusOK, nil)
	})

	// Rule 8: Pessimistic locking (POST /events/{id}/seats/hold — lock before reading).
	mux.HandleFunc("POST /events/{id}/seats/hold", func(w http.ResponseWriter, r *http.Request) {
		ctx := httpkit.EnsureTrace(w, r, deps.Clock)
		caller, ok := httpkit.RequireAuth(ctx, w, r, deps.Tokens, deps.Logger, "seats.hold")
		if !ok {
			return
		}
		eventID := r.PathValue("id")
		soldOut := false
		err := deps.Store.Transaction(ctx, func(rawTx platform.Tx) error {
			tx := platform.Scoped(rawTx, caller.Tenant)
			if err := tx.Lock("seats", eventID); err != nil {
				return err
			}
			var inv SeatInventory
			version, err := tx.Get("seats", eventID, &inv)
			if err != nil {
				return err
			}
			if inv.Free <= 0 {
				soldOut = true
				return nil
			}
			inv.Free--
			_, err = tx.Put("seats", eventID, inv, version)
			return err
		})
		if err != nil {
			status := httpkit.WriteError(w, err)
			httpkit.LogOutcome(ctx, deps.Logger, "seats.hold", caller.Tenant, status, nil)
			return
		}
		if soldOut {
			platform.WriteError(w, http.StatusConflict, "sold out")
			httpkit.LogOutcome(ctx, deps.Logger, "seats.hold", caller.Tenant, http.StatusConflict, nil)
			return
		}
		platform.WriteJSON(w, http.StatusCreated, map[string]string{"eventId": eventID, "status": "held"})
		httpkit.LogOutcome(ctx, deps.Logger, "seats.hold", caller.Tenant, http.StatusCreated, nil)
	})

	// Rule 15: Graceful degradation (Price required -> 503; Recommendations optional -> 200 with degraded=true).
	mux.HandleFunc("GET /products/{id}", func(w http.ResponseWriter, r *http.Request) {
		ctx := httpkit.EnsureTrace(w, r, deps.Clock)
		caller, ok := httpkit.RequireAuth(ctx, w, r, deps.Tokens, deps.Logger, "products.get")
		if !ok {
			return
		}
		productID := r.PathValue("id")
		priceCtx, cancelPrice := context.WithTimeout(ctx, 2*time.Second)
		price, err := deps.Catalogue.Price(priceCtx, productID)
		cancelPrice()
		if err != nil {
			status := httpkit.WriteError(w, err)
			httpkit.LogOutcome(ctx, deps.Logger, "products.get", caller.Tenant, status, nil)
			return
		}
		recCtx, cancelRec := context.WithTimeout(ctx, 500*time.Millisecond)
		recs, recErr := deps.Catalogue.Recommendations(recCtx, productID)
		cancelRec()
		degraded := recErr != nil
		if degraded {
			recs = []string{}
		}
		platform.WriteJSON(w, http.StatusOK, map[string]any{
			"id":              productID,
			"price":           price,
			"recommendations": recs,
			"degraded":        degraded,
		})
		httpkit.LogOutcome(ctx, deps.Logger, "products.get", caller.Tenant, http.StatusOK, map[string]any{"degraded": degraded})
	})

	// Rules 16 & 17: Partner rate limiting (429 + Retry-After) + bounded backpressure pool (503).
	mux.HandleFunc("POST /partner/imports", func(w http.ResponseWriter, r *http.Request) {
		ctx := httpkit.EnsureTrace(w, r, deps.Clock)
		caller, ok := httpkit.RequireAuth(ctx, w, r, deps.Tokens, deps.Logger, "partner.imports")
		if !ok {
			return
		}
		if !httpkit.RequireRole(ctx, w, caller, deps.Logger, "partner.imports", "partner") {
			return
		}
		if allowed, retryAfter := limiter.AllowCaller(caller); !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			platform.WriteError(w, http.StatusTooManyRequests, "rate limit exceeded")
			httpkit.LogOutcome(ctx, deps.Logger, "partner.imports", caller.Tenant, http.StatusTooManyRequests, nil)
			return
		}
		var req struct {
			SKU string `json:"sku"`
		}
		if _, err := httpkit.ReadJSON(r, &req); err != nil || req.SKU == "" {
			if err == nil {
				err = platform.FieldError{Field: "sku", Message: "required"}
			}
			status := httpkit.WriteError(w, err)
			httpkit.LogOutcome(ctx, deps.Logger, "partner.imports", caller.Tenant, status, nil)
			return
		}
		jobCtx := platform.WithTrace(context.Background(), platform.TraceID(ctx))
		if err := pool.Submit(importJob{ctx: jobCtx, tenant: caller.Tenant, sku: req.SKU}); err != nil {
			status := httpkit.WriteError(w, err)
			httpkit.LogOutcome(ctx, deps.Logger, "partner.imports", caller.Tenant, status, nil)
			return
		}
		platform.WriteJSON(w, http.StatusAccepted, map[string]string{"sku": req.SKU, "status": "queued"})
		httpkit.LogOutcome(ctx, deps.Logger, "partner.imports", caller.Tenant, http.StatusAccepted, nil)
	})

	return platform.Service{
		HTTP: mux,
		Stop: pool.Stop,
	}
}
