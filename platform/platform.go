// Package platform holds what every endpoint of the service shares: authentication, the request id,
// the logger, the downstream client and the JSON answers. The team rules say how to use it.
package platform

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// ErrUnavailable means the downstream service did not answer in time, or answered 5xx. A retry may help.
var ErrUnavailable = errors.New("downstream unavailable")

// ErrRejected means the downstream service refused the request (4xx). A retry never helps.
var ErrRejected = errors.New("downstream rejected the request")

// Downstream is the shared client for the downstream service. Every endpoint calls the downstream
// service through it, never with net/http directly.
type Downstream interface {
	// Call runs one operation with a payload, and decodes the answer into result.
	Call(ctx context.Context, operation string, payload any, result any) error
}

// Logger is the shared logger. One line per request, with the request id. Never the token.
type Logger interface {
	Request(requestID string, method string, path string, status int)
}

// Dependencies is what the service gives to every endpoint.
type Dependencies struct {
	Downstream Downstream
	Logger     Logger
}

const validToken = "Bearer team-token"

// Authenticate reports whether the request carries a valid token.
func Authenticate(request *http.Request) bool {
	return request.Header.Get("Authorization") == validToken
}

// RequestID returns the request id from the X-Request-Id header.
func RequestID(request *http.Request) string {
	return strings.TrimSpace(request.Header.Get("X-Request-Id"))
}

// WriteJSON writes a JSON answer with a status.
func WriteJSON(writer http.ResponseWriter, status int, body any) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(body)
}

// WriteError writes {"error": message} with a status.
func WriteError(writer http.ResponseWriter, status int, message string) {
	WriteJSON(writer, status, map[string]string{"error": message})
}

// FieldError names the field that broke a validation rule.
type FieldError struct {
	Field   string
	Message string
}

func (fieldError FieldError) Error() string {
	return fieldError.Field + ": " + fieldError.Message
}
