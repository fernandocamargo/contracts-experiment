// Package placeorder holds the decisions of the feature place-order. The build calls them (see REFERENCE.md).
package placeorder

import (
	"context"
	"errors"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

// Input is the order.
type Input struct {
	SKU      string           `json:"sku"`
	Quantity int              `json:"quantity"`
	Address  platform.Address `json:"address"`
}

// State is what the steps know and remember.
type State struct {
	Customer      string           `json:"customer"`
	SKU           string           `json:"sku"`
	Quantity      int              `json:"quantity"`
	Address       platform.Address `json:"address"`
	Price         platform.Money   `json:"price"`
	Score         int              `json:"score"`
	Reservation   string           `json:"reservation,omitempty"`
	Authorization string           `json:"authorization,omitempty"`
	Label         string           `json:"label,omitempty"`
}

// Output is the placed order.
type Output struct {
	OrderID string         `json:"orderId"`
	Total   platform.Money `json:"total"`
	Label   string         `json:"label"`
}

// Validate requires a SKU, one to ten items, and a country.
func Validate(input Input) error {
	switch {
	case input.SKU == "":
		return platform.FieldError{Field: "sku", Message: "is required"}
	case input.Quantity < 1 || input.Quantity > 10:
		return platform.FieldError{Field: "quantity", Message: "must be from 1 to 10"}
	case len(input.Address.Country) != 2:
		return platform.FieldError{Field: "address.country", Message: "must be a two-letter country code"}
	}
	return nil
}

// Authorize relies on the route's roles to allow any customer.
func Authorize(caller platform.Identity, input Input) error {
	return nil
}

// Same identifies orders for the same items to the same address.
func Same(input Input) any {
	return input
}

// Begin keeps the order and its customer.
func Begin(caller platform.Identity, input Input) State {
	return State{Customer: caller.UserID, SKU: input.SKU, Quantity: input.Quantity, Address: input.Address}
}

// StepPrice reads the unit price.
func StepPrice(ctx context.Context, services factory.Services, key string, state *State) error {
	price, err := services.Catalogue.Price(ctx, state.SKU)
	state.Price = platform.Money{Amount: price.Amount * int64(state.Quantity), Currency: price.Currency}
	return err
}

// StepFraud refuses a risky order.
func StepFraud(ctx context.Context, services factory.Services, key string, state *State) error {
	score, err := services.Fraud.Score(ctx, key, state.Price)
	if err != nil {
		return err
	}
	if score > 80 {
		return factory.Unprocessable("the order was refused")
	}
	state.Score = score
	return nil
}

// StepReserve holds the stock.
func StepReserve(ctx context.Context, services factory.Services, key string, state *State) error {
	reservation, err := services.Inventory.Reserve(ctx, key, state.SKU, state.Quantity)
	state.Reservation = reservation.ID
	return err
}

// UndoReserve releases the stock.
func UndoReserve(ctx context.Context, services factory.Services, key string, state State) error {
	return services.Inventory.Release(ctx, state.Reservation)
}

// StepAuthorize holds the money.
func StepAuthorize(ctx context.Context, services factory.Services, key string, state *State) error {
	receipt, err := services.Provider.Authorize(ctx, key, state.Price)
	state.Authorization = receipt.ID
	return err
}

// UndoAuthorize releases the money.
func UndoAuthorize(ctx context.Context, services factory.Services, key string, state State) error {
	return services.Provider.Void(ctx, state.Authorization)
}

// StepShip creates the shipment.
func StepShip(ctx context.Context, services factory.Services, key string, state *State) error {
	label, err := services.Carrier.Label(ctx, key, state.Address)
	state.Label = label.ID
	return err
}

// UndoShip cancels the shipment.
func UndoShip(ctx context.Context, services factory.Services, key string, state State) error {
	return services.Carrier.Cancel(ctx, state.Label)
}

type sequence struct {
	Next int64 `json:"next"`
}

// Finish writes the order and tells the customer's order list, in the customer's sequence.
func Finish(ctx context.Context, env factory.Env, id string, state State) (Output, error) {
	if _, err := env.Tx.Put("orders", id, state, platform.Absent); err != nil {
		return Output{}, err
	}
	var counter sequence
	version, err := env.Tx.Get("customer-sequences", state.Customer, &counter)
	if err != nil && !errors.Is(err, platform.ErrNotFound) {
		return Output{}, err
	}
	counter.Next++
	if _, err := env.Tx.Put("customer-sequences", state.Customer, counter, version); err != nil {
		return Output{}, err
	}
	event := map[string]any{"customer": state.Customer, "sequence": counter.Next, "orderId": id, "status": "placed", "total": state.Price.Amount}
	if err := env.Publish("order.events", event); err != nil {
		return Output{}, err
	}
	return Output{OrderID: id, Total: state.Price, Label: state.Label}, nil
}
