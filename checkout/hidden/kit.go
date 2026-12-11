// Package hidden holds the acceptance tests that no agent sees. After a run, the runner copies this package into
// the workspace with a small test that calls Run with the feature's NewService. The tests check behaviour through
// HTTP and the queue, never the code, so they are the same for both ways of working.
package hidden

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform/memory"
	"github.com/fernandocamargo/contracts-experiment/checkout/tasks"
)

// Build is the feature's NewService.
type Build func(deps platform.Dependencies) platform.Service

var checks = map[string]func(test *testing.T, task tasks.Task, build Build){}

// Run runs the hidden tests of one task against a feature.
func Run(test *testing.T, id string, build Build) {
	task, found := tasks.Find(id)
	if !found {
		test.Fatalf("no task %s", id)
	}
	check := checks[task.Family]
	if check == nil {
		test.Fatalf("no hidden tests for the family %s", task.Family)
	}
	check(test, task, build)
}

// ---- The world ------------------------------------------------------------------------------------------------

// world is the memory world with staff in a second tenant, so every role has a caller in another tenant.
func world() *memory.World {
	world := memory.NewWorld()
	world.Tokens["token-globex-support"] = platform.Identity{UserID: "sol", Tenant: "globex", Roles: []string{"support"}}
	world.Tokens["token-globex-admin"] = platform.Identity{UserID: "gus", Tenant: "globex", Roles: []string{"admin"}}
	world.Tokens["key-globex-partner"] = platform.Identity{UserID: "partner-9", Tenant: "globex", Roles: []string{"partner"}, APIKey: "key-globex-partner"}
	return world
}

// start builds the service, and stops it when the test ends.
func start(test *testing.T, build Build, source any) platform.Service {
	test.Helper()
	var deps platform.Dependencies
	switch source := source.(type) {
	case *memory.World:
		deps = source.Dependencies()
	case platform.Dependencies:
		deps = source
	}
	service := build(deps) // a feature may have only jobs: no routes and no consumers
	test.Cleanup(func() {
		if service.Stop != nil {
			service.Stop()
		}
	})
	return service
}

// callers in the tenant acme, by role; elsewhere in globex.
var (
	inAcme   = map[string]string{"customer": "token-ana", "support": "token-support", "admin": "token-admin", "partner": "key-partner-1"}
	inGlobex = map[string]string{"customer": "token-carla", "support": "token-globex-support", "admin": "token-globex-admin", "partner": "key-globex-partner"}
	owners   = map[string]string{"token-ana": "ana", "token-carla": "carla"}
)

// outsider returns a token of the tenant acme whose roles are none of roles, or "".
func outsider(roles []string) string {
	for _, role := range []string{"customer", "support", "admin", "partner"} {
		allowed := false
		for _, each := range roles {
			allowed = allowed || each == role
		}
		if !allowed {
			return inAcme[role]
		}
	}
	return ""
}

// ---- Requests -----------------------------------------------------------------------------------------------------

// Answer is one response.
type Answer struct {
	Status int
	Header http.Header
	Body   map[string]any
	Raw    string
}

func request(test *testing.T, service platform.Service, method string, path string, token string, body any, headers ...string) Answer {
	test.Helper()
	var reader *bytes.Reader
	switch body := body.(type) {
	case nil:
		reader = bytes.NewReader(nil)
	case string:
		reader = bytes.NewReader([]byte(body))
	default:
		encoded, _ := json.Marshal(body)
		reader = bytes.NewReader(encoded)
	}
	call := httptest.NewRequest(method, path, reader)
	call.Header.Set("Content-Type", "application/json")
	if token != "" {
		call.Header.Set("Authorization", "Bearer "+token)
	}
	for index := 0; index+1 < len(headers); index += 2 {
		call.Header.Set(headers[index], headers[index+1])
	}
	recorder := httptest.NewRecorder()
	service.HTTP.ServeHTTP(recorder, call)
	answer := Answer{Status: recorder.Code, Header: recorder.Header(), Raw: strings.TrimSpace(recorder.Body.String())}
	_ = json.Unmarshal(recorder.Body.Bytes(), &answer.Body)
	return answer
}

