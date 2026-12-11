package hidden

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
	"github.com/fernandocamargo/contracts-experiment/checkout/tasks"
)

func init() { checks["sagas"] = checkFlow }

// ---- A recorder around every client -------------------------------------------------------------------------------

type recorded struct {
	op  string
	key string
	ok  bool
}

// recorder wraps the clients: it keeps one order of every call, and it can fail, crash or move the clock at a call.
type recorder struct {
	mutex   sync.Mutex
	log     []recorded
	fail    map[string]error         // the call fails without reaching the service
	crash   map[string]string        // "before" or "after" the call's effect, once
	advance map[string]time.Duration // move the clock after the call
	hook    map[string]func()        // run before the call
	clock   *memory.Clock
}

func newRecorder(clock *memory.Clock) *recorder {
	return &recorder{fail: map[string]error{}, crash: map[string]string{}, advance: map[string]time.Duration{}, hook: map[string]func(){}, clock: clock}
}

func (rec *recorder) around(op string, key string, call func() error) error {
	rec.mutex.Lock()
	failure, when, advance, hook := rec.fail[op], rec.crash[op], rec.advance[op], rec.hook[op]
	delete(rec.crash, op)
	rec.mutex.Unlock()
	if hook != nil {
		hook()
	}
	if when == "before" {
		panic("hidden test: a crash before " + op)
	}
	err := failure
	if err == nil {
		err = call()
	}
	rec.mutex.Lock()
	rec.log = append(rec.log, recorded{op, key, err == nil})
	rec.mutex.Unlock()
	if when == "after" {
		panic("hidden test: a crash after " + op)
	}
	if advance > 0 {
		rec.clock.Advance(advance)
	}
	return err
}

func (rec *recorder) calls() []recorded {
	rec.mutex.Lock()
	defer rec.mutex.Unlock()
	return append([]recorded(nil), rec.log...)
}

func (rec *recorder) deps(world *memory.World) platform.Dependencies {
	deps := world.Dependencies()
	deps.Provider, deps.Carrier, deps.Inventory = recProvider{world.Provider, rec}, recCarrier{world.Carrier, rec}, recInventory{world.Inventory, rec}
	deps.Catalogue, deps.Fraud = recCatalogue{world.Catalogue, rec}, recFraud{world.Fraud, rec}
	return deps
}

type recProvider struct {
	*memory.Provider
	rec *recorder
}

func (client recProvider) Authorize(ctx context.Context, id string, amount platform.Money) (receipt platform.Receipt, err error) {
	err = client.rec.around("authorize", id, func() (err error) { receipt, err = client.Provider.Authorize(ctx, id, amount); return })
	return
}

func (client recProvider) Void(ctx context.Context, id string) error {
	return client.rec.around("void", id, func() error { return client.Provider.Void(ctx, id) })
}

func (client recProvider) Capture(ctx context.Context, id string, amount platform.Money) (receipt platform.Receipt, err error) {
	err = client.rec.around("capture", id, func() (err error) { receipt, err = client.Provider.Capture(ctx, id, amount); return })
	return
}

func (client recProvider) Refund(ctx context.Context, id string, amount platform.Money) (receipt platform.Receipt, err error) {
	err = client.rec.around("refund", id, func() (err error) { receipt, err = client.Provider.Refund(ctx, id, amount); return })
	return
}

type recCarrier struct {
	*memory.Carrier
	rec *recorder
}

func (client recCarrier) Label(ctx context.Context, id string, address platform.Address) (label platform.Label, err error) {
	err = client.rec.around("label", id, func() (err error) { label, err = client.Carrier.Label(ctx, id, address); return })
	return
}

func (client recCarrier) Cancel(ctx context.Context, id string) error {
	return client.rec.around("cancel", id, func() error { return client.Carrier.Cancel(ctx, id) })
}

type recInventory struct {
	*memory.Inventory
	rec *recorder
}

