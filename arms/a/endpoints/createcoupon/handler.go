// Package createcoupon is the POST /coupons endpoint.
package createcoupon

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/fernandocamargo/contracts-experiment/platform"
)

type input struct {
	CouponReference *string  `json:"couponReference"`
	Seats           *float64 `json:"seats"`
	Express         *bool    `json:"express"`
	Country         *string  `json:"country"`
}

type result struct {
	ID string `json:"id"`
}

const attempts = 1

func validate(input input) error {
	if input.CouponReference == nil {
		return platform.FieldError{Field: "couponReference", Message: "is required"}
	}
	if input.Seats == nil {
		return platform.FieldError{Field: "seats", Message: "is required"}
	}
	if input.Seats != nil && *input.Seats < 1 {
		return platform.FieldError{Field: "seats", Message: "must be at least 1"}
	}
	if input.Seats != nil && *input.Seats > 1000 {
		return platform.FieldError{Field: "seats", Message: "must be at most 1000"}
	}
	if input.Country == nil {
		return platform.FieldError{Field: "country", Message: "is required"}
	}
	if input.Country != nil && !slices.Contains([]string{"BR", "ES", "PT"}, *input.Country) {
		return platform.FieldError{Field: "country", Message: "must be one of BR, ES, PT"}
	}
	if input.Seats != nil && *input.Seats > 487 && input.Express != nil && *input.Express {
		return platform.FieldError{Field: "express", Message: "express must not be true when seats is more than 487"}
	}
	if input.Country != nil && *input.Country == "BR" && input.Seats != nil && *input.Seats > 487 {
		return platform.FieldError{Field: "seats", Message: "when country is BR, seats must be at most 487"}
	}
	return nil
}

// Handler handles POST /coupons.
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
			err = dependencies.Downstream.Call(request.Context(), "coupons.create", map[string]any{"couponReference": input.CouponReference, "seats": input.Seats, "express": input.Express, "country": input.Country}, &answerFromDownstream)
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
