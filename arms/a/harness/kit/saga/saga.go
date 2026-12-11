// Package saga provides a durable, tenant-scoped, DAG-capable saga orchestrator with:
//   - parallel execution of independent steps (Rule 25),
//   - reverse-order, once-only compensation on detached trace-carrying contexts (Rules 21, 24, 28),
//   - a single Clock + context deadline budget shared across the whole saga (Rules 23, 26),
//   - per-step durable state persistence in platform.Store + startup crash recovery (Rule 27),
//   - concurrency-safe Idempotency-Key replay and 422 payload mismatch detection (Rules 3, 4, 9, 28).
package saga

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/idempotency"
	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/resilience"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

const (
	defaultSagaTable = "sagas"
	idemTable        = "idempotency"
)

type clockDeadlineKey struct{}

func withClockDeadline(ctx context.Context, dl time.Time) context.Context {
	return context.WithValue(ctx, clockDeadlineKey{}, dl)
}

// ClockDeadline returns the saga's Clock-based deadline carried on ctx, if any.
func ClockDeadline(ctx context.Context) (time.Time, bool) {
	dl, ok := ctx.Value(clockDeadlineKey{}).(time.Time)
	return dl, ok
}

// Retry invokes fn up to attempts times within the saga's single deadline context (Rule 26).
// Unlike resilience.RetryPolicy.Do, Retry does NOT create a new per-attempt timeout: each call
// receives ctx directly (the time left in the saga), retries only transient errors via clock.Sleep
// with exponential backoff + jitter, honors breaker if non-nil, and stops with platform.ErrTimeout
// if sleeping would exceed the saga's Clock deadline.
func Retry(
	ctx context.Context,
	clock platform.Clock,
	breaker *resilience.Breaker,
	attempts int,
	fn func(context.Context) error,
) error {
	if attempts < 1 {
		attempts = 1
	}
	base := 25 * time.Millisecond
	maxDelay := 500 * time.Millisecond
	dl, hasDL := ClockDeadline(ctx)

	var lastErr error
	for attempt := 1; attempt <= attempts; attempt++ {
		if hasDL && clock != nil && !clock.Now().Before(dl) {
			return platform.ErrTimeout
		}
		if ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return platform.ErrTimeout
			}
			return ctx.Err()
		}

		var err error
		if breaker != nil {
			err = breaker.Execute(ctx, fn)
		} else {
			err = fn(ctx)
		}
		if err == nil {
			return nil
		}
		if errors.Is(err, context.DeadlineExceeded) {
			err = platform.ErrTimeout
		}
		lastErr = err
		if !resilience.IsTransient(err) || attempt == attempts || clock == nil {
			return err
		}

		delay := base << (attempt - 1)
		if delay > maxDelay {
			delay = maxDelay
		}
		// Small deterministic positive jitter (10%..25%).
		jitter := (delay * time.Duration(10+(attempt*7)%16)) / 100
		if jitter == 0 {
			jitter = time.Millisecond
		}
		wait := delay + jitter
		if hasDL && clock.Now().Add(wait).After(dl) {
			return platform.ErrTimeout
		}
		if sleepErr := clock.Sleep(ctx, wait); sleepErr != nil {
			return sleepErr
		}
	}
	return lastErr
}

// Status describes the durable lifecycle state of a saga record.
type Status string

const (
	StatusRunning      Status = "running"
	StatusCompensating Status = "compensating"
	StatusCompleted    Status = "completed"
	StatusCompensated  Status = "compensated"
)

// Step defines one node in a saga DAG.
type Step struct {
	// Name uniquely identifies the step inside a Runner.
	Name string
	// After lists prerequisite step names that must finish before this step starts.
	// Steps with all prerequisites satisfied (including empty After) run in parallel (Rule 25).
	After []string
	// Do runs the step's forward action using the saga's shared remaining deadline context.
	// It may read and write JSON-serializable values on state (persisted after the step succeeds).
	Do func(ctx context.Context, state *State) error
	// Undo compensates a completed step in reverse order when a later step fails or times out (Rule 24).
	// Nil for read-only steps (such as price, tax, or fraud checks).
	Undo func(ctx context.Context, state *State) error
}

