// Package memory holds the in-memory implementations of the platform: what the service runs on in development,
// and what the hidden tests drive. The tests can make each part fail, slow down or redeliver.
package memory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

// ---- Store -------------------------------------------------------------------------------------------------------

type row struct {
	raw     json.RawMessage
	version int64
}

// Store is an in-memory database with transactions, versions, row locks and an outbox.
type Store struct {
	mutex     sync.Mutex
	tables    map[string]map[string]row
	locks     map[string]*sync.Mutex
	failing   map[string]bool
	queue     platform.Queue
	Commits   int
	Rollbacks int
}

// NewStore returns an empty store whose outbox publishes to queue.
func NewStore(queue platform.Queue) *Store {
	return &Store{tables: map[string]map[string]row{}, locks: map[string]*sync.Mutex{}, failing: map[string]bool{}, queue: queue}
}

// ErrWriteFailed is the error of a write into a table that FailWrites made fail.
var ErrWriteFailed = errors.New("store: write failed")

// FailWrites makes every write into a table fail, as a broken disk or a constraint would.
func (store *Store) FailWrites(table string, fail bool) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	store.failing[table] = fail
}

// Read returns a committed row, for the tests.
func (store *Store) Read(table string, key string, value any) (int64, bool) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	found, ok := store.tables[table][key]
	if !ok {
		return 0, false
	}
	_ = json.Unmarshal(found.raw, value)
	return found.version, true
}

// Write puts a committed row directly, for the tests' fixtures.
func (store *Store) Write(table string, key string, value any) {
	raw, _ := json.Marshal(value)
	store.mutex.Lock()
	defer store.mutex.Unlock()
	if store.tables[table] == nil {
		store.tables[table] = map[string]row{}
	}
	current := store.tables[table][key]
	store.tables[table][key] = row{raw, current.version + 1}
}

// Count returns how many committed rows a table holds, for the tests.
func (store *Store) Count(table string) int {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	return len(store.tables[table])
}

type pending struct {
	raw      json.RawMessage
	expected int64
	remove   bool
}

type transaction struct {
	store    *Store
	writes   map[string]map[string]pending
	held     []*sync.Mutex
	outbox   []platform.Message
	finished bool
}

func (store *Store) lockFor(table string, key string) *sync.Mutex {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	name := table + "/" + key
	if store.locks[name] == nil {
		store.locks[name] = &sync.Mutex{}
	}
	return store.locks[name]
}

func (tx *transaction) Get(table string, key string, value any) (int64, error) {
	if write, ok := tx.writes[table][key]; ok {
		if write.remove {
			return 0, platform.ErrNotFound
		}
		_ = json.Unmarshal(write.raw, value)
		tx.store.mutex.Lock()
		version := tx.store.tables[table][key].version + 1
		tx.store.mutex.Unlock()
		return version, nil
	}
	tx.store.mutex.Lock()
	found, ok := tx.store.tables[table][key]
	tx.store.mutex.Unlock()
	if !ok {
		return 0, platform.ErrNotFound
	}
	return found.version, json.Unmarshal(found.raw, value)
}

func (tx *transaction) Put(table string, key string, value any, expected int64) (int64, error) {
	tx.store.mutex.Lock()
	failing := tx.store.failing[table]
	current := tx.store.tables[table][key]
	tx.store.mutex.Unlock()
	if failing {
		return 0, ErrWriteFailed
	}
	if expected != platform.Any && expected != current.version {
		return 0, platform.ErrConflict
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return 0, err
	}
	if tx.writes[table] == nil {
		tx.writes[table] = map[string]pending{}
	}
	tx.writes[table][key] = pending{raw: raw, expected: expected}
	return current.version + 1, nil
}

func (tx *transaction) Delete(table string, key string) error {
	if tx.writes[table] == nil {
		tx.writes[table] = map[string]pending{}
	}
	tx.writes[table][key] = pending{remove: true, expected: platform.Any}
	return nil
}

func (tx *transaction) Lock(table string, key string) error {
	lock := tx.store.lockFor(table, key)
	lock.Lock()
	tx.held = append(tx.held, lock)
	return nil
}

