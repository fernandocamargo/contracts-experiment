package createsubscription

import (
	"context"
	"errors"
	"slices"

	"github.com/fernandocamargo/contracts-experiment/platform"
)

// Validate returns a platform.FieldError for the first argument, or combination of arguments, that breaks a rule.
func Validate(input Input) error {
	if input.SubscriptionReference == nil {
		return platform.FieldError{Field: "subscriptionReference", Message: "is required"}
	}
	if input.Amount == nil {
		return platform.FieldError{Field: "amount", Message: "is required"}
	}
	if input.Amount != nil && *input.Amount < 1 {
		return platform.FieldError{Field: "amount", Message: "must be at least 1"}
	}
	if input.Amount != nil && *input.Amount > 950 {
		return platform.FieldError{Field: "amount", Message: "must be at most 950"}
	}
	if input.Market == nil {
		return platform.FieldError{Field: "market", Message: "is required"}
	}
	if input.Market != nil && !slices.Contains([]string{"BR", "DE", "FR", "IT", "NL"}, *input.Market) {
		return platform.FieldError{Field: "market", Message: "must be one of BR, DE, FR, IT, NL"}
	}
	if input.Amount != nil && *input.Amount > 347 && input.Express != nil && *input.Express {
		return platform.FieldError{Field: "express", Message: "express must not be true when amount is more than 347"}
	}
	if input.Market != nil && *input.Market == "BR" && input.Amount != nil && *input.Amount > 347 {
		return platform.FieldError{Field: "amount", Message: "when market is BR, amount must be at most 347"}
	}
	return nil
}

// Call calls the downstream service once, through the shared client, and returns its answer.
func Call(ctx context.Context, downstream platform.Downstream, input Input) (Result, error) {
	var result Result
	err := downstream.Call(ctx, "subscriptions.create", map[string]any{"subscriptionReference": input.SubscriptionReference, "amount": input.Amount, "express": input.Express, "market": input.Market}, &result)
	return result, err
}

// Retry reports whether the build should call the downstream service again after this failed attempt.
func Retry(attempt int, err error) bool {
	return attempt < 4 && errors.Is(err, platform.ErrUnavailable)
}