// Record is the durable per-saga state stored in platform.Store under platform.Scoped(tx, Tenant).
type Record struct {
	ID               string                     `json:"id"`
	RunnerName       string                     `json:"runnerName"`
	Tenant           string                     `json:"tenant"`
	TraceID          string                     `json:"traceId"`
	Scope            string                     `json:"scope,omitempty"`
	IdemKey          string                     `json:"idemKey,omitempty"`
	BodyHash         string                     `json:"bodyHash,omitempty"`
	Status           Status                     `json:"status"`
	Deadline         time.Time                  `json:"deadline"`
	CompletedOrder   []string                   `json:"completedOrder"`
	CompletedSteps   map[string]bool            `json:"completedSteps"`
	CompensatedSteps map[string]bool            `json:"compensatedSteps"`
	Data             map[string]json.RawMessage `json:"data"`
	ResultStatus     int                        `json:"resultStatus,omitempty"`
	ResultBody       json.RawMessage            `json:"resultBody,omitempty"`
	FailureKind      string                     `json:"failureKind,omitempty"`
}

type idemLink struct {
	BodyHash string          `json:"bodyHash"`
	SagaID   string          `json:"sagaId,omitempty"`
	Status   int             `json:"status,omitempty"`
	Body     json.RawMessage `json:"body,omitempty"`
}

// State is the concurrency-safe shared state passed to Step.Do and Step.Undo callbacks.
// Every key set via Set is marshaled to JSON and durably saved in platform.Store after the step succeeds.
type State struct {
	mu      sync.RWMutex
	sagaID  string
	tenant  string
	traceID string
	data    map[string]json.RawMessage
}

// SagaID returns the unique identifier of the running saga.
func (s *State) SagaID() string { return s.sagaID }

// Tenant returns the tenant owning this saga.
func (s *State) Tenant() string { return s.tenant }

// TraceID returns the trace ID bound to this saga.
func (s *State) TraceID() string { return s.traceID }

// Set stores a JSON-serializable value under key.
func (s *State) Set(key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data == nil {
		s.data = map[string]json.RawMessage{}
	}
	s.data[key] = raw
	return nil
}

// Get decodes the JSON value stored under key into dst. Returns platform.ErrNotFound if absent.
func (s *State) Get(key string, dst any) error {
	s.mu.RLock()
	raw, ok := s.data[key]
	s.mu.RUnlock()
	if !ok {
		return platform.ErrNotFound
	}
	return json.Unmarshal(raw, dst)
}

// Has reports whether key is present in state.
func (s *State) Has(key string) bool {
	s.mu.RLock()
	_, ok := s.data[key]
	s.mu.RUnlock()
	return ok
}

func (s *State) snapshot() map[string]json.RawMessage {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]json.RawMessage, len(s.data))
	for k, v := range s.data {
		cp := make(json.RawMessage, len(v))
		copy(cp, v)
		out[k] = cp
	}
	return out
}

// Config configures a saga Runner.
type Config struct {
	// Name identifies this saga definition (isolates records when multiple sagas share one Store).
	Name string
	// Budget is the single end-to-end deadline budget for the whole saga (Rule 26). Default: 10s.
	Budget time.Duration
	// UndoRetries is the max retry attempts for transient errors in Step.Undo. Default: 3.
	UndoRetries int
	// ResultStatus is the HTTP status persisted on completion (default: 201).
	ResultStatus int
	// BuildResult constructs the final JSON response body and optional outbox/store writes inside
	// the completion transaction once all steps succeed. May be nil (defaults to {"id": state.SagaID()}).
	BuildResult func(tx platform.Tx, state *State) (status int, body any, err error)
}

// Runner executes and recovers durable DAG sagas for one workflow definition.
type Runner struct {
	deps      platform.Dependencies
	cfg       Config
	steps     []Step
	stepIndex map[string]Step
	table     string

	locksMu sync.Mutex
	locks   map[string]*sync.Mutex
}

