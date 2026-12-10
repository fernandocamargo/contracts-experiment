package scheduleshipment

import (
	"context"
	"errors"
	"slices"

	"github.com/fernandocamargo/contracts-experiment/platform"
)

// Validate returns a platform.FieldError for the first argument, or combination of arguments, that breaks a rule.
func Validate(input Input) error {
	if input.ShipmentReference == nil {
		return platform.FieldError{Field: "shipmentReference", Message: "is required"}
	}
	if input.Quantity == nil {
		return platform.FieldError{Field: "quantity", Message: "is required"}
	}
	if input.Quantity != nil && *input.Quantity < 1 {
		return platform.FieldError{Field: "quantity", Message: "must be at least 1"}
	}
	if input.Quantity != nil && *input.Quantity > 800 {
		return platform.FieldError{Field: "quantity", Message: "must be at most 800"}
	}
	if input.Country == nil {
		return platform.FieldError{Field: "country", Message: "is required"}
	}
	if input.Country != nil && !slices.Contains([]string{"ES", "FR", "IT", "NL", "PT"}, *input.Country) {
		return platform.FieldError{Field: "country", Message: "must be one of ES, FR, IT, NL, PT"}
	}
	if input.Quantity != nil && *input.Quantity > 467 && input.Recurring != nil && *input.Recurring {
		return platform.FieldError{Field: "recurring", Message: "recurring must not be true when quantity is more than 467"}
	}
	if input.Country != nil && *input.Country == "ES" && input.Quantity != nil && *input.Quantity > 467 {
		return platform.FieldError{Field: "quantity", Message: "when country is ES, quantity must be at most 467"}
	}
	return nil
}

// Call calls the downstream service once, through the shared client, and returns its answer.
func Call(ctx context.Context, downstream platform.Downstream, input Input) (Result, error) {
	var result Result
	err := downstream.Call(ctx, "shipments.schedule", map[string]any{"shipmentReference": input.ShipmentReference, "quantity": input.Quantity, "recurring": input.Recurring, "country": input.Country}, &result)
	return result, err
}

// Retry reports whether the build should call the downstream service again after this failed attempt.
func Retry(attempt int, err error) bool {
	return attempt < 3 && errors.Is(err, platform.ErrUnavailable)
}
