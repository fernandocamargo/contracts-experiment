package hidden

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
	"github.com/fernandocamargo/contracts-experiment/checkout/tasks"
)

func init() {
	checks["limits"] = checkLimit
	checks["backpressure"] = checkBacklog
}

// ---- Rate limiting --------------------------------------------------------------------------------------------------

func checkLimit(test *testing.T, task tasks.Task, build Build) {
	limit := tasks.Decode[tasks.Limit](task)
	path := fmt.Sprintf(limit.Path, "x1")
	setup := func() (*memory.World, platform.Service) {
		world := world()
		world.Tokens["key-partner-3"] = platform.Identity{UserID: "partner-3", Tenant: "acme", Roles: []string{"partner"}, APIKey: "key-partner-3"}
		world.Store.Write(limit.Table, "acme|x1", map[string]any{"id": "x1", "status": "shipped", "note": "kept"})
		world.Store.Write(limit.Table, "globex|x1", map[string]any{"id": "x1", "status": "globex's"})
		world.Store.Write(limit.Table, "globex|x2", map[string]any{"id": "x2", "status": "globex only"})
		return world, start(test, build, world)
	}
	send := func(service platform.Service, token string, path string, trace string) Answer {
		return request(test, service, "GET", path, token, nil, "X-Trace-Id", trace)
	}

	test.Run("the read", func(test *testing.T) {
		world, service := setup()
		answer := send(service, "key-partner-1", path, "trace-ok")
		if expect(test, "the read", answer, http.StatusOK) && (answer.Body["status"] != "shipped" || answer.Body["note"] != "kept") {
			test.Errorf("the answer: %s", answer.Raw)
		}
		oneLogLine(test, world, "trace-ok", "acme")
		expect(test, "no token", send(service, "", path, "t-1"), http.StatusUnauthorized)
		expect(test, "a customer", send(service, "token-ana", path, "t-2"), http.StatusForbidden)
		expect(test, "a row of another tenant", send(service, "key-partner-2", fmt.Sprintf(limit.Path, "x2"), "t-3"), http.StatusNotFound)
		if answer := send(service, "key-globex-partner", path, "t-4"); answer.Body["status"] != "globex's" {
			test.Errorf("globex's partner read %s", answer.Raw)
		}
	})

	test.Run("the limit", func(test *testing.T) {
		world, service := setup()
		for index := range limit.Burst {
			if !expect(test, fmt.Sprintf("request %d of the burst", index+1), send(service, "key-partner-1", path, fmt.Sprintf("t-%d", index)), http.StatusOK) {
				return
			}
		}
		over := send(service, "key-partner-1", path, "t-over")
		expect(test, "one request over the burst", over, http.StatusTooManyRequests)
		safe(test, "over the limit", over)
		want := int(math.Ceil(1 / limit.Rate))
		if got, err := strconv.Atoi(over.Header.Get("Retry-After")); err != nil || got != want {
			test.Errorf("Retry-After is %q, want %d", over.Header.Get("Retry-After"), want)
		}
		expect(test, "another key of the same tenant", send(service, "key-partner-2", path, "t-other"), http.StatusOK)
		expect(test, "a partner of another tenant", send(service, "key-globex-partner", path, "t-globex"), http.StatusOK)
		world.Clock.Advance(time.Duration(float64(time.Second) / limit.Rate))
		expect(test, "after one refill", send(service, "key-partner-1", path, "t-refill"), http.StatusOK)
		expect(test, "right after the refill", send(service, "key-partner-1", path, "t-again"), http.StatusTooManyRequests)
		world.Clock.Advance(time.Hour)
		for index := range limit.Burst {
			expect(test, fmt.Sprintf("request %d after a long pause", index+1), send(service, "key-partner-1", path, fmt.Sprintf("t-later-%d", index)), http.StatusOK)
		}
		expect(test, "over the burst again: the allowance never grows past it", send(service, "key-partner-1", path, "t-over-again"), http.StatusTooManyRequests)
	})

	test.Run("keys at the same moment", func(test *testing.T) {
		_, service := setup()
		statuses := make([]int, 3*limit.Burst+6)
		var group sync.WaitGroup
		for index := range statuses {
			group.Add(1)
			go func() {
				defer group.Done()
				statuses[index] = send(service, "key-partner-3", path, fmt.Sprintf("t-%d", index)).Status
			}()
		}
		group.Wait()
		allowed := 0
		for _, status := range statuses {
			if status == http.StatusOK {
				allowed++
			}
		}
		if allowed != limit.Burst {
			test.Errorf("%d requests at once passed, want the burst of %d", allowed, limit.Burst)
		}
	})
}

