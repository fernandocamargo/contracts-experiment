// Package capturepayment holds the decisions of the feature capture-payment. The build calls them (see REFERENCE.md).
package capturepayment

import (
	"context"
	"errors"
	"regexp"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

// Input is the request: the payment in the path, the amount in the body.
type Input struct {
	PaymentID string `json:"-" path:"id"`
	Amount    int64  `json:"amount"`
	Currency  string `json:"currency"`
}

// Resource is the stored payment.
type Resource struct {
	ID       string         `json:"id"`
	Owner    string         `json:"owner"`
	Amount   platform.Money `json:"amount"`
	Status   string         `json:"status"` // authorized, captured
	Receipt  string         `json:"receipt,omitempty"`
	Captured int64          `json:"captured,omitempty"`
}

// Output is the answer.
type Output struct {
	PaymentID string `json:"paymentId"`
	Receipt   string `json:"receipt"`
	Status    string `json:"status"`
}

var currency = regexp.MustCompile(`^[A-Z]{3}$`)

// Validate requires a positive amount in a three-letter currency.
func Validate(input Input) error {
	if input.Amount <= 0 {
		return platform.FieldError{Field: "amount", Message: "must be more than 0"}
	}
	if !currency.MatchString(input.Currency) {
		return platform.FieldError{Field: "currency", Message: "must be three capital letters"}
	}
	return nil
}

// Authorize allows the payment's owner or support staff.
func Authorize(caller platform.Identity, resource Resource, input Input) error {
	if caller.Has("support") || resource.Owner == caller.UserID {
		return nil
	}
	return factory.Forbidden("only the payment's owner or support may capture it")
}

// Same treats the same payment and amount as the same capture.
func Same(input Input) any {
	return input
}

// Steps captures the amount at the provider, and records it on the payment.
func Steps(ctx context.Context, env factory.Env, resource Resource, input Input) (Output, error) {
	if resource.Status != "authorized" {
		return Output{}, factory.Conflict("the payment is not waiting for a capture")
	}
	if input.Currency != resource.Amount.Currency || input.Amount > resource.Amount.Amount {
		return Output{}, factory.Unprocessable("the amount is more than the authorisation")
	}
	receipt, err := env.Provider.Capture(ctx, resource.ID, platform.Money{Amount: input.Amount, Currency: input.Currency})
	if err != nil {
		return Output{}, err
	}
	resource.Status, resource.Receipt, resource.Captured = "captured", receipt.ID, input.Amount
	if _, err := env.Tx.Put("payments", resource.ID, resource, platform.Any); err != nil {
		return Output{}, err
	}
	if err := env.Publish("payment.captured", Output{resource.ID, receipt.ID, "captured"}); err != nil {
		return Output{}, err
	}
	return Output{PaymentID: resource.ID, Receipt: receipt.ID, Status: "captured"}, nil
}

// Transient allows retries for provider outages and timeouts. A refusal is final.
func Transient(err error) bool {
	return errors.Is(err, platform.ErrUnavailable) || errors.Is(err, platform.ErrTimeout)
}
