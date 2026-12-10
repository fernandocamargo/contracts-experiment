// Package createsubscription is the POST /subscriptions endpoint.
package createsubscription

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/fernandocamargo/contracts-experiment/platform"
)

type input struct {
	SubscriptionReference *string  `json:"subscriptionReference"`
	Amount                *float64 `json:"amount"`
	Express               *bool    `json:"express"`
	Market                *string  `json:"market"`
}

type result struct {
	ID string `json:"id"`
}

const attempts = 4

func validate(input input) error {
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

// Handler handles POST /subscriptions.
func Handler(dependencies platform.Dependencies) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		status := http.StatusInternalServerError
		defer func() {
			dependencies.Logger.Request(platform.RequestID(request), request.Method, request.URL.Path, status)
		}()
		answer := func(code int, body any) { status = code; platform.WriteJSON(writer, code, body) }
		if !platform.Authenticate(request) {
			answer(http.StatusUnauthorized, map[string]string{"error": "missing or invalid token"})
			return
		}
		var input input
		if err := json.NewDecoder(request.Body).Decode(&input); err != nil {
			answer(http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if err := validate(input); err != nil {
			answer(http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		var answerFromDownstream result
		var err error
		for attempt := 1; attempt <= attempts; attempt++ {
			err = dependencies.Downstream.Call(request.Context(), "subscriptions.create", map[string]any{"subscriptionReference": input.SubscriptionReference, "amount": input.Amount, "express": input.Express, "market": input.Market}, &answerFromDownstream)
			if err == nil || !errors.Is(err, platform.ErrUnavailable) {
				break
			}
		}
		switch {
		case err == nil:
			answer(http.StatusCreated, map[string]string{"id": answerFromDownstream.ID})
		case errors.Is(err, platform.ErrUnavailable):
			answer(http.StatusServiceUnavailable, map[string]string{"error": "the downstream service is unavailable"})
		case errors.Is(err, platform.ErrRejected):
			answer(http.StatusUnprocessableEntity, map[string]string{"error": "the downstream service rejected the request"})
		default:
			answer(http.StatusInternalServerError, map[string]string{"error": "internal error"})
		}
	}
}
