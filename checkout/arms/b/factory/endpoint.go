package factory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

// ---- The service ------------------------------------------------------------------------------------------------

// Service collects what the features register: routes, consumers, and work to stop.
type Service struct {
	Mux       *http.ServeMux
	Consumers map[string]platform.Handler
	routes    map[string]bool
	stops     []func()
}

// Mount is what the build writes for each feature: it adds the feature to the service.
type Mount func(runtime *Runtime, service *Service) error

// Build makes the service from features. One runtime serves them all, so breakers and rate limits are shared by
// the whole service. A feature that cannot register is a mistake in feature.json, so Build panics at start.
func Build(deps platform.Dependencies, mounts ...Mount) platform.Service {
	runtime := New(deps)
	service := &Service{Mux: http.NewServeMux(), Consumers: map[string]platform.Handler{}, routes: map[string]bool{}}
	for _, mount := range mounts {
		if err := mount(runtime, service); err != nil {
			panic(err)
		}
	}
	return platform.Service{
		HTTP:      service.Mux,
		Consumers: service.Consumers,
		Stop: func() {
			for _, stop := range service.stops {
				stop()
			}
		},
		Recover: runtime.Recover,
	}
}

func (service *Service) route(route string, handler http.HandlerFunc) error {
	if service.routes[route] {
		return fmt.Errorf("two features answer %s", route)
	}
	service.routes[route] = true
	service.Mux.HandleFunc(route, handler)
	return nil
}

func (service *Service) consume(topic string, handler platform.Handler) error {
	if service.Consumers[topic] != nil {
		return fmt.Errorf("two features consume %s", topic)
	}
	service.Consumers[topic] = handler
	return nil
}

// ---- Settings from feature.json ----------------------------------------------------------------------------------

// Source is the resource a request acts on: a row of a table, or a read model, whose key is a path parameter.
type Source struct {
	Table string
	View  string
	Param string
}

// Allowance is the rate limit of one caller: Burst requests at once, refilled at Rate a second (rule 16).
type Allowance struct {
	Rate  float64
	Burst float64
}

// Capacity is how much background work may wait, and how many workers do it (rule 17).
type Capacity struct {
	Waiting int
	Workers int
}

// ---- An HTTP feature ----------------------------------------------------------------------------------------------

// Endpoint is one HTTP feature. I is the input, R the resource (struct{} when there is none), O the output. The
// build fills the settings from feature.json and the functions from contracts.go. Exactly one of Steps, Apply,
// Claim and Process is set.
type Endpoint[I, R, O any] struct {
	Name       string
	Route      string // "POST /payments/{id}/capture"
	Roles      []string
	Status     int
	Allowance  *Allowance
	Resource   *Source
	Idempotent bool
	Policies   map[string]Policy
	Capacity   *Capacity

	Bind      func(input *I, request *http.Request) error // path and query parameters
	Validate  func(input I) error
	Authorize func(caller platform.Identity, resource R, input I) error
	Same      func(input I) any
	Transient Transient
	Steps     func(ctx context.Context, env Env, resource R, input I) (O, error)
	Apply     func(ctx context.Context, env Env, resource R, input I) (R, O, error)
	Claim     func(ctx context.Context, env Env, resource R, input I) (R, O, error)
	Process   func(ctx context.Context, env Env, input I) error
	Optional  func(ctx context.Context, services Services, resource R, input I, output *O) error
}

// ErrStale means the caller's version is not the current one (rule 7).
var ErrStale = Status{http.StatusPreconditionFailed, "the resource changed; read it again"}

// Serve registers the endpoint.
func Serve[I, R, O any](runtime *Runtime, service *Service, endpoint Endpoint[I, R, O]) error {
	if err := endpoint.check(); err != nil {
		return fmt.Errorf("%s: %w", endpoint.Name, err)
	}
	if endpoint.Status == 0 {
		endpoint.Status = http.StatusOK
	}
	var limiter *Limiter
	if endpoint.Allowance != nil {
		limiter = runtime.Limiter(endpoint.Name, endpoint.Allowance.Rate, endpoint.Allowance.Burst)
	}
	services := runtime.resilient(endpoint.Policies, endpoint.Transient)
	var workers *Workers[job[I]]
	if endpoint.Process != nil {
		workers = NewWorkers(endpoint.Capacity.Waiting, endpoint.Capacity.Workers, func(_ context.Context, item job[I]) error {
			return endpoint.process(runtime, services, item)
		})
		service.stops = append(service.stops, workers.Stop)
	}
	return service.route(endpoint.Route, func(writer http.ResponseWriter, request *http.Request) {
		ctx := Trace(request.Context(), request)
		writer.Header().Set(platform.TraceHeader, platform.TraceID(ctx))
		var caller platform.Identity
		status := endpoint.serve(ctx, runtime, services, limiter, workers, &caller, writer, request)
		runtime.Log(ctx, endpoint.Name, caller.Tenant, status, map[string]any{"route": endpoint.Route, "caller": caller.UserID})
	})
}

