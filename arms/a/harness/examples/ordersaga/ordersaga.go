// Package ordersaga is a reference feature implementing the 15th concern (Rules 24–28) alongside
// Rules 1–6, 9, 11–14, and 20–23:
//   - POST /orders runs a durable DAG saga:
//       [price, tax, fraud] (parallel) -> reserve (Undo: Release) -> authorize (Undo: Void)
//       -> shipment (Undo: Cancel) -> confirm (store order + outbox "orders.confirmed")
//   - One deadline budget covers the entire saga; compensation runs in reverse order once per step
//   - Service.Recover finishes or compensates crashed sagas on restart without double charging
//   - GET /orders/{id} enforces tenant scoping (404 cross-tenant)
package ordersaga

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/httpkit"
	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/idempotency"
	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/resilience"
	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/saga"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

const (
	placeEvent = "orders.place"
	getEvent   = "orders.get"
	maxFraud   = 80
)

// PlaceRequest is the JSON request body for POST /orders.
type PlaceRequest struct {
	ProductID       string           `json:"productId"`
	Quantity        int              `json:"quantity"`
	EstimatedAmount platform.Money   `json:"estimatedAmount"`
	Address         platform.Address `json:"address"`
}

// Order is the confirmed order stored in the "orders" table and returned on 201 / 200.
type Order struct {
	ID              string         `json:"id"`
	OwnerID         string         `json:"ownerId"`
	ProductID       string         `json:"productId"`
	Quantity        int            `json:"quantity"`
	Total           platform.Money `json:"total"`
	ReservationID   string         `json:"reservationId"`
	AuthorizationID string         `json:"authorizationId"`
	LabelID         string         `json:"labelId"`
	Status          string         `json:"status"`
}

var orderSeq atomic.Uint64

