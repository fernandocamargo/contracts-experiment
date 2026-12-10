package issuetransfer

import (
	"context"
	"errors"
	"slices"

	"github.com/fernandocamargo/contracts-experiment/platform"
)

// Validate returns a platform.FieldError for the first argument, or combination of arguments, that breaks a rule.
func Validate(input Input) error {
	if input.TransferReference == nil {
		return platform.FieldError{Field: "transferReference", Message: "is required"}
	}
	if input.WeightKg == nil {
		return platform.FieldError{Field: "weightKg", Message: "is required"}
	}
	if input.WeightKg != nil && *input.WeightKg < 1 {
		return platform.FieldError{Field: "weightKg", Message: "must be at least 1"}
	}
	if input.WeightKg != nil && *input.WeightKg > 400 {
		return platform.FieldError{Field: "weightKg", Message: "must be at most 400"}
	}
	if input.Market == nil {
		return platform.FieldError{Field: "market", Message: "is required"}
	}
	if input.Market != nil && !slices.Contains([]string{"BR", "DE", "PT"}, *input.Market) {
		return platform.FieldError{Field: "market", Message: "must be one of BR, DE, PT"}
	}
	if input.WeightKg != nil && *input.WeightKg > 160 && input.International != nil && *input.International {
		return platform.FieldError{Field: "international", Message: "international must not be true when weightKg is more than 160"}
	}
	if input.Market != nil && *input.Market == "BR" && input.WeightKg != nil && *input.WeightKg > 160 {
		return platform.FieldError{Field: "weightKg", Message: "when market is BR, weightKg must be at most 160"}
	}
	return nil
}

// Call calls the downstream service once, through the shared client, and returns its answer.
func Call(ctx context.Context, downstream platform.Downstream, input Input) (Result, error) {
	var result Result
	err := downstream.Call(ctx, "transfers.issue", map[string]any{"transferReference": input.TransferReference, "weightKg": input.WeightKg, "international": input.International, "market": input.Market}, &result)
	return result, err
}

// Retry reports whether the build should call the downstream service again after this failed attempt.
func Retry(attempt int, err error) bool {
	return attempt < 4 && errors.Is(err, platform.ErrUnavailable)
}
