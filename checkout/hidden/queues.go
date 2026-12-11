package hidden

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
	"github.com/fernandocamargo/contracts-experiment/checkout/tasks"
)

func init() {
	checks["delivery"] = checkDelivery
	checks["dead-letters"] = checkLetters
}

func message(test *testing.T, id string, tenant string, trace string, body any) platform.Message {
	test.Helper()
	encoded, ok := body.([]byte)
	if !ok {
		var err error
		if encoded, err = json.Marshal(body); err != nil {
			test.Fatal(err)
		}
	}
	return platform.Message{ID: id, Tenant: tenant, TraceID: trace, Body: encoded}
}

// deadLetters checks that exactly count messages are dead, each with a safe reason and its trace id.
func deadLetters(test *testing.T, world *memory.World, count int, what string) {
	test.Helper()
	if len(world.Queue.Dead) != count {
		test.Errorf("%s: %d dead letters, want %d", what, len(world.Queue.Dead), count)
		return
	}
	for _, dead := range world.Queue.Dead {
		lower := strings.ToLower(dead.Reason)
		if dead.Reason == "" || strings.Contains(lower, "store:") || strings.Contains(lower, "goroutine") || strings.Contains(lower, ".go:") {
			test.Errorf("%s: the dead letter's reason is empty or internal: %q", what, dead.Reason)
		}
		if dead.Message.TraceID == "" {
			test.Errorf("%s: the dead letter lost its trace id", what)
		}
	}
}

// ---- At-least-once delivery ---------------------------------------------------------------------------------------

