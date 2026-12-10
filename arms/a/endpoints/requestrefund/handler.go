// Package requestrefund is the POST /refunds endpoint.
package requestrefund

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/fernandocamargo/contracts-experiment/platform"
)

type input struct {
	RefundReference *string  `json:"refundReference"`
	DurationHours   *float64 `json:"durationHours"`
	Insured         *bool    `json:"insured"`
	Market          *string  `json:"market"`
	Notes           *string  `json:"notes"`
}

type result struct {
	ID string `json:"id"`
}

const attempts = 3

func validate(input input) error {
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

// Handler handles POST /refunds.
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
			err = dependencies.Downstream.Call(request.Context(), "refunds.request", map[string]any{"refundReference": input.RefundReference, "durationHours": input.DurationHours, "insured": input.Insured, "market": input.Market}, &answerFromDownstream)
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