func (endpoint Endpoint[I, R, O]) check() error {
	works := 0
	for _, set := range []bool{endpoint.Steps != nil, endpoint.Apply != nil, endpoint.Claim != nil, endpoint.Process != nil} {
		if set {
			works++
		}
	}
	switch {
	case works != 1:
		return errors.New("exactly one of Steps, Apply, Claim and Process is needed")
	case endpoint.Validate == nil || endpoint.Authorize == nil:
		return errors.New("the Validate and Authorize contracts are needed")
	case (endpoint.Apply != nil || endpoint.Claim != nil) && (endpoint.Resource == nil || endpoint.Resource.Table == ""):
		return errors.New("to change a resource with Apply or Claim, feature.json needs a resource with a table")
	case endpoint.Process != nil && (endpoint.Capacity == nil || endpoint.Capacity.Waiting < 1 || endpoint.Resource != nil || endpoint.Idempotent):
		return errors.New("a Process endpoint needs a capacity, and no resource or idempotency")
	case endpoint.Optional != nil && endpoint.Idempotent:
		return errors.New("an idempotent feature stores its answer, so it cannot leave optional parts out")
	case endpoint.Resource != nil && endpoint.Resource.Param == "":
		return errors.New("the resource needs the path parameter that holds its key")
	}
	return nil
}

func (endpoint Endpoint[I, R, O]) serve(ctx context.Context, runtime *Runtime, services Services, limiter *Limiter, workers *Workers[job[I]],
	caller *platform.Identity, writer http.ResponseWriter, request *http.Request) int {
	identity, err := runtime.Identify(request)
	if err != nil {
		return Fail(writer, err)
	}
	*caller = identity
	if roleError := Require(identity, endpoint.Roles); roleError != nil {
		return Fail(writer, roleError)
	}
	if limiter != nil {
		if allowanceError := limiter.Allow(identity); allowanceError != nil {
			return Fail(writer, allowanceError)
		}
	}
	var input I
	if request.Method == http.MethodPost || request.Method == http.MethodPut || request.Method == http.MethodPatch {
		if _, decodeError := Decode(request, &input); decodeError != nil {
			return Fail(writer, decodeError)
		}
	}
	if endpoint.Bind != nil {
		if bindError := endpoint.Bind(&input, request); bindError != nil {
			return Fail(writer, bindError)
		}
	}
	if validationError := endpoint.Validate(input); validationError != nil {
		return Fail(writer, validationError)
	}
	if endpoint.Resource == nil {
		var none R
		if authorizationError := endpoint.Authorize(identity, none, input); authorizationError != nil {
			return Fail(writer, authorizationError)
		}
	}
	if workers != nil {
		if submissionError := workers.Submit(job[I]{traceID: platform.TraceID(ctx), caller: identity, input: input}); submissionError != nil {
			return Fail(writer, submissionError)
		}
		Reply(writer, http.StatusAccepted, map[string]bool{"accepted": true})
		return http.StatusAccepted
	}
	var expected int64
	if endpoint.Apply != nil {
		if expected, err = IfMatch(request); err != nil {
			return Fail(writer, err)
		}
	}
	var output O
	var loaded R
	var version int64
	work := func(raw platform.Tx) (int, any, error) {
		env := Env{Tx: traced{raw, ctx}, Caller: identity, Services: services}
		var resource R
		var current int64
		if source := endpoint.Resource; source != nil {
			key := request.PathValue(source.Param)
			if endpoint.Claim != nil {
				if lockError := raw.Lock(source.Table, key); lockError != nil {
					return 0, nil, lockError
				}
			}
			var loadError error
			if source.Table != "" {
				current, loadError = raw.Get(source.Table, key, &resource)
			} else {
				resource, current, loadError = Read[R](raw, source.View, key)
			}
			if errors.Is(loadError, platform.ErrNotFound) {
				return 0, nil, NotFound("not found")
			} else if loadError != nil {
				return 0, nil, loadError
			}
			if authorizationError := endpoint.Authorize(identity, resource, input); authorizationError != nil {
				return 0, nil, authorizationError
			}
			version, loaded = current, resource
			switch {
			case endpoint.Apply != nil:
				if current != expected {
					return 0, nil, ErrStale
				}
				next, result, applyError := endpoint.Apply(ctx, env, resource, input)
				if applyError != nil {
					return 0, nil, applyError
				}
				var writeError error
				if version, writeError = raw.Put(source.Table, key, next, current); errors.Is(writeError, platform.ErrConflict) {
					return 0, nil, ErrStale
				} else if writeError != nil {
					return 0, nil, writeError
				}
				output = result
				return endpoint.Status, result, nil
			case endpoint.Claim != nil:
				next, result, claimError := endpoint.Claim(ctx, env, resource, input)
				if claimError != nil {
					return 0, nil, claimError
				}
				var writeError error
				if version, writeError = raw.Put(source.Table, key, next, platform.Any); writeError != nil {
					return 0, nil, writeError
				}
				output = result
				return endpoint.Status, result, nil
			}
		}
		result, stepsError := endpoint.Steps(ctx, env, resource, input)
		if stepsError != nil {
			return 0, nil, stepsError
		}
		output = result
		return endpoint.Status, result, nil
	}
	var status int
	var body json.RawMessage
	if endpoint.Idempotent {
		key := strings.TrimSpace(request.Header.Get("Idempotency-Key"))
		same := any(input)
		if endpoint.Same != nil {
			same = endpoint.Same(input)
		}
		status, body, err = runtime.Once(ctx, identity.Tenant, endpoint.Name, key, Fingerprint(same), work)
		if err != nil {
			return Fail(writer, endpoint.stale(err))
		}
	} else {
		err = runtime.Deps.Store.Transaction(ctx, func(raw platform.Tx) error {
			var answer any
			var workError error
			status, answer, workError = work(platform.Scoped(raw, identity.Tenant))
			if workError != nil {
				return workError
			}
			var encodingError error
			body, encodingError = json.Marshal(answer)
			return encodingError
		})
		if err != nil {
			return Fail(writer, endpoint.stale(err))
		}
	}
	if endpoint.Optional != nil {
		if optionalError := endpoint.Optional(ctx, services, loaded, input, &output); optionalError != nil {
			// The feature answers without the optional part, and says so (rule 15).
			if body, err = degraded(output); err != nil {
				return Fail(writer, err)
			}
		} else if body, err = json.Marshal(output); err != nil {
			return Fail(writer, err)
		}
	}
	if endpoint.Resource != nil && endpoint.Resource.Table != "" && version > 0 {
		writer.Header().Set("ETag", strconv.Quote(strconv.FormatInt(version, 10)))
	}
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	// The status is already committed, so a write failure cannot change the answer.
	_, _ = writer.Write(append(body, '\n'))
	return status
}

