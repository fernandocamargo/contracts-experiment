package hidden

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
	"github.com/fernandocamargo/contracts-experiment/checkout/tasks"
)

func init() { checks["growth"] = checkGrowth }

func checkGrowth(test *testing.T, task tasks.Task, build Build) {
	growth := tasks.Decode[tasks.Growth](task)
	if growth.Variant == "webhook" {
		checkWebhook(test, growth, build)
		return
	}
	checkExpiry(test, growth, build)
}

// ---- Signed webhooks ---------------------------------------------------------------------------------------------------

func checkWebhook(test *testing.T, growth tasks.Growth, build Build) {
	extra := any("t-77")
	if growth.Extra == "amount" {
		extra = map[string]any{"amount": float64(1500), "currency": "EUR"}
	}
	event := func(id string, partner string) map[string]any {
		return map[string]any{"eventId": id, growth.Key: "k-" + id, "partner": partner, growth.Extra: extra}
	}
	setup := func() (*memory.World, platform.Service) {
		world := world()
		return world, start(test, build, world)
	}
	send := func(service platform.Service, id string, tenant string, trace string, body any, attempt int) error {
		each := message(test, "m-"+id+"-"+trace, tenant, trace, body)
		each.Attempt = attempt
		return deliver(service, growth.Topic, each)
	}
	logRow := func(world *memory.World, tenant string, id string) map[string]any {
		var row map[string]any
		world.Store.Read("partner-deliveries", tenant+"|"+id, &row)
		return row
	}
	logged := func(test *testing.T, world *memory.World, tenant string, id string, status string, attempts int) {
		test.Helper()
		row := logRow(world, tenant, id)
		if row["status"] != status || row["attempts"] != float64(attempts) || row["partner"] != "partner-1" || row["eventId"] != id {
			test.Errorf("the delivery log of %s: %v, want status %s after %d deliveries", id, row, status, attempts)
		}
	}

	test.Run("a signed delivery", func(test *testing.T) {
		world, service := setup()
		if err := send(service, "e1", "acme", "trace-ok", event("e1", "partner-1"), 1); err != nil {
			test.Fatalf("a delivered event was not acknowledged: %v", err)
		}
		received := world.Partners.Received()
		if len(received) != 1 || received[0].Partner != "partner-1" {
			test.Fatalf("the partners received %+v", received)
		}
		webhook := received[0].Webhook
		var body map[string]any
		if err := json.Unmarshal(webhook.Body, &body); err != nil || body["event"] != growth.Event || body["eventId"] != "e1" ||
			body[growth.Key] != "k-e1" || fmt.Sprint(body[growth.Extra]) != fmt.Sprint(extra) {
			test.Errorf("the body: %s", webhook.Body)
		}
		mac := hmac.New(sha256.New, []byte("secret-one"))
		mac.Write(webhook.Body)
		if want := "sha256=" + hex.EncodeToString(mac.Sum(nil)); webhook.Headers["X-Signature"] != want {
			test.Errorf("X-Signature is %q, want %q", webhook.Headers["X-Signature"], want)
		}
		if webhook.Headers["X-Event-Id"] != "e1" || webhook.Headers["X-Trace-Id"] != "trace-ok" || received[0].TraceID != "trace-ok" {
			test.Errorf("the headers %v, or the call's trace %q", webhook.Headers, received[0].TraceID)
		}
		logged(test, world, "acme", "e1", "delivered", 1)
		oneLogLine(test, world, "trace-ok", "acme")
	})

	test.Run("the same event again", func(test *testing.T) {
		world, service := setup()
		send(service, "e1", "acme", "t-1", event("e1", "partner-1"), 1)
		if err := send(service, "e1", "acme", "t-1", event("e1", "partner-1"), 2); err != nil {
			test.Errorf("a redelivery was not acknowledged: %v", err)
		}
		send(service, "e1", "acme", "t-2", event("e1", "partner-1"), 1)
		if len(world.Partners.Received()) != 1 {
			test.Errorf("one event reached the partner %d times", len(world.Partners.Received()))
		}
		send(service, "e1", "globex", "t-3", event("e1", "partner-1"), 1)
		if len(world.Partners.Received()) != 2 {
			test.Error("the same event id in another tenant did not reach the partner")
		}
	})

	test.Run("a failure that can pass", func(test *testing.T) {
		// A retry inside the delivery (rules 12 and 13) or a redelivery: either way the partner gets the event once.
		world, service := setup()
		world.Partners.Errors = []error{platform.ErrUnavailable}
		deliveries := 1
		if err := send(service, "e1", "acme", "t-1", event("e1", "partner-1"), 1); err != nil {
			deliveries = 2
			if err := send(service, "e1", "acme", "t-1", event("e1", "partner-1"), 2); err != nil {
				test.Errorf("the redelivery was not acknowledged: %v", err)
			}
		}
		if len(world.Partners.Received()) != 1 {
			test.Errorf("the partner received the event %d times", len(world.Partners.Received()))
		}
		logged(test, world, "acme", "e1", "delivered", deliveries)
	})

	test.Run("a partner that stays down", func(test *testing.T) {
		world, service := setup()
		world.Partners.Always = platform.ErrUnavailable
		for attempt := 1; attempt < growth.Attempts; attempt++ {
			if err := send(service, "e1", "acme", "t-1", event("e1", "partner-1"), attempt); err == nil {
				test.Fatalf("delivery %d was acknowledged while the partner is down", attempt)
			}
		}
		if err := send(service, "e1", "acme", "t-1", event("e1", "partner-1"), growth.Attempts); err != nil {
			test.Errorf("the last delivery was not acknowledged: %v", err)
		}
		deadLetters(test, world, 1, "after the last delivery")
		logged(test, world, "acme", "e1", "failed", growth.Attempts)
	})

	test.Run("a refusal", func(test *testing.T) {
		world, service := setup()
		world.Partners.Always = platform.ErrRejected
		if err := send(service, "e1", "acme", "t-1", event("e1", "partner-1"), 1); err != nil {
			test.Errorf("a refused delivery was not acknowledged at once: %v", err)
		}
		if world.Partners.Count("send", "") != 1 {
			test.Errorf("a refusal was retried: %d sends", world.Partners.Count("send", ""))
		}
		deadLetters(test, world, 1, "a refusal")
		logged(test, world, "acme", "e1", "failed", 1)
	})

	test.Run("events that can never succeed", func(test *testing.T) {
		world, service := setup()
		missing := event("e2", "partner-1")
		delete(missing, growth.Key)
		poison := map[string]any{"an unknown partner": event("e1", "partner-9"), "a missing field": missing, "a body that is not JSON": []byte("{")}
		for what, body := range poison {
			if err := send(service, "p", "acme", "t-"+what, body, 1); err != nil {
				test.Errorf("%s: the message was not acknowledged at once: %v", what, err)
			}
		}
		deadLetters(test, world, len(poison), "poison")
		if len(world.Partners.Received()) != 0 {
			test.Error("a poison event reached a partner")
		}
	})
}

