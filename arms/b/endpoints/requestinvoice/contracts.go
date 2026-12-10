package requestinvoice

import (
	"context"
	"errors"
	"slices"

	"github.com/fernandocamargo/contracts-experiment/platform"
)

// Validate returns a platform.FieldError for the first argument, or combination of arguments, that breaks a rule.
func Validate(input Input) error {
	if input.InvoiceReference == nil {
		return platform.FieldError{Field: "invoiceReference", Message: "is required"}
	}
	if input.WeightKg == nil {
		return platform.FieldError{Field: "weightKg", Message: "is required"}
	}
	if input.WeightKg != nil && *input.WeightKg < 1 {
		return platform.FieldError{Field: "weightKg", Message: "must be at least 1"}
	}
	if input.WeightKg != nil && *input.WeightKg > 450 {
		return platform.FieldError{Field: "weightKg", Message: "must be at most 450"}
	}
	if input.Market == nil {
		return platform.FieldError{Field: "market", Message: "is required"}
	}
	if input.Market != nil && !slices.Contains([]string{"BR", "DE", "FR", "IT", "NL"}, *input.Market) {
		return platform.FieldError{Field: "market", Message: "must be one of BR, DE, FR, IT, NL"}
	}
	if input.WeightKg != nil && *input.WeightKg > 293 && input.Priority != nil && *input.Priority {
		return platform.FieldError{Field: "priority", Message: "priority must not be true when weightKg is more than 293"}
	}
	if input.Market != nil && *input.Market == "BR" && input.WeightKg != nil && *input.WeightKg > 293 {
		return platform.FieldError{Field: "weightKg", Message: "when market is BR, weightKg must be at most 293"}
	}
	return nil
}

// Call calls the downstream service once, through the shared client, and returns its answer.
func Call(ctx context.Context, downstream platform.Downstream, input Input) (Result, error) {
	var result Result
	err := downstream.Call(ctx, "invoices.request", map[string]any{"invoiceReference": input.InvoiceReference, "weightKg": input.WeightKg, "priority": input.Priority, "market": input.Market}, &result)
	return result, err
}

// Retry reports whether the build should call the downstream service again after this failed attempt.
func Retry(attempt int, err error) bool {
	return attempt < 4 && errors.Is(err, platform.ErrUnavailable)
}
