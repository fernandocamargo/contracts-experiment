package factory

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
)

func payments(effects *int, failWith error) Consumer {
	return Consumer{
		Topic: "provider.events", Attempts: 3,
		Handle: func(_ context.Context, tx platform.Tx, message platform.Message) error {
			if failWith != nil {
				return failWith
			}
			*effects++
			_, err := tx.Put("payments", "p1", map[string]string{"status": "captured"}, platform.Any)
			return err
		},
		Poison: func(err error) bool { return errors.Is(err, errMalformed) },
	}
}

var errMalformed = errors.New("malformed event")

func TestConsumerHandlesARedeliveredMessageOnce(test *testing.T) {
	world := memory.NewWorld()
	runtime := runtimeOf(world)
	effects := 0
	handler := runtime.Handler(payments(&effects, nil))
	message := platform.Message{ID: "evt-1", Tenant: "acme", Attempt: 1}
	for index := 0; index < 3; index++ {
		if err := handler(context.Background(), message); err != nil {
			test.Fatal(err)
		}
	}
	if effects != 1 {
		test.Fatalf("one event, %d effects", effects)
	}
}

func TestConsumerSendsPoisonToTheDeadLetterQueueAtOnceAndRetriesOthersUpToTheLimit(test *testing.T) {
	world := memory.NewWorld()
	runtime := runtimeOf(world)
	effects := 0
	poison := runtime.Handler(payments(&effects, errMalformed))
	if err := poison(context.Background(), platform.Message{ID: "bad", Tenant: "acme", Attempt: 1}); err != nil {
		test.Fatalf("a poison message must be acknowledged, got %v", err)
	}
	transient := runtime.Handler(payments(&effects, platform.ErrUnavailable))
	if err := transient(context.Background(), platform.Message{ID: "slow", Tenant: "acme", Attempt: 1}); err == nil {
		test.Fatal("a transient failure before the limit must ask for a redelivery")
	}
	if err := transient(context.Background(), platform.Message{ID: "slow", Tenant: "acme", Attempt: 3}); err != nil {
		test.Fatalf("the last attempt must go to the dead letter queue, got %v", err)
	}
	if len(world.Queue.Dead) != 2 || world.Queue.Dead[0].Message.ID != "bad" || world.Queue.Dead[1].Message.ID != "slow" {
		test.Fatalf("dead letters %+v", world.Queue.Dead)
	}
	for _, dead := range world.Queue.Dead {
		if dead.Message.TraceID == "" {
			test.Fatal("a dead letter must keep its trace id")
		}
	}
}

func TestConsumerIsolatesTenantsAndRefusesAMessageWithoutOne(test *testing.T) {
	world := memory.NewWorld()
	runtime := runtimeOf(world)
	effects := 0
	handler := runtime.Handler(payments(&effects, nil))
	for _, tenant := range []string{"acme", "globex"} {
		if err := handler(context.Background(), platform.Message{ID: "evt-1", Tenant: tenant, Attempt: 1}); err != nil {
			test.Fatal(err)
		}
	}
	if effects != 2 {
		test.Fatalf("the same id in two tenants is two events: %d effects", effects)
	}
	if err := handler(context.Background(), platform.Message{ID: "evt-2", Attempt: 1}); err != nil || len(world.Queue.Dead) != 1 {
		test.Fatalf("a message without a tenant goes to the dead letter queue: %v %+v", err, world.Queue.Dead)
	}
}

type totals struct {
	Orders int   `json:"orders"`
	Spent  int64 `json:"spent"`
}

func add(current totals, event Event) (totals, error) {
	var amount int64
	if err := json.Unmarshal(event.Body, &amount); err != nil {
		return totals{}, err
	}
	return totals{current.Orders + 1, current.Spent + amount}, nil
}

func TestProjectionAppliesEventsOnceAndInOrderAndAReplayGivesTheSameView(test *testing.T) {
	events := []Event{{"ana", 2, json.RawMessage("20")}, {"ana", 1, json.RawMessage("10")}, {"ana", 2, json.RawMessage("20")}, {"ana", 3, json.RawMessage("30")}}
	build := func() totals {
		store := memory.NewStore(&memory.Queue{})
		for _, event := range events {
			if err := store.Transaction(context.Background(), func(tx platform.Tx) error { return Project(tx, "spend", event, add) }); err != nil {
				test.Fatal(err)
			}
		}
		var result totals
		if err := store.Transaction(context.Background(), func(tx platform.Tx) error {
			value, applied, err := Read[totals](tx, "spend", "ana")
			if err != nil {
				return err
			}
			if applied != 3 {
				test.Fatalf("applied %d", applied)
			}
			result = value
			return nil
		}); err != nil {
			test.Fatal(err)
		}
		return result
	}
	first, replay := build(), build()
	if first != (totals{3, 60}) || first != replay {
		test.Fatalf("view %+v, replay %+v", first, replay)
	}
}
