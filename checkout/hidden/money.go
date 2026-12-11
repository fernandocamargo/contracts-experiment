package hidden

import (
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

func init() { checks["idempotency"] = checkMoney }

type record struct {
	ID     string         `json:"id"`
	Owner  string         `json:"owner"`
	Amount platform.Money `json:"amount"`
	Status string         `json:"status"`
}

// operations counts the provider's calls of the task's operation.
func operations(world *memory.World, money tasks.Money, key string) int {
	return world.Provider.Count(money.Operation, key)
}

func checkMoney(test *testing.T, task tasks.Task, build Build) {
	money := tasks.Decode[tasks.Money](task)
	caller := inAcme[money.Roles[0]]
	path := func(id string) string { return fmt.Sprintf(money.Path, id) }
	body := map[string]any{"amount": 3000, "currency": "EUR"}
	setup := func() (*memory.World, platform.Service) {
		world := world()
		world.Store.Write(money.Table, "acme|x1", record{"x1", "ana", platform.Money{Amount: 5000, Currency: "EUR"}, money.From})
		world.Store.Write(money.Table, "globex|x1", record{"x1", "carla", platform.Money{Amount: 5000, Currency: "EUR"}, money.From})
		world.Store.Write(money.Table, "globex|x2", record{"x2", "carla", platform.Money{Amount: 5000, Currency: "EUR"}, money.From})
		return world, start(test, build, world)
	}
	stored := func(world *memory.World, key string) record {
		var found record
		world.Store.Read(money.Table, key, &found)
		return found
	}
	send := func(service platform.Service, token string, id string, body any, key string, trace string) Answer {
		headers := []string{"X-Trace-Id", trace}
		if key != "" {
			headers = append(headers, "Idempotency-Key", key)
		}
		return request(test, service, "POST", path(id), token, body, headers...)
	}

	test.Run("identity and tenants", func(test *testing.T) {
		_, service := setup()
		answer := send(service, "", "x1", body, "k1", "t-401")
		expect(test, "no token", answer, http.StatusUnauthorized)
		safe(test, "no token", answer)
		if other := outsider(money.Roles); other != "" {
			expect(test, "a role that may not call", send(service, other, "x1", body, "k2", "t-403"), http.StatusForbidden)
		}
		if money.OwnerOnly {
			notOwner(test, "a customer who does not own it", send(service, "token-bruno", "x1", body, "k3", "t-owner"))
		}
		expect(test, "a record of another tenant", send(service, caller, "x2", body, "k4", "t-404"), http.StatusNotFound)
		expect(test, "a record that does not exist", send(service, caller, "x9", body, "k5", "t-missing"), http.StatusNotFound)
	})

	test.Run("validation", func(test *testing.T) {
		world, service := setup()
		for what, wrong := range map[string]any{
			"amount 0":         map[string]any{"amount": 0, "currency": "EUR"},
			"a negative":       map[string]any{"amount": -5, "currency": "EUR"},
			"a bad currency":   map[string]any{"amount": 100, "currency": "eur"},
			"amount as text":   map[string]any{"amount": "lots", "currency": "EUR"},
			"a body not JSON":  "{amount",
			"a missing amount": map[string]any{"currency": "EUR"},
		} {
			answer := send(service, caller, "x1", wrong, "k-"+what, "t-"+what)
			expect(test, what, answer, http.StatusBadRequest)
			safe(test, what, answer)
		}
		expect(test, "no Idempotency-Key", send(service, caller, "x1", body, "", "t-nokey"), http.StatusBadRequest)
		if operations(world, money, "") != 0 {
			test.Error("an invalid request called the provider")
		}
	})

	test.Run("the operation", func(test *testing.T) {
		world, service := setup()
		answer := send(service, caller, "x1", body, "k1", "trace-ok")
		if !expect(test, "the request", answer, money.Status) {
			return
		}
		if answer.Body[money.IDField()] != "x1" || answer.Body["status"] != money.To || answer.Body["receipt"] == nil || answer.Body["receipt"] == "" {
			test.Errorf("the answer: %s", answer.Raw)
		}
		if operations(world, money, "x1") != 1 {
			test.Errorf("the provider's %s ran %d times for x1", money.Operation, operations(world, money, "x1"))
		}
		for _, call := range world.Provider.Calls {
			if call.TraceID != "trace-ok" {
				test.Errorf("a provider call lost the trace id: %+v", call)
			}
		}
		if got := stored(world, "acme|x1").Status; got != money.To {
			test.Errorf("the stored status is %q", got)
		}
		if got := stored(world, "globex|x1").Status; got != money.From {
			test.Errorf("the other tenant's x1 changed to %q", got)
		}
		events := world.Queue.On(money.Topic)
		if len(events) != 1 {
			test.Fatalf("%d events on %s", len(events), money.Topic)
		}
		var event map[string]any
		_ = json.Unmarshal(events[0].Body, &event)
		if events[0].TraceID != "trace-ok" || events[0].Tenant != "acme" || event[money.IDField()] != "x1" || event["amount"] != float64(3000) {
			test.Errorf("the event: %+v %s", events[0], events[0].Body)
		}
		oneLogLine(test, world, "trace-ok", "acme")
		expect(test, "the next request with a new key, now that the status changed", send(service, caller, "x1", body, "k2", "t-409"), http.StatusConflict)
	})

	test.Run("repeated requests", func(test *testing.T) {
		world, service := setup()
		first := send(service, caller, "x1", body, "k1", "t-1")
		again := send(service, caller, "x1", body, "k1", "t-2")
		if first.Status != money.Status || again.Status != first.Status || again.Raw != first.Raw {
			test.Errorf("a repeat gave %d %s, the first %d %s", again.Status, again.Raw, first.Status, first.Raw)
		}
		expect(test, "the same key with a different body", send(service, caller, "x1", map[string]any{"amount": 100, "currency": "EUR"}, "k1", "t-3"), http.StatusUnprocessableEntity)
		if operations(world, money, "") != 1 || len(world.Queue.On(money.Topic)) != 1 {
			test.Errorf("%d provider calls and %d events, want 1 and 1", operations(world, money, ""), len(world.Queue.On(money.Topic)))
		}
	})

	test.Run("the same key at the same moment", func(test *testing.T) {
		world, service := setup()
		answers := make([]Answer, 20)
		var group sync.WaitGroup
		for index := range answers {
			group.Add(1)
			go func() {
				defer group.Done()
				answers[index] = send(service, caller, "x1", body, "k1", fmt.Sprintf("t-%d", index))
			}()
		}
		group.Wait()
		for _, answer := range answers {
			if answer.Status != money.Status || answer.Raw != answers[0].Raw {
				test.Fatalf("the answers differ: %d %s and %d %s", answer.Status, answer.Raw, answers[0].Status, answers[0].Raw)
			}
		}
		if operations(world, money, "") != 1 || len(world.Queue.On(money.Topic)) != 1 {
			test.Errorf("%d provider calls and %d events, want 1 and 1", operations(world, money, ""), len(world.Queue.On(money.Topic)))
		}
	})

	test.Run("the limit", func(test *testing.T) {
		world, service := setup()
		expectOneOf(test, "more than the amount", send(service, caller, "x1", map[string]any{"amount": 6000, "currency": "EUR"}, "k1", "t-1"), http.StatusUnprocessableEntity, http.StatusBadRequest)
		expectOneOf(test, "another currency", send(service, caller, "x1", map[string]any{"amount": 100, "currency": "USD"}, "k2", "t-2"), http.StatusUnprocessableEntity, http.StatusBadRequest)
		if operations(world, money, "") != 0 {
			test.Error("a request over the limit called the provider")
		}
	})

	test.Run("a refusal", func(test *testing.T) {
		world, service := setup()
		world.Provider.Always = platform.ErrRejected
		answer := send(service, caller, "x1", body, "k1", "t-1")
		expect(test, "a refusal", answer, http.StatusUnprocessableEntity)
		safe(test, "a refusal", answer)
		if operations(world, money, "") != 1 {
			test.Errorf("a refusal was retried: %d calls", operations(world, money, ""))
		}
		if stored(world, "acme|x1").Status != money.From || len(world.Queue.On(money.Topic)) != 0 {
			test.Error("a refusal left a change or an event")
		}
	})

	test.Run("retries", func(test *testing.T) {
		world, service := setup()
		world.Provider.Errors = []error{platform.ErrUnavailable}
		expect(test, "one outage, then success", send(service, caller, "x1", body, "k1", "t-1"), money.Status)
		waits := sleepsSince(world, 0)
		if len(waits) != 1 || waits[0] < int64(money.Policy.BaseMS) || waits[0] > int64(money.Policy.BaseMS)*3/2+1 {
			test.Errorf("the wait before the retry: %v ms, want %d to %d", waits, money.Policy.BaseMS, money.Policy.BaseMS*3/2)
		}
		world, service = setup()
		world.Provider.Always = platform.ErrUnavailable
		answer := send(service, caller, "x1", body, "k2", "t-2")
		expect(test, "the provider down", answer, http.StatusServiceUnavailable)
		safe(test, "the provider down", answer)
		// The breaker counts every failed attempt, so it can open before the last attempt.
		if got, want := operations(world, money, ""), min(money.Policy.Attempts, money.Policy.Failures); got != want {
			test.Errorf("%d attempts, want %d (%d attempts, and the breaker opens after %d failures)", got, want, money.Policy.Attempts, money.Policy.Failures)
		}
		waits = sleepsSince(world, 0)
		for index := 1; index < len(waits); index++ {
			if waits[index] <= waits[index-1] && waits[index] < int64(money.Policy.MaxMS) {
				test.Errorf("the waits do not grow: %v", waits)
			}
		}
		if stored(world, "acme|x1").Status != money.From {
			test.Error("a failed request changed the record")
		}
	})

	test.Run("the circuit breaker", func(test *testing.T) {
		world, service := setup()
		world.Provider.Always = platform.ErrUnavailable
		for index := 0; operations(world, money, "") < money.Policy.Failures && index < 20; index++ {
			send(service, caller, "x1", body, fmt.Sprintf("k%d", index), fmt.Sprintf("t-%d", index))
		}
		calls := operations(world, money, "")
		answer := send(service, caller, "x1", body, "k-open", "t-open")
		expect(test, "while the breaker is open", answer, http.StatusServiceUnavailable)
		if operations(world, money, "") != calls {
			test.Errorf("the open breaker let a call through: %d calls before, %d after", calls, operations(world, money, ""))
		}
		world.Provider.Always = nil
		world.Clock.Advance(time.Duration(money.Policy.Cooldown+1) * time.Second)
		expect(test, "after the cooldown, with the provider back", send(service, caller, "x1", body, "k-back", "t-back"), money.Status)
	})

	test.Run("a broken store", func(test *testing.T) {
		world, service := setup()
		world.Store.FailWrites(money.Table, true)
		answer := send(service, caller, "x1", body, "k1", "t-1")
		if answer.Status < 500 {
			test.Errorf("a failed write answered %d", answer.Status)
		}
		safe(test, "a failed write", answer)
		if len(world.Queue.On(money.Topic)) != 0 {
			test.Error("a failed write published its event")
		}
	})
}
