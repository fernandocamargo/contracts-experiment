package factory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
)

// placement is the state of the order saga in these tests.
type placement struct {
	SKU           string         `json:"sku"`
	Quantity      int            `json:"quantity"`
	Price         platform.Money `json:"price"`
	Score         int            `json:"score"`
	Reservation   string         `json:"reservation,omitempty"`
	Authorization string         `json:"authorization,omitempty"`
	Label         string         `json:"label,omitempty"`
}

// hooks run inside a step: "before:<step>" before its call, "after:<step>" after it, "undo:<step>" after its undo.
// A hook that panics is a crash at that point.
type hooks struct {
	mutex sync.Mutex
	at    map[string]func()
	order []string // undos, in the order they ran
}

func (hooks *hooks) run(point string) {
	hooks.mutex.Lock()
	hook := hooks.at[point]
	if strings.HasPrefix(point, "undo:") {
		hooks.order = append(hooks.order, strings.TrimPrefix(point, "undo:"))
	}
	hooks.mutex.Unlock()
	if hook != nil {
		hook()
	}
}

func (hooks *hooks) set(point string, hook func()) {
	hooks.mutex.Lock()
	defer hooks.mutex.Unlock()
	hooks.at[point] = hook
}

func (hooks *hooks) undone() []string {
	hooks.mutex.Lock()
	defer hooks.mutex.Unlock()
	return slices.Clone(hooks.order)
}

var quick = Policy{Dependency: "", Attempts: 3, Base: 100 * time.Millisecond, Max: time.Second, Failures: 50, Cooldown: time.Minute}

func policy(dependency string) Policy {
	copied := quick
	copied.Dependency = dependency
	return copied
}

// orderSaga: price, fraud and reserve run in parallel; authorize waits for all three; label waits for authorize.
func orderSaga(world *memory.World, hooks *hooks, finish func(_ context.Context, tx platform.Tx, id string, state placement) (int, any, error)) Saga[placement] {
	if finish == nil {
		finish = func(_ context.Context, tx platform.Tx, id string, state placement) (int, any, error) {
			if _, err := tx.Put("orders", id, state, platform.Absent); err != nil {
				return 0, nil, err
			}
			tx.Publish("order.placed", platform.Message{ID: id, Topic: "order.placed"})
			return http.StatusCreated, map[string]string{"id": id, "label": state.Label}, nil
		}
	}
	return Saga[placement]{
		Name:     "place-order",
		Deadline: 10 * time.Second,
		Finish:   finish,
		Steps: []Step[placement]{
			{Name: "price", Policy: policy("catalogue"), Do: func(ctx context.Context, state *placement) error {
				hooks.run("before:price")
				price, err := world.Catalogue.Price(ctx, state.SKU)
				state.Price = price
				hooks.run("after:price")
				return err
			}},
			{Name: "fraud", Policy: policy("fraud"), Do: func(ctx context.Context, state *placement) error {
				hooks.run("before:fraud")
				score, err := world.Fraud.Score(ctx, StepKey(ctx), platform.Money{})
				state.Score = score
				hooks.run("after:fraud")
				return err
			}},
			{Name: "reserve", Policy: policy("inventory"),
				Do: func(ctx context.Context, state *placement) error {
					hooks.run("before:reserve")
					reservation, err := world.Inventory.Reserve(ctx, StepKey(ctx), state.SKU, state.Quantity)
					state.Reservation = reservation.ID
					hooks.run("after:reserve")
					return err
				},
				Undo: func(ctx context.Context, state placement) error {
					err := world.Inventory.Release(ctx, state.Reservation)
					if err == nil {
						hooks.run("undo:reserve")
					}
					return err
				}},
			{Name: "authorize", After: []string{"price", "fraud", "reserve"}, Policy: policy("provider"),
				Do: func(ctx context.Context, state *placement) error {
					hooks.run("before:authorize")
					receipt, err := world.Provider.Authorize(ctx, StepKey(ctx), state.Price)
					state.Authorization = receipt.ID
					hooks.run("after:authorize")
					return err
				},
				Undo: func(ctx context.Context, state placement) error {
					err := world.Provider.Void(ctx, state.Authorization)
					if err == nil {
						hooks.run("undo:authorize")
					}
					return err
				}},
			{Name: "label", After: []string{"authorize"}, Policy: policy("carrier"),
				Do: func(ctx context.Context, state *placement) error {
					hooks.run("before:label")
					label, err := world.Carrier.Label(ctx, StepKey(ctx), platform.Address{Country: "DE"})
					state.Label = label.ID
					hooks.run("after:label")
					return err
				},
				Undo: func(ctx context.Context, state placement) error {
					err := world.Carrier.Cancel(ctx, state.Label)
					if err == nil {
						hooks.run("undo:label")
					}
					return err
				}},
		},
	}
}