func (tx *transaction) Scan(table string, prefix string, each func(string, json.RawMessage) bool) error {
	tx.store.mutex.Lock()
	keys := make([]string, 0)
	rows := map[string]json.RawMessage{}
	for key, found := range tx.store.tables[table] {
		if strings.HasPrefix(key, prefix) {
			keys = append(keys, key)
			rows[key] = found.raw
		}
	}
	tx.store.mutex.Unlock()
	for key, write := range tx.writes[table] {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		if write.remove {
			delete(rows, key)
			continue
		}
		if _, seen := rows[key]; !seen {
			keys = append(keys, key)
		}
		rows[key] = write.raw
	}
	sort.Strings(keys)
	for _, key := range keys {
		if raw, ok := rows[key]; ok && !each(key, raw) {
			break
		}
	}
	return nil
}

func (tx *transaction) Publish(topic string, message platform.Message) {
	message.Topic = topic
	tx.outbox = append(tx.outbox, message)
}

func (tx *transaction) release() {
	for index := len(tx.held) - 1; index >= 0; index-- {
		tx.held[index].Unlock()
	}
	tx.held = nil
	tx.finished = true
}

// Transaction runs work atomically.
func (store *Store) Transaction(ctx context.Context, work func(platform.Tx) error) error {
	tx := &transaction{store: store, writes: map[string]map[string]pending{}}
	defer func() {
		if !tx.finished {
			tx.release()
		}
	}()
	if err := work(tx); err != nil {
		store.mutex.Lock()
		store.Rollbacks++
		store.mutex.Unlock()
		tx.release()
		return err
	}
	store.mutex.Lock()
	for table, writes := range tx.writes {
		for key, write := range writes {
			if write.expected != platform.Any && store.tables[table][key].version != write.expected {
				store.Rollbacks++
				store.mutex.Unlock()
				tx.release()
				return platform.ErrConflict
			}
		}
	}
	for table, writes := range tx.writes {
		if store.tables[table] == nil {
			store.tables[table] = map[string]row{}
		}
		for key, write := range writes {
			if write.remove {
				delete(store.tables[table], key)
				continue
			}
			store.tables[table][key] = row{write.raw, store.tables[table][key].version + 1}
		}
	}
	store.Commits++
	store.mutex.Unlock()
	tx.release()
	for _, message := range tx.outbox {
		if store.queue != nil {
			if message.TraceID == "" {
				message.TraceID = platform.TraceID(ctx)
			}
			_ = store.queue.Publish(ctx, message.Topic, message)
		}
	}
	return nil
}

// ---- Queue -------------------------------------------------------------------------------------------------------

// Dead is a dead-lettered message.
type Dead struct {
	Message platform.Message
	Reason  string
}

// Queue records what is published and what is dead-lettered.
type Queue struct {
	mutex     sync.Mutex
	Published []platform.Message
	Dead      []Dead
}

func (queue *Queue) Publish(ctx context.Context, topic string, message platform.Message) error {
	queue.mutex.Lock()
	defer queue.mutex.Unlock()
	message.Topic = topic
	if message.TraceID == "" {
		message.TraceID = platform.TraceID(ctx)
	}
	queue.Published = append(queue.Published, message)
	return nil
}

func (queue *Queue) DeadLetter(_ context.Context, message platform.Message, reason string) error {
	queue.mutex.Lock()
	defer queue.mutex.Unlock()
	queue.Dead = append(queue.Dead, Dead{message, reason})
	return nil
}

// On returns the messages published on a topic.
func (queue *Queue) On(topic string) []platform.Message {
	queue.mutex.Lock()
	defer queue.mutex.Unlock()
	var result []platform.Message
	for _, message := range queue.Published {
		if message.Topic == topic {
			result = append(result, message)
		}
	}
	return result
}

// ---- Clock -------------------------------------------------------------------------------------------------------

// Clock is a clock the tests move. Sleep moves it forward at once, and records the wait.
type Clock struct {
	mutex  sync.Mutex
	now    time.Time
	Sleeps []time.Duration
}

// NewClock returns a clock at a fixed time.
func NewClock() *Clock { return &Clock{now: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)} }