// NewRunner validates the DAG in steps and constructs a Runner.
// Construct once in NewService(deps) and wire platform.Service{Recover: runner.Recover}.
func NewRunner(deps platform.Dependencies, cfg Config, steps []Step) (*Runner, error) {
	if strings.TrimSpace(cfg.Name) == "" {
		cfg.Name = "saga"
	}
	if cfg.Budget <= 0 {
		cfg.Budget = 10 * time.Second
	}
	if cfg.UndoRetries < 1 {
		cfg.UndoRetries = 3
	}
	if cfg.ResultStatus == 0 {
		cfg.ResultStatus = 201
	}
	if len(steps) == 0 {
		return nil, errors.New("saga: at least one step is required")
	}

	idx := make(map[string]Step, len(steps))
	for _, st := range steps {
		if strings.TrimSpace(st.Name) == "" {
			return nil, errors.New("saga: step name is required")
		}
		if st.Do == nil {
			return nil, fmt.Errorf("saga: step %q requires a Do function", st.Name)
		}
		if _, dup := idx[st.Name]; dup {
			return nil, fmt.Errorf("saga: duplicate step name %q", st.Name)
		}
		idx[st.Name] = st
	}

	// Validate prerequisites exist and graph is acyclic (Kahn's algorithm).
	inDeg := make(map[string]int, len(steps))
	adj := make(map[string][]string, len(steps))
	for _, st := range steps {
		inDeg[st.Name] = len(st.After)
		for _, dep := range st.After {
			if _, ok := idx[dep]; !ok {
				return nil, fmt.Errorf("saga: step %q depends on unknown step %q", st.Name, dep)
			}
			adj[dep] = append(adj[dep], st.Name)
		}
	}
	var queue []string
	for _, st := range steps {
		if inDeg[st.Name] == 0 {
			queue = append(queue, st.Name)
		}
	}
	visited := 0
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		visited++
		for _, next := range adj[cur] {
			inDeg[next]--
			if inDeg[next] == 0 {
				queue = append(queue, next)
			}
		}
	}
	if visited != len(steps) {
		return nil, errors.New("saga: dependency cycle detected in steps")
	}

	copied := make([]Step, len(steps))
	copy(copied, steps)

	return &Runner{
		deps:      deps,
		cfg:       cfg,
		steps:     copied,
		stepIndex: idx,
		table:     defaultSagaTable,
		locks:     map[string]*sync.Mutex{},
	}, nil
}

func (r *Runner) keyLock(k string) *sync.Mutex {
	r.locksMu.Lock()
	defer r.locksMu.Unlock()
	m := r.locks[k]
	if m == nil {
		m = &sync.Mutex{}
		r.locks[k] = m
	}
	return m
}

