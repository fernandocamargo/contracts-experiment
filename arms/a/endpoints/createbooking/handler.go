// Package createbooking is the POST /bookings endpoint.
package createbooking

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/fernandocamargo/contracts-experiment/platform"
)

type input struct {
	BookingReference *string  `json:"bookingReference"`
	Quantity         *float64 `json:"quantity"`
	Express          *bool    `json:"express"`
	Region           *string  `json:"region"`
	Notes            *string  `json:"notes"`
}

type result struct {
	ID string `json:"id"`
}

const attempts = 4

func validate(input input) error {
	if input.BookingReference == nil {
		return platform.FieldError{Field: "bookingReference", Message: "is required"}
	}
	if input.Quantity == nil {
		return platform.FieldError{Field: "quantity", Message: "is required"}
	}
	if input.Quantity != nil && *input.Quantity < 1 {
		return platform.FieldError{Field: "quantity", Message: "must be at least 1"}
	}
	if input.Quantity != nil && *input.Quantity > 1000 {
		return platform.FieldError{Field: "quantity", Message: "must be at most 1000"}
	}
	if input.Region == nil {
		return platform.FieldError{Field: "region", Message: "is required"}
	}
	if input.Region != nil && !slices.Contains([]string{"BR", "FR", "PT"}, *input.Region) {
		return platform.FieldError{Field: "region", Message: "must be one of BR, FR, PT"}
	}
	if input.Quantity != nil && *input.Quantity > 590 && input.Express != nil && *input.Express {
		return platform.FieldError{Field: "express", Message: "express must not be true when quantity is more than 590"}
	}
	if input.Region != nil && *input.Region == "BR" && input.Quantity != nil && *input.Quantity > 590 {
		return platform.FieldError{Field: "quantity", Message: "when region is BR, quantity must be at most 590"}
	}
	return nil
}

// Handler handles POST /bookings.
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
			err = dependencies.Downstream.Call(request.Context(), "bookings.create", map[string]any{"bookingReference": input.BookingReference, "quantity": input.Quantity, "express": input.Express, "region": input.Region}, &answerFromDownstream)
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
