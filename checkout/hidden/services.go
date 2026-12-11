package hidden

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
	"github.com/fernandocamargo/contracts-experiment/checkout/tasks"
)

func init() {
	checks["degradation"] = checkDegrade
	checks["breaker"] = checkBreaker
}

// ---- Graceful degradation -------------------------------------------------------------------------------------------

func checkDegrade(test *testing.T, task tasks.Task, build Build) {
	degrade := tasks.Decode[tasks.Degrade](task)
	caller := inAcme[degrade.Roles[0]]
	setup := func() (*memory.World, platform.Service) {
		world := world()
		world.Store.Write(degrade.Table, "acme|x1", degrade.Row)
		other := map[string]any{}
		for key, value := range degrade.Row {
			other[key] = value
		}
		other["id"], other["owner"] = "x2", "carla"
		world.Store.Write(degrade.Table, "globex|x2", other)
		return world, start(test, build, world)
	}
	optional := func(world *memory.World) *memory.Script {
		return map[string]*memory.Script{"track": &world.Carrier.Script, "score": &world.Fraud.Script,
			"recommendations": &world.Catalogue.Suggested, "tax": &world.Catalogue.Taxes}[degrade.Optional]
	}
	read := func(service platform.Service, token string, id string, trace string) Answer {
		return request(test, service, "GET", fmt.Sprintf(degrade.Path, id), token, nil, "X-Trace-Id", trace)
	}
	whole := func(test *testing.T, answer Answer) {
		test.Helper()
		if answer.Body["id"] != "x1" || (degrade.Required == "price" && answer.Body["price"] == nil) {
			test.Errorf("the required part is missing: %s", answer.Raw)
		}
	}

	test.Run("every part", func(test *testing.T) {
		world, service := setup()
		answer := read(service, caller, "x1", "trace-ok")
		if !expect(test, "the read", answer, http.StatusOK) {
			return
		}
		whole(test, answer)
		if answer.Body[degrade.Field] == nil || answer.Body["degraded"] == true {
			test.Errorf("with every service up, the answer lacks %s or says degraded: %s", degrade.Field, answer.Raw)
		}
		oneLogLine(test, world, "trace-ok", "acme")
	})

	for what, failure := range map[string]error{"down": platform.ErrUnavailable, "refusing": platform.ErrRejected} {
		test.Run("the optional service "+what, func(test *testing.T) {
			world, service := setup()
			optional(world).Always = failure
			answer := read(service, caller, "x1", "t-degraded")
			if !expect(test, "the read without the optional part", answer, http.StatusOK) {
				return
			}
			whole(test, answer)
			if answer.Body["degraded"] != true || answer.Body[degrade.Field] != nil {
				test.Errorf("the answer does not say degraded, or still holds %s: %s", degrade.Field, answer.Raw)
			}
		})
	}

	if degrade.Required == "price" {
		test.Run("the required service down", func(test *testing.T) {
			world, service := setup()
			world.Catalogue.Prices.Always = platform.ErrUnavailable
			answer := read(service, caller, "x1", "t-503")
			expect(test, "the read without the price", answer, http.StatusServiceUnavailable)
			safe(test, "the read without the price", answer)
		})
	}

	test.Run("identity and tenants", func(test *testing.T) {
		_, service := setup()
		expect(test, "no token", read(service, "", "x1", "t-1"), http.StatusUnauthorized)
		if other := outsider(degrade.Roles); other != "" {
			expect(test, "a role that may not read", read(service, other, "x1", "t-2"), http.StatusForbidden)
		}
		if degrade.OwnerOnly {
			expect(test, "a customer who does not own it", read(service, "token-bruno", "x1", "t-3"), http.StatusForbidden)
		}
		expect(test, "a row of another tenant", read(service, caller, "x2", "t-4"), http.StatusNotFound)
		expect(test, "a row that does not exist", read(service, caller, "x9", "t-5"), http.StatusNotFound)
	})
}

// ---- Circuit breaker ------------------------------------------------------------------------------------------------

