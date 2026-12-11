package hidden

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
	"github.com/fernandocamargo/contracts-experiment/checkout/tasks"
)

func init() {
	checks["optimistic"] = checkUpdate
	checks["pessimistic"] = checkClaim
}

// ---- Optimistic concurrency ---------------------------------------------------------------------------------------

func checkUpdate(test *testing.T, task tasks.Task, build Build) {
	update := tasks.Decode[tasks.Update](task)
	caller := inAcme[update.Roles[0]]
	path := func(id string) string { return fmt.Sprintf(update.Path, id) }
	valid := "Fresh value"
	if len(update.Choices) > 0 {
		valid = update.Choices[len(update.Choices)-1]
	}
	body := func(value any) map[string]any { return map[string]any{update.Field: value} }
	setup := func() (*memory.World, platform.Service) {
		world := world()
		world.Store.Write(update.Table, "acme|x1", update.Record())
		other := update.Record()
		other["id"], other["owner"] = "x2", "carla"
		world.Store.Write(update.Table, "globex|x2", other)
		if update.Open != "" {
			closed := update.Record()
			closed["id"], closed["status"] = "x3", "closed"
			world.Store.Write(update.Table, "acme|x3", closed)
		}
		return world, start(test, build, world)
	}
	send := func(service platform.Service, token string, id string, body any, version string, trace string) Answer {
		headers := []string{"X-Trace-Id", trace}
		if version != "" {
			headers = append(headers, "If-Match", version)
		}
		return request(test, service, "PATCH", path(id), token, body, headers...)
	}
	stored := func(world *memory.World, key string) (map[string]any, int64) {
		var row map[string]any
		version, _ := world.Store.Read(update.Table, key, &row)
		return row, version
	}

	test.Run("identity and tenants", func(test *testing.T) {
		_, service := setup()
		answer := send(service, "", "x1", body(valid), `"1"`, "t-401")
		expect(test, "no token", answer, http.StatusUnauthorized)
		safe(test, "no token", answer)
		if other := outsider(update.Roles); other != "" {
			expect(test, "a role that may not call", send(service, other, "x1", body(valid), `"1"`, "t-403"), http.StatusForbidden)
		}
		if update.OwnerOnly {
			notOwner(test, "a customer who does not own it", send(service, "token-bruno", "x1", body(valid), `"1"`, "t-owner"))
		}
		expect(test, "a record of another tenant", send(service, caller, "x2", body(valid), `"1"`, "t-404"), http.StatusNotFound)
		expect(test, "a record that does not exist", send(service, caller, "x9", body(valid), `"1"`, "t-missing"), http.StatusNotFound)
	})

	test.Run("validation", func(test *testing.T) {
		world, service := setup()
		wrong := map[string]any{"a number": body(42), "an empty value": body(""), "no field": map[string]any{}}
		if len(update.Choices) > 0 {
			wrong["a value that is not a choice"] = body("sometimes")
		} else {
			wrong["one character too many"] = body(strings.Repeat("é", update.MaxLength+1))
		}
		for what, each := range wrong {
			answer := send(service, caller, "x1", each, `"1"`, "t-"+what)
			expect(test, what, answer, http.StatusBadRequest)
			safe(test, what, answer)
		}
		expectOneOf(test, "no If-Match", send(service, caller, "x1", body(valid), "", "t-428"), http.StatusPreconditionRequired, http.StatusBadRequest)
		if _, version := stored(world, "acme|x1"); version != 1 {
			test.Error("an invalid request changed the record")
		}
	})

	test.Run("the update", func(test *testing.T) {
		world, service := setup()
		value := valid
		if len(update.Choices) == 0 {
			value = strings.Repeat("é", update.MaxLength) // the longest valid value, in characters
		}
		answer := send(service, caller, "x1", body(value), `"1"`, "trace-ok")
		if !expect(test, "the update", answer, http.StatusOK) {
			return
		}
		if answer.Body["id"] != "x1" || answer.Body[update.Field] != value {
			test.Errorf("the answer: %s", answer.Raw)
		}
		if etag := answer.Header.Get("ETag"); etag != `"2"` {
			test.Errorf("ETag is %q, want \"2\"", etag)
		}
		row, version := stored(world, "acme|x1")
		if version != 2 || row[update.Field] != value || row["owner"] != "ana" || (update.Open != "" && row["status"] != update.Open) {
			test.Errorf("the stored row (version %d): %v", version, row)
		}
		oneLogLine(test, world, "trace-ok", "acme")
		expect(test, "the same old version again", send(service, caller, "x1", body(valid), `"1"`, "t-412"), http.StatusPreconditionFailed)
		expect(test, "the new version", send(service, caller, "x1", body(valid), `"2"`, "t-next"), http.StatusOK)
		if update.Open != "" {
			expect(test, "a record whose status is not "+update.Open, send(service, caller, "x3", body(valid), `"1"`, "t-409"), http.StatusConflict)
		}
	})

	test.Run("two updates at the same moment", func(test *testing.T) {
		world, service := setup()
		values := make([]string, 10)
		for index := range values {
			values[index] = fmt.Sprintf("Value %d", index)
			if len(update.Choices) > 0 {
				values[index] = update.Choices[index%len(update.Choices)]
			}
		}
		statuses := make([]int, len(values))
		var group sync.WaitGroup
		for index := range values {
			group.Add(1)
			go func() {
				defer group.Done()
				statuses[index] = send(service, caller, "x1", body(values[index]), `"1"`, fmt.Sprintf("t-%d", index)).Status
			}()
		}
		group.Wait()
		won := -1
		for index, status := range statuses {
			switch {
			case status == http.StatusOK && won == -1:
				won = index
			case status == http.StatusOK:
				test.Fatalf("two updates with the same version both succeeded: %v", statuses)
			case status != http.StatusPreconditionFailed:
				test.Fatalf("got %d", status)
			}
		}
		row, version := stored(world, "acme|x1")
		if won == -1 || version != 2 || row[update.Field] != values[won] {
			test.Errorf("statuses %v; stored version %d, value %v", statuses, version, row[update.Field])
		}
	})
}