func (clock *Clock) Now() time.Time {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	return clock.now
}

func (clock *Clock) Sleep(ctx context.Context, duration time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	clock.Sleeps = append(clock.Sleeps, duration)
	clock.now = clock.now.Add(duration)
	return nil
}

// Advance moves the clock forward.
func (clock *Clock) Advance(duration time.Duration) {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	clock.now = clock.now.Add(duration)
}

// ---- Tokens ------------------------------------------------------------------------------------------------------

// Tokens is a fixed table of tokens.
type Tokens map[string]platform.Identity

func (tokens Tokens) Lookup(token string) (platform.Identity, bool) {
	identity, ok := tokens[token]
	return identity, ok
}

// ---- Logger ------------------------------------------------------------------------------------------------------

// Line is one log line.
type Line struct {
	TraceID string
	Event   string
	Fields  map[string]any
}

// Logger records every line.
type Logger struct {
	mutex sync.Mutex
	Lines []Line
}

func (logger *Logger) Log(ctx context.Context, event string, fields map[string]any) {
	logger.mutex.Lock()
	defer logger.mutex.Unlock()
	logger.Lines = append(logger.Lines, Line{platform.TraceID(ctx), event, fields})
}

// ---- Scripted clients ------------------------------------------------------------------------------------------

// Call is one call a client received.
type Call struct {
	Operation string
	Key       string
	TraceID   string
	At        time.Time
}

// Script decides how a client answers: the next error in Errors, then Always, then success.
type Script struct {
	mutex  sync.Mutex
	Errors []error
	Always error
	Calls  []Call
	Clock  platform.Clock
}

func (script *Script) next(ctx context.Context, operation string, key string) error {
	script.mutex.Lock()
	defer script.mutex.Unlock()
	call := Call{Operation: operation, Key: key, TraceID: platform.TraceID(ctx)}
	if script.Clock != nil {
		call.At = script.Clock.Now()
	}
	script.Calls = append(script.Calls, call)
	if len(script.Errors) > 0 {
		next := script.Errors[0]
		script.Errors = script.Errors[1:]
		if next != nil {
			return next
		}
	}
	return script.Always
}

// Count returns how many calls an operation received, for a key ("" for any key).
func (script *Script) Count(operation string, key string) int {
	script.mutex.Lock()
	defer script.mutex.Unlock()
	count := 0
	for _, call := range script.Calls {
		if call.Operation == operation && (key == "" || call.Key == key) {
			count++
		}
	}
	return count
}

// Provider is a scripted payment provider.
type Provider struct{ Script }

func (provider *Provider) Authorize(ctx context.Context, paymentID string, amount platform.Money) (platform.Receipt, error) {
	if err := provider.next(ctx, "authorize", paymentID); err != nil {
		return platform.Receipt{}, err
	}
	return platform.Receipt{ID: fmt.Sprintf("auth-%s-%d", paymentID, provider.Count("authorize", paymentID)), Status: "authorized"}, nil
}

func (provider *Provider) Void(ctx context.Context, authorizationID string) error {
	return provider.next(ctx, "void", authorizationID)
}

func (provider *Provider) Capture(ctx context.Context, paymentID string, amount platform.Money) (platform.Receipt, error) {
	if err := provider.next(ctx, "capture", paymentID); err != nil {
		return platform.Receipt{}, err
	}
	return platform.Receipt{ID: fmt.Sprintf("rcpt-%s-%d", paymentID, provider.Count("capture", paymentID)), Status: "captured"}, nil
}

func (provider *Provider) Refund(ctx context.Context, paymentID string, amount platform.Money) (platform.Receipt, error) {
	if err := provider.next(ctx, "refund", paymentID); err != nil {
		return platform.Receipt{}, err
	}
	return platform.Receipt{ID: fmt.Sprintf("rfnd-%s-%d", paymentID, provider.Count("refund", paymentID)), Status: "refunded"}, nil
}

// Carrier is a scripted shipping carrier.
type Carrier struct{ Script }

