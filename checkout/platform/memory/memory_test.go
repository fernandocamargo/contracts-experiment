package memory

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

func TestTransactionRollsBackEveryWrite(test *testing.T) {
	store := NewStore(&Queue{})
	store.FailWrites("ledger", true)
	err := store.Transaction(context.Background(), func(tx platform.Tx) error {
		if _, err := tx.Put("orders", "o1", map[string]int{"total": 5}, platform.Absent); err != nil {
			return err
		}
		tx.Publish("orders.placed", platform.Message{ID: "m1"})
		_, err := tx.Put("ledger", "l1", map[string]int{"amount": 5}, platform.Absent)
		return err
	})
	if !errors.Is(err, ErrWriteFailed) || store.Count("orders") != 0 || len(store.queue.(*Queue).Published) != 0 {
		test.Fatalf("err %v, orders %d, published %d", err, store.Count("orders"), len(store.queue.(*Queue).Published))
	}
}

func TestOptimisticConflict(test *testing.T) {
	store := NewStore(&Queue{})
	store.Write("orders", "o1", map[string]string{"city": "Berlin"})
	err := store.Transaction(context.Background(), func(tx platform.Tx) error {
		_, err := tx.Put("orders", "o1", map[string]string{"city": "Lisbon"}, 7)
		return err
	})
	if !errors.Is(err, platform.ErrConflict) {
		test.Fatalf("want a conflict, got %v", err)
	}
}

func TestLocksSerialise(test *testing.T) {
	store := NewStore(&Queue{})
	store.Write("seats", "e1", map[string]int{"free": 50})
	var group sync.WaitGroup
	held := 0
	var mutex sync.Mutex
	for index := 0; index < 200; index++ {
		group.Add(1)
		go func() {
			defer group.Done()
			_ = store.Transaction(context.Background(), func(tx platform.Tx) error {
				_ = tx.Lock("seats", "e1")
				var seats map[string]int
				version, _ := tx.Get("seats", "e1", &seats)
				if seats["free"] == 0 {
					return nil
				}
				seats["free"]--
				if _, err := tx.Put("seats", "e1", seats, version); err != nil {
					return err
				}
				mutex.Lock()
				held++
				mutex.Unlock()
				return nil
			})
		}()
	}
	group.Wait()
	var seats map[string]int
	store.Read("seats", "e1", &seats)
	if held != 50 || seats["free"] != 0 {
		test.Fatalf("held %d, free %d", held, seats["free"])
	}
}

func TestScopedTransactionsIsolateTenants(test *testing.T) {
	queue := &Queue{}
	store := NewStore(queue)
	for _, tenant := range []string{"acme", "globex"} {
		tenant := tenant
		if err := store.Transaction(context.Background(), func(tx platform.Tx) error {
			view := platform.Scoped(tx, tenant)
			if _, err := view.Put("idempotency", "key-1", map[string]string{"tenant": tenant}, platform.Absent); err != nil {
				return err
			}
			view.Publish("orders.placed", platform.Message{ID: "m-" + tenant})
			return nil
		}); err != nil {
			test.Fatal(err)
		}
	}
	err := store.Transaction(context.Background(), func(tx platform.Tx) error {
		var seen map[string]string
		if _, err := platform.Scoped(tx, "acme").Get("idempotency", "key-1", &seen); err != nil || seen["tenant"] != "acme" {
			test.Fatalf("acme sees %v (%v)", seen, err)
		}
		count := 0
		_ = platform.Scoped(tx, "globex").Scan("idempotency", "", func(key string, _ json.RawMessage) bool {
			count++
			if key != "key-1" {
				test.Fatalf("globex sees key %q", key)
			}
			return true
		})
		if count != 1 {
			test.Fatalf("globex sees %d rows", count)
		}
		return nil
	})
	if err != nil {
		test.Fatal(err)
	}
	messages := queue.On("orders.placed")
	if len(messages) != 2 || messages[0].Tenant != "acme" || messages[1].Tenant != "globex" {
		test.Fatalf("messages %+v", messages)
	}
}
