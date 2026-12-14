// Package listcustomerorders holds the decisions of the feature list-customer-orders. The build calls them (see REFERENCE.md).
package listcustomerorders

import (
	"context"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

// Input is the customer in the path.
type Input struct {
	Customer string `json:"-" path:"id"`
}

// Resource is the customer's orders, as the projection customer-orders keeps them.
type Resource struct {
	Customer string `json:"customer"`
	Orders   []Line `json:"orders"`
}

// Line is one order.
type Line struct {
	OrderID string `json:"orderId"`
	Status  string `json:"status"`
	Total   int64  `json:"total"`
}

// Output is the list.
type Output struct {
	Orders []Line `json:"orders"`
}

// Validate requires no checks beyond the path.
func Validate(input Input) error {
	return nil
}

// Authorize allows the customer or support staff.
func Authorize(caller platform.Identity, resource Resource, input Input) error {
	if caller.Has("support") || caller.UserID == resource.Customer {
		return nil
	}
	return factory.Forbidden("only the customer or support may see these orders")
}

// Steps answers the view.
func Steps(ctx context.Context, env factory.Env, resource Resource, input Input) (Output, error) {
	return Output{Orders: resource.Orders}, nil
}