// stale maps a conflict at commit to 412 for a versioned change: another request changed the resource first.
func (endpoint Endpoint[I, R, O]) stale(err error) error {
	if endpoint.Apply != nil && errors.Is(err, platform.ErrConflict) {
		return ErrStale
	}
	return err
}

// degraded encodes the output with "degraded": true.
func degraded(output any) (json.RawMessage, error) {
	encoded, err := json.Marshal(output)
	if err != nil {
		return nil, err
	}
	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal(encoded, &fields); err != nil {
		return nil, errors.New("an output with an optional part must be a struct")
	}
	fields["degraded"] = json.RawMessage("true")
	return json.Marshal(fields)
}

// job is one accepted item of background work.
type job[I any] struct {
	traceID string
	caller  platform.Identity
	input   I
}

func (endpoint Endpoint[I, R, O]) process(runtime *Runtime, services Services, item job[I]) error {
	ctx := platform.WithTrace(context.Background(), item.traceID)
	err := runtime.Deps.Store.Transaction(ctx, func(raw platform.Tx) error {
		tx := platform.Scoped(raw, item.caller.Tenant)
		return endpoint.Process(ctx, Env{Tx: traced{tx, ctx}, Caller: item.caller, Services: services}, item.input)
	})
	status, _ := Answer(err)
	runtime.Log(ctx, endpoint.Name+" (work)", item.caller.Tenant, status, map[string]any{"caller": item.caller.UserID})
	return err
}

// ---- Path and query parameters ------------------------------------------------------------------------------------

// Text reads a path or query parameter.
func Text(request *http.Request, path string, query string) string {
	if path != "" {
		return request.PathValue(path)
	}
	return request.URL.Query().Get(query)
}

// Number reads a whole-number path or query parameter. An empty one is 0; a wrong one names the field (400).
func Number(request *http.Request, path string, query string) (int64, error) {
	text := Text(request, path, query)
	if text == "" {
		return 0, nil
	}
	number, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0, platform.FieldError{Field: path + query, Message: "must be a whole number"}
	}
	return number, nil
}