type fixture struct {
	world   *memory.World
	runtime *Runtime
	hooks   *hooks
	runner  *Runner[placement]
}

func newFixture(test *testing.T, finish func(context.Context, platform.Tx, string, placement) (int, any, error)) fixture {
	test.Helper()
	world := memory.NewWorld()
	runtime := New(world.Dependencies())
	hooks := &hooks{at: map[string]func(){}}
	runner, err := Register(runtime, orderSaga(world, hooks, finish))
	if err != nil {
		test.Fatal(err)
	}
	return fixture{world, runtime, hooks, runner}
}

// restart is a new process on the same store: a new runtime, the saga registered again, then Recover.
func (fixture *fixture) restart(test *testing.T) error {
	test.Helper()
	fixture.runtime = New(fixture.world.Dependencies())
	runner, err := Register(fixture.runtime, orderSaga(fixture.world, fixture.hooks, nil))
	if err != nil {
		test.Fatal(err)
	}
	fixture.runner = runner
	return fixture.runtime.Recover(context.Background())
}

const fixtureKey = "k1"

func (fixture *fixture) run(ctx context.Context, tenant string) (int, string, error) {
	status, body, err := fixture.runner.Run(ctx, tenant, fixtureKey, "fingerprint", placement{SKU: "sku-1", Quantity: 2})
	return status, string(body), err
}

func crashes(work func()) (crashed bool) {
	defer func() { crashed = recover() != nil }()
	work()
	return false
}

func (fixture *fixture) status(tenant string) sagaRecord {
	var record sagaRecord
	fixture.world.Store.Read(sagaTable, tenant+"|place-order/"+fixtureKey, &record)
	return record
}

func TestSagaEndpointPreservesJSONAnswerBytesOnReplay(test *testing.T) {
	world := memory.NewWorld()
	service := Build(world.Dependencies(), func(runtime *Runtime, service *Service) error {
		return ServeSaga(runtime, service, SagaEndpoint[struct{}, struct{}, json.RawMessage]{
			Name:     "answer",
			Route:    "POST /answer",
			Deadline: time.Second,
			Validate: func(struct{}) error { return nil },
			Authorize: func(platform.Identity, struct{}) error {
				return nil
			},
			Begin: func(platform.Identity, struct{}) struct{} { return struct{}{} },
			Steps: []Step[struct{}]{{Name: "prepare", Do: func(context.Context, *struct{}) error { return nil }}},
			Finish: func(context.Context, Env, string, struct{}) (json.RawMessage, error) {
				return json.RawMessage(" { \"text\" : \"<>&\u2028\u2029\", \"number\" : 1e+02 } "), nil
			},
		})
	})
	const expected = `{"text":"\u003c\u003e\u0026\u2028\u2029","number":1e+02}` + "\n"
	for range 2 {
		request := httptest.NewRequestWithContext(test.Context(), http.MethodPost, "/answer", nil)
		request.Header.Set("Authorization", "Bearer token-ana")
		request.Header.Set("Idempotency-Key", fixtureKey)
		reply := httptest.NewRecorder()
		service.HTTP.ServeHTTP(reply, request)
		if reply.Code != http.StatusCreated || reply.Header().Get("Content-Type") != "application/json" || reply.Body.String() != expected {
			test.Fatalf("status %d, headers %v, body %q", reply.Code, reply.Header(), reply.Body.String())
		}
	}
}

// ---- The graph --------------------------------------------------------------------------------------------------

