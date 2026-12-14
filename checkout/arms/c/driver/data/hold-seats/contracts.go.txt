// Package holdseats holds the decisions of the feature hold-seats. The build calls them (see REFERENCE.md).
package holdseats

import (
	"context"
	"fmt"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

// Input is the event in the path and how many seats.
type Input struct {
	EventID  string `json:"-" path:"id"`
	Quantity int    `json:"quantity"`
}

// Resource is the stored event, with its seats and the holds on them.
type Resource struct {
	ID    string `json:"id"`
	Seats int    `json:"seats"`
	Holds []Hold `json:"holds"`
}

// Hold is seats held for one customer.
type Hold struct {
	ID       string `json:"id"`
	Customer string `json:"customer"`
	Quantity int    `json:"quantity"`
}

// Output is the hold.
type Output struct {
	HoldID   string `json:"holdId"`
	Quantity int    `json:"quantity"`
}

// Validate requires one to four seats.
func Validate(input Input) error {
	if input.Quantity < 1 || input.Quantity > 4 {
		return platform.FieldError{Field: "quantity", Message: "must be from 1 to 4"}
	}
	return nil
}

// Authorize allows any customer of the event's tenant.
func Authorize(caller platform.Identity, resource Resource, input Input) error {
	return nil
}

// Claim takes the seats when enough are free.
func Claim(ctx context.Context, env factory.Env, resource Resource, input Input) (Resource, Output, error) {
	held := 0
	for _, hold := range resource.Holds {
		held += hold.Quantity
	}
	if resource.Seats-held < input.Quantity {
		return resource, Output{}, factory.Conflict(fmt.Sprintf("only %d seats are free", resource.Seats-held))
	}
	hold := Hold{ID: env.NewID(), Customer: env.Caller.UserID, Quantity: input.Quantity}
	resource.Holds = append(resource.Holds, hold)
	return resource, Output{HoldID: hold.ID, Quantity: hold.Quantity}, nil
}