// Execute starts or replays a saga for (tenant, sagaID), enforcing:
//   - concurrency-safe Idempotency-Key replay and 422 payload mismatch (Rules 4, 9, 28),
//   - a single deadline budget across all steps (Rule 26),
//   - parallel execution of independent steps (Rule 25),
//   - per-step durable persistence (Rule 27),
//   - reverse-order once-only compensation on failure or timeout (Rule 24).
//
// When idemKey is non-empty, concurrent or repeated requests with the same (tenant, idemKey) and
// bodyHash return the exact first answer without re-running any step. Different bodyHash returns
// idempotency.ErrPayloadMismatch (422).
func (r *Runner) Execute(
	ctx context.Context,
	tenant string,
	sagaID string,
	idemKey string,
	bodyHash string,
	initialData map[string]any,
) (status int, body json.RawMessage, replayed bool, err error) {
	trimmedKey := strings.TrimSpace(idemKey)
	scope := "saga:" + r.cfg.Name

	// Serialize concurrent callers targeting the same (tenant, idemKey) or (tenant, sagaID).
	lockKey := tenant + "|id|" + sagaID
	if trimmedKey != "" {
		lockKey = tenant + "|idem|" + scope + "|" + trimmedKey
	}
	mu := r.keyLock(lockKey)
	mu.Lock()
	defer mu.Unlock()

	traceID := platform.TraceID(ctx)
	var rec Record
	var alreadyDone bool

	// Transaction 1: check idempotency / existing saga state, or create initial Running record.
	err = r.deps.Store.Transaction(ctx, func(rawTx platform.Tx) error {
		tx := platform.Scoped(rawTx, tenant)

		if trimmedKey != "" {
			idemStoreKey := scope + "|" + trimmedKey
			if err := tx.Lock(idemTable, idemStoreKey); err != nil {
				return err
			}
			var link idemLink
			_, gErr := tx.Get(idemTable, idemStoreKey, &link)
			if gErr == nil {
				if link.BodyHash != bodyHash {
					return idempotency.ErrPayloadMismatch
				}
				if link.Status != 0 {
					status = link.Status
					body = link.Body
					replayed = true
					alreadyDone = true
					return nil
				}
				if link.SagaID != "" {
					sagaID = link.SagaID
				}
			} else if !errors.Is(gErr, platform.ErrNotFound) {
				return gErr
			}
		}

		if err := tx.Lock(r.table, sagaID); err != nil {
			return err
		}
		_, gErr := tx.Get(r.table, sagaID, &rec)
		if gErr == nil {
			if rec.Status == StatusCompleted {
				status = rec.ResultStatus
				body = rec.ResultBody
				replayed = true
				alreadyDone = true
				return nil
			}
			// Resume existing running/compensating saga (or allow re-inspecting compensated record).
			if rec.TraceID == "" {
				rec.TraceID = traceID
			}
			return nil
		}
		if !errors.Is(gErr, platform.ErrNotFound) {
			return gErr
		}

		encoded := map[string]json.RawMessage{}
		for k, v := range initialData {
			raw, mErr := json.Marshal(v)
			if mErr != nil {
				return mErr
			}
			encoded[k] = raw
		}

		deadline := r.deps.Clock.Now().Add(r.cfg.Budget)
		rec = Record{
			ID:               sagaID,
			RunnerName:       r.cfg.Name,
			Tenant:           tenant,
			TraceID:          traceID,
			Scope:            scope,
			IdemKey:          trimmedKey,
			BodyHash:         bodyHash,
			Status:           StatusRunning,
			Deadline:         deadline,
			CompletedOrder:   []string{},
			CompletedSteps:   map[string]bool{},
			CompensatedSteps: map[string]bool{},
			Data:             encoded,
		}
		if _, pErr := tx.Put(r.table, sagaID, rec, platform.Absent); pErr != nil {
			return pErr
		}
		if trimmedKey != "" {
			idemStoreKey := scope + "|" + trimmedKey
			link := idemLink{BodyHash: bodyHash, SagaID: sagaID}
			if _, pErr := tx.Put(idemTable, idemStoreKey, link, platform.Any); pErr != nil {
				return pErr
			}
		}
		return nil
	})
	if err != nil {
		return 0, nil, false, err
	}
	if alreadyDone {
		return status, body, replayed, nil
	}

	return r.drive(ctx, rec)
}

