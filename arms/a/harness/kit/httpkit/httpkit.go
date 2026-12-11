// Package httpkit provides reusable HTTP helpers aligned with checkout/TEAM-RULES.md:
// bearer authentication, role checks, trace propagation, safe error mapping, and structured logging.
package httpkit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

const maxBodyBytes = 1 << 20 // 1 MiB

var traceSeq atomic.Uint64

// ErrIdempotencyMismatch indicates an Idempotency-Key was reused with a different request payload.
var ErrIdempotencyMismatch = errors.New("idempotency key reused with different payload")

// ErrCircuitOpen indicates a circuit breaker rejected a call while open.
var ErrCircuitOpen = errors.New("circuit open")

// ErrOverloaded indicates a bounded background queue is full.
var ErrOverloaded = errors.New("service overloaded")

// EnsureTrace reads X-Trace-Id from the request or generates a new one via clock,
// echoes it on the response header, and attaches it to the returned context.
func EnsureTrace(w http.ResponseWriter, r *http.Request, clock platform.Clock) context.Context {
	traceID := strings.TrimSpace(r.Header.Get(platform.TraceHeader))
	if traceID == "" {
		seq := traceSeq.Add(1)
		traceID = fmt.Sprintf("tr-%d-%d", clock.Now().UnixNano(), seq)
	}
	w.Header().Set(platform.TraceHeader, traceID)
	return platform.WithTrace(r.Context(), traceID)
}

// ExtractToken extracts the caller token from Authorization: Bearer <token> or X-API-Key.
func ExtractToken(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	if key := strings.TrimSpace(r.Header.Get("X-API-Key")); key != "" {
		return key
	}
	return ""
}

// Authenticate resolves the request token to a platform.Identity.
func Authenticate(tokens platform.Tokens, r *http.Request) (platform.Identity, bool) {
	token := ExtractToken(r)
	if token == "" || tokens == nil {
		return platform.Identity{}, false
	}
	return tokens.Lookup(token)
}

// RequireAuth authenticates the request; on failure it responds with 401 and emits one log line.
func RequireAuth(
	ctx context.Context,
	w http.ResponseWriter,
	r *http.Request,
	tokens platform.Tokens,
	logger platform.Logger,
	event string,
) (platform.Identity, bool) {
	caller, ok := Authenticate(tokens, r)
	if !ok {
		platform.WriteError(w, http.StatusUnauthorized, "unauthorized")
		LogOutcome(ctx, logger, event, "", http.StatusUnauthorized, nil)
		return platform.Identity{}, false
	}
	return caller, true
}

// RequireRole checks that caller has at least one of roles; on failure it responds with 403 and logs.
func RequireRole(
	ctx context.Context,
	w http.ResponseWriter,
	caller platform.Identity,
	logger platform.Logger,
	event string,
	roles ...string,
) bool {
	for _, role := range roles {
		if caller.Has(role) {
			return true
		}
	}
	platform.WriteError(w, http.StatusForbidden, "forbidden")
	LogOutcome(ctx, logger, event, caller.Tenant, http.StatusForbidden, nil)
	return false
}

// ReadJSON reads up to 1 MiB from the request body and decodes JSON into dst.
// It returns the raw bytes (useful for idempotency hashing).
func ReadJSON(r *http.Request, dst any) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes+1))
	if err != nil {
		return nil, platform.FieldError{Field: "body", Message: "unreadable body"}
	}
	if len(raw) > maxBodyBytes {
		return nil, platform.FieldError{Field: "body", Message: "body too large"}
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, platform.FieldError{Field: "body", Message: "body is required"}
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return nil, platform.FieldError{Field: "body", Message: "invalid json"}
	}
	return raw, nil
}

// ParseIfMatch parses an integer version from the If-Match header (supporting quoted and weak ETags).
func ParseIfMatch(r *http.Request) (int64, error) {
	raw := strings.TrimSpace(r.Header.Get("If-Match"))
	if raw == "" {
		return 0, platform.FieldError{Field: "If-Match", Message: "required"}
	}
	raw = strings.TrimPrefix(raw, "W/")
	raw = strings.Trim(raw, `"`)
	version, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || version < 0 {
		return 0, platform.FieldError{Field: "If-Match", Message: "must be a non-negative version"}
	}
	return version, nil
}

// WriteRawJSON writes an already-encoded JSON payload with status (useful after idempotency.Run).
func WriteRawJSON(w http.ResponseWriter, status int, raw json.RawMessage) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

// WriteError maps err to the team-rule HTTP status and a safe non-leaking error body.
// It returns the written HTTP status code.
func WriteError(w http.ResponseWriter, err error) int {
	var fieldErr platform.FieldError
	if errors.As(err, &fieldErr) {
		platform.WriteJSON(w, http.StatusBadRequest, map[string]string{
			"error": fieldErr.Error(),
			"field": fieldErr.Field,
		})
		return http.StatusBadRequest
	}
	switch {
	case errors.Is(err, platform.ErrNotFound):
		platform.WriteError(w, http.StatusNotFound, "not found")
		return http.StatusNotFound
	case errors.Is(err, platform.ErrConflict):
		platform.WriteError(w, http.StatusPreconditionFailed, "version conflict")
		return http.StatusPreconditionFailed
	case errors.Is(err, ErrIdempotencyMismatch):
		platform.WriteError(w, http.StatusUnprocessableEntity, "idempotency key reused with different payload")
		return http.StatusUnprocessableEntity
	case errors.Is(err, platform.ErrRejected):
		platform.WriteError(w, http.StatusUnprocessableEntity, "downstream rejected")
		return http.StatusUnprocessableEntity
	case errors.Is(err, platform.ErrUnavailable),
		errors.Is(err, platform.ErrTimeout),
		errors.Is(err, context.DeadlineExceeded),
		errors.Is(err, ErrCircuitOpen):
		platform.WriteError(w, http.StatusServiceUnavailable, "service unavailable")
		return http.StatusServiceUnavailable
	case errors.Is(err, ErrOverloaded):
		platform.WriteError(w, http.StatusServiceUnavailable, "service overloaded")
		return http.StatusServiceUnavailable
	default:
		platform.WriteError(w, http.StatusInternalServerError, "internal error")
		return http.StatusInternalServerError
	}
}

var forbiddenLogKeys = map[string]bool{
	"token":         true,
	"authorization": true,
	"card":          true,
	"cardnumber":    true,
	"card_number":   true,
	"pan":           true,
	"cvv":           true,
	"secret":        true,
	"password":      true,
	"apikey":        true,
	"api_key":       true,
}

// LogOutcome writes one structured log line with tenant, status, and safe extra fields.
func LogOutcome(ctx context.Context, logger platform.Logger, event string, tenant string, status int, extra map[string]any) {
	if logger == nil {
		return
	}
	fields := map[string]any{
		"tenant": tenant,
		"status": status,
	}
	for k, v := range extra {
		if forbiddenLogKeys[strings.ToLower(k)] {
			continue
		}
		fields[k] = v
	}
	logger.Log(ctx, event, fields)
}