func TestRegisterRejectsABrokenGraph(test *testing.T) {
	do := func(context.Context, *struct{}) error { return nil }
	finish := func(context.Context, platform.Tx, string, struct{}) (int, any, error) { return 200, nil, nil }
	cases := map[string][]Step[struct{}]{
		"not a step": {{Name: "a", Do: do}, {Name: "b", After: []string{"c"}, Do: do}},
		"wait for":   {{Name: "a", After: []string{"c"}, Do: do}, {Name: "b", After: []string{"a"}, Do: do}, {Name: "c", After: []string{"b"}, Do: do}},
		"called a":   {{Name: "a", Do: do}, {Name: "a", Do: do}},
		"needs a":    {{Name: "a"}},
	}
	for want, steps := range cases {
		_, err := Register(New(memory.NewWorld().Dependencies()), Saga[struct{}]{Name: "s", Deadline: time.Second, Steps: steps, Finish: finish})
		if err == nil || !strings.Contains(err.Error(), want) {
			test.Errorf("%q: got %v", want, err)
		}
	}
	_, err := Register(New(memory.NewWorld().Dependencies()), Saga[int]{Name: "s", Deadline: time.Second,
		Steps: []Step[int]{{Name: "a", Do: func(context.Context, *int) error { return nil }}}, Finish: func(context.Context, platform.Tx, string, int) (int, any, error) { return 200, nil, nil }})
	if err == nil {
		test.Error("a state that is not a struct was accepted")
	}
}

// ---- The happy path ---------------------------------------------------------------------------------------------

func TestTheSagaCompletesAndRunsIndependentStepsInParallel(test *testing.T) {
	fixture := newFixture(test, nil)
	// price, fraud and reserve each wait until all three have started: they finish only if they run in parallel.
	var started sync.WaitGroup
	started.Add(3)
	all := make(chan struct{})
	go func() { started.Wait(); close(all) }()
	for _, step := range []string{"price", "fraud", "reserve"} {
		fixture.hooks.set("before:"+step, func() {
			started.Done()
			select {
			case <-all:
			case <-time.After(2 * time.Second):
				panic("the independent steps did not run in parallel")
			}
		})
	}
	ctx := platform.WithTrace(context.Background(), "trace-1")
	status, body, err := fixture.run(ctx, "acme")
	if err != nil || status != http.StatusCreated {
		test.Fatalf("got %d %s %v", status, body, err)
	}
	record := fixture.status("acme")
	if record.Status != sagaCompleted || len(record.Done) != 5 || record.Done[3] != "authorize" || record.Done[4] != "label" {
		test.Fatalf("record: %+v", record)
	}
	var order placement
	if _, found := fixture.world.Store.Read("orders", "acme|"+record.ID, &order); !found || order.Label == "" || order.Price.Amount != 1999 {
		test.Fatalf("the order was not written with the state: %+v", order)
	}
	if len(fixture.world.Queue.On("order.placed")) != 1 {
		test.Fatal("the event was not published")
	}
	for _, call := range fixture.world.Provider.Calls {
		if call.TraceID != "trace-1" {
			test.Fatalf("a call lost the trace id: %+v", call)
		}
	}
}

func TestTheSameKeyRunsTheSagaOnce(test *testing.T) {
	fixture := newFixture(test, nil)
	var group sync.WaitGroup
	bodies := make([]string, 20)
	for index := range bodies {
		group.Add(1)
		go func() {
			defer group.Done()
			_, body, err := fixture.run(context.Background(), "acme")
			if err != nil {
				test.Error(err)
			}
			bodies[index] = body
		}()
	}
	group.Wait()
	if fixture.world.Provider.Count("authorize", "") != 1 || fixture.world.Inventory.Count("reserve", "") != 1 {
		test.Fatalf("the saga ran more than once: %d authorisations", fixture.world.Provider.Count("authorize", ""))
	}
	for _, body := range bodies {
		if body != bodies[0] {
			test.Fatalf("different answers: %s and %s", body, bodies[0])
		}
	}
	_, _, err := fixture.runner.Run(context.Background(), "acme", fixtureKey, "another", placement{SKU: "sku-9"})
	if !errors.Is(err, ErrDifferentRequest) {
		test.Fatalf("a different request with the same key: %v", err)
	}
}

func TestTheSameKeyInTwoTenantsIsTwoSagasWithTheirOwnStepKeys(test *testing.T) {
	fixture := newFixture(test, nil)
	for _, tenant := range []string{"acme", "globex"} {
		if _, _, err := fixture.run(context.Background(), tenant); err != nil {
			test.Fatal(err)
		}
	}
	keys := map[string]bool{}
	for _, call := range fixture.world.Provider.Calls {
		keys[call.Key] = true
	}
	if len(keys) != 2 || fixture.status("acme").ID == fixture.status("globex").ID {
		test.Fatalf("the tenants share a saga or a payment key: %v", keys)
	}
}