// NewService wires POST /orders, GET /orders/{id}, and Service.Recover into a platform.Service.
func NewService(deps platform.Dependencies, sagaBudget time.Duration) platform.Service {
	if sagaBudget <= 0 {
		sagaBudget = 10 * time.Second
	}

	// Construct circuit breakers once at wiring time, never inside HandleFunc (Rule 14).
	catBreaker := resilience.NewBreaker(deps.Clock, 3, 30*time.Second)
	fraudBreaker := resilience.NewBreaker(deps.Clock, 3, 30*time.Second)
	invBreaker := resilience.NewBreaker(deps.Clock, 3, 30*time.Second)
	payBreaker := resilience.NewBreaker(deps.Clock, 3, 30*time.Second)
	carBreaker := resilience.NewBreaker(deps.Clock, 3, 30*time.Second)

	steps := []saga.Step{
		// Independent roots (After: nil) run in parallel (Rule 25).
		{
			Name: "price",
			Do: func(ctx context.Context, st *saga.State) error {
				var input PlaceRequest
				if err := st.Get("input", &input); err != nil {
					return err
				}
				var price platform.Money
				err := saga.Retry(ctx, deps.Clock, catBreaker, 3, func(callCtx context.Context) error {
					var cErr error
					price, cErr = deps.Catalogue.Price(callCtx, input.ProductID)
					return cErr
				})
				if err != nil {
					return err
				}
				return st.Set("price", price)
			},
		},
		{
			Name: "tax",
			Do: func(ctx context.Context, st *saga.State) error {
				var input PlaceRequest
				if err := st.Get("input", &input); err != nil {
					return err
				}
				var tax platform.Money
				err := saga.Retry(ctx, deps.Clock, catBreaker, 3, func(callCtx context.Context) error {
					var cErr error
					tax, cErr = deps.Catalogue.Tax(callCtx, input.Address.Country, input.EstimatedAmount)
					return cErr
				})
				if err != nil {
					return err
				}
				return st.Set("tax", tax)
			},
		},
		{
			Name: "fraud",
			Do: func(ctx context.Context, st *saga.State) error {
				var input PlaceRequest
				if err := st.Get("input", &input); err != nil {
					return err
				}
				var score int
				err := saga.Retry(ctx, deps.Clock, fraudBreaker, 3, func(callCtx context.Context) error {
					var cErr error
					score, cErr = deps.Fraud.Score(callCtx, st.SagaID(), input.EstimatedAmount)
					return cErr
				})
				if err != nil {
					return err
				}
				if score >= maxFraud {
					return platform.ErrRejected
				}
				return st.Set("fraudScore", score)
			},
		},
		// Sequential mutating steps — every step has an Undo run in reverse order on failure (Rule 24).
		{
			Name:  "reserve",
			After: []string{"price", "tax", "fraud"},
			Do: func(ctx context.Context, st *saga.State) error {
				var input PlaceRequest
				if err := st.Get("input", &input); err != nil {
					return err
				}
				var res platform.Reservation
				err := saga.Retry(ctx, deps.Clock, invBreaker, 3, func(callCtx context.Context) error {
					var cErr error
					res, cErr = deps.Inventory.Reserve(callCtx, st.SagaID(), input.ProductID, input.Quantity)
					return cErr
				})
				if err != nil {
					return err
				}
				return st.Set("reservation", res)
			},
			Undo: func(ctx context.Context, st *saga.State) error {
				var res platform.Reservation
				if err := st.Get("reservation", &res); err != nil {
					return nil
				}
				return deps.Inventory.Release(ctx, res.ID)
			},
		},
		{
			Name:  "authorize",
			After: []string{"reserve"},
			Do: func(ctx context.Context, st *saga.State) error {
				var input PlaceRequest
				var price, tax platform.Money
				if err := st.Get("input", &input); err != nil {
					return err
				}
				if err := st.Get("price", &price); err != nil {
					return err
				}
				if err := st.Get("tax", &tax); err != nil {
					return err
				}
				total := platform.Money{
					Amount:   price.Amount*int64(input.Quantity) + tax.Amount,
					Currency: price.Currency,
				}
				var rcpt platform.Receipt
				err := saga.Retry(ctx, deps.Clock, payBreaker, 3, func(callCtx context.Context) error {
					var cErr error
					rcpt, cErr = deps.Provider.Authorize(callCtx, st.SagaID(), total)
					return cErr
				})
				if err != nil {
					return err
				}
				if err := st.Set("total", total); err != nil {
					return err
				}
				return st.Set("authorization", rcpt)
			},
			Undo: func(ctx context.Context, st *saga.State) error {
				var rcpt platform.Receipt
				if err := st.Get("authorization", &rcpt); err != nil {
					return nil
				}
				return deps.Provider.Void(ctx, rcpt.ID)
			},
		},
		{
			Name:  "shipment",
			After: []string{"authorize"},
			Do: func(ctx context.Context, st *saga.State) error {
				var input PlaceRequest
				if err := st.Get("input", &input); err != nil {
					return err
				}
				var lbl platform.Label
				err := saga.Retry(ctx, deps.Clock, carBreaker, 3, func(callCtx context.Context) error {
					var cErr error
					lbl, cErr = deps.Carrier.Label(callCtx, st.SagaID(), input.Address)
					return cErr
				})
				if err != nil {
					return err
				}
				return st.Set("label", lbl)
			},
			Undo: func(ctx context.Context, st *saga.State) error {
				var lbl platform.Label
				if err := st.Get("label", &lbl); err != nil {
					return nil
				}
				return deps.Carrier.Cancel(ctx, lbl.ID)
			},
		},
	}

	runner, err := saga.NewRunner(deps, saga.Config{
		Name:         "place_order",
		Budget:       sagaBudget,
		ResultStatus: http.StatusCreated,
		BuildResult: func(tx platform.Tx, st *saga.State) (int, any, error) {
			var input PlaceRequest
			var ownerID string
			var total platform.Money
			var res platform.Reservation
			var auth platform.Receipt
			var lbl platform.Label
			if err := st.Get("input", &input); err != nil {
				return 0, nil, err
			}
			_ = st.Get("ownerId", &ownerID)
			_ = st.Get("total", &total)
			_ = st.Get("reservation", &res)
			_ = st.Get("authorization", &auth)
			_ = st.Get("label", &lbl)

			order := Order{
				ID:              st.SagaID(),
				OwnerID:         ownerID,
				ProductID:       input.ProductID,
				Quantity:        input.Quantity,
				Total:           total,
				ReservationID:   res.ID,
				AuthorizationID: auth.ID,
				LabelID:         lbl.ID,
				Status:          "confirmed",
			}
			if _, err := tx.Put("orders", order.ID, order, platform.Any); err != nil {
				return 0, nil, err
			}
			payload, _ := json.Marshal(order)
			tx.Publish("orders.confirmed", platform.Message{
				ID:      "confirmed-" + order.ID,
				Body:    payload,
				TraceID: st.TraceID(),
			})
			return http.StatusCreated, order, nil
		},
	}, steps)
	if err != nil {
		panic(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /orders", func(w http.ResponseWriter, r *http.Request) {
		ctx := httpkit.EnsureTrace(w, r, deps.Clock)
		caller, ok := httpkit.RequireAuth(ctx, w, r, deps.Tokens, deps.Logger, placeEvent)
		if !ok {
			return
		}
		if !httpkit.RequireRole(ctx, w, caller, deps.Logger, placeEvent, "customer") {
			return
		}

		var req PlaceRequest
		raw, err := httpkit.ReadJSON(r, &req)
		if err != nil {
			status := httpkit.WriteError(w, err)
			httpkit.LogOutcome(ctx, deps.Logger, placeEvent, caller.Tenant, status, nil)
			return
		}
		if err := validatePlaceRequest(req); err != nil {
			status := httpkit.WriteError(w, err)
			httpkit.LogOutcome(ctx, deps.Logger, placeEvent, caller.Tenant, status, nil)
			return
		}

		idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
		bodyHash := idempotency.HashBody(raw)
		orderID := fmt.Sprintf("ord-%d-%d", deps.Clock.Now().UnixNano(), orderSeq.Add(1))

		status, body, _, err := runner.Execute(ctx, caller.Tenant, orderID, idemKey, bodyHash, map[string]any{
			"input":   req,
			"ownerId": caller.UserID,
		})
		if err != nil {
			code := httpkit.WriteError(w, err)
			httpkit.LogOutcome(ctx, deps.Logger, placeEvent, caller.Tenant, code, nil)
			return
		}

		httpkit.WriteRawJSON(w, status, body)
		httpkit.LogOutcome(ctx, deps.Logger, placeEvent, caller.Tenant, status, map[string]any{"orderId": orderID})
	})

	mux.HandleFunc("GET /orders/{id}", func(w http.ResponseWriter, r *http.Request) {
		ctx := httpkit.EnsureTrace(w, r, deps.Clock)
		caller, ok := httpkit.RequireAuth(ctx, w, r, deps.Tokens, deps.Logger, getEvent)
		if !ok {
			return
		}
		orderID := r.PathValue("id")
		var order Order
		err := deps.Store.Transaction(ctx, func(rawTx platform.Tx) error {
			tx := platform.Scoped(rawTx, caller.Tenant)
			_, err := tx.Get("orders", orderID, &order)
			return err
		})
		if err != nil {
			status := httpkit.WriteError(w, err)
			httpkit.LogOutcome(ctx, deps.Logger, getEvent, caller.Tenant, status, nil)
			return
		}
		if !caller.Has("support") && !caller.Has("admin") && order.OwnerID != caller.UserID {
			status := httpkit.WriteError(w, platform.ErrNotFound)
			httpkit.LogOutcome(ctx, deps.Logger, getEvent, caller.Tenant, status, nil)
			return
		}
		platform.WriteJSON(w, http.StatusOK, order)
		httpkit.LogOutcome(ctx, deps.Logger, getEvent, caller.Tenant, http.StatusOK, map[string]any{"orderId": orderID})
	})

	return platform.Service{
		HTTP:    mux,
		Recover: runner.Recover,
	}
}

func validatePlaceRequest(req PlaceRequest) error {
	if strings.TrimSpace(req.ProductID) == "" {
		return platform.FieldError{Field: "productId", Message: "required"}
	}
	if req.Quantity <= 0 {
		return platform.FieldError{Field: "quantity", Message: "must be positive"}
	}
	if req.EstimatedAmount.Amount <= 0 || len(req.EstimatedAmount.Currency) != 3 {
		return platform.FieldError{Field: "estimatedAmount", Message: "must have positive amount and 3-letter currency"}
	}
	if strings.TrimSpace(req.Address.Line1) == "" || strings.TrimSpace(req.Address.Country) == "" {
		return platform.FieldError{Field: "address", Message: "line1 and country are required"}
	}
	return nil
}
