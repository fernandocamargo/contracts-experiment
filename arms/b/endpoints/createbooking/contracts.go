package createbooking

import (
	"context"
	"errors"
	"slices"

	"github.com/fernandocamargo/contracts-experiment/platform"
)

// Validate returns a platform.FieldError for the first argument, or combination of arguments, that breaks a rule.
func Validate(input Input) error {
	if input.BookingReference == nil {
		return platform.FieldError{Field: "bookingReference", Message: "is required"}
	}
	if input.Quantity == nil {
		return platform.FieldError{Field: "quantity", Message: "is required"}
	}
	if input.Quantity != nil && *input.Quantity < 1 {
		return platform.FieldError{Field: "quantity", Message: "must be at least 1"}
	}
	if input.Quantity != nil && *input.Quantity > 1000 {
		return platform.FieldError{Field: "quantity", Message: "must be at most 1000"}
	}
	if input.Region == nil {
		return platform.FieldError{Field: "region", Message: "is required"}
	}
	if input.Region != nil && !slices.Contains([]string{"BR", "FR", "PT"}, *input.Region) {
		return platform.FieldError{Field: "region", Message: "must be one of BR, FR, PT"}
	}
	if input.Quantity != nil && *input.Quantity > 590 && input.Express != nil && *input.Express {
		return platform.FieldError{Field: "express", Message: "express must not be true when quantity is more than 590"}
	}
	if input.Region != nil && *input.Region == "BR" && input.Quantity != nil && *input.Quantity > 590 {
		return platform.FieldError{Field: "quantity", Message: "when region is BR, quantity must be at most 590"}
	}
	return nil
}

// Call calls the downstream service once, through the shared client, and returns its answer.
func Call(ctx context.Context, downstream platform.Downstream, input Input) (Result, error) {
	var result Result
	err := downstream.Call(ctx, "bookings.create", map[string]any{"bookingReference": input.BookingReference, "quantity": input.Quantity, "express": input.Express, "region": input.Region}, &result)
	return result, err
}

// Retry reports whether the build should call the downstream service again after this failed attempt.
func Retry(attempt int, err error) bool {
	return attempt < 4 && errors.Is(err, platform.ErrUnavailable)
}
