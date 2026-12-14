// Package factory is way B's runtime: the tested policies that the generated code calls. The agent never calls it
// directly: the build writes the calls. Every policy follows checkout/TEAM-RULES.md.
package factory

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

// Runtime holds the state that lives as long as the service: breakers and rate limits are shared by all requests.
type Runtime struct {
	Deps     platform.Dependencies
	mutex    sync.Mutex
	breakers map[string]*Breaker
	limiters map[string]*Limiter
	sagas    map[string]recoverer
	keys     map[string]*sync.Mutex
}

// New returns a runtime over the platform's dependencies.
func New(deps platform.Dependencies) *Runtime {
	return &Runtime{Deps: deps, breakers: map[string]*Breaker{}, limiters: map[string]*Limiter{}, sagas: map[string]recoverer{}, keys: map[string]*sync.Mutex{}}
}

// ---- Errors that carry their answer -------------------------------------------------------------------------

// Status is an error that knows its HTTP status. Its message is safe to show (rule 20).
type Status struct {
	Code    int
	Message string
}

func (status Status) Error() string { return status.Message }

// Forbidden is the error a contract returns when the caller may not act (403).
func Forbidden(message string) error { return Status{http.StatusForbidden, message} }

// NotFound is the error a contract returns when the resource does not exist, or belongs to another tenant (404).
func NotFound(message string) error { return Status{http.StatusNotFound, message} }

// Conflict is the error a contract returns when the request is valid but the state forbids it (409).
func Conflict(message string) error { return Status{http.StatusConflict, message} }

// Unprocessable is the error a contract returns when a valid request cannot be done (422).
func Unprocessable(message string) error { return Status{http.StatusUnprocessableEntity, message} }

// Answer maps any error to its status and a safe message (rules 12, 15, 20).
func Answer(err error) (int, string) {
	var status Status
	var field platform.FieldError
	switch {
	case err == nil:
		return http.StatusOK, ""
	case errors.As(err, &status):
		return status.Code, status.Message
	case errors.As(err, &field):
		return http.StatusBadRequest, field.Error()
	case errors.Is(err, ErrBreakerOpen), errors.Is(err, platform.ErrUnavailable), errors.Is(err, platform.ErrTimeout), errors.Is(err, context.DeadlineExceeded):
		return http.StatusServiceUnavailable, "a service this needs is unavailable; try again later"
	case errors.Is(err, platform.ErrRejected):
		return http.StatusUnprocessableEntity, "the request was refused by a service it needs"
	case errors.Is(err, platform.ErrNotFound):
		return http.StatusNotFound, "not found"
	case errors.Is(err, platform.ErrConflict):
		return http.StatusConflict, "the resource changed; read it again"
	default:
		return http.StatusInternalServerError, "internal error"
	}
}

// ---- Trace, identity, logs ------------------------------------------------------------------------------------

// NewID returns a random id.
func NewID() string {
	buffer := make([]byte, 8)
	// rand.Read fills the buffer or terminates the process.
	_, _ = rand.Read(buffer)
	return hex.EncodeToString(buffer)
}

// Trace returns a context with the request's trace id, from X-Trace-Id or a new one (rule 21).
func Trace(ctx context.Context, request *http.Request) context.Context {
	traceID := strings.TrimSpace(request.Header.Get(platform.TraceHeader))
	if traceID == "" {
		traceID = NewID()
	}
	return platform.WithTrace(ctx, traceID)
}

// Identify reads the caller from the bearer token (rule 1).
func (runtime *Runtime) Identify(request *http.Request) (platform.Identity, error) {
	token := strings.TrimSpace(strings.TrimPrefix(request.Header.Get("Authorization"), "Bearer "))
	if token == "" {
		return platform.Identity{}, Status{http.StatusUnauthorized, "missing or invalid token"}
	}
	identity, ok := runtime.Deps.Tokens.Lookup(token)
	if !ok {
		return platform.Identity{}, Status{http.StatusUnauthorized, "missing or invalid token"}
	}
	return identity, nil
}

// Require checks that the caller has one of the roles (rule 2). No roles means any authenticated caller.
func Require(identity platform.Identity, roles []string) error {
	if len(roles) == 0 {
		return nil
	}
	for _, role := range roles {
		if identity.Has(role) {
			return nil
		}
	}
	return Forbidden("this role may not do this")
}

