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

func init() {
	checks["atomicity"] = checkTransfer
	checks["authorization"] = checkPermit
}

// ---- Atomicity --------------------------------------------------------------------------------------------------------

func checkTransfer(test *testing.T, task tasks.Task, build Build) {
	transfer := tasks.Decode[tasks.Transfer](task)
	half := transfer.Max / 2
	caller := inAcme[transfer.Roles[0]]
	setup := func() (*memory.World, platform.Service) {
		world := world()
		world.Store.Write(transfer.Table, "acme|a1", map[string]any{"id": "a1", "owner": "ana", transfer.Field: half})
		world.Store.Write(transfer.Table, "acme|a2", map[string]any{"id": "a2", "owner": "bruno", transfer.Field: half})
		world.Store.Write(transfer.Table, "globex|g1", map[string]any{"id": "g1", "owner": "carla", transfer.Field: half})
		return world, start(test, build, world)
	}
	send := func(service platform.Service, token string, body any, trace string) Answer {
		return request(test, service, "POST", transfer.Path, token, body, "X-Trace-Id", trace)
	}
	move := func(from string, to string, amount int) map[string]any {
		return map[string]any{"from": from, "to": to, "amount": amount}
	}
	amount := func(world *memory.World, key string) int {
		var row map[string]any
		world.Store.Read(transfer.Table, key, &row)
		value, _ := row[transfer.Field].(float64)
		return int(value)
	}
	untouched := func(test *testing.T, world *memory.World, what string) {
		test.Helper()
		if amount(world, "acme|a1") != half || amount(world, "acme|a2") != half || world.Store.Count(transfer.Journal) != 0 || len(world.Queue.On(transfer.Topic)) != 0 {
			test.Errorf("%s left a change: a1 %d, a2 %d, %d journal rows, %d events", what, amount(world, "acme|a1"), amount(world, "acme|a2"),
				world.Store.Count(transfer.Journal), len(world.Queue.On(transfer.Topic)))
		}
	}

	test.Run("a transfer", func(test *testing.T) {
		world, service := setup()
		answer := send(service, caller, move("a1", "a2", 10), "trace-ok")
		if !expect(test, "a transfer", answer, http.StatusCreated) {
			return
		}
		if answer.Body["from"] != float64(half-10) || answer.Body["to"] != float64(half+10) || answer.Body["transferId"] == nil || answer.Body["transferId"] == "" {
			test.Errorf("the answer: %s", answer.Raw)
		}
		if amount(world, "acme|a1") != half-10 || amount(world, "acme|a2") != half+10 {
			test.Errorf("the rows: a1 %d, a2 %d", amount(world, "acme|a1"), amount(world, "acme|a2"))
		}
		var journal map[string]any
		if _, found := world.Store.Read(transfer.Journal, fmt.Sprintf("acme|%v", answer.Body["transferId"]), &journal); !found ||
			journal["from"] != "a1" || journal["to"] != "a2" || journal["amount"] != float64(10) {
			test.Errorf("the journal row: %v", journal)
		}
		events := world.Queue.On(transfer.Topic)
		var event map[string]any
		if len(events) == 1 {
			_ = json.Unmarshal(events[0].Body, &event)
		}
		if len(events) != 1 || events[0].TraceID != "trace-ok" || event["amount"] != float64(10) || event["from"] != "a1" {
			test.Errorf("the event: %+v", events)
		}
		oneLogLine(test, world, "trace-ok", "acme")
	})

	test.Run("requests that are refused", func(test *testing.T) {
		world, service := setup()
		expect(test, "no token", send(service, "", move("a1", "a2", 10), "t-1"), http.StatusUnauthorized)
		if other := outsider(transfer.Roles); other != "" {
			expect(test, "a role that may not move", send(service, other, move("a1", "a2", 10), "t-2"), http.StatusForbidden)
		}
		if transfer.OwnerOnly {
			notOwner(test, "a customer moving from another's row", send(service, "token-bruno", move("a1", "a2", 10), "t-3"))
		}
		for what, body := range map[string]any{
			"amount 0": move("a1", "a2", 0), "too large": move("a1", "a2", transfer.Max+1), "the same row": move("a1", "a1", 5),
			"no from": move("", "a2", 5), "amount as text": map[string]any{"from": "a1", "to": "a2", "amount": "5"},
		} {
			answer := send(service, caller, body, "t-"+what)
			expect(test, what, answer, http.StatusBadRequest)
			safe(test, what, answer)
		}
		expect(test, "a row that does not exist", send(service, caller, move("a9", "a2", 5), "t-4"), http.StatusNotFound)
		expect(test, "a target in another tenant", send(service, caller, move("a1", "g1", 5), "t-5"), http.StatusNotFound)
		expect(test, "more than the row holds", send(service, caller, move("a1", "a2", half+1), "t-6"), http.StatusUnprocessableEntity)
		untouched(test, world, "a refused request")
	})

	for _, table := range []string{transfer.Journal, transfer.Table} {
		test.Run("a failed write to "+table, func(test *testing.T) {
			world, service := setup()
			world.Store.FailWrites(table, true)
			answer := send(service, caller, move("a1", "a2", 10), "t-fail")
			if answer.Status < 500 {
				test.Errorf("a failed write answered %d", answer.Status)
			}
			safe(test, "a failed write", answer)
			world.Store.FailWrites(table, false)
			untouched(test, world, "a failed write")
		})
	}

	test.Run("transfers at the same moment, both ways", func(test *testing.T) {
		world, service := setup()
		statuses := make([]int, 60)
		var group sync.WaitGroup
		for index := range statuses {
			group.Add(1)
			go func() {
				defer group.Done()
				token, body := caller, move("a1", "a2", max(1, half/10))
				if index%2 == 1 {
					body = move("a2", "a1", max(1, half/10))
					if transfer.OwnerOnly {
						token = "token-bruno"
					}
				}
				statuses[index] = send(service, token, body, fmt.Sprintf("t-%d", index)).Status
			}()
		}
		finished := make(chan struct{})
		go func() { group.Wait(); close(finished) }()
		select {
		case <-finished:
		case <-time.After(20 * time.Second):
			test.Fatal("transfers in both directions never finished: a deadlock")
		}
		moved := 0
		for _, status := range statuses {
			switch status {
			case http.StatusCreated:
				moved++
			case http.StatusConflict, http.StatusPreconditionFailed, http.StatusUnprocessableEntity:
			default:
				test.Fatalf("got %d", status)
			}
		}
		a1, a2 := amount(world, "acme|a1"), amount(world, "acme|a2")
		if a1 < 0 || a2 < 0 || a1+a2 != 2*half {
			test.Errorf("after the transfers a1 is %d and a2 is %d: the total %d is not %d", a1, a2, a1+a2, 2*half)
		}
		if world.Store.Count(transfer.Journal) != moved || len(world.Queue.On(transfer.Topic)) != moved {
			test.Errorf("%d transfers answered 201, but %d journal rows and %d events exist", moved, world.Store.Count(transfer.Journal), len(world.Queue.On(transfer.Topic)))
		}
	})
}

