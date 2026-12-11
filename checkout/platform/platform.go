// Package platform is the checkout team's shared library: the primitives every feature uses. It gives mechanisms
// (a store with transactions and locks, a queue, clients, a clock, identity, tracing), never policies. Policies
// (idempotency, circuit breakers, retries, rate limits, dead letters) are written per feature.
package platform

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

// ---- Errors ----------------------------------------------------------------------------------------------------

var (
	// ErrUnavailable: a downstream service did not answer, or answered 5xx. A retry may help.
	ErrUnavailable = errors.New("downstream unavailable")
	// ErrTimeout: a downstream call took too long. A retry may help.
	ErrTimeout = errors.New("downstream timeout")
	// ErrRejected: a downstream service refused the request. A retry never helps.
	ErrRejected = errors.New("downstream rejected")
	// ErrConflict: a write expected a version that is not the current one.
	ErrConflict = errors.New("version conflict")
	// ErrNotFound: no row with that key.
	ErrNotFound = errors.New("not found")
)

// FieldError names the argument that broke a validation rule.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

func (fieldError FieldError) Error() string { return fieldError.Field + ": " + fieldError.Message }

// ---- Identity --------------------------------------------------------------------------------------------------

// Identity is the caller.
type Identity struct {
	UserID string   `json:"userId"`
	Tenant string   `json:"tenant"`
	Roles  []string `json:"roles"`
	APIKey string   `json:"apiKey,omitempty"` // set for partner calls
}

// Has reports whether the caller has a role.
func (identity Identity) Has(role string) bool {
	for _, each := range identity.Roles {
		if each == role {
			return true
		}
	}
	return false
}

// Tokens resolves a bearer token to an identity.
type Tokens interface {
	Lookup(token string) (Identity, bool)
}

// ---- Time ------------------------------------------------------------------------------------------------------

// Clock is the only source of time. Never call time.Now or time.Sleep directly.
type Clock interface {
	Now() time.Time
	// Sleep waits for a duration, or until the context ends.
	Sleep(ctx context.Context, duration time.Duration) error
}

// ---- Store -----------------------------------------------------------------------------------------------------

// Store is the database.
type Store interface {
	// Transaction runs work atomically: every write commits together, or none does. An error from work rolls back.
	Transaction(ctx context.Context, work func(Tx) error) error
}

// Any is the expected version for a write that does not check the version.
const Any int64 = -1

// Absent is the expected version for a write that must create the row.
const Absent int64 = 0

// Tx is one transaction.
type Tx interface {
	// Get reads a row into value, and returns its version. ErrNotFound when there is no row.
	Get(table string, key string, value any) (version int64, err error)
	// Put writes a row if its current version is expected (Any skips the check, Absent requires no row).
	// It returns the new version, or ErrConflict.
	Put(table string, key string, value any, expected int64) (version int64, err error)
	// Delete removes a row.
	Delete(table string, key string) error
	// Lock holds the row's lock until the transaction ends. Another transaction that locks it waits.
	Lock(table string, key string) error
	// Scan calls each for every row whose key starts with prefix, in key order, until each returns false.
	Scan(table string, prefix string, each func(key string, raw json.RawMessage) bool) error
	// Publish sends a message after the transaction commits, and never if it rolls back (an outbox).
	Publish(topic string, message Message)
}

// ---- Tenants ---------------------------------------------------------------------------------------------------

// Scoped returns a view of a transaction that only sees one tenant's rows: every key is read and written under the
// tenant, so another tenant's row with the same key is invisible. Messages published through it carry the tenant.
// Every feature must use it for tenant data. Shared tables (the catalogue, for example) use the plain transaction.
func Scoped(tx Tx, tenant string) Tx { return scoped{tx, tenant} }

type scoped struct {
	tx     Tx
	tenant string
}

func (view scoped) key(key string) string { return view.tenant + "|" + key }

func (view scoped) Get(table string, key string, value any) (int64, error) {
	return view.tx.Get(table, view.key(key), value)
}

func (view scoped) Put(table string, key string, value any, expected int64) (int64, error) {
	return view.tx.Put(table, view.key(key), value, expected)
}

func (view scoped) Delete(table string, key string) error {
	return view.tx.Delete(table, view.key(key))
}

func (view scoped) Lock(table string, key string) error { return view.tx.Lock(table, view.key(key)) }

func (view scoped) Scan(table string, prefix string, each func(string, json.RawMessage) bool) error {
	return view.tx.Scan(table, view.key(prefix), func(key string, raw json.RawMessage) bool {
		return each(key[len(view.tenant)+1:], raw)
	})
}

func (view scoped) Publish(topic string, message Message) {
	message.Tenant = view.tenant
	view.tx.Publish(topic, message)
}

// ---- Queue -----------------------------------------------------------------------------------------------------

// Message is one queue message. Delivery is at least once: the same message may arrive more than once.
type Message struct {
	ID      string          `json:"id"`
	Topic   string          `json:"topic"`
	Body    json.RawMessage `json:"body"`
	TraceID string          `json:"traceId"`
	Tenant  string          `json:"tenant"`
	Attempt int             `json:"attempt"` // 1 on the first delivery
}

// Handler consumes one message. A nil error acknowledges it. An error asks for a redelivery.
type Handler func(ctx context.Context, message Message) error

