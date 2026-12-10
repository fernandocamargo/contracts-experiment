// Package scheduleshipment is the POST /shipments endpoint.
package scheduleshipment

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/fernandocamargo/contracts-experiment/platform"
)

type input struct {
	ShipmentReference *string  `json:"shipmentReference"`
	Quantity          *float64 `json:"quantity"`
	Recurring         *bool    `json:"recurring"`
	Country           *string  `json:"country"`
}

type result struct {
	ID string `json:"id"`
}

const attempts = 3

func validate(input input) error {
	if input.ShipmentReference == nil {
		return platform.FieldError{Field: "shipmentReference", Message: "is required"}
	}
	if input.Quantity == nil {
		return platform.FieldError{Field: "quantity", Message: "is required"}
	}
	if input.Quantity != nil && *input.Quantity < 1 {
		return platform.FieldError{Field: "quantity", Message: "must be at least 1"}
	}
	if input.Quantity != nil && *input.Quantity > 800 {
		return platform.FieldError{Field: "quantity", Message: "must be at most 800"}
	}
	if input.Country == nil {
		return platform.FieldError{Field: "country", Message: "is required"}
	}
	if input.Country != nil && !slices.Contains([]string{"ES", "FR", "IT", "NL", "PT"}, *input.Country) {
		return platform.FieldError{Field: "country", Message: "must be one of ES, FR, IT, NL, PT"}
	}
	if input.Quantity != nil && *input.Quantity > 467 && input.Recurring != nil && *input.Recurring {
		return platform.FieldError{Field: "recurring", Message: "recurring must not be true when quantity is more than 467"}
	}
	if input.Country != nil && *input.Country == "ES" && input.Quantity != nil && *input.Quantity > 467 {
		return platform.FieldError{Field: "quantity", Message: "when country is ES, quantity must be at most 467"}
	}
	return nil
}

// Handler handles POST /shipments.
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
			err = dependencies.Downstream.Call(request.Context(), "shipments.schedule", map[string]any{"shipmentReference": input.ShipmentReference, "quantity": input.Quantity, "recurring": input.Recurring, "country": input.Country}, &answerFromDownstream)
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