// ---- A saga behind an HTTP route ------------------------------------------------------------------------------------

// SagaEndpoint is an HTTP feature that runs a saga. It always takes an Idempotency-Key (rule 28).
type SagaEndpoint[I, S, O any] struct {
	Name      string
	Route     string
	Roles     []string
	Status    int
	Allowance *Allowance
	Deadline  time.Duration

	Bind      func(input *I, request *http.Request) error
	Validate  func(input I) error
	Authorize func(caller platform.Identity, input I) error
	Same      func(input I) any
	Begin     func(caller platform.Identity, input I) S
	Steps     []Step[S]
	Finish    func(ctx context.Context, env Env, id string, state S) (O, error)
}

// SagaStep makes a saga step from a contract. The contract gets the plain services and the step's stable key.
func SagaStep[S any](runtime *Runtime, name string, after []string, dependency string, policies map[string]Policy, transient Transient,
	do func(ctx context.Context, services Services, key string, state *S) error,
	undo func(ctx context.Context, services Services, key string, state S) error) Step[S] {
	services := runtime.plain()
	step := Step[S]{Name: name, After: after, Policy: policyOf(policies, dependency), Transient: transient,
		Do: func(ctx context.Context, state *S) error { return do(ctx, services, StepKey(ctx), state) }}
	if undo != nil {
		step.Undo = func(ctx context.Context, state S) error { return undo(ctx, services, StepKey(ctx), state) }
	}
	return step
}

// ServeSaga registers the saga's route and the saga, so Recover finds its unfinished runs.
func ServeSaga[I, S, O any](runtime *Runtime, service *Service, endpoint SagaEndpoint[I, S, O]) error {
	if endpoint.Validate == nil || endpoint.Authorize == nil || endpoint.Begin == nil || endpoint.Finish == nil {
		return fmt.Errorf("%s: Validate, Authorize, Begin and Finish are needed", endpoint.Name)
	}
	if endpoint.Status == 0 {
		endpoint.Status = http.StatusCreated
	}
	services := runtime.plain()
	runner, err := Register(runtime, Saga[S]{Name: endpoint.Name, Deadline: endpoint.Deadline, Steps: endpoint.Steps,
		Finish: func(ctx context.Context, tx platform.Tx, id string, state S) (int, any, error) {
			tenant, _ := ctx.Value(tenantContext{}).(string)
			output, err := endpoint.Finish(ctx, Env{Tx: traced{tx, ctx}, Caller: platform.Identity{Tenant: tenant}, Services: services}, id, state)
			return endpoint.Status, output, err
		}})
	if err != nil {
		return err
	}
	var limiter *Limiter
	if endpoint.Allowance != nil {
		limiter = runtime.Limiter(endpoint.Name, endpoint.Allowance.Rate, endpoint.Allowance.Burst)
	}
	return service.route(endpoint.Route, func(writer http.ResponseWriter, request *http.Request) {
		ctx := Trace(request.Context(), request)
		writer.Header().Set(platform.TraceHeader, platform.TraceID(ctx))
		var caller platform.Identity
		status := endpoint.serve(ctx, runtime, runner, limiter, &caller, writer, request)
		runtime.Log(ctx, endpoint.Name, caller.Tenant, status, map[string]any{"route": endpoint.Route, "caller": caller.UserID})
	})
}

type tenantContext struct{}

func (endpoint SagaEndpoint[I, S, O]) serve(ctx context.Context, runtime *Runtime, runner *Runner[S], limiter *Limiter,
	caller *platform.Identity, writer http.ResponseWriter, request *http.Request) int {
	identity, err := runtime.Identify(request)
	if err != nil {
		return Fail(writer, err)
	}
	*caller = identity
	if roleError := Require(identity, endpoint.Roles); roleError != nil {
		return Fail(writer, roleError)
	}
	if limiter != nil {
		if allowanceError := limiter.Allow(identity); allowanceError != nil {
			return Fail(writer, allowanceError)
		}
	}
	var input I
	if _, decodeError := Decode(request, &input); decodeError != nil {
		return Fail(writer, decodeError)
	}
	if endpoint.Bind != nil {
		if bindError := endpoint.Bind(&input, request); bindError != nil {
			return Fail(writer, bindError)
		}
	}
	if validationError := endpoint.Validate(input); validationError != nil {
		return Fail(writer, validationError)
	}
	if authorizationError := endpoint.Authorize(identity, input); authorizationError != nil {
		return Fail(writer, authorizationError)
	}
	same := any(input)
	if endpoint.Same != nil {
		same = endpoint.Same(input)
	}
	key := strings.TrimSpace(request.Header.Get("Idempotency-Key"))
	ctx = context.WithValue(ctx, requestContext{}, true)
	status, body, err := runner.Run(ctx, identity.Tenant, key, Fingerprint(same), endpoint.Begin(identity, input))
	if err != nil {
		return Fail(writer, err)
	}
	// The saga stores compact, HTML-escaped JSON. Encoding it as a RawMessage only adds the final newline.
	Reply(writer, status, body)
	return status
}