// ---- Failures at each node --------------------------------------------------------------------------------------

func TestAFailureAtEachStepUndoesTheDoneStepsInReverseOnce(test *testing.T) {
	cases := []struct {
		step   string
		fail   func(world *memory.World)
		undone []string // in order
	}{
		{"price", func(world *memory.World) { world.Catalogue.Prices.Always = platform.ErrRejected }, []string{"reserve"}},
		{"fraud", func(world *memory.World) { world.Fraud.Always = platform.ErrRejected }, []string{"reserve"}},
		{"reserve", func(world *memory.World) { world.Inventory.Always = platform.ErrRejected }, nil},
		{"authorize", func(world *memory.World) { world.Provider.Always = platform.ErrRejected }, []string{"reserve"}},
		{"label", func(world *memory.World) { world.Carrier.Always = platform.ErrRejected }, []string{"authorize", "reserve"}},
	}
	for _, each := range cases {
		test.Run(each.step, func(test *testing.T) {
			fixture := newFixture(test, nil)
			each.fail(fixture.world)
			_, _, err := fixture.run(context.Background(), "acme")
			if status, _ := Answer(err); status != http.StatusUnprocessableEntity {
				test.Fatalf("got %v", err)
			}
			if got := fixture.hooks.undone(); !slices.Equal(got, each.undone) {
				test.Fatalf("undone %v, want %v", got, each.undone)
			}
			record := fixture.status("acme")
			if record.Status != sagaCompensated || fixture.world.Store.Count("orders") != 0 || len(fixture.world.Queue.On("order.placed")) != 0 {
				test.Fatalf("record %+v", record)
			}
			// A repeat gives the same failure, and runs nothing again.
			calls := len(fixture.world.Provider.Calls) + len(fixture.world.Inventory.Calls)
			_, _, again := fixture.run(context.Background(), "acme")
			if again == nil || again.Error() != err.Error() || len(fixture.world.Provider.Calls)+len(fixture.world.Inventory.Calls) != calls {
				test.Fatalf("the repeat: %v", again)
			}
			if fixture.restart(test) != nil || len(fixture.hooks.undone()) != len(each.undone) {
				test.Fatal("recovery touched a finished saga")
			}
		})
	}
}

func TestAFailedFinishUndoesEveryStep(test *testing.T) {
	fixture := newFixture(test, nil)
	fixture.world.Store.FailWrites("orders", true)
	_, _, err := fixture.run(context.Background(), "acme")
	if err == nil {
		test.Fatal("the saga succeeded without its order")
	}
	if got := fixture.hooks.undone(); !slices.Equal(got, []string{"label", "authorize", "reserve"}) {
		test.Fatalf("undone %v", got)
	}
	if len(fixture.world.Queue.On("order.placed")) != 0 {
		test.Fatal("the event was published for a rolled-back order")
	}
}

func TestATransientFailureIsRetriedInsideTheStep(test *testing.T) {
	fixture := newFixture(test, nil)
	fixture.world.Provider.Errors = []error{platform.ErrUnavailable, platform.ErrTimeout}
	if _, _, err := fixture.run(context.Background(), "acme"); err != nil {
		test.Fatal(err)
	}
	if count := fixture.world.Provider.Count("authorize", ""); count != 3 || len(fixture.hooks.undone()) != 0 {
		test.Fatalf("%d attempts", count)
	}
	keys := map[string]bool{}
	for _, call := range fixture.world.Provider.Calls {
		keys[call.Key] = true
	}
	if len(keys) != 1 {
		test.Fatalf("the retries used different payment keys: %v", keys)
	}
}

// ---- One deadline (rule 26) -------------------------------------------------------------------------------------

func TestTheDeadlineStopsTheSagaAndUndoesIt(test *testing.T) {
	fixture := newFixture(test, nil)
	fixture.hooks.set("after:authorize", func() { fixture.world.Clock.Advance(11 * time.Second) })
	_, _, err := fixture.run(context.Background(), "acme")
	if status, _ := Answer(err); status != http.StatusServiceUnavailable {
		test.Fatalf("got %v", err)
	}
	if fixture.world.Carrier.Count("label", "") != 0 {
		test.Fatal("a step started after the deadline")
	}
	if got := fixture.hooks.undone(); !slices.Equal(got, []string{"authorize", "reserve"}) {
		test.Fatalf("undone %v", got)
	}
}

