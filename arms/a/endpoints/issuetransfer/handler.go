// Package issuetransfer is the POST /transfers endpoint.
package issuetransfer

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/fernandocamargo/contracts-experiment/platform"
)

type input struct {
	TransferReference *string  `json:"transferReference"`
	WeightKg          *float64 `json:"weightKg"`
	International     *bool    `json:"international"`
	Market            *string  `json:"market"`
}

type result struct {
	ID string `json:"id"`
}

const attempts = 4

func validate(input input) error {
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

// Handler handles POST /transfers.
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
			err = dependencies.Downstream.Call(request.Context(), "transfers.issue", map[string]any{"transferReference": input.TransferReference, "weightKg": input.WeightKg, "international": input.International, "market": input.Market}, &answerFromDownstream)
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
