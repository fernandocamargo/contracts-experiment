// Package changeaddress holds the decisions of the feature change-address. The build calls them (see REFERENCE.md).
package changeaddress

import (
	"context"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

// Input is the order in the path and the new address in the body.
type Input struct {
	OrderID string           `json:"-" path:"id"`
	Address platform.Address `json:"address"`
}

// Resource is the stored order.
type Resource struct {
	ID      string           `json:"id"`
	Owner   string           `json:"owner"`
	Status  string           `json:"status"` // placed, shipped
	Address platform.Address `json:"address"`
}

// Output is the order's new address.
type Output struct {
	OrderID string           `json:"orderId"`
	Address platform.Address `json:"address"`
}

// Validate checks every line of the address.
func Validate(input Input) error {
	switch {
	case input.Address.Line1 == "":
		return platform.FieldError{Field: "address.line1", Message: "is required"}
	case input.Address.City == "":
		return platform.FieldError{Field: "address.city", Message: "is required"}
	case len(input.Address.Country) != 2:
		return platform.FieldError{Field: "address.country", Message: "must be a two-letter country code"}
	}
	return nil
}

// Authorize allows only the order's owner.
func Authorize(caller platform.Identity, resource Resource, input Input) error {
	if resource.Owner != caller.UserID {
		return factory.Forbidden("only the order's owner may change its address")
	}
	return nil
}

// Apply changes the address only before the order ships.
func Apply(ctx context.Context, env factory.Env, resource Resource, input Input) (Resource, Output, error) {
	if resource.Status == "shipped" {
		return resource, Output{}, factory.Conflict("the order has shipped")
	}
	resource.Address = input.Address
	return resource, Output{OrderID: resource.ID, Address: resource.Address}, nil
}