func TestRetriesStopAtTheSagaDeadline(test *testing.T) {
	fixture := newFixture(test, nil)
	fixture.runtime = New(fixture.world.Dependencies())
	saga := orderSaga(fixture.world, fixture.hooks, nil)
	saga.Name, saga.Deadline = "slow", 3*time.Second
	saga.Steps[3].Policy = Policy{Dependency: "provider", Attempts: 50, Base: time.Second, Max: time.Second, Failures: 100, Cooldown: time.Minute}
	runner, err := Register(fixture.runtime, saga)
	if err != nil {
		test.Fatal(err)
	}
	fixture.world.Provider.Always = platform.ErrUnavailable
	start := fixture.world.Clock.Now()
	_, _, err = runner.Run(context.Background(), "acme", fixtureKey, "f", placement{SKU: "sku-1", Quantity: 1})
	if status, _ := Answer(err); status != http.StatusServiceUnavailable {
		test.Fatalf("got %v", err)
	}
	if elapsed := fixture.world.Clock.Now().Sub(start); elapsed > 3*time.Second {
		test.Fatalf("the retries waited %v, past the saga's 3s", elapsed)
	}
	if count := fixture.world.Provider.Count("authorize", ""); count >= 50 || count < 2 {
		test.Fatalf("%d attempts", count)
	}
	// The undos run after the deadline: their context is not the saga's.
	if got := fixture.hooks.undone(); !slices.Equal(got, []string{"reserve"}) {
		test.Fatalf("undone %v", got)
	}
}

// ---- Crashes (rule 27) ------------------------------------------------------------------------------------------

func TestACrashAtEachPointIsFinishedByRecoverWithoutASecondEffect(test *testing.T) {
	for _, step := range []string{"price", "fraud", "reserve", "authorize", "label"} {
		for _, when := range []string{"before", "after"} {
			test.Run(when+" "+step, func(test *testing.T) {
				fixture := newFixture(test, nil)
				var once atomic.Bool
				fixture.hooks.set(when+":"+step, func() {
					if once.CompareAndSwap(false, true) {
						panic("crash")
					}
				})
				ctx := platform.WithTrace(context.Background(), "trace-crash")
				if !crashes(func() {
					// This test checks for a panic from the crash hook.
					_, _, _ = fixture.run(ctx, "acme")
				}) {
					test.Fatal("no crash")
				}
				if fixture.status("acme").Status != sagaRunning {
					test.Fatalf("after the crash: %+v", fixture.status("acme"))
				}
				if err := fixture.restart(test); err != nil {
					test.Fatal(err)
				}
				record := fixture.status("acme")
				if record.Status != sagaCompleted || fixture.world.Store.Count("orders") != 1 || len(fixture.world.Queue.On("order.placed")) != 1 {
					test.Fatalf("after recovery: %+v", record)
				}
				// A step may run twice after a crash, but always with the same key: the provider charges once.
				for _, client := range []*memory.Script{&fixture.world.Provider.Script, &fixture.world.Inventory.Script, &fixture.world.Carrier.Script} {
					keys := map[string]bool{}
					for _, call := range client.Calls {
						keys[call.Key] = true
						if call.TraceID != "trace-crash" {
							test.Fatalf("a call after recovery lost the trace id: %+v", call)
						}
					}
					if len(keys) != 1 {
						test.Fatalf("calls with different keys: %v", keys)
					}
				}
				// The client sees the stored answer.
				status, _, err := fixture.run(context.Background(), "acme")
				if err != nil || status != http.StatusCreated || fixture.world.Provider.Count("authorize", "") > 2 {
					test.Fatalf("the repeat after recovery: %d %v", status, err)
				}
			})
		}
	}
}

