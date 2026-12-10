package createcoupon

import (
	"context"
	"errors"
	"slices"

	"github.com/fernandocamargo/contracts-experiment/platform"
)

// Validate returns a platform.FieldError for the first argument, or combination of arguments, that breaks a rule.
func Validate(input Input) error {
	if input.CouponReference == nil {
		return platform.FieldError{Field: "couponReference", Message: "is required"}
	}
	if input.Seats == nil {
		return platform.FieldError{Field: "seats", Message: "is required"}
	}
	if input.Seats != nil && *input.Seats < 1 {
		return platform.FieldError{Field: "seats", Message: "must be at least 1"}
	}
	if input.Seats != nil && *input.Seats > 1000 {
		return platform.FieldError{Field: "seats", Message: "must be at most 1000"}
	}
	if input.Country == nil {
		return platform.FieldError{Field: "country", Message: "is required"}
	}
	if input.Country != nil && !slices.Contains([]string{"BR", "ES", "PT"}, *input.Country) {
		return platform.FieldError{Field: "country", Message: "must be one of BR, ES, PT"}
	}
	if input.Seats != nil && *input.Seats > 487 && input.Express != nil && *input.Express {
		return platform.FieldError{Field: "express", Message: "express must not be true when seats is more than 487"}
	}
	if input.Country != nil && *input.Country == "BR" && input.Seats != nil && *input.Seats > 487 {
		return platform.FieldError{Field: "seats", Message: "when country is BR, seats must be at most 487"}
	}
	return nil
}

// Call calls the downstream service once, through the shared client, and returns its answer.
func Call(ctx context.Context, downstream platform.Downstream, input Input) (Result, error) {
	var result Result
	err := downstream.Call(ctx, "coupons.create", map[string]any{"couponReference": input.CouponReference, "seats": input.Seats, "express": input.Express, "country": input.Country}, &result)
	return result, err
}

// Retry reports whether the build should call the downstream service again after this failed attempt.
func Retry(attempt int, err error) bool {
	return attempt < 1 && errors.Is(err, platform.ErrUnavailable)
}