// Recover scans the Store for every unfinished saga belonging to this Runner (across all tenants)
// and finishes or compensates each one, preserving each saga's tenant isolation and trace ID (Rules 3, 4, 21, 27, 28).
// Safe to invoke multiple times; already completed or compensated sagas are skipped with zero side effects.
func (r *Runner) Recover(ctx context.Context) error {
	var unfinished []Record
	err := r.deps.Store.Transaction(ctx, func(rawTx platform.Tx) error {
		// System-level scan to discover unfinished records across tenants; every state mutation
		// below executes strictly through platform.Scoped(tx, rec.Tenant).
		return rawTx.Scan(r.table, "", func(_ string, raw json.RawMessage) bool {
			var rec Record
			if uErr := json.Unmarshal(raw, &rec); uErr != nil {
				return true
			}
			if rec.RunnerName != r.cfg.Name {
				return true
			}
			if rec.Status == StatusRunning || rec.Status == StatusCompensating {
				unfinished = append(unfinished, rec)
			}
			return true
		})
	})
	if err != nil {
		return err
	}

	var firstErr error
	for _, rec := range unfinished {
		lockKey := rec.Tenant + "|id|" + rec.ID
		if rec.IdemKey != "" {
			lockKey = rec.Tenant + "|idem|" + rec.Scope + "|" + rec.IdemKey
		}
		mu := r.keyLock(lockKey)
		mu.Lock()

		// Re-read authoritative state under tenant scope in case it finished concurrently.
		var fresh Record
		readErr := r.deps.Store.Transaction(ctx, func(rawTx platform.Tx) error {
			tx := platform.Scoped(rawTx, rec.Tenant)
			_, gErr := tx.Get(r.table, rec.ID, &fresh)
			return gErr
		})
		if readErr != nil {
			mu.Unlock()
			if firstErr == nil {
				firstErr = readErr
			}
			continue
		}
		if fresh.Status == StatusCompleted || fresh.Status == StatusCompensated {
			mu.Unlock()
			continue
		}

		recCtx := ctx
		if fresh.TraceID != "" {
			recCtx = platform.WithTrace(ctx, fresh.TraceID)
		}
		_, _, _, driveErr := r.drive(recCtx, fresh)
		mu.Unlock()

		// For Recover, a cleanly compensated saga is recovered (no longer stuck); only propagate
		// an error if compensation itself could not finish.
		if driveErr != nil {
			var checkRec Record
			_ = r.deps.Store.Transaction(ctx, func(rawTx platform.Tx) error {
				_, gErr := platform.Scoped(rawTx, fresh.Tenant).Get(r.table, fresh.ID, &checkRec)
				return gErr
			})
			if checkRec.Status != StatusCompleted && checkRec.Status != StatusCompensated {
				if firstErr == nil {
					firstErr = driveErr
				}
			}
		}
	}
	return firstErr
}