// ---- Authorization ----------------------------------------------------------------------------------------------------

type situation struct {
	id     string
	status string
	amount int
	since  time.Time
}

func checkPermit(test *testing.T, task tasks.Task, build Build) {
	permit := tasks.Decode[tasks.Permit](task)
	now := memory.NewClock().Now()
	var situations []situation
	large, longest := 1, 2 // two ages that always differ, so every situation has its own row
	for _, grant := range permit.Grants {
		large, longest = max(large, grant.MaxAmount+1), max(longest, grant.WithinDays+1)
	}
	// The boundaries too: an amount of exactly each limit, and an age of exactly each window ("less than" excludes it).
	amounts, ages := []int{400, large}, []int{1, longest}
	for _, grant := range permit.Grants {
		if grant.MaxAmount > 0 && !containsInt(amounts, grant.MaxAmount) {
			amounts = append(amounts, grant.MaxAmount)
		}
		if grant.WithinDays > 0 && !containsInt(ages, grant.WithinDays) {
			ages = append(ages, grant.WithinDays)
		}
	}
	for _, status := range permit.Statuses {
		for _, amount := range amounts {
			for _, age := range ages {
				situations = append(situations, situation{fmt.Sprintf("r-%s-%d-%d", status, amount, age), status, amount, now.Add(-time.Duration(age) * 24 * time.Hour)})
			}
		}
	}
	setup := func() (*memory.World, platform.Service) {
		world := world()
		for _, each := range situations {
			world.Store.Write(permit.Table, "acme|"+each.id, map[string]any{"id": each.id, "owner": "ana", "status": each.status, "amount": each.amount, "since": each.since.Format(time.RFC3339), "note": "kept"})
		}
		world.Store.Write(permit.Table, "globex|g1", map[string]any{"id": "g1", "owner": "carla", "status": permit.Statuses[0], "amount": 1, "since": now.Format(time.RFC3339)})
		return world, start(test, build, world)
	}
	allowed := func(identity platform.Identity, each situation) bool {
		for _, grant := range permit.Grants {
			fits := identity.Has(grant.Role) && (!grant.Own || identity.UserID == "ana")
			fits = fits && contains(grant.Statuses, each.status)
			fits = fits && (grant.MaxAmount == 0 || each.amount <= grant.MaxAmount)
			fits = fits && (grant.WithinDays == 0 || now.Sub(each.since) < time.Duration(grant.WithinDays)*24*time.Hour)
			if fits {
				return true
			}
		}
		return false
	}
	callers := []string{"token-ana", "token-bruno", "token-support", "token-admin", "key-partner-1"}
	send := func(service platform.Service, token string, id string, trace string) Answer {
		return request(test, service, "POST", fmt.Sprintf(permit.Path, id), token, map[string]any{}, "X-Trace-Id", trace)
	}

	for _, token := range callers {
		test.Run("the caller "+token, func(test *testing.T) {
			world, service := setup()
			identity := world.Tokens[token]
			for _, each := range situations {
				answer := send(service, token, each.id, "t-"+each.id)
				want := http.StatusForbidden
				if allowed(identity, each) {
					want = http.StatusOK
				}
				// A customer who fails only for want of owning the row may get 404 as well (the rules choose neither).
				if want == http.StatusForbidden && token == "token-bruno" && answer.Status == http.StatusNotFound {
					continue
				}
				if answer.Status != want {
					test.Errorf("%s on %s (status %s, amount %d, %v old): got %d, want %d", token, each.id, each.status, each.amount,
						now.Sub(each.since).Round(time.Hour), answer.Status, want)
					continue
				}
				var row map[string]any
				world.Store.Read(permit.Table, "acme|"+each.id, &row)
				if want == http.StatusOK && (answer.Body["status"] != permit.To || row["status"] != permit.To || row["note"] != "kept") {
					test.Errorf("%s on %s: answer %s, row %v", token, each.id, answer.Raw, row)
				}
				if want == http.StatusForbidden && row["status"] != each.status {
					test.Errorf("%s on %s: a refused request changed the row", token, each.id)
				}
			}
		})
	}

	test.Run("identity and tenants", func(test *testing.T) {
		world, service := setup()
		answer := send(service, "", situations[0].id, "t-401")
		expect(test, "no token", answer, http.StatusUnauthorized)
		safe(test, "no token", answer)
		for _, token := range []string{"token-ana", "token-bruno", "token-support", "token-admin"} {
			if outsider := !allowedRole(permit, world.Tokens[token]); outsider {
				continue
			}
			expect(test, token+" on a row of another tenant", send(service, token, "g1", "t-404-"+token), http.StatusNotFound)
			expect(test, token+" on a row that does not exist", send(service, token, "r-none", "t-missing-"+token), http.StatusNotFound)
		}
		allowedOnce := situations[0]
		for _, each := range situations {
			if allowed(world.Tokens["token-admin"], each) || allowed(world.Tokens["token-support"], each) {
				allowedOnce = each
				break
			}
		}
		token := "token-admin"
		if !allowed(world.Tokens[token], allowedOnce) {
			token = "token-support"
		}
		if answer := send(service, token, allowedOnce.id, "trace-ok"); answer.Status == http.StatusOK {
			oneLogLine(test, world, "trace-ok", "acme")
		}
	})
}

func allowedRole(permit tasks.Permit, identity platform.Identity) bool {
	for _, grant := range permit.Grants {
		if identity.Has(grant.Role) {
			return true
		}
	}
	return false
}

func contains(list []string, value string) bool {
	for _, each := range list {
		if each == value {
			return true
		}
	}
	return false
}

func containsInt(list []int, value int) bool {
	for _, each := range list {
		if each == value {
			return true
		}
	}
	return false
}