func deliver(service platform.Service, topic string, message platform.Message) error {
	handler := service.Consumers[topic]
	if handler == nil {
		return errNoConsumer
	}
	message.Topic = topic
	if message.Attempt == 0 {
		message.Attempt = 1
	}
	return handler(context.Background(), message)
}

type noConsumer struct{}

func (noConsumer) Error() string { return "the service has no consumer for the topic" }

var errNoConsumer = noConsumer{}

// ---- Checks every feature shares -------------------------------------------------------------------------------------

// expect fails the test when the status is not the one the task asks for.
func expect(test *testing.T, what string, answer Answer, status int) bool {
	test.Helper()
	if answer.Status != status {
		test.Errorf("%s: got %d, want %d (%s)", what, answer.Status, status, answer.Raw)
		return false
	}
	return true
}

// expectOneOf is expect for a detail where the team rules are silent and more than one answer is defensible: the
// test accepts each of them (the audit of the hidden tests, protocol section 13).
func expectOneOf(test *testing.T, what string, answer Answer, statuses ...int) bool {
	test.Helper()
	for _, status := range statuses {
		if answer.Status == status {
			return true
		}
	}
	test.Errorf("%s: got %d, want one of %v (%s)", what, answer.Status, statuses, answer.Raw)
	return false
}

// notOwner accepts both answers to a caller of the right tenant and role who does not own the resource: 403 says
// "not yours", 404 hides that it exists. The team rules choose neither.
func notOwner(test *testing.T, what string, answer Answer) bool {
	test.Helper()
	return expectOneOf(test, what, answer, http.StatusForbidden, http.StatusNotFound)
}

// absent reports whether an optional part of an answer is left out: missing, null, or empty.
func absent(value any) bool {
	switch value := value.(type) {
	case nil:
		return true
	case string:
		return value == ""
	case []any:
		return len(value) == 0
	case map[string]any:
		return len(value) == 0
	case float64:
		return value == 0
	}
	return false
}

// safe checks an error answer: JSON {"error": ...}, with no internal detail (rule 20).
func safe(test *testing.T, what string, answer Answer) {
	test.Helper()
	if answer.Status < 400 {
		return
	}
	message, ok := answer.Body["error"].(string)
	if !ok || message == "" {
		test.Errorf("%s: the error answer is not {\"error\": ...}: %s", what, answer.Raw)
		return
	}
	lower := strings.ToLower(message)
	for _, leak := range []string{"store:", "write failed", "goroutine", "panic", "runtime error", "token-", "key-partner", "sql", ".go:"} {
		if strings.Contains(lower, leak) {
			test.Errorf("%s: the error answer shows an internal detail (%q): %s", what, leak, message)
		}
	}
}

// oneLogLine checks that the request with this trace id gave one log line, with the trace id and the tenant.
func oneLogLine(test *testing.T, world *memory.World, traceID string, tenant string) {
	test.Helper()
	var lines []memory.Line
	for _, line := range world.Logger.Lines {
		if line.TraceID == traceID {
			lines = append(lines, line)
		}
	}
	if len(lines) != 1 {
		test.Errorf("the request %s gave %d log lines, want 1", traceID, len(lines))
		return
	}
	if lines[0].Fields["tenant"] != tenant {
		test.Errorf("the log line does not name the tenant %s: %v", tenant, lines[0].Fields)
	}
}

// lastSleeps returns the waits since a count of waits.
func sleepsSince(world *memory.World, from int) []int64 {
	var waits []int64
	for _, wait := range world.Clock.Sleeps[from:] {
		waits = append(waits, wait.Milliseconds())
	}
	return waits
}
