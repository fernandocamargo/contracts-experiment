package requestrefund

import (
	"context"
	"errors"
	"slices"

	"github.com/fernandocamargo/contracts-experiment/platform"
)

// Validate returns a platform.FieldError for the first argument, or combination of arguments, that breaks a rule.
func Validate(input Input) error {
	if input.RefundReference == nil {
		return platform.FieldError{Field: "refundReference", Message: "is required"}
	}
	if input.DurationHours == nil {
		return platform.FieldError{Field: "durationHours", Message: "is required"}
	}
	if input.DurationHours != nil && *input.DurationHours < 1 {
		return platform.FieldError{Field: "durationHours", Message: "must be at least 1"}
	}
	if input.DurationHours != nil && *input.DurationHours > 650 {
		return platform.FieldError{Field: "durationHours", Message: "must be at most 650"}
	}
	if input.Market == nil {
		return platform.FieldError{Field: "market", Message: "is required"}
	}
	if input.Market != nil && !slices.Contains([]string{"BR", "ES", "IT", "NL", "PT"}, *input.Market) {
		return platform.FieldError{Field: "market", Message: "must be one of BR, ES, IT, NL, PT"}
	}
	if input.DurationHours != nil && *input.DurationHours > 443 && input.Insured != nil && *input.Insured {
		return platform.FieldError{Field: "insured", Message: "insured must not be true when durationHours is more than 443"}
	}
	if input.Market != nil && *input.Market == "BR" && input.DurationHours != nil && *input.DurationHours > 443 {
		return platform.FieldError{Field: "durationHours", Message: "when market is BR, durationHours must be at most 443"}
	}
	return nil
}

// Call calls the downstream service once, through the shared client, and returns its answer.
func Call(ctx context.Context, downstream platform.Downstream, input Input) (Result, error) {
	var result Result
	err := downstream.Call(ctx, "refunds.request", map[string]any{"refundReference": input.RefundReference, "durationHours": input.DurationHours, "insured": input.Insured, "market": input.Market}, &result)
	return result, err
}

// Retry reports whether the build should call the downstream service again after this failed attempt.
func Retry(attempt int, err error) bool {
	return attempt < 3 && errors.Is(err, platform.ErrUnavailable)
}
