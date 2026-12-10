package registerticket

import (
	"context"
	"errors"
	"slices"

	"github.com/fernandocamargo/contracts-experiment/platform"
)

// Validate returns a platform.FieldError for the first argument, or combination of arguments, that breaks a rule.
func Validate(input Input) error {
	if input.TicketReference == nil {
		return platform.FieldError{Field: "ticketReference", Message: "is required"}
	}
	if input.WeightKg == nil {
		return platform.FieldError{Field: "weightKg", Message: "is required"}
	}
	if input.WeightKg != nil && *input.WeightKg < 1 {
		return platform.FieldError{Field: "weightKg", Message: "must be at least 1"}
	}
	if input.WeightKg != nil && *input.WeightKg > 950 {
		return platform.FieldError{Field: "weightKg", Message: "must be at most 950"}
	}
	if input.Country == nil {
		return platform.FieldError{Field: "country", Message: "is required"}
	}
	if input.Country != nil && !slices.Contains([]string{"DE", "ES", "FR", "IT", "PT"}, *input.Country) {
		return platform.FieldError{Field: "country", Message: "must be one of DE, ES, FR, IT, PT"}
	}
	if input.WeightKg != nil && *input.WeightKg > 576 && input.Insured != nil && *input.Insured {
		return platform.FieldError{Field: "insured", Message: "insured must not be true when weightKg is more than 576"}
	}
	if input.Country != nil && *input.Country == "DE" && input.WeightKg != nil && *input.WeightKg > 576 {
		return platform.FieldError{Field: "weightKg", Message: "when country is DE, weightKg must be at most 576"}
	}
	return nil
}

// Call calls the downstream service once, through the shared client, and returns its answer.
func Call(ctx context.Context, downstream platform.Downstream, input Input) (Result, error) {
	var result Result
	err := downstream.Call(ctx, "tickets.register", map[string]any{"ticketReference": input.TicketReference, "weightKg": input.WeightKg, "insured": input.Insured, "country": input.Country}, &result)
	return result, err
}

// Retry reports whether the build should call the downstream service again after this failed attempt.
func Retry(attempt int, err error) bool {
	return attempt < 4 && errors.Is(err, platform.ErrUnavailable)
}