func TestACrashDuringTheUndosIsFinishedByRecoverWithEachUndoOnce(test *testing.T) {
	fixture := newFixture(test, nil)
	fixture.world.Carrier.Always = platform.ErrRejected
	var once atomic.Bool
	fixture.hooks.set("undo:authorize", func() {
		if once.CompareAndSwap(false, true) {
			panic("crash")
		}
	})
	if !crashes(func() {
		// This test checks for a panic from the crash hook.
		_, _, _ = fixture.run(context.Background(), "acme")
	}) {
		test.Fatal("no crash")
	}
	if fixture.status("acme").Status != sagaCompensating {
		test.Fatalf("after the crash: %+v", fixture.status("acme"))
	}
	if err := fixture.restart(test); err != nil {
		test.Fatal(err)
	}
	// The void ran before the crash, but was not yet stored as done: it runs again, with the same authorisation.
	if fixture.world.Inventory.Count("release", "") != 1 {
		test.Fatalf("the reservation was released %d times", fixture.world.Inventory.Count("release", ""))
	}
	voids := map[string]bool{}
	for _, call := range fixture.world.Provider.Calls {
		if call.Operation == "void" {
			voids[call.Key] = true
		}
	}
	if len(voids) != 1 || fixture.status("acme").Status != sagaCompensated {
		test.Fatalf("voids %v, record %+v", voids, fixture.status("acme"))
	}
}

func TestRecoverUndoesARunWhoseDeadlinePassedDuringTheCrash(test *testing.T) {
	fixture := newFixture(test, nil)
	fixture.hooks.set("before:label", func() { panic("crash") })
	if !crashes(func() {
		// This test checks for a panic from the crash hook.
		_, _, _ = fixture.run(context.Background(), "acme")
	}) {
		test.Fatal("no crash")
	}
	fixture.hooks.set("before:label", nil)
	fixture.world.Clock.Advance(time.Minute)
	if err := fixture.restart(test); err != nil {
		test.Fatal(err)
	}
	if fixture.world.Carrier.Count("label", "") != 0 || fixture.status("acme").Status != sagaCompensated {
		test.Fatalf("record %+v", fixture.status("acme"))
	}
	if got := fixture.hooks.undone(); !slices.Equal(got, []string{"authorize", "reserve"}) {
		test.Fatalf("undone %v", got)
	}
}

func TestAnUndoThatKeepsFailingIsRetriedByRecoverAndDoneUndosDoNotRunAgain(test *testing.T) {
	fixture := newFixture(test, nil)
	fixture.world.Carrier.Always = platform.ErrRejected
	fixture.world.Inventory.Errors = []error{nil, platform.ErrUnavailable, platform.ErrUnavailable, platform.ErrUnavailable} // the reservation, then three failed releases
	_, _, err := fixture.run(context.Background(), "acme")
	if status, _ := Answer(err); status != http.StatusUnprocessableEntity {
		test.Fatalf("the client's answer is the saga's failure, not the undo's: %v", err)
	}
	if fixture.status("acme").Status != sagaCompensating || fixture.world.Provider.Count("void", "") != 1 {
		test.Fatalf("record %+v", fixture.status("acme"))
	}
	if err := fixture.restart(test); err != nil {
		test.Fatal(err)
	}
	// The void was stored as done before the release failed: recovery runs the release only.
	if fixture.status("acme").Status != sagaCompensated || fixture.world.Provider.Count("void", "") != 1 || fixture.world.Inventory.Count("release", "") != 4 {
		test.Fatalf("voids %d, releases %d, record %+v", fixture.world.Provider.Count("void", ""), fixture.world.Inventory.Count("release", ""), fixture.status("acme"))
	}
	if err := fixture.restart(test); err != nil || fixture.world.Inventory.Count("release", "") != 4 {
		test.Fatal("a second recovery undid again")
	}
}

