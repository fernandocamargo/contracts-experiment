package paymentevents_test

import (
	"testing"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/features/check"
	paymentevents "github.com/fernandocamargo/contracts-experiment/checkout/arms/b/features/payment-events"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
)

func TestAnEventDeliveredThreeTimesHasOneEffectAndPoisonGoesToTheDeadLetters(test *testing.T) {
	world := memory.NewWorld()
	world.Store.Write("payments", "acme|p1", map[string]string{"id": "p1", "status": "authorized"})
	service := paymentevents.NewService(world.Dependencies())
	event := check.Body(test, paymentevents.Event{ID: "ev1", Type: "payment.captured", PaymentID: "p1"})
	for attempt := 1; attempt <= 3; attempt++ {
		if err := check.Deliver(test, service, "provider.events", platform.Message{ID: "m1", Tenant: "acme", Body: event, Attempt: attempt}); err != nil {
			test.Fatal(err)
		}
	}
	version, found := world.Store.Read("payments", "acme|p1", &map[string]string{})
	if !found {
		test.Fatal("the payment is missing")
	}
	if version != 2 {
		test.Fatalf("the payment was written %d times", version-1)
	}
	// Malformed and unknown events go to the dead letter queue at once, and the next event still passes.
	if err := check.Deliver(test, service, "provider.events", platform.Message{ID: "m2", Tenant: "acme", Body: []byte("{not json")}); err != nil {
		test.Fatal(err)
	}
	if err := check.Deliver(test, service, "provider.events", platform.Message{ID: "m3", Tenant: "acme", Body: check.Body(test, paymentevents.Event{ID: "ev3", Type: "payment.lost", PaymentID: "p1"})}); err != nil {
		test.Fatal(err)
	}
	if err := check.Deliver(test, service, "provider.events", platform.Message{ID: "m4", Tenant: "acme", Body: check.Body(test, paymentevents.Event{ID: "ev4", Type: "payment.refunded", PaymentID: "p1"})}); err != nil {
		test.Fatal(err)
	}
	var stored map[string]string
	if _, found := world.Store.Read("payments", "acme|p1", &stored); !found {
		test.Fatal("the payment is missing")
	}
	if stored["status"] != "refunded" || len(world.Queue.Dead) != 2 {
		test.Fatalf("status %s, %d dead letters", stored["status"], len(world.Queue.Dead))
	}
	// A payment that is missing for now is retried, then dead-lettered at the attempt limit.
	missing := check.Body(test, paymentevents.Event{ID: "ev5", Type: "payment.captured", PaymentID: "p9"})
	if err := check.Deliver(test, service, "provider.events", platform.Message{ID: "m5", Tenant: "acme", Body: missing, Attempt: 1}); err == nil {
		test.Fatal("a missing payment was acknowledged at the first attempt")
	}
	if err := check.Deliver(test, service, "provider.events", platform.Message{ID: "m5", Tenant: "acme", Body: missing, Attempt: 3}); err != nil || len(world.Queue.Dead) != 3 {
		test.Fatalf("at the limit: %v, %d dead letters", err, len(world.Queue.Dead))
	}
}
