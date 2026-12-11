package hidden

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
	"github.com/fernandocamargo/contracts-experiment/checkout/tasks"
)

func init() { checks["views"] = checkViews }

func checkViews(test *testing.T, task tasks.Task, build Build) {
	projected := tasks.Decode[tasks.Projected](task)
	setup := func() (*memory.World, platform.Service) {
		world := world()
		return world, start(test, build, world)
	}
	counter := 0
	send := func(test *testing.T, service platform.Service, tenant string, key string, customer string, sequence int, entry string) error {
		counter++
		body := map[string]any{projected.Key: key, "customer": customer, "sequence": sequence, projected.Entry: entry}
		return deliver(service, projected.Topic, message(test, fmt.Sprintf("m%d", counter), tenant, fmt.Sprintf("t-m%d", counter), body))
	}
	read := func(test *testing.T, service platform.Service, token string, key string, trace string) Answer {
		return request(test, service, "GET", fmt.Sprintf(projected.Path, key), token, nil, "X-Trace-Id", trace)
	}
	entries := func(answer Answer) []string {
		var list []string
		raw, _ := answer.Body["entries"].([]any)
		for _, each := range raw {
			list = append(list, fmt.Sprint(each))
		}
		return list
	}
	same := func(left []string, right ...string) bool { return fmt.Sprint(left) == fmt.Sprint(right) }

	test.Run("events in order", func(test *testing.T) {
		world, service := setup()
		for index, entry := range []string{"first", "second"} {
			if err := send(test, service, "acme", "o1", "ana", index+1, entry); err != nil {
				test.Fatalf("event %d was not acknowledged: %v", index+1, err)
			}
		}
		answer := read(test, service, "token-ana", "o1", "trace-ok")
		if expect(test, "the view", answer, http.StatusOK) && !same(entries(answer), "first", "second") {
			test.Errorf("the entries: %s", answer.Raw)
		}
		oneLogLine(test, world, "trace-ok", "acme")
	})

	test.Run("events late, early and repeated", func(test *testing.T) {
		_, service := setup()
		send(test, service, "acme", "o1", "ana", 2, "second")
		if answer := read(test, service, "token-ana", "o1", "t-early"); answer.Status == http.StatusOK && len(entries(answer)) > 0 {
			test.Errorf("the view showed event 2 before event 1: %s", answer.Raw)
		}
		send(test, service, "acme", "o1", "ana", 4, "fourth")
		send(test, service, "acme", "o1", "ana", 1, "first")
		send(test, service, "acme", "o1", "ana", 1, "first")
		if answer := read(test, service, "token-ana", "o1", "t-gap"); !same(entries(answer), "first", "second") {
			test.Errorf("with event 3 missing, the view shows %s, want [first second]", answer.Raw)
		}
		send(test, service, "acme", "o1", "ana", 3, "third")
		send(test, service, "acme", "o1", "ana", 2, "second")
		if answer := read(test, service, "token-ana", "o1", "t-all"); !same(entries(answer), "first", "second", "third", "fourth") {
			test.Errorf("the view: %s", answer.Raw)
		}
	})

	test.Run("a replay gives the same view", func(test *testing.T) {
		_, service := setup()
		for round := 0; round < 2; round++ {
			for _, sequence := range []int{3, 1, 2} {
				send(test, service, "acme", "o1", "ana", sequence, fmt.Sprintf("entry %d", sequence))
			}
		}
		if answer := read(test, service, "token-ana", "o1", "t-replay"); !same(entries(answer), "entry 1", "entry 2", "entry 3") {
			test.Errorf("after a replay the view is %s", answer.Raw)
		}
	})

	test.Run("tenants and callers", func(test *testing.T) {
		_, service := setup()
		send(test, service, "acme", "o1", "ana", 1, "acme's")
		send(test, service, "globex", "o1", "carla", 1, "globex's")
		send(test, service, "globex", "o2", "carla", 1, "only globex")
		if answer := read(test, service, "token-ana", "o1", "t-1"); !same(entries(answer), "acme's") {
			test.Errorf("acme's view: %s", answer.Raw)
		}
		if answer := read(test, service, "token-carla", "o1", "t-2"); !same(entries(answer), "globex's") {
			test.Errorf("globex's view: %s", answer.Raw)
		}
		answer := read(test, service, "", "o1", "t-3")
		expect(test, "no token", answer, http.StatusUnauthorized)
		safe(test, "no token", answer)
		expect(test, "another customer", read(test, service, "token-bruno", "o1", "t-4"), http.StatusForbidden)
		expect(test, "support staff", read(test, service, "token-support", "o1", "t-5"), http.StatusOK)
		expect(test, "a view of another tenant", read(test, service, "token-ana", "o2", "t-6"), http.StatusNotFound)
		expect(test, "a view that does not exist", read(test, service, "token-ana", "o9", "t-7"), http.StatusNotFound)
		expect(test, "a role that may not read", read(test, service, "token-admin", "o1", "t-8"), http.StatusForbidden)
	})

	test.Run("events that can never succeed", func(test *testing.T) {
		world, service := setup()
		poison := map[string]platform.Message{
			"sequence 0":              message(test, "p1", "acme", "t-p1", map[string]any{projected.Key: "o1", "customer": "ana", "sequence": 0, projected.Entry: "x"}),
			"no key":                  message(test, "p2", "acme", "t-p2", map[string]any{projected.Key: "", "customer": "ana", "sequence": 1, projected.Entry: "x"}),
			"a body that is not JSON": message(test, "p3", "acme", "t-p3", []byte("[")),
		}
		for what, each := range poison {
			if err := deliver(service, projected.Topic, each); err != nil {
				test.Errorf("%s: the message was not acknowledged: %v", what, err)
			}
		}
		deadLetters(test, world, len(poison), "poison")
	})
}