// ---- Backpressure ---------------------------------------------------------------------------------------------------

// gated is a store whose writes to one table wait until the gate opens: the background work stalls, so the buffer
// fills, as it does when a database is slow.
type gated struct {
	platform.Store
	table string
	open  chan struct{}
}

type gatedTx struct {
	platform.Tx
	store *gated
}

func (store *gated) Transaction(ctx context.Context, work func(platform.Tx) error) error {
	return store.Store.Transaction(ctx, func(tx platform.Tx) error { return work(gatedTx{tx, store}) })
}

func (tx gatedTx) Put(table string, key string, value any, expected int64) (int64, error) {
	if table == tx.store.table {
		<-tx.store.open
	}
	return tx.Tx.Put(table, key, value, expected)
}

func checkBacklog(test *testing.T, task tasks.Task, build Build) {
	backlog := tasks.Decode[tasks.Backlog](task)
	batch := func(prefix string, count int) map[string]any {
		items := make([]map[string]any, count)
		for index := range items {
			items[index] = map[string]any{"sku": fmt.Sprintf("%s%d", prefix, index), backlog.Item: index}
		}
		return map[string]any{"items": items}
	}
	send := func(service platform.Service, token string, body any, trace string) Answer {
		return request(test, service, "POST", backlog.Path, token, body, "X-Trace-Id", trace)
	}

	test.Run("the request", func(test *testing.T) {
		world := world()
		service := build(world.Dependencies())
		answer := send(service, "key-partner-1", batch("a", 3), "trace-ok")
		if expect(test, "an upload", answer, http.StatusAccepted) && answer.Body["accepted"] != true {
			test.Errorf("the answer: %s", answer.Raw)
		}
		expect(test, "no token", send(service, "", batch("b", 1), "t-1"), http.StatusUnauthorized)
		expect(test, "a customer", send(service, "token-ana", batch("b", 1), "t-2"), http.StatusForbidden)
		for what, wrong := range map[string]any{
			"no items": map[string]any{"items": []any{}}, "too many items": batch("c", backlog.Max+1),
			"an item without a sku":   map[string]any{"items": []any{map[string]any{"sku": "", backlog.Item: 1}}},
			"a negative value":        map[string]any{"items": []any{map[string]any{"sku": "d", backlog.Item: -1}}},
			"a body that is not JSON": "{",
		} {
			answer := send(service, "key-partner-1", wrong, "t-"+what)
			expect(test, what, answer, http.StatusBadRequest)
			safe(test, what, answer)
		}
		service.Stop()
		var row map[string]any
		if _, found := world.Store.Read(backlog.Table, "acme|key-partner-1/a2", &row); !found || row[backlog.Item] != float64(2) || row["sku"] != "a2" {
			test.Errorf("the item a2 is not stored as it came: %v", row)
		}
		if world.Store.Count(backlog.Table) != 3 {
			test.Errorf("%d rows, want the 3 accepted items", world.Store.Count(backlog.Table))
		}
	})

	test.Run("a full buffer", func(test *testing.T) {
		world := world()
		deps := world.Dependencies()
		gate := &gated{Store: world.Store, table: backlog.Table, open: make(chan struct{})}
		deps.Store = gate
		service := build(deps)
		accepted, refused := 0, 0
		total := backlog.Waiting + backlog.Workers + 5
		for index := range total {
			answer := send(service, "key-partner-1", batch(fmt.Sprintf("r%d-", index), 1), fmt.Sprintf("t-%d", index))
			switch answer.Status {
			case http.StatusAccepted:
				accepted++
			case http.StatusServiceUnavailable:
				refused++
				safe(test, "a full buffer", answer)
			default:
				test.Fatalf("request %d: got %d %s", index, answer.Status, answer.Raw)
			}
			if answer.Status == http.StatusAccepted {
				time.Sleep(2 * time.Millisecond) // a worker may take the item now; the experiment's real time, not the service's
			}
		}
		if accepted < backlog.Waiting || accepted > backlog.Waiting+backlog.Workers || refused == 0 {
			test.Errorf("%d accepted and %d refused, with %d waiting and %d workers", accepted, refused, backlog.Waiting, backlog.Workers)
		}
		close(gate.open)
		service.Stop()
		if got := world.Store.Count(backlog.Table); got != accepted {
			test.Errorf("%d rows after Stop, but %d requests were accepted: work was lost", got, accepted)
		}
	})
}