// ---- Pessimistic locking ------------------------------------------------------------------------------------------

type claimed struct {
	ID       string `json:"id"`
	Customer string `json:"customer"`
	Quantity int    `json:"quantity"`
}

type limited struct {
	ID       string    `json:"id"`
	Capacity int       `json:"capacity"`
	Claims   []claimed `json:"claims"`
}

func checkClaim(test *testing.T, task tasks.Task, build Build) {
	claim := tasks.Decode[tasks.Claim](task)
	path := func(id string) string { return fmt.Sprintf(claim.Path, id) }
	setup := func(capacity int) (*memory.World, platform.Service) {
		world := world()
		for index := range 300 {
			world.Tokens[fmt.Sprintf("token-c%d", index)] = platform.Identity{UserID: fmt.Sprintf("c%d", index), Tenant: "acme", Roles: []string{"customer"}}
		}
		world.Store.Write(claim.Table, "acme|x1", limited{ID: "x1", Capacity: capacity, Claims: []claimed{}})
		world.Store.Write(claim.Table, "globex|x2", limited{ID: "x2", Capacity: capacity, Claims: []claimed{}})
		return world, start(test, build, world)
	}
	send := func(service platform.Service, token string, id string, body any, trace string) Answer {
		return request(test, service, "POST", path(id), token, body, "X-Trace-Id", trace)
	}
	stored := func(world *memory.World) limited {
		var row limited
		world.Store.Read(claim.Table, "acme|x1", &row)
		return row
	}
	one := map[string]any{"quantity": 1}

	test.Run("identity and tenants", func(test *testing.T) {
		_, service := setup(claim.Capacity)
		answer := send(service, "", "x1", one, "t-401")
		expect(test, "no token", answer, http.StatusUnauthorized)
		safe(test, "no token", answer)
		expect(test, "a role that may not call", send(service, outsider(claim.Roles), "x1", one, "t-403"), http.StatusForbidden)
		expect(test, "a record of another tenant", send(service, "token-ana", "x2", one, "t-404"), http.StatusNotFound)
		expect(test, "a record that does not exist", send(service, "token-ana", "x9", one, "t-missing"), http.StatusNotFound)
	})

	test.Run("validation", func(test *testing.T) {
		world, service := setup(claim.Capacity)
		for what, wrong := range map[string]any{
			"quantity 0": map[string]any{"quantity": 0}, "too many at once": map[string]any{"quantity": claim.MaxQuantity + 1},
			"quantity as text": map[string]any{"quantity": "two"}, "no quantity": map[string]any{},
		} {
			answer := send(service, "token-ana", "x1", wrong, "t-"+what)
			expect(test, what, answer, http.StatusBadRequest)
			safe(test, what, answer)
		}
		if len(stored(world).Claims) != 0 {
			test.Error("an invalid request made a claim")
		}
	})

	test.Run("a claim", func(test *testing.T) {
		world, service := setup(claim.Capacity)
		quantity := min(2, claim.MaxQuantity)
		answer := send(service, "token-ana", "x1", map[string]any{"quantity": quantity}, "trace-ok")
		if !expect(test, "a claim", answer, http.StatusCreated) {
			return
		}
		if answer.Body["claimId"] == nil || answer.Body["claimId"] == "" || answer.Body["quantity"] != float64(quantity) || answer.Body["left"] != float64(claim.Capacity-quantity) {
			test.Errorf("the answer: %s", answer.Raw)
		}
		row := stored(world)
		if len(row.Claims) != 1 || row.Claims[0].Customer != "ana" || row.Claims[0].Quantity != quantity || row.Claims[0].ID != answer.Body["claimId"] || row.Capacity != claim.Capacity {
			test.Errorf("the stored row: %+v", row)
		}
		oneLogLine(test, world, "trace-ok", "acme")
	})

	test.Run("two hundred customers at the same moment", func(test *testing.T) {
		world, service := setup(claim.Capacity)
		statuses := make([]int, 200)
		var group sync.WaitGroup
		for index := range statuses {
			group.Add(1)
			go func() {
				defer group.Done()
				statuses[index] = send(service, fmt.Sprintf("token-c%d", index), "x1", one, fmt.Sprintf("t-%d", index)).Status
			}()
		}
		group.Wait()
		won := 0
		for _, status := range statuses {
			if status == http.StatusCreated {
				won++
			} else if status != http.StatusConflict {
				test.Fatalf("got %d", status)
			}
		}
		total := 0
		for _, each := range stored(world).Claims {
			total += each.Quantity
		}
		if won != claim.Capacity || total != claim.Capacity {
			test.Errorf("%d claims answered 201 and %d %s are stored, for a capacity of %d", won, total, claim.Unit, claim.Capacity)
		}
	})

	test.Run("not enough left", func(test *testing.T) {
		_, service := setup(claim.MaxQuantity - 1) // one less than the largest quantity
		expect(test, "more than is free", send(service, "token-ana", "x1", map[string]any{"quantity": claim.MaxQuantity}, "t-409"), http.StatusConflict)
	})

	if claim.PerCustomer > 0 {
		test.Run("the limit of one customer", func(test *testing.T) {
			_, service := setup(claim.Capacity)
			for held := 0; held < claim.PerCustomer; {
				quantity := min(claim.MaxQuantity, claim.PerCustomer-held)
				if !expect(test, "a claim within the limit", send(service, "token-ana", "x1", map[string]any{"quantity": quantity}, fmt.Sprintf("t-%d", held)), http.StatusCreated) {
					return
				}
				held += quantity
			}
			expect(test, "one more than the limit", send(service, "token-ana", "x1", one, "t-over"), http.StatusConflict)
			expect(test, "another customer", send(service, "token-bruno", "x1", one, "t-other"), http.StatusCreated)
		})
	}
}