func (carrier *Carrier) Label(ctx context.Context, shipmentID string, address platform.Address) (platform.Label, error) {
	if err := carrier.next(ctx, "label", shipmentID); err != nil {
		return platform.Label{}, err
	}
	return platform.Label{ID: "lbl-" + shipmentID, Carrier: "fastship", URL: "https://labels.example/" + shipmentID}, nil
}

func (carrier *Carrier) Cancel(ctx context.Context, labelID string) error {
	return carrier.next(ctx, "cancel", labelID)
}

func (carrier *Carrier) Track(ctx context.Context, shipmentID string) (string, error) {
	if err := carrier.next(ctx, "track", shipmentID); err != nil {
		return "", err
	}
	return "in-transit", nil
}

// Catalogue is a scripted catalogue. Prices, recommendations (Suggested) and taxes have their own scripts.
type Catalogue struct {
	Prices    Script
	Suggested Script
	Taxes     Script
}

func (catalogue *Catalogue) Price(ctx context.Context, productID string) (platform.Money, error) {
	if err := catalogue.Prices.next(ctx, "price", productID); err != nil {
		return platform.Money{}, err
	}
	return platform.Money{Amount: 1999, Currency: "EUR"}, nil
}

func (catalogue *Catalogue) Recommendations(ctx context.Context, productID string) ([]string, error) {
	if err := catalogue.Suggested.next(ctx, "recommendations", productID); err != nil {
		return nil, err
	}
	return []string{productID + "-a", productID + "-b"}, nil
}

func (catalogue *Catalogue) Tax(ctx context.Context, country string, amount platform.Money) (platform.Money, error) {
	if err := catalogue.Taxes.next(ctx, "tax", country); err != nil {
		return platform.Money{}, err
	}
	return platform.Money{Amount: amount.Amount / 5, Currency: amount.Currency}, nil
}

// Fraud is a scripted fraud service.
type Fraud struct{ Script }

func (fraud *Fraud) Score(ctx context.Context, orderID string, amount platform.Money) (int, error) {
	if err := fraud.next(ctx, "score", orderID); err != nil {
		return 0, err
	}
	return 10, nil
}

// Inventory is a scripted stock service.
type Inventory struct{ Script }

func (inventory *Inventory) Reserve(ctx context.Context, orderID string, sku string, quantity int) (platform.Reservation, error) {
	if err := inventory.next(ctx, "reserve", orderID); err != nil {
		return platform.Reservation{}, err
	}
	return platform.Reservation{ID: fmt.Sprintf("res-%s-%s", orderID, sku), SKU: sku, Quantity: quantity}, nil
}

func (inventory *Inventory) Release(ctx context.Context, reservationID string) error {
	return inventory.next(ctx, "release", reservationID)
}

// Partners is a scripted set of partners: each request answers with the next error of the script, then Always.
type Partners struct {
	Script
	Secrets map[string]string
	Sent    []Sent
}

// Sent is one webhook a partner received.
type Sent struct {
	Partner string
	Webhook platform.Webhook
	TraceID string
}

func (partners *Partners) Secret(partner string) (string, bool) {
	secret, found := partners.Secrets[partner]
	return secret, found
}

func (partners *Partners) Send(ctx context.Context, partner string, webhook platform.Webhook) error {
	if _, found := partners.Secrets[partner]; !found {
		return platform.ErrRejected
	}
	if err := partners.next(ctx, "send", partner); err != nil {
		return err
	}
	partners.mutex.Lock()
	defer partners.mutex.Unlock()
	partners.Sent = append(partners.Sent, Sent{partner, webhook, platform.TraceID(ctx)})
	return nil
}

// Received returns the webhooks that partners received.
func (partners *Partners) Received() []Sent {
	partners.mutex.Lock()
	defer partners.mutex.Unlock()
	return append([]Sent(nil), partners.Sent...)
}

// Scheduler keeps the jobs; Run runs the ones that are due on the clock, for every tenant.
type Scheduler struct {
	mutex   sync.Mutex
	clock   platform.Clock
	tenants []string
	jobs    []*scheduled
}

type scheduled struct {
	name     string
	interval time.Duration
	job      platform.Job
	next     time.Time
}

