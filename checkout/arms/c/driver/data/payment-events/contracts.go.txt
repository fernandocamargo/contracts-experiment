// Package paymentevents holds the decisions of the feature payment-events. The build calls them (see REFERENCE.md).
package paymentevents

import (
	"context"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

// Event is one webhook event of the payment provider.
type Event struct {
	ID        string `json:"id"`
	Type      string `json:"type"` // payment.captured, payment.refunded
	PaymentID string `json:"paymentId"`
}

type payment struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

// Identify returns the provider's event ID.
func Identify(event Event) string {
	return event.ID
}

// Handle records the payment's new status.
func Handle(ctx context.Context, env factory.Env, event Event) error {
	status := map[string]string{"payment.captured": "captured", "payment.refunded": "refunded"}[event.Type]
	if status == "" {
		return platform.FieldError{Field: "type", Message: "is not an event this service knows"}
	}
	var stored payment
	if _, err := env.Tx.Get("payments", event.PaymentID, &stored); err != nil {
		return err
	}
	stored.Status = status
	_, err := env.Tx.Put("payments", event.PaymentID, stored, platform.Any)
	return err
}
