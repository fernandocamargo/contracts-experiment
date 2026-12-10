package memory

import (
	"context"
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