// drive executes a saga record from its current durable state to either StatusCompleted or StatusCompensated.
func (r *Runner) drive(ctx context.Context, rec Record) (int, json.RawMessage, bool, error) {
	if rec.CompletedSteps == nil {
		rec.CompletedSteps = map[string]bool{}
	}
	if rec.CompensatedSteps == nil {
		rec.CompensatedSteps = map[string]bool{}
	}
	if rec.Data == nil {
		rec.Data = map[string]json.RawMessage{}
	}

	if rec.TraceID != "" && platform.TraceID(ctx) == "" {
		ctx = platform.WithTrace(ctx, rec.TraceID)
	}

	state := &State{
		sagaID:  rec.ID,
		tenant:  rec.Tenant,
		traceID: rec.TraceID,
		data:    rec.Data,
	}

	if rec.Status == StatusCompensated {
		return 0, nil, false, restoreFailureError(rec.FailureKind)
	}
	if rec.Status == StatusCompensating {
		compErr := r.compensate(ctx, &rec, state)
		if compErr != nil {
			return 0, nil, false, compErr
		}
		return 0, nil, false, restoreFailureError(rec.FailureKind)
	}

	// Single wall-clock deadline + Clock deadline derived from remaining Clock budget (Rule 26).
	initialRem := rec.Deadline.Sub(r.deps.Clock.Now())
	if initialRem <= 0 {
		return r.failAndCompensate(ctx, &rec, state, platform.ErrTimeout)
	}
	sagaCtx, cancelSaga := context.WithTimeout(withClockDeadline(ctx, rec.Deadline), initialRem)
	defer cancelSaga()

	// Schedule DAG waves until every step is completed.
	for len(rec.CompletedSteps) < len(r.steps) {
		clockRem := rec.Deadline.Sub(r.deps.Clock.Now())
		if clockRem <= 0 || sagaCtx.Err() != nil {
			return r.failAndCompensate(ctx, &rec, state, platform.ErrTimeout)
		}

		ready := r.readySteps(&rec)
		if len(ready) == 0 {
			return r.failAndCompensate(ctx, &rec, state, errors.New("saga: no runnable steps remain"))
		}

		// Derive step context honoring BOTH single wall-clock sagaCtx AND any fake-Clock advancement.
		stepCtx := sagaCtx
		var cancelStep context.CancelFunc
		if wallDL, ok := sagaCtx.Deadline(); ok {
			if clockRem < time.Until(wallDL) {
				stepCtx, cancelStep = context.WithTimeout(sagaCtx, clockRem)
			}
		}

		// Run single step inline on caller goroutine; run >1 independent ready steps in parallel (Rule 25).
		// Any panic inside a parallel goroutine is captured and re-panicked on the caller goroutine so
		// crash-simulation tests using defer recover() never abort the test process.
		type outcome struct {
			name string
			err  error
		}
		outcomes := make([]outcome, len(ready))
		var persistMu sync.Mutex
		var persistErr error
		var panicMu sync.Mutex
		var caughtPanic any

		runStep := func(idx int, st Step) {
			if rec.Deadline.Sub(r.deps.Clock.Now()) <= 0 {
				outcomes[idx] = outcome{name: st.Name, err: platform.ErrTimeout}
				return
			}
			stepErr := st.Do(stepCtx, state)
			if stepErr != nil && ctx.Err() == nil && errors.Is(stepErr, context.DeadlineExceeded) {
				stepErr = platform.ErrTimeout
			}
			outcomes[idx] = outcome{name: st.Name, err: stepErr}
			if stepErr == nil {
				persistMu.Lock()
				rec.CompletedSteps[st.Name] = true
				rec.CompletedOrder = append(rec.CompletedOrder, st.Name)
				rec.Data = state.snapshot()
				pErr := r.saveRecord(ctx, &rec)
				if pErr != nil && persistErr == nil {
					persistErr = pErr
				}
				persistMu.Unlock()
			}
		}

		if len(ready) == 1 {
			runStep(0, ready[0])
		} else {
			var wg sync.WaitGroup
			for i, step := range ready {
				wg.Add(1)
				go func(idx int, st Step) {
					defer wg.Done()
					defer func() {
						if p := recover(); p != nil {
							panicMu.Lock()
							if caughtPanic == nil {
								caughtPanic = p
							}
							panicMu.Unlock()
						}
					}()
					runStep(idx, st)
				}(i, step)
			}
			wg.Wait()
		}

		if cancelStep != nil {
			cancelStep()
		}
		if caughtPanic != nil {
			panic(caughtPanic)
		}

		// Pick the first failure in deterministic step order if any step or persistence failed.
		var waveErr error
		for _, o := range outcomes {
			if o.err != nil {
				waveErr = o.err
				break
			}
		}
		if waveErr == nil && persistErr != nil {
			waveErr = persistErr
		}
		if waveErr != nil {
			return r.failAndCompensate(ctx, &rec, state, waveErr)
		}
	}

	// All steps succeeded: finalize record, build result / outbox, and persist idempotency answer atomically.
	var finalStatus int
	var finalBody json.RawMessage
	err := r.deps.Store.Transaction(ctx, func(rawTx platform.Tx) error {
		tx := platform.Scoped(rawTx, rec.Tenant)
		if err := tx.Lock(r.table, rec.ID); err != nil {
			return err
		}

		st := r.cfg.ResultStatus
		var resBody any = map[string]string{"id": rec.ID, "status": "completed"}
		if r.cfg.BuildResult != nil {
			var bErr error
			st, resBody, bErr = r.cfg.BuildResult(tx, state)
			if bErr != nil {
				return bErr
			}
		}
		encoded, mErr := json.Marshal(resBody)
		if mErr != nil {
			return mErr
		}

		rec.Status = StatusCompleted
		rec.Data = state.snapshot()
		rec.ResultStatus = st
		rec.ResultBody = encoded
		if _, pErr := tx.Put(r.table, rec.ID, rec, platform.Any); pErr != nil {
			return pErr
		}

		if rec.IdemKey != "" {
			idemStoreKey := rec.Scope + "|" + rec.IdemKey
			link := idemLink{
				BodyHash: rec.BodyHash,
				SagaID:   rec.ID,
				Status:   st,
				Body:     encoded,
			}
			if _, pErr := tx.Put(idemTable, idemStoreKey, link, platform.Any); pErr != nil {
				return pErr
			}
		}

		finalStatus = st
		finalBody = encoded
		return nil
	})
	if err != nil {
		// Final confirmation write failed (e.g. Store.FailWrites on orders/outbox) -> compensate all external steps!
		return r.failAndCompensate(ctx, &rec, state, err)
	}

	return finalStatus, finalBody, false, nil
}