// Queue sends messages and keeps the dead letters.
type Queue interface {
	Publish(ctx context.Context, topic string, message Message) error
	// DeadLetter moves a message out of the topic for good, with a reason, so later messages are not blocked.
	DeadLetter(ctx context.Context, message Message, reason string) error
}

// ---- Clients of other services -----------------------------------------------------------------------------------

// Money is an amount in minor units (cents).
type Money struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

// Receipt is the payment provider's answer to a capture or a refund.
type Receipt struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

// Provider is the payment provider. Authorize holds the money; Capture takes it; Void releases an authorisation.
type Provider interface {
	Authorize(ctx context.Context, paymentID string, amount Money) (Receipt, error)
	Void(ctx context.Context, authorizationID string) error
	Capture(ctx context.Context, paymentID string, amount Money) (Receipt, error)
	Refund(ctx context.Context, paymentID string, amount Money) (Receipt, error)
}

// Label is a shipping label.
type Label struct {
	ID      string `json:"id"`
	Carrier string `json:"carrier"`
	URL     string `json:"url"`
}

// Carrier is the shipping carrier.
type Carrier interface {
	Label(ctx context.Context, shipmentID string, address Address) (Label, error)
	Cancel(ctx context.Context, labelID string) error
	Track(ctx context.Context, shipmentID string) (string, error)
}

// Reservation is stock that the inventory service holds for an order.
type Reservation struct {
	ID       string `json:"id"`
	SKU      string `json:"sku"`
	Quantity int    `json:"quantity"`
}

// Inventory is the stock service of the warehouses (another team's service).
type Inventory interface {
	Reserve(ctx context.Context, orderID string, sku string, quantity int) (Reservation, error)
	Release(ctx context.Context, reservationID string) error
}

// Address is a postal address.
type Address struct {
	Line1      string `json:"line1"`
	City       string `json:"city"`
	PostalCode string `json:"postalCode"`
	Country    string `json:"country"`
}

// Catalogue answers about products: prices (required) and recommendations (optional).
type Catalogue interface {
	Price(ctx context.Context, productID string) (Money, error)
	Recommendations(ctx context.Context, productID string) ([]string, error)
	Tax(ctx context.Context, country string, amount Money) (Money, error)
}

// Fraud scores an order.
type Fraud interface {
	Score(ctx context.Context, orderID string, amount Money) (int, error)
}

// ---- Partners -----------------------------------------------------------------------------------------------------

// Webhook is one request to a partner's webhook address.
type Webhook struct {
	Headers map[string]string `json:"headers"`
	Body    []byte            `json:"body"`
}

// Partners reaches the partners' webhook addresses. The platform knows each partner's address and shared secret.
type Partners interface {
	// Secret returns the secret the partner and the team share, for signatures. false: no such partner.
	Secret(partner string) (string, bool)
	// Send posts one request to the partner. ErrUnavailable or ErrTimeout: a retry may help. ErrRejected: the
	// partner refused the request, and a retry never helps.
	Send(ctx context.Context, partner string, webhook Webhook) error
}

// ---- Time-based work ---------------------------------------------------------------------------------------------

// Job is work that runs on time, for one tenant.
type Job func(ctx context.Context, tenant string) error

// Scheduler runs work on time. Every registers a job: the platform runs it about once each interval, for each
// tenant, on one instance of the service. A job that fails runs again at its next time.
type Scheduler interface {
	Every(name string, interval time.Duration, job Job)
}

// ---- Tracing and logs -------------------------------------------------------------------------------------------

type traceKey struct{}

// WithTrace returns a context that carries a trace id.
func WithTrace(ctx context.Context, traceID string) context.Context {
	return context.WithValue(ctx, traceKey{}, traceID)
}

// TraceID returns the context's trace id, or "".
func TraceID(ctx context.Context) string {
	traceID, _ := ctx.Value(traceKey{}).(string)
	return traceID
}

// TraceHeader is the request header that carries the trace id.
const TraceHeader = "X-Trace-Id"

// Logger writes one line per operation. Every line carries the trace id. Never a token or a card number.
type Logger interface {
	Log(ctx context.Context, event string, fields map[string]any)
}

// ---- HTTP helpers ------------------------------------------------------------------------------------------------

// WriteJSON writes a JSON answer.
func WriteJSON(writer http.ResponseWriter, status int, body any) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(body)
}

// WriteError writes {"error": message}.
func WriteError(writer http.ResponseWriter, status int, message string) {
	WriteJSON(writer, status, map[string]string{"error": message})
}

// ---- Everything a feature can use ----------------------------------------------------------------------------------

// Dependencies is what the service gives every feature.
type Dependencies struct {
	Tokens    Tokens
	Clock     Clock
	Store     Store
	Queue     Queue
	Provider  Provider
	Carrier   Carrier
	Catalogue Catalogue
	Fraud     Fraud
	Inventory Inventory
	Logger    Logger
	Partners  Partners
	Scheduler Scheduler
}

// Service is what the hidden tests build: the HTTP routes, the queue consumers, and background work.
type Service struct {
	HTTP      http.Handler
	Consumers map[string]Handler
	// Stop ends background work and waits for it. It may be nil.
	Stop func()
	// Recover runs once when the service starts on a store that may hold unfinished work (for example a saga
	// stopped by a crash). It finishes or compensates that work. It may be nil.
	Recover func(ctx context.Context) error
}