// ---- Expiry ----------------------------------------------------------------------------------------------------------

func checkExpiry(test *testing.T, growth tasks.Growth, build Build) {
	after := time.Duration(growth.AfterMin) * time.Minute
	every := time.Duration(growth.EveryMin) * time.Minute
	setup := func() *memory.World {
		world := world()
		now := world.Clock.Now()
		row := func(id string, status string, age time.Duration) map[string]any {
			return map[string]any{"id": id, "eventId": "ev-" + id, "customer": "ana", "quantity": 2, "status": status,
				growth.Since: now.Add(-age).Format(time.RFC3339), "reservationId": "res-" + id}
		}
		world.Store.Write(growth.Table, "acme|r1", row("r1", growth.From, after+time.Minute))
		// r2 is due one minute after the first run, so the second run changes it.
		world.Store.Write(growth.Table, "acme|r2", row("r2", growth.From, after-every-time.Minute))
		world.Store.Write(growth.Table, "acme|r3", row("r3", "confirmed", after+30*time.Minute))
		world.Store.Write(growth.Table, "globex|g1", row("g1", growth.From, after+time.Minute))
		start(test, build, world)
		if len(world.Scheduler.Jobs()) == 0 {
			test.Fatal("NewService registered no job with the Scheduler")
		}
		return world
	}
	status := func(world *memory.World, key string) string {
		var row map[string]any
		world.Store.Read(growth.Table, key, &row)
		value, _ := row["status"].(string)
		return value
	}
	signals := func(world *memory.World) []platform.Message { return world.Queue.On(growth.Signal) }
	run := func(world *memory.World) {
		world.Clock.Advance(every)
		_ = world.Scheduler.Run(context.Background())
	}

	test.Run("rows past their time change once", func(test *testing.T) {
		world := setup()
		_ = world.Scheduler.Run(context.Background())
		if status(world, "acme|r1") != growth.From {
			test.Fatal("the job ran before its interval")
		}
		run(world)
		if status(world, "acme|r1") != growth.To || status(world, "acme|r2") != growth.From || status(world, "acme|r3") != "confirmed" || status(world, "globex|g1") != growth.To {
			test.Errorf("after the first run: r1 %s, r2 %s, r3 %s, globex's g1 %s", status(world, "acme|r1"), status(world, "acme|r2"), status(world, "acme|r3"), status(world, "globex|g1"))
		}
		var row map[string]any
		world.Store.Read(growth.Table, "acme|r1", &row)
		if row["customer"] != "ana" || row["quantity"] != float64(2) {
			test.Errorf("the change lost fields: %v", row)
		}
		events := signals(world)
		tenants := map[string]bool{}
		for _, each := range events {
			tenants[each.Tenant] = true
			if each.TraceID == "" {
				test.Error("an event has no trace id")
			}
		}
		if len(events) != 2 || !tenants["acme"] || !tenants["globex"] {
			test.Errorf("%d events, in the tenants %v; want one for acme's r1 and one for globex's g1", len(events), tenants)
		}
		var body map[string]any
		for _, each := range events {
			if each.Tenant == "acme" {
				_ = json.Unmarshal(each.Body, &body)
			}
		}
		if growth.Release && body["orderId"] != "r1" || !growth.Release && (body["holdId"] != "r1" || body["eventId"] != "ev-r1") {
			test.Errorf("the event's body: %v", body)
		}
		run(world)
		if status(world, "acme|r2") != growth.To || len(signals(world)) != 3 {
			test.Errorf("after the second run: r2 %s, %d events; want r2 changed and one more event", status(world, "acme|r2"), len(signals(world)))
		}
		run(world)
		if len(signals(world)) != 3 {
			test.Errorf("a row changed twice: %d events after a third run", len(signals(world)))
		}
		if growth.Release && (world.Inventory.Count("release", "res-r1") != 1 || world.Inventory.Count("release", "res-r3") != 0) {
			test.Errorf("releases: r1 %d, r3 %d", world.Inventory.Count("release", "res-r1"), world.Inventory.Count("release", "res-r3"))
		}
	})

	if growth.Release {
		test.Run("a release that fails", func(test *testing.T) {
			// The inventory is down for the whole first run, so retries inside the run (rules 12 and 13) cannot help.
			world := setup()
			world.Inventory.Always = platform.ErrUnavailable
			run(world)
			if status(world, "acme|r1") != growth.From || status(world, "globex|g1") != growth.From || len(signals(world)) != 0 {
				test.Errorf("with the inventory down: r1 %s, g1 %s, %d events; want no order cancelled", status(world, "acme|r1"), status(world, "globex|g1"), len(signals(world)))
			}
			world.Inventory.Always = nil
			run(world)
			if status(world, "acme|r1") != growth.To || status(world, "globex|g1") != growth.To || len(signals(world)) != 3 {
				test.Errorf("the next run did not try again: r1 %s, g1 %s, %d events", status(world, "acme|r1"), status(world, "globex|g1"), len(signals(world)))
			}
		})
	}
}