func (scheduler *Scheduler) Every(name string, interval time.Duration, job platform.Job) {
	scheduler.mutex.Lock()
	defer scheduler.mutex.Unlock()
	scheduler.jobs = append(scheduler.jobs, &scheduled{name, interval, job, scheduler.clock.Now().Add(interval)})
}

// Jobs returns the names of the registered jobs.
func (scheduler *Scheduler) Jobs() []string {
	scheduler.mutex.Lock()
	defer scheduler.mutex.Unlock()
	var names []string
	for _, each := range scheduler.jobs {
		names = append(names, each.name)
	}
	return names
}

// Run runs every job that is due now, once for each tenant, as the platform would. It returns the jobs' errors.
func (scheduler *Scheduler) Run(ctx context.Context) error {
	scheduler.mutex.Lock()
	now := scheduler.clock.Now()
	var due []*scheduled
	for _, each := range scheduler.jobs {
		if !now.Before(each.next) {
			due = append(due, each)
			each.next = now.Add(each.interval)
		}
	}
	tenants := append([]string(nil), scheduler.tenants...)
	scheduler.mutex.Unlock()
	var errs []error
	for _, each := range due {
		for _, tenant := range tenants {
			if err := each.job(ctx, tenant); err != nil {
				errs = append(errs, fmt.Errorf("%s for %s: %w", each.name, tenant, err))
			}
		}
	}
	return errors.Join(errs...)
}

// ---- Everything at once ------------------------------------------------------------------------------------------

// World is a full set of in-memory dependencies, for development and for the tests.
type World struct {
	Clock     *Clock
	Store     *Store
	Queue     *Queue
	Provider  *Provider
	Carrier   *Carrier
	Catalogue *Catalogue
	Fraud     *Fraud
	Inventory *Inventory
	Logger    *Logger
	Tokens    Tokens
	Partners  *Partners
	Scheduler *Scheduler
}

// NewWorld returns a world with three tenants' users, staff and partner keys.
func NewWorld() *World {
	clock := NewClock()
	queue := &Queue{}
	world := &World{
		Clock: clock, Queue: queue, Store: NewStore(queue),
		Provider: &Provider{Script{Clock: clock}}, Carrier: &Carrier{Script{Clock: clock}}, Fraud: &Fraud{Script{Clock: clock}}, Inventory: &Inventory{Script{Clock: clock}},
		Catalogue: &Catalogue{Prices: Script{Clock: clock}, Suggested: Script{Clock: clock}, Taxes: Script{Clock: clock}},
		Logger:    &Logger{},
		Partners:  &Partners{Script: Script{Clock: clock}, Secrets: map[string]string{"partner-1": "secret-one", "partner-2": "secret-two"}},
		Scheduler: &Scheduler{clock: clock, tenants: []string{"acme", "globex"}},
		Tokens: Tokens{
			"token-ana":     {UserID: "ana", Tenant: "acme", Roles: []string{"customer"}},
			"token-bruno":   {UserID: "bruno", Tenant: "acme", Roles: []string{"customer"}},
			"token-carla":   {UserID: "carla", Tenant: "globex", Roles: []string{"customer"}},
			"token-support": {UserID: "sam", Tenant: "acme", Roles: []string{"support"}},
			"token-admin":   {UserID: "ada", Tenant: "acme", Roles: []string{"admin"}},
			"key-partner-1": {UserID: "partner-1", Tenant: "acme", Roles: []string{"partner"}, APIKey: "key-partner-1"},
			"key-partner-2": {UserID: "partner-2", Tenant: "acme", Roles: []string{"partner"}, APIKey: "key-partner-2"},
		},
	}
	return world
}

// Dependencies returns the world as the platform's dependencies.
func (world *World) Dependencies() platform.Dependencies {
	return platform.Dependencies{
		Tokens: world.Tokens, Clock: world.Clock, Store: world.Store, Queue: world.Queue,
		Provider: world.Provider, Carrier: world.Carrier, Catalogue: world.Catalogue, Fraud: world.Fraud, Inventory: world.Inventory, Logger: world.Logger,
		Partners: world.Partners, Scheduler: world.Scheduler,
	}
}