func (client recInventory) Reserve(ctx context.Context, id string, sku string, quantity int) (reservation platform.Reservation, err error) {
	err = client.rec.around("reserve", id, func() (err error) { reservation, err = client.Inventory.Reserve(ctx, id, sku, quantity); return })
	return
}

func (client recInventory) Release(ctx context.Context, id string) error {
	return client.rec.around("release", id, func() error { return client.Inventory.Release(ctx, id) })
}

type recCatalogue struct {
	*memory.Catalogue
	rec *recorder
}

func (client recCatalogue) Price(ctx context.Context, id string) (price platform.Money, err error) {
	err = client.rec.around("price", id, func() (err error) { price, err = client.Catalogue.Price(ctx, id); return })
	return
}

type recFraud struct {
	*memory.Fraud
	rec *recorder
}

func (client recFraud) Score(ctx context.Context, id string, amount platform.Money) (score int, err error) {
	err = client.rec.around("fraud", id, func() (err error) { score, err = client.Fraud.Score(ctx, id, amount); return })
	return
}

// undoOf is the undo call of a step's call.
var undoOf = map[string]string{"reserve": "release", "authorize": "void", "label": "cancel", "capture": "refund"}

// ---- The checks --------------------------------------------------------------------------------------------------------

func checkFlow(test *testing.T, task tasks.Task, build Build) {
	flow := tasks.Decode[tasks.Flow](task)
	body := map[string]any{"sku": "sku-1", "quantity": 2, "address": map[string]any{"line1": "Main 1", "city": "Berlin", "postalCode": "10115", "country": "DE"}}
	setup := func() (*memory.World, *recorder, platform.Service) {
		world := world()
		rec := newRecorder(world.Clock)
		return world, rec, start(test, build, rec.deps(world))
	}
	send := func(service platform.Service, token string, key string, trace string, payload any) Answer {
		headers := []string{"X-Trace-Id", trace}
		if key != "" {
			headers = append(headers, "Idempotency-Key", key)
		}
		return request(test, service, "POST", flow.Path, token, payload, headers...)
	}
	count := func(rec *recorder, op string, ok bool) int {
		total := 0
		for _, call := range rec.calls() {
			if call.op == op && (call.ok || !ok) {
				total++
			}
		}
		return total
	}
	rows := func(world *memory.World) int { return world.Store.Count(flow.Table) }
	// dependents returns the steps that come after a step, directly or not.
	dependents := func(name string) map[string]bool {
		found := map[string]bool{}
		changed := true
		for changed {
			changed = false
			for _, step := range flow.Steps {
				for _, first := range step.After {
					if (first == name || found[first]) && !found[step.Name] {
						found[step.Name], changed = true, true
					}
				}
			}
		}
		return found
	}

	// undone checks that every step that finished was undone once, in the reverse order of finishing.
	undone := func(test *testing.T, rec *recorder, what string) {
		test.Helper()
		var finished, undos []string
		for _, call := range rec.calls() {
			if !call.ok {
				continue
			}
			if _, has := undoOf[call.op]; has && flow.Has(call.op) {
				finished = append(finished, call.op)
			}
			for step, undo := range undoOf {
				if undo == call.op && flow.Has(step) {
					undos = append(undos, step)
				}
			}
		}
		// Each finished step is undone once. A step that came after another is undone before it; steps that ran in
		// parallel may be undone in either order.
		times := map[string]int{}
		place := map[string]int{}
		for index, step := range undos {
			times[step]++
			place[step] = index
		}
		for _, step := range finished {
			if times[step] != 1 {
				test.Errorf("%s: the step %s was undone %d times, want once (undos: %v)", what, step, times[step], undos)
			}
		}
		if len(undos) != len(finished) {
			test.Errorf("%s: the undos ran for %v, but the finished steps are %v", what, undos, finished)
		}
		for _, earlier := range finished {
			for later := range dependents(earlier) {
				if times[later] == 1 && times[earlier] == 1 && place[later] > place[earlier] {
					test.Errorf("%s: %s was undone before %s, which came after it", what, earlier, later)
				}
			}
		}
	}
	// keysOnce checks that every step's calls used one key: a step that ran again could not charge twice.
	keysOnce := func(test *testing.T, rec *recorder, what string) {
		test.Helper()
		keys := map[string]map[string]bool{}
		for _, call := range rec.calls() {
			if call.op == "price" {
				continue
			}
			if keys[call.op] == nil {
				keys[call.op] = map[string]bool{}
			}
			keys[call.op][call.key] = true
		}
		for op, set := range keys {
			if len(set) != 1 {
				test.Errorf("%s: the calls of %s used %d keys: a step that ran again used a new key", what, op, len(set))
			}
		}
	}
	test.Run("the request", func(test *testing.T) {
		_, rec, service := setup()
		expect(test, "no token", send(service, "", "k1", "t-1", body), http.StatusUnauthorized)
		expect(test, "support staff", send(service, "token-support", "k1", "t-2", body), http.StatusForbidden)
		expect(test, "no Idempotency-Key", send(service, "token-ana", "", "t-3", body), http.StatusBadRequest)
		for what, wrong := range map[string]any{
			"quantity 0": map[string]any{"sku": "sku-1", "quantity": 0, "address": body["address"]},
			"too many":   map[string]any{"sku": "sku-1", "quantity": flow.MaxQuantity + 1, "address": body["address"]},
			"no sku":     map[string]any{"sku": "", "quantity": 1, "address": body["address"]},
		} {
			answer := send(service, "token-ana", "k-"+what, "t-"+what, wrong)
			expect(test, what, answer, http.StatusBadRequest)
			safe(test, what, answer)
		}
		if len(rec.calls()) != 0 {
			test.Error("a refused request called a service")
		}
	})

	test.Run("every step succeeds", func(test *testing.T) {
		world, rec, service := setup()
		answer := send(service, "token-ana", "k1", "trace-ok", body)
		if !expect(test, "the saga", answer, http.StatusCreated) {
			return
		}
		id, _ := answer.Body["id"].(string)
		var row map[string]any
		if _, found := world.Store.Read(flow.Table, "acme|"+id, &row); id == "" || !found || row["sku"] != "sku-1" {
			test.Errorf("the row of %q: %v", id, row)
		}
		events := world.Queue.On(flow.Topic)
		var event map[string]any
		if len(events) == 1 {
			_ = json.Unmarshal(events[0].Body, &event)
		}
		if len(events) != 1 || event["id"] != id || events[0].TraceID != "trace-ok" {
			test.Errorf("the event: %+v", events)
		}
		for _, step := range flow.Steps {
			if count(rec, step.Name, true) != 1 {
				test.Errorf("the step %s ran %d times", step.Name, count(rec, step.Name, true))
			}
		}
		for _, call := range world.Provider.Calls {
			if call.TraceID != "trace-ok" {
				test.Errorf("a call lost the trace id: %+v", call)
			}
		}
		oneLogLine(test, world, "trace-ok", "acme")
	})

	test.Run("independent steps run in parallel", func(test *testing.T) {
		_, rec, service := setup()
		var first []string
		for _, step := range flow.Steps {
			if len(step.After) == 0 {
				first = append(first, step.Name)
			}
		}
		if len(first) < 2 {
			return
		}
		var started sync.WaitGroup
		started.Add(len(first))
		all := make(chan struct{})
		go func() { started.Wait(); close(all) }()
		parallel := true
		var mutex sync.Mutex
		for _, name := range first {
			rec.hook[name] = func() {
				started.Done()
				select {
				case <-all:
				case <-time.After(2 * time.Second):
					mutex.Lock()
					parallel = false
					mutex.Unlock()
				}
			}
		}
		send(service, "token-ana", "k1", "t-1", body)
		if !parallel {
			test.Errorf("the steps %v do not wait for each other, but they did not run at the same time", first)
		}
	})

	test.Run("repeated requests", func(test *testing.T) {
		_, rec, service := setup()
		answers := make([]Answer, 10)
		var group sync.WaitGroup
		for index := range answers {
			group.Add(1)
			go func() {
				defer group.Done()
				answers[index] = send(service, "token-ana", "k1", fmt.Sprintf("t-%d", index), body)
			}()
		}
		group.Wait()
		for _, answer := range answers {
			if answer.Status != http.StatusCreated || answer.Raw != answers[0].Raw {
				test.Fatalf("the answers differ: %d %s and %d %s", answer.Status, answer.Raw, answers[0].Status, answers[0].Raw)
			}
		}
		for _, step := range flow.Steps {
			if count(rec, step.Name, false) != 1 {
				test.Errorf("ten requests with one key ran the step %s %d times", step.Name, count(rec, step.Name, false))
			}
		}
		other := map[string]any{"sku": "sku-2", "quantity": 1, "address": body["address"]}
		expect(test, "the same key with a different body", send(service, "token-ana", "k1", "t-x", other), http.StatusUnprocessableEntity)
	})

	for _, step := range flow.Steps {
		for what, failure := range map[string]error{"refused": platform.ErrRejected, "down": platform.ErrUnavailable} {
			test.Run(fmt.Sprintf("the step %s %s", step.Name, what), func(test *testing.T) {
				world, rec, service := setup()
				rec.fail[step.Name] = failure
				want := http.StatusUnprocessableEntity
				if failure == platform.ErrUnavailable {
					want = http.StatusServiceUnavailable
				}
				answer := send(service, "token-ana", "k1", "t-1", body)
				expect(test, "the saga", answer, want)
				safe(test, "the saga", answer)
				undone(test, rec, "after the failure")
				for later := range dependents(step.Name) {
					if count(rec, later, false) != 0 {
						test.Errorf("the step %s ran after the step %s failed", later, step.Name)
					}
				}
				if rows(world) != 0 || len(world.Queue.On(flow.Topic)) != 0 {
					test.Error("a failed saga wrote its row or its event")
				}
				again := send(service, "token-ana", "k1", "t-2", body)
				if again.Status != answer.Status {
					test.Errorf("the repeat of a failed saga answered %d, the first %d", again.Status, answer.Status)
				}
			})
		}
	}

	test.Run("the final write fails", func(test *testing.T) {
		world, rec, service := setup()
		world.Store.FailWrites(flow.Table, true)
		answer := send(service, "token-ana", "k1", "t-1", body)
		if answer.Status < 500 {
			test.Errorf("a failed final write answered %d", answer.Status)
		}
		safe(test, "a failed final write", answer)
		undone(test, rec, "after the failed write")
		if len(world.Queue.On(flow.Topic)) != 0 {
			test.Error("a failed saga published its event")
		}
	})

	test.Run("the deadline", func(test *testing.T) {
		world, rec, service := setup()
		var middle string
		for _, step := range flow.Steps {
			if len(dependents(step.Name)) > 0 && middle == "" {
				middle = step.Name
			}
		}
		rec.advance[middle] = time.Duration(flow.DeadlineS+1) * time.Second
		answer := send(service, "token-ana", "k1", "t-1", body)
		expect(test, "a saga past its deadline", answer, http.StatusServiceUnavailable)
		for later := range dependents(middle) {
			if count(rec, later, false) != 0 {
				test.Errorf("the step %s ran after the deadline", later)
			}
		}
		undone(test, rec, "after the deadline")
		if rows(world) != 0 {
			test.Error("a saga past its deadline wrote its row")
		}
	})

	for _, step := range flow.Steps {
		for _, when := range []string{"before", "after"} {
			test.Run(fmt.Sprintf("a crash %s the step %s", when, step.Name), func(test *testing.T) {
				world, rec, service := setup()
				rec.crash[step.Name] = when
				if !crashes(func() { send(service, "token-ana", "k1", "trace-crash", body) }) {
					test.Fatal("the crash did not stop the request")
				}
				restarted := start(test, build, rec.deps(world))
				if restarted.Recover == nil {
					test.Fatal("the service has no Recover")
				}
				if err := restarted.Recover(context.Background()); err != nil {
					test.Fatalf("Recover: %v", err)
				}
				if rows(world) != 1 || len(world.Queue.On(flow.Topic)) != 1 {
					test.Fatalf("after the recovery: %d rows and %d events, want 1 and 1", rows(world), len(world.Queue.On(flow.Topic)))
				}
				keysOnce(test, rec, "after the recovery")
				answer := send(restarted, "token-ana", "k1", "t-repeat", body)
				var row map[string]any
				world.Store.Read(flow.Table, fmt.Sprintf("acme|%v", answer.Body["id"]), &row)
				if answer.Status != http.StatusCreated || row == nil {
					test.Errorf("the client's repeat after the recovery: %d %s", answer.Status, answer.Raw)
				}
				if err := restarted.Recover(context.Background()); err != nil || rows(world) != 1 || len(world.Queue.On(flow.Topic)) != 1 {
					test.Error("a second recovery changed something")
				}
			})
		}
	}

	test.Run("a crash during the undos", func(test *testing.T) {
		last := flow.Steps[len(flow.Steps)-1].Name
		var undoable string
		for _, step := range flow.Steps {
			if _, has := undoOf[step.Name]; has && step.Name != last && undoable == "" {
				undoable = step.Name
			}
		}
		if undoable == "" {
			return
		}
		world, rec, service := setup()
		rec.fail[last] = platform.ErrRejected
		rec.crash[undoOf[undoable]] = "before"
		if !crashes(func() { send(service, "token-ana", "k1", "t-1", body) }) {
			test.Fatal("the crash did not stop the request")
		}
		restarted := start(test, build, rec.deps(world))
		if err := restarted.Recover(context.Background()); err != nil {
			test.Fatalf("Recover: %v", err)
		}
		undone(test, rec, "after the recovery")
		if rows(world) != 0 {
			test.Error("an undone saga wrote its row")
		}
	})

	test.Run("the deadline passes during a crash", func(test *testing.T) {
		last := flow.Steps[len(flow.Steps)-1].Name
		world, rec, service := setup()
		rec.crash[last] = "before"
		if !crashes(func() { send(service, "token-ana", "k1", "t-1", body) }) {
			test.Fatal("the crash did not stop the request")
		}
		world.Clock.Advance(time.Duration(flow.DeadlineS+1) * time.Second)
		restarted := start(test, build, rec.deps(world))
		if err := restarted.Recover(context.Background()); err != nil {
			test.Fatalf("Recover: %v", err)
		}
		if count(rec, last, false) != 0 || rows(world) != 0 {
			test.Error("a saga past its deadline went on after the recovery")
		}
		undone(test, rec, "after the recovery")
	})

	test.Run("tenants", func(test *testing.T) {
		_, rec, service := setup()
		first := send(service, "token-ana", "k1", "t-1", body)
		second := send(service, "token-carla", "k1", "t-2", body)
		if first.Status != http.StatusCreated || second.Status != http.StatusCreated || first.Body["id"] == second.Body["id"] {
			test.Fatalf("two tenants with one Idempotency-Key: %s and %s", first.Raw, second.Raw)
		}
		for _, step := range flow.Steps {
			if step.Name == "price" {
				continue
			}
			keys := map[string]bool{}
			for _, call := range rec.calls() {
				if call.op == step.Name {
					keys[call.key] = true
				}
			}
			if len(keys) != 2 {
				test.Errorf("the step %s used %d keys for the two tenants' sagas, want 2", step.Name, len(keys))
			}
		}
	})
}

// crashes reports whether work panicked.
func crashes(work func()) (crashed bool) {
	defer func() { crashed = recover() != nil }()
	work()
	return false
}
