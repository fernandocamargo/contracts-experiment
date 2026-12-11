package holdseats_test

import (
	"net/http"
	"sync"
	"testing"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/features/check"
	holdseats "github.com/fernandocamargo/contracts-experiment/checkout/arms/b/features/hold-seats"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
)

func TestTwoHundredBuyersForFiftySeats(test *testing.T) {
	world := memory.NewWorld()
	world.Store.Write("events", "acme|e1", holdseats.Resource{ID: "e1", Seats: 50})
	world.Store.Write("events", "globex|e1", holdseats.Resource{ID: "e1", Seats: 50})
	service := holdseats.NewService(world.Dependencies())
	var group sync.WaitGroup
	statuses := make([]int, 200)
	for index := range statuses {
		group.Add(1)
		go func() {
			defer group.Done()
			statuses[index] = check.Request(test, service, "POST", "/events/e1/seats/hold", "token-ana", map[string]int{"quantity": 1}).Status
		}()
	}
	group.Wait()
	held := 0
	for _, status := range statuses {
		if status == http.StatusCreated {
			held++
		} else if status != http.StatusConflict {
			test.Fatalf("got %d", status)
		}
	}
	var event holdseats.Resource
	world.Store.Read("events", "acme|e1", &event)
	if held != 50 || len(event.Holds) != 50 {
		test.Fatalf("%d holds answered, %d stored", held, len(event.Holds))
	}
	// The other tenant's event with the same id is untouched.
	world.Store.Read("events", "globex|e1", &event)
	if len(event.Holds) != 0 {
		test.Fatal("a hold crossed tenants")
	}
}