func TestTheUndosFinishWhenTheClientGoesAway(test *testing.T) {
	fixture := newFixture(test, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fixture.hooks.set("after:authorize", cancel)
	_, _, err := fixture.run(ctx, "acme")
	if err == nil {
		test.Fatal("the saga went on after its request ended")
	}
	if got := fixture.hooks.undone(); !slices.Equal(got, []string{"authorize", "reserve"}) || fixture.status("acme").Status != sagaCompensated {
		test.Fatalf("undone %v, record %+v", got, fixture.status("acme"))
	}
}

func TestRecoverUndoesARunThatCrashedInFinishAfterItsDeadline(test *testing.T) {
	fixture := newFixture(test, func(context.Context, platform.Tx, string, placement) (int, any, error) { panic("crash") })
	if !crashes(func() {
		// This test checks for a panic from the crash hook.
		_, _, _ = fixture.run(context.Background(), "acme")
	}) {
		test.Fatal("no crash")
	}
	fixture.world.Clock.Advance(time.Minute)
	if err := fixture.restart(test); err != nil {
		test.Fatal(err)
	}
	if fixture.status("acme").Status != sagaCompensated || fixture.world.Store.Count("orders") != 0 {
		test.Fatalf("record %+v", fixture.status("acme"))
	}
	if got := fixture.hooks.undone(); !slices.Equal(got, []string{"label", "authorize", "reserve"}) {
		test.Fatalf("undone %v", got)
	}
}

func TestNoStepStartsAfterAFailure(test *testing.T) {
	world := memory.NewWorld()
	runtime := New(world.Dependencies())
	failed := make(chan struct{})
	var later atomic.Int32
	runner, err := Register(runtime, Saga[placement]{Name: "stop", Deadline: time.Second,
		Steps: []Step[placement]{
			{Name: "a", Do: func(context.Context, *placement) error { defer close(failed); return platform.ErrRejected }},
			{Name: "b", Do: func(context.Context, *placement) error { <-failed; time.Sleep(10 * time.Millisecond); return nil }},
			{Name: "c", After: []string{"b"}, Do: func(context.Context, *placement) error { later.Add(1); return nil }},
		},
		Finish: func(context.Context, platform.Tx, string, placement) (int, any, error) { return 200, nil, nil }})
	if err != nil {
		test.Fatal(err)
	}
	if _, _, err := runner.Run(context.Background(), "acme", "k", "f", placement{}); err == nil {
		test.Fatal("the saga succeeded")
	}
	if later.Load() != 0 {
		test.Fatal("a step started after another step failed")
	}
}

func TestRecoverFindsRunsInEveryTenantAndKeepsThemApart(test *testing.T) {
	fixture := newFixture(test, nil)
	var crashing atomic.Bool
	crashing.Store(true)
	fixture.hooks.set("before:label", func() {
		if crashing.Load() {
			panic("crash")
		}
	})
	for _, tenant := range []string{"acme", "globex"} {
		if !crashes(func() {
			// This test checks for a panic from the crash hook.
			_, _, _ = fixture.run(context.Background(), tenant)
		}) {
			test.Fatal("no crash")
		}
	}
	crashing.Store(false)
	if err := fixture.restart(test); err != nil {
		test.Fatal(err)
	}
	for _, tenant := range []string{"acme", "globex"} {
		record := fixture.status(tenant)
		var order placement
		if _, found := fixture.world.Store.Read("orders", tenant+"|"+record.ID, &order); record.Status != sagaCompleted || record.Tenant != tenant || !found {
			test.Fatalf("%s: %+v", tenant, record)
		}
	}
	for _, message := range fixture.world.Queue.On("order.placed") {
		if message.Tenant == "" {
			test.Fatal("an event lost its tenant")
		}
	}
}

// ---- The contract's own mistakes ----------------------------------------------------------------------------------

func TestTwoParallelStepsThatChangeTheSameFieldFail(test *testing.T) {
	world := memory.NewWorld()
	runtime := New(world.Dependencies())
	var started sync.WaitGroup
	started.Add(2)
	write := func(value int) func(context.Context, *placement) error {
		return func(_ context.Context, state *placement) error {
			started.Done()
			started.Wait()
			state.Score = value
			return nil
		}
	}
	runner, err := Register(runtime, Saga[placement]{Name: "clash", Deadline: time.Second,
		Steps:  []Step[placement]{{Name: "a", Do: write(1)}, {Name: "b", Do: write(2)}},
		Finish: func(context.Context, platform.Tx, string, placement) (int, any, error) { return 200, nil, nil }})
	if err != nil {
		test.Fatal(err)
	}
	_, _, err = runner.Run(context.Background(), "acme", "k", "f", placement{})
	if status, _ := Answer(err); status != http.StatusInternalServerError {
		test.Fatalf("got %v", err)
	}
	found := false
	for _, line := range world.Logger.Lines {
		if line.Event == "saga.failed" && strings.Contains(fmt.Sprint(line.Fields["cause"]), "500") {
			found = true
		}
	}
	if !found {
		test.Fatal("the failure was not logged")
	}
}