func checkBreaker(test *testing.T, task tasks.Task, build Build) {
	breaker := tasks.Decode[tasks.Breaker](task)
	setup := func() (*memory.World, platform.Service) {
		world := world()
		world.Store.Write(breaker.Table, "acme|x1", breaker.Row)
		closed := map[string]any{}
		for key, value := range breaker.Row {
			closed[key] = value
		}
		closed["id"], closed["status"] = "x3", "done"
		world.Store.Write(breaker.Table, "acme|x3", closed)
		world.Store.Write(breaker.Table, "globex|x2", breaker.Row)
		return world, start(test, build, world)
	}
	client := func(world *memory.World) *memory.Script {
		if breaker.Service == "carrier" {
			return &world.Carrier.Script
		}
		return &world.Inventory.Script
	}
	calls := func(world *memory.World) int { return client(world).Count(breaker.Operation, "") }
	send := func(service platform.Service, token string, id string, trace string) Answer {
		return request(test, service, "POST", fmt.Sprintf(breaker.Path, id), token, map[string]any{}, "X-Trace-Id", trace)
	}
	row := func(world *memory.World) map[string]any {
		var found map[string]any
		world.Store.Read(breaker.Table, "acme|x1", &found)
		return found
	}
	// open sends failing requests until the breaker has seen its failures.
	open := func(world *memory.World, service platform.Service) {
		for index := 0; calls(world) < breaker.Policy.Failures && index < 30; index++ {
			send(service, "token-support", "x1", fmt.Sprintf("t-fail-%d", index))
		}
	}

	test.Run("the change", func(test *testing.T) {
		world, service := setup()
		answer := send(service, "token-support", "x1", "trace-ok")
		if !expect(test, "the change", answer, http.StatusOK) {
			return
		}
		if answer.Body["id"] != "x1" || answer.Body["status"] != breaker.To {
			test.Errorf("the answer: %s", answer.Raw)
		}
		found := row(world)
		if found["status"] != breaker.To || (breaker.Result != "" && (found[breaker.Result] == nil || found[breaker.Result] == "")) {
			test.Errorf("the stored row: %v", found)
		}
		for key := range breaker.Row {
			if key != "status" && fmt.Sprint(found[key]) != fmt.Sprint(breaker.Row[key]) {
				test.Errorf("the field %s changed: %v", key, found[key])
			}
		}
		if client(world).Count(breaker.Operation, breaker.Key) != 1 || client(world).Calls[0].TraceID != "trace-ok" {
			test.Errorf("the %s's calls: %+v", breaker.Service, client(world).Calls)
		}
		oneLogLine(test, world, "trace-ok", "acme")
		expect(test, "a row whose status is not "+breaker.From, send(service, "token-support", "x3", "t-409"), http.StatusConflict)
	})

	test.Run("identity and tenants", func(test *testing.T) {
		world, service := setup()
		expect(test, "no token", send(service, "", "x1", "t-1"), http.StatusUnauthorized)
		expect(test, "a customer", send(service, "token-ana", "x1", "t-2"), http.StatusForbidden)
		expect(test, "a row of another tenant", send(service, "token-support", "x2", "t-3"), http.StatusNotFound)
		if calls(world) != 0 {
			test.Error("a refused request called the service")
		}
	})

	test.Run("a refusal", func(test *testing.T) {
		world, service := setup()
		client(world).Always = platform.ErrRejected
		answer := send(service, "token-support", "x1", "t-1")
		expect(test, "a refusal", answer, http.StatusUnprocessableEntity)
		safe(test, "a refusal", answer)
		if calls(world) != 1 || row(world)["status"] != breaker.From {
			test.Errorf("a refusal was retried (%d calls), or changed the row", calls(world))
		}
	})

	test.Run("retries", func(test *testing.T) {
		world, service := setup()
		client(world).Errors = []error{platform.ErrTimeout}
		expect(test, "one timeout, then success", send(service, "token-support", "x1", "t-1"), http.StatusOK)
		waits := sleepsSince(world, 0)
		if len(waits) != 1 || waits[0] < int64(breaker.Policy.BaseMS) || waits[0] > int64(breaker.Policy.BaseMS)*3/2+1 {
			test.Errorf("the wait before the retry: %v ms, want %d to %d", waits, breaker.Policy.BaseMS, breaker.Policy.BaseMS*3/2)
		}
		world, service = setup()
		client(world).Always = platform.ErrUnavailable
		answer := send(service, "token-support", "x1", "t-2")
		expect(test, "the service down", answer, http.StatusServiceUnavailable)
		safe(test, "the service down", answer)
		// The breaker counts every failed attempt, so it can open before the last attempt.
		if want := min(breaker.Policy.Attempts, breaker.Policy.Failures); calls(world) != want {
			test.Errorf("%d attempts, want %d (%d attempts, and the breaker opens after %d failures)", calls(world), want, breaker.Policy.Attempts, breaker.Policy.Failures)
		}
		waits = sleepsSince(world, 0)
		for index := 1; index < len(waits); index++ {
			if waits[index] <= waits[index-1] && waits[index] < int64(breaker.Policy.MaxMS) {
				test.Errorf("the waits do not grow: %v", waits)
			}
		}
	})

	test.Run("the breaker opens and fails fast", func(test *testing.T) {
		world, service := setup()
		client(world).Always = platform.ErrUnavailable
		open(world, service)
		before := calls(world)
		answer := send(service, "token-support", "x1", "t-open")
		expect(test, "while the breaker is open", answer, http.StatusServiceUnavailable)
		safe(test, "while the breaker is open", answer)
		if calls(world) != before {
			test.Errorf("the open breaker let %d calls through", calls(world)-before)
		}
	})

	test.Run("a failed trial opens it again", func(test *testing.T) {
		world, service := setup()
		client(world).Always = platform.ErrUnavailable
		open(world, service)
		world.Clock.Advance(time.Duration(breaker.Policy.Cooldown+1) * time.Second)
		before := calls(world)
		send(service, "token-support", "x1", "t-trial")
		if got := calls(world) - before; got != 1 {
			test.Errorf("after the wait, %d calls went through, want one trial", got)
		}
		before = calls(world)
		send(service, "token-support", "x1", "t-after-trial")
		if calls(world) != before {
			test.Error("after a failed trial the breaker did not open again")
		}
		client(world).Always = nil
		world.Clock.Advance(time.Duration(breaker.Policy.Cooldown+1) * time.Second)
		expect(test, "a successful trial", send(service, "token-support", "x1", "t-back"), http.StatusOK)
	})

	test.Run("one trial at a time", func(test *testing.T) {
		world := world()
		world.Store.Write(breaker.Table, "acme|x1", breaker.Row)
		deps := world.Dependencies()
		hold := &held{gate: make(chan struct{})}
		deps.Carrier, deps.Inventory = heldCarrier{world.Carrier, hold}, heldInventory{world.Inventory, hold}
		service := start(test, build, deps)
		client(world).Always = platform.ErrUnavailable
		open(world, service)
		world.Clock.Advance(time.Duration(breaker.Policy.Cooldown+1) * time.Second)
		hold.on.Store(true)
		var group sync.WaitGroup
		for index := range 5 {
			group.Add(1)
			go func() {
				defer group.Done()
				send(service, "token-support", "x1", fmt.Sprintf("t-trial-%d", index))
			}()
		}
		time.Sleep(100 * time.Millisecond) // the experiment's real time: let the requests reach the breaker
		if waiting := hold.waiting.Load(); waiting != 1 {
			test.Errorf("%d calls went through while one trial was running, want 1", waiting)
		}
		close(hold.gate)
		group.Wait()
	})

	test.Run("refusals do not open the breaker", func(test *testing.T) {
		world, service := setup()
		client(world).Always = platform.ErrRejected
		for index := range breaker.Policy.Failures + 2 {
			send(service, "token-support", "x1", fmt.Sprintf("t-%d", index))
		}
		if calls(world) != breaker.Policy.Failures+2 {
			test.Errorf("%d calls for %d refused requests: the refusals opened the breaker", calls(world), breaker.Policy.Failures+2)
		}
	})
}

// held holds the calls of the carrier and the inventory at a gate, while on, so a call can still be running when the
// next requests arrive.
type held struct {
	on      atomic.Bool
	waiting atomic.Int32
	gate    chan struct{}
}

func (hold *held) wait() {
	if hold.on.Load() {
		hold.waiting.Add(1)
		<-hold.gate
	}
}

type heldCarrier struct {
	*memory.Carrier
	hold *held
}

func (client heldCarrier) Label(ctx context.Context, shipmentID string, address platform.Address) (platform.Label, error) {
	client.hold.wait()
	return client.Carrier.Label(ctx, shipmentID, address)
}

func (client heldCarrier) Cancel(ctx context.Context, labelID string) error {
	client.hold.wait()
	return client.Carrier.Cancel(ctx, labelID)
}

type heldInventory struct {
	*memory.Inventory
	hold *held
}

func (client heldInventory) Reserve(ctx context.Context, orderID string, sku string, quantity int) (platform.Reservation, error) {
	client.hold.wait()
	return client.Inventory.Reserve(ctx, orderID, sku, quantity)
}

func (client heldInventory) Release(ctx context.Context, reservationID string) error {
	client.hold.wait()
	return client.Inventory.Release(ctx, reservationID)
}