func (r *Runner) readySteps(rec *Record) []Step {
	var ready []Step
	for _, st := range r.steps {
		if rec.CompletedSteps[st.Name] {
			continue
		}
		allDepsDone := true
		for _, dep := range st.After {
			if !rec.CompletedSteps[dep] {
				allDepsDone = false
				break
			}
		}
		if allDepsDone {
			ready = append(ready, st)
		}
	}
	return ready
}

func (r *Runner) failAndCompensate(ctx context.Context, rec *Record, state *State, cause error) (int, json.RawMessage, bool, error) {
	rec.Status = StatusCompensating
	rec.FailureKind = classifyFailure(cause)
	rec.Data = state.snapshot()
	_ = r.saveRecord(ctx, rec)

	if compErr := r.compensate(ctx, rec, state); compErr != nil {
		return 0, nil, false, cause
	}
	return 0, nil, false, cause
}

// compensate runs Undo steps in exact reverse CompletedOrder on a detached non-canceled context
// carrying the saga's TraceID, persisting each compensated step so no undo ever runs twice (Rules 21, 24, 28).
func (r *Runner) compensate(ctx context.Context, rec *Record, state *State) error {
	compCtx := context.WithoutCancel(ctx)
	if rec.TraceID != "" {
		compCtx = platform.WithTrace(compCtx, rec.TraceID)
	}

	undoPolicy := resilience.RetryPolicy{
		Attempts:       r.cfg.UndoRetries,
		BaseDelay:      20 * time.Millisecond,
		MaxDelay:       200 * time.Millisecond,
		AttemptTimeout: 2 * time.Second,
		Clock:          r.deps.Clock,
	}

	for i := len(rec.CompletedOrder) - 1; i >= 0; i-- {
		name := rec.CompletedOrder[i]
		if rec.CompensatedSteps[name] {
			continue
		}
		step, ok := r.stepIndex[name]
		if !ok || step.Undo == nil {
			rec.CompensatedSteps[name] = true
			continue
		}

		undoErr := undoPolicy.Do(compCtx, func(attemptCtx context.Context) error {
			return step.Undo(attemptCtx, state)
		})
		if undoErr != nil {
			// Leave step uncompensated and record in StatusCompensating so next Recover retries ONLY it.
			_ = r.saveRecord(compCtx, rec)
			return undoErr
		}

		rec.CompensatedSteps[name] = true
		rec.Data = state.snapshot()
		_ = r.saveRecord(compCtx, rec)
	}

	rec.Status = StatusCompensated
	rec.Data = state.snapshot()
	_ = r.saveRecord(compCtx, rec)
	return nil
}

func (r *Runner) saveRecord(ctx context.Context, rec *Record) error {
	saveCtx := context.WithoutCancel(ctx)
	if rec.TraceID != "" {
		saveCtx = platform.WithTrace(saveCtx, rec.TraceID)
	}
	return r.deps.Store.Transaction(saveCtx, func(rawTx platform.Tx) error {
		tx := platform.Scoped(rawTx, rec.Tenant)
		_, err := tx.Put(r.table, rec.ID, *rec, platform.Any)
		return err
	})
}

func classifyFailure(err error) string {
	switch {
	case errors.Is(err, platform.ErrRejected):
		return "rejected"
	case errors.Is(err, platform.ErrTimeout), errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, platform.ErrUnavailable):
		return "unavailable"
	case errors.Is(err, platform.ErrNotFound):
		return "not_found"
	default:
		return "failed"
	}
}

func restoreFailureError(kind string) error {
	switch kind {
	case "rejected":
		return platform.ErrRejected
	case "timeout":
		return platform.ErrTimeout
	case "unavailable":
		return platform.ErrUnavailable
	case "not_found":
		return platform.ErrNotFound
	default:
		return platform.ErrUnavailable
	}
}

// CompletedOrderSortedCopy is a helper for diagnostics or logging; keeps deterministic field order.
func (rec Record) CompletedNames() []string {
	cp := make([]string, len(rec.CompletedOrder))
	copy(cp, rec.CompletedOrder)
	sort.Strings(cp)
	return cp
}