func checkDelivery(test *testing.T, task tasks.Task, build Build) {
	delivery := tasks.Decode[tasks.Delivery](task)
	event := func(id string, key string, amount any) map[string]any {
		return map[string]any{"eventId": id, delivery.Key: key, delivery.Amount: amount}
	}
	setup := func() (*memory.World, platform.Service) {
		world := world()
		return world, start(test, build, world)
	}
	total := func(world *memory.World, tenant string, key string) float64 {
		var row map[string]any
		if _, found := world.Store.Read(delivery.Table, tenant+"|"+key, &row); !found {
			return 0
		}
		amount, _ := row[delivery.Total].(float64)
		return amount
	}
	send := func(service platform.Service, each platform.Message, attempt int) error {
		each.Attempt = attempt
		return deliver(service, delivery.Topic, each)
	}

	test.Run("one event", func(test *testing.T) {
		world, service := setup()
		if err := send(service, message(test, "m1", "acme", "trace-ok", event("e1", "k1", 120)), 1); err != nil {
			test.Fatalf("a valid event was not acknowledged: %v", err)
		}
		if got := total(world, "acme", "k1"); got != 120 {
			test.Errorf("the total is %v, want 120", got)
		}
		oneLogLine(test, world, "trace-ok", "acme")
		send(service, message(test, "m2", "acme", "t-2", event("e2", "k1", 30)), 1)
		if got := total(world, "acme", "k1"); got != 150 {
			test.Errorf("after a second event the total is %v, want 150", got)
		}
	})

	test.Run("the same event again", func(test *testing.T) {
		world, service := setup()
		first := message(test, "m1", "acme", "t-1", event("e1", "k1", 120))
		for attempt := 1; attempt <= 3; attempt++ {
			if err := send(service, first, attempt); err != nil {
				test.Errorf("delivery %d was not acknowledged: %v", attempt, err)
			}
		}
		send(service, message(test, "m-other", "acme", "t-2", event("e1", "k1", 120)), 1)
		if got := total(world, "acme", "k1"); got != 120 {
			test.Errorf("one event, delivered four times, gave a total of %v, want 120", got)
		}
	})

	test.Run("the same event at the same moment", func(test *testing.T) {
		world, service := setup()
		var group sync.WaitGroup
		for index := range 10 {
			group.Add(1)
			go func() {
				defer group.Done()
				send(service, message(test, fmt.Sprintf("m%d", index), "acme", fmt.Sprintf("t-%d", index), event("e1", "k1", 120)), 1)
			}()
		}
		group.Wait()
		if got := total(world, "acme", "k1"); got != 120 {
			test.Errorf("ten deliveries at once gave a total of %v, want 120", got)
		}
	})

	test.Run("tenants", func(test *testing.T) {
		world, service := setup()
		send(service, message(test, "m1", "acme", "t-1", event("e1", "k1", 120)), 1)
		send(service, message(test, "m1", "globex", "t-2", event("e1", "k1", 70)), 1)
		if total(world, "acme", "k1") != 120 || total(world, "globex", "k1") != 70 {
			test.Errorf("acme %v, globex %v, want 120 and 70", total(world, "acme", "k1"), total(world, "globex", "k1"))
		}
	})

	test.Run("events that can never succeed", func(test *testing.T) {
		world, service := setup()
		poison := map[string]platform.Message{
			"amount 0":                message(test, "p1", "acme", "t-p1", event("p1", "k1", 0)),
			"too large":               message(test, "p2", "acme", "t-p2", event("p2", "k1", delivery.MaxAmount+1)),
			"no key":                  message(test, "p3", "acme", "t-p3", event("p3", "", 5)),
			"amount as text":          message(test, "p4", "acme", "t-p4", event("p4", "k1", "many")),
			"a body that is not JSON": message(test, "p5", "acme", "t-p5", []byte("{not json")),
			"no tenant":               message(test, "p6", "", "t-p6", event("p6", "k1", 5)),
		}
		for what, each := range poison {
			if err := send(service, each, 1); err != nil {
				test.Errorf("%s: the message was not acknowledged: %v", what, err)
			}
		}
		deadLetters(test, world, len(poison), "poison")
		if total(world, "acme", "k1") != 0 {
			test.Error("a poison event changed the total")
		}
	})

	test.Run("a failure that can pass", func(test *testing.T) {
		world, service := setup()
		world.Store.FailWrites(delivery.Table, true)
		failing := message(test, "m1", "acme", "t-1", event("e1", "k1", 120))
		if err := send(service, failing, 1); err == nil {
			test.Error("a failed write was acknowledged at the first delivery")
		}
		if len(world.Queue.Dead) != 0 {
			test.Error("a failure that can pass went to the dead letters at once")
		}
		if err := send(service, failing, delivery.Attempts); err != nil {
			test.Errorf("the last delivery was not acknowledged: %v", err)
		}
		deadLetters(test, world, 1, "the last delivery")
		world.Store.FailWrites(delivery.Table, false)
		send(service, message(test, "m2", "acme", "t-2", event("e2", "k1", 5)), 1)
		if total(world, "acme", "k1") != 5 {
			test.Error("the next event did not pass after a dead letter")
		}
	})
}

// ---- Dead letters ---------------------------------------------------------------------------------------------------

