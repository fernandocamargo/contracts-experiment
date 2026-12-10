// Package registerticket is the POST /tickets endpoint.
package registerticket

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/fernandocamargo/contracts-experiment/platform"
)

type input struct {
	TicketReference *string  `json:"ticketReference"`
	WeightKg        *float64 `json:"weightKg"`
	Insured         *bool    `json:"insured"`
	Country         *string  `json:"country"`
}

type result struct {
	ID string `json:"id"`
}

const attempts = 4

func validate(input input) error {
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

// Handler handles POST /tickets.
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
			err = dependencies.Downstream.Call(request.Context(), "tickets.register", map[string]any{"ticketReference": input.TicketReference, "weightKg": input.WeightKg, "insured": input.Insured, "country": input.Country}, &answerFromDownstream)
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
