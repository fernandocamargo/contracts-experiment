// Package webhook is a reference queue consumer + read-model query implementing Rules 1-6, 10, 18-23:
// - Consumes "payment.events" at-least-once with tenant-scoped dedup by sender event ID, poison & max-attempt DeadLetter
// - Projects ordered, replay-safe customer order views via kit/consumer.ApplyOrdered
// - Exposes GET /customers/{id}/orders with AuthN, AuthZ, tenant scoping, trace, and logging
package webhook

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/consumer"
	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/httpkit"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

const (
	Topic        = "payment.events"
	consumerName = "payment_webhook"
	queryEvent   = "customers.orders.list"
)

// PaymentEvent is the body of a payment.events queue message.
type PaymentEvent struct {
	EventID    string `json:"eventId"`
	OrderID    string `json:"orderId"`
	CustomerID string `json:"customerId"`
	Status     string `json:"status"`
	Seq        int64  `json:"seq"`
}

// OrderSummary is stored in the customer's read model.
type OrderSummary struct {
	OrderID string `json:"orderId"`
	Status  string `json:"status"`
}

var errPoison = errors.New("poison event")

// NewService wires the payment.events consumer and GET /customers/{id}/orders endpoint.
func NewService(deps platform.Dependencies) platform.Service {
	consume := func(ctx context.Context, msg platform.Message) error {
		var evt PaymentEvent
		if err := json.Unmarshal(msg.Body, &evt); err != nil {
			return consumer.DeadLetter(ctx, deps, consumerName, msg, "malformed json")
		}
		if evt.EventID == "" || evt.OrderID == "" || evt.CustomerID == "" || evt.Status == "" || evt.Seq < 1 {
			return consumer.DeadLetter(ctx, deps, consumerName, msg, "invalid event")
		}
		return consumer.ProcessOnce(
			ctx,
			deps,
			consumerName,
			msg,
			evt.EventID,
			3,
			func(err error) bool { return errors.Is(err, errPoison) },
			func(_ context.Context, tx platform.Tx) error {
				_, err := consumer.ApplyOrdered(tx, "customer_orders", evt.CustomerID+"/"+evt.OrderID, evt.Seq, func(_ json.RawMessage) (any, error) {
					return OrderSummary{OrderID: evt.OrderID, Status: evt.Status}, nil
				})
				return err
			},
		)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /customers/{id}/orders", func(w http.ResponseWriter, r *http.Request) {
		ctx := httpkit.EnsureTrace(w, r, deps.Clock)
		caller, ok := httpkit.RequireAuth(ctx, w, r, deps.Tokens, deps.Logger, queryEvent)
		if !ok {
			return
		}
		if !httpkit.RequireRole(ctx, w, caller, deps.Logger, queryEvent, "customer", "support") {
			return
		}

		customerID := r.PathValue("id")
		if !caller.Has("support") && caller.UserID != customerID {
			status := httpkit.WriteError(w, platform.ErrNotFound)
			httpkit.LogOutcome(ctx, deps.Logger, queryEvent, caller.Tenant, status, nil)
			return
		}

		var items []OrderSummary
		err := deps.Store.Transaction(ctx, func(rawTx platform.Tx) error {
			tx := platform.Scoped(rawTx, caller.Tenant)
			var scanErr error
			items, scanErr = consumer.ScanOrdered[OrderSummary](tx, "customer_orders", customerID+"/")
			return scanErr
		})
		if err != nil {
			status := httpkit.WriteError(w, err)
			httpkit.LogOutcome(ctx, deps.Logger, queryEvent, caller.Tenant, status, nil)
			return
		}
		platform.WriteJSON(w, http.StatusOK, map[string]any{"orders": items})
		httpkit.LogOutcome(ctx, deps.Logger, queryEvent, caller.Tenant, http.StatusOK, nil)
	})

	return platform.Service{
		HTTP:      mux,
		Consumers: map[string]platform.Handler{Topic: consume},
	}
}