// ---- Consumers and projections -------------------------------------------------------------------------------------

// ErrMalformed means the message's body is not the event the feature expects. It never succeeds, so it goes to the
// dead letter queue at once.
var ErrMalformed = Status{http.StatusBadRequest, "the message is malformed"}

// DefaultPoison names the failures that never succeed: malformed messages, invalid fields, refusals, and the
// feature's own 4xx errors.
func DefaultPoison(err error) bool {
	var status Status
	var field platform.FieldError
	return errors.Is(err, ErrMalformed) || errors.As(err, &field) || errors.Is(err, platform.ErrRejected) ||
		(errors.As(err, &status) && status.Code >= 400 && status.Code < 500)
}

// Subscriber is one queue consumer. E is the event in the message's body.
type Subscriber[E any] struct {
	Name      string
	Topic     string
	Attempts  int
	Policies  map[string]Policy
	Transient Transient
	Identify  func(event E) string
	Handle    func(ctx context.Context, env Env, event E) error
	Poison    func(err error) bool
}

// Subscribe registers the consumer.
func Subscribe[E any](runtime *Runtime, service *Service, subscriber Subscriber[E]) error {
	if subscriber.Identify == nil || subscriber.Handle == nil {
		return fmt.Errorf("%s: Identify and Handle are needed", subscriber.Name)
	}
	services := runtime.resilient(subscriber.Policies, subscriber.Transient)
	return service.consume(subscriber.Topic, runtime.Handler(Consumer{
		Topic:    subscriber.Topic,
		Attempts: subscriber.Attempts,
		Identify: func(message platform.Message) string {
			var event E
			if json.Unmarshal(message.Body, &event) != nil {
				return message.ID
			}
			return subscriber.Identify(event)
		},
		Handle: func(ctx context.Context, tx platform.Tx, message platform.Message) error {
			var event E
			if json.Unmarshal(message.Body, &event) != nil {
				return ErrMalformed
			}
			return subscriber.Handle(ctx, Env{Tx: traced{tx, ctx}, Caller: platform.Identity{Tenant: message.Tenant}, Services: services}, event)
		},
		Poison: poison(subscriber.Poison),
	}))
}

func poison(contract func(error) bool) func(error) bool {
	return func(err error) bool {
		return errors.Is(err, ErrMalformed) || (contract != nil && contract(err)) || (contract == nil && DefaultPoison(err))
	}
}

// Projection is a read model fed by a topic. E is the event, V the view.
type Projection[E, V any] struct {
	Name     string
	Topic    string
	View     string
	Attempts int
	Order    func(event E) (key string, sequence int64)
	Project  func(view V, event E) (V, error)
	Poison   func(err error) bool
}

// Follow registers the projection.
func Follow[E, V any](runtime *Runtime, service *Service, projection Projection[E, V]) error {
	if projection.Order == nil || projection.Project == nil || projection.View == "" {
		return fmt.Errorf("%s: Order, Project and a view are needed", projection.Name)
	}
	decode := func(body json.RawMessage) (E, error) {
		var event E
		if json.Unmarshal(body, &event) != nil {
			return event, ErrMalformed
		}
		return event, nil
	}
	return service.consume(projection.Topic, runtime.Handler(Consumer{
		Topic:    projection.Topic,
		Attempts: projection.Attempts,
		Identify: func(message platform.Message) string {
			event, err := decode(message.Body)
			if err != nil {
				return message.ID
			}
			key, sequence := projection.Order(event)
			return fmt.Sprintf("%s/%d", key, sequence)
		},
		Handle: func(ctx context.Context, tx platform.Tx, message platform.Message) error {
			event, err := decode(message.Body)
			if err != nil {
				return err
			}
			key, sequence := projection.Order(event)
			if key == "" || sequence < 1 {
				return ErrMalformed
			}
			return Project(tx, projection.View, Event{Key: key, Sequence: sequence, Body: message.Body}, func(current V, next Event) (V, error) {
				event, err := decode(next.Body)
				if err != nil {
					return current, err
				}
				return projection.Project(current, event)
			})
		},
		Poison: poison(projection.Poison),
	}))
}