// Log writes the one log line of a request or a message (rules 4, 22).
func (runtime *Runtime) Log(ctx context.Context, event string, tenant string, status int, fields map[string]any) {
	line := map[string]any{"tenant": tenant, "status": status}
	for key, value := range fields {
		line[key] = value
	}
	runtime.Deps.Logger.Log(ctx, event, line)
}

// ---- HTTP answers ---------------------------------------------------------------------------------------------

// Reply writes a JSON answer, or the safe error answer.
func Reply(writer http.ResponseWriter, status int, body any) {
	platform.WriteJSON(writer, status, body)
}

// Fail writes the error's answer and returns its status.
func Fail(writer http.ResponseWriter, err error) int {
	status, message := Answer(err)
	var retry RetryAfter
	if errors.As(err, &retry) {
		writer.Header().Set("Retry-After", strconv.Itoa(retry.Seconds))
		status, message = http.StatusTooManyRequests, retry.Error()
	}
	platform.WriteError(writer, status, message)
	return status
}

// Decode reads a JSON body into value. A wrong type names the field (rule from Validate's 400).
func Decode(request *http.Request, value any) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(request.Body, 1<<20))
	if err != nil {
		return nil, Status{http.StatusBadRequest, "the body cannot be read"}
	}
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	if err := json.Unmarshal(raw, value); err != nil {
		var typeError *json.UnmarshalTypeError
		if errors.As(err, &typeError) {
			return nil, platform.FieldError{Field: typeError.Field, Message: "has the wrong type"}
		}
		return nil, Status{http.StatusBadRequest, "the body is not valid JSON"}
	}
	return raw, nil
}

// IfMatch reads the version the caller expects (rule 7). A missing header gives 428.
func IfMatch(request *http.Request) (int64, error) {
	header := strings.Trim(strings.TrimSpace(request.Header.Get("If-Match")), `"`)
	if header == "" {
		return 0, Status{http.StatusPreconditionRequired, "If-Match is required"}
	}
	version, err := strconv.ParseInt(header, 10, 64)
	if err != nil {
		return 0, Status{http.StatusBadRequest, "If-Match must be a version number"}
	}
	return version, nil
}

// ---- Idempotency (rule 9) -------------------------------------------------------------------------------------

// Fingerprint is a stable hash of what makes two requests the same.
func Fingerprint(value any) string {
	// Keep the hash of empty bytes when the value cannot be encoded.
	raw, _ := json.Marshal(value)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

type stored struct {
	Fingerprint string          `json:"fingerprint"`
	Status      int             `json:"status"`
	Body        json.RawMessage `json:"body"`
}

// ErrDifferentRequest means the same key was used with a different request (422).
var ErrDifferentRequest = Status{http.StatusUnprocessableEntity, "this Idempotency-Key was used for a different request"}

// Once runs work at most once per (tenant, operation, key). The first answer is stored in the same transaction as
// the work, so a crash cannot store one without the other. A repeat returns the stored answer. Requests with the
// same key at the same moment wait on the key's lock, so the work runs once.
func (runtime *Runtime) Once(ctx context.Context, tenant string, operation string, key string, fingerprint string,
	work func(tx platform.Tx) (int, any, error)) (int, json.RawMessage, error) {
	if key == "" {
		return 0, nil, platform.FieldError{Field: "Idempotency-Key", Message: "is required"}
	}
	var status int
	var body json.RawMessage
	err := runtime.Deps.Store.Transaction(ctx, func(raw platform.Tx) error {
		tx := platform.Scoped(raw, tenant)
		name := operation + "/" + key
		if err := tx.Lock("idempotency", name); err != nil {
			return err
		}
		var previous stored
		if _, err := tx.Get("idempotency", name, &previous); err == nil {
			if previous.Fingerprint != fingerprint {
				return ErrDifferentRequest
			}
			status, body = previous.Status, previous.Body
			return nil
		} else if !errors.Is(err, platform.ErrNotFound) {
			return err
		}
		code, answer, err := work(tx)
		if err != nil {
			return err
		}
		encoded, err := json.Marshal(answer)
		if err != nil {
			return err
		}
		status, body = code, encoded
		_, err = tx.Put("idempotency", name, stored{fingerprint, code, encoded}, platform.Absent)
		return err
	})
	return status, body, err
}