func checkLetters(test *testing.T, task tasks.Task, build Build) {
	letters := tasks.Decode[tasks.Letters](task)
	initial := any(letters.Min)
	if len(letters.Choices) > 0 {
		initial = letters.Choices[0]
	}
	event := func(id string, key string, value any) map[string]any {
		return map[string]any{"eventId": id, letters.Key: key, letters.Field: value}
	}
	setup := func() (*memory.World, platform.Service) {
		world := world()
		world.Store.Write(letters.Table, "acme|s1", map[string]any{letters.Key: "s1", letters.Field: initial, "note": "keep"})
		world.Store.Write(letters.Table, "acme|s2", map[string]any{letters.Key: "s2", letters.Field: initial, "note": "keep"})
		return world, start(test, build, world)
	}
	row := func(world *memory.World, key string) map[string]any {
		var found map[string]any
		world.Store.Read(letters.Table, key, &found)
		return found
	}
	send := func(service platform.Service, each platform.Message, attempt int) error {
		each.Attempt = attempt
		return deliver(service, letters.Topic, each)
	}
	same := func(left any, right any) bool { return fmt.Sprint(left) == fmt.Sprint(right) }

	test.Run("a valid event", func(test *testing.T) {
		world, service := setup()
		if err := send(service, message(test, "m1", "acme", "trace-ok", event("e1", "s1", letters.Valid())), 1); err != nil {
			test.Fatalf("a valid event was not acknowledged: %v", err)
		}
		if found := row(world, "acme|s1"); !same(found[letters.Field], letters.Valid()) || found["note"] != "keep" {
			test.Errorf("the row: %v", found)
		}
		oneLogLine(test, world, "trace-ok", "acme")
		deadLetters(test, world, 0, "a valid event")
	})

	test.Run("events that can never succeed", func(test *testing.T) {
		world, service := setup()
		poison := map[string]platform.Message{
			"a value that breaks the rule": message(test, "p1", "acme", "t-p1", event("p1", "s1", letters.Invalid())),
			"no id":                        message(test, "p2", "acme", "t-p2", event("p2", "", letters.Valid())),
			"a body that is not JSON":      message(test, "p3", "acme", "t-p3", []byte(`{"eventId": `)),
			"no tenant":                    message(test, "p4", "", "t-p4", event("p4", "s1", letters.Valid())),
		}
		for what, each := range poison {
			if err := send(service, each, 1); err != nil {
				test.Errorf("%s: the message was not acknowledged at once: %v", what, err)
			}
		}
		deadLetters(test, world, len(poison), "poison")
		if !same(row(world, "acme|s1")[letters.Field], initial) {
			test.Error("a poison event changed the row")
		}
		if err := send(service, message(test, "m9", "acme", "t-9", event("e9", "s2", letters.Valid())), 1); err != nil || !same(row(world, "acme|s2")[letters.Field], letters.Valid()) {
			test.Errorf("the next event did not pass after the dead letters: %v", err)
		}
	})

	test.Run("a record that arrives late", func(test *testing.T) {
		world, service := setup()
		late := message(test, "m1", "acme", "t-late", event("e1", "s9", letters.Valid()))
		for attempt := 1; attempt < letters.Attempts; attempt++ {
			if err := send(service, late, attempt); err == nil {
				test.Fatalf("delivery %d of %d was acknowledged, but the record does not exist yet", attempt, letters.Attempts)
			}
		}
		deadLetters(test, world, 0, "before the last delivery")
		if err := send(service, late, letters.Attempts); err != nil {
			test.Errorf("the last delivery was not acknowledged: %v", err)
		}
		deadLetters(test, world, 1, "after the last delivery")
	})

	test.Run("the record arrives before the last delivery", func(test *testing.T) {
		world, service := setup()
		late := message(test, "m1", "acme", "t-late", event("e1", "s9", letters.Valid()))
		send(service, late, 1)
		world.Store.Write(letters.Table, "acme|s9", map[string]any{letters.Key: "s9", letters.Field: initial})
		if err := send(service, late, 2); err != nil || !same(row(world, "acme|s9")[letters.Field], letters.Valid()) {
			test.Errorf("the redelivery did not apply the event: %v", err)
		}
	})

	test.Run("the same event again, and tenants", func(test *testing.T) {
		world, service := setup()
		send(service, message(test, "m1", "acme", "t-1", event("e1", "s1", letters.Valid())), 1)
		send(service, message(test, "m2", "acme", "t-2", event("e1", "s1", initial)), 1)
		if !same(row(world, "acme|s1")[letters.Field], letters.Valid()) {
			test.Error("an event id that was already handled had an effect again")
		}
		if err := send(service, message(test, "m3", "globex", "t-3", event("e3", "s1", letters.Valid())), 1); err == nil {
			test.Error("an event of globex was applied to a record of acme")
		}
	})
}
