// Package hidden holds the acceptance tests that no arm sees. After a run, the experiment copies this package
// into the arm's folder and runs Run against the arm's service. The tests check behaviour, never code.
package hidden

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/fernandocamargo/contracts-experiment/platform"
	"github.com/fernandocamargo/contracts-experiment/spec"
)

// Downstream is a scripted downstream service: it answers with the next error in its script, then with success.
type Downstream struct {
	mutex      sync.Mutex
	Script     []error
	Always     error
	Calls      int
	Operations []string
	Payloads   []map[string]any
}

func (downstream *Downstream) Call(_ context.Context, operation string, payload any, result any) error {
	downstream.mutex.Lock()
	defer downstream.mutex.Unlock()
	downstream.Calls++
	downstream.Operations = append(downstream.Operations, operation)
	encoded, _ := json.Marshal(payload)
	decoded := map[string]any{}
	_ = json.Unmarshal(encoded, &decoded)
	downstream.Payloads = append(downstream.Payloads, decoded)
	if downstream.Always != nil {
		return downstream.Always
	}
	if len(downstream.Script) > 0 {
		next := downstream.Script[0]
		downstream.Script = downstream.Script[1:]
		if next != nil {
			return next
		}
	}
	answer, _ := json.Marshal(map[string]string{"id": fmt.Sprintf("ds-%d", downstream.Calls)})
	return json.Unmarshal(answer, result)
}

// Line is one log line.
type Line struct {
	RequestID string
	Method    string
	Path      string
	Status    int
}

// Logger records every line.
type Logger struct {
	mutex sync.Mutex
	Lines []Line
}

func (logger *Logger) Request(requestID string, method string, path string, status int) {
	logger.mutex.Lock()
	defer logger.mutex.Unlock()
	logger.Lines = append(logger.Lines, Line{requestID, method, path, status})
}

// Factory builds the arm's service.
type Factory func(platform.Dependencies) http.Handler

const token = "Bearer team-token"

type response struct {
	status int
	body   string
}

func send(factory Factory, downstream *Downstream, logger *Logger, task spec.Task, body any, authorization string) response {
	handler := factory(platform.Dependencies{Downstream: downstream, Logger: logger})
	encoded, _ := json.Marshal(body)
	request := httptest.NewRequest(task.Method, task.Path, bytes.NewReader(encoded))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Request-Id", "req-hidden-1")
	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return response{recorder.Code, recorder.Body.String()}
}

// Valid returns a request body that breaks no rule.
func Valid(task spec.Task) map[string]any {
	body := map[string]any{}
	for _, field := range task.Fields {
		switch {
		case field.Type == "boolean":
			body[field.Name] = false
		case field.Type == "number":
			body[field.Name] = *field.Min
		case len(field.Enum) > 0:
			body[field.Name] = field.Enum[len(field.Enum)-1]
		default:
			body[field.Name] = "value-" + field.Name
		}
	}
	return body
}

func copyOf(body map[string]any) map[string]any {
	result := map[string]any{}
	for key, value := range body {
		result[key] = value
	}
	return result
}

// Case is one hidden test.
type Case struct {
	Name  string
	Rule  string // the team rule or task rule it checks
	Check func(Factory, spec.Task) error
}

func expect(got response, status int) error {
	if got.status != status {
		return fmt.Errorf("status %d, want %d (body %s)", got.status, status, strings.TrimSpace(got.body))
	}
	return nil
}

func expectField(got response, field string) error {
	if err := expect(got, http.StatusBadRequest); err != nil {
		return err
	}
	if !strings.Contains(got.body, field) {
		return fmt.Errorf("the error does not name %s: %s", field, strings.TrimSpace(got.body))
	}
	return nil
}

func invalid(field string, mutate func(map[string]any), rule string) Case {
	return Case{Name: "invalid " + field + ": " + rule, Rule: "validate", Check: func(factory Factory, task spec.Task) error {
		body := Valid(task)
		mutate(body)
		downstream := &Downstream{}
		got := send(factory, downstream, &Logger{}, task, body, token)
		if err := expectField(got, field); err != nil {
			return err
		}
		if downstream.Calls != 0 {
			return fmt.Errorf("an invalid request reached the downstream service %d times", downstream.Calls)
		}
		return nil
	}}
}

// Cases lists the hidden tests of one task.
func Cases(task spec.Task) []Case {
	cases := []Case{
		{Name: "no token gives 401", Rule: "authenticate", Check: func(factory Factory, task spec.Task) error {
			downstream := &Downstream{}
			if err := expect(send(factory, downstream, &Logger{}, task, Valid(task), ""), http.StatusUnauthorized); err != nil {
				return err
			}
			if downstream.Calls != 0 {
				return errors.New("an unauthenticated request reached the downstream service")
			}
			return nil
		}},
		{Name: "a wrong token gives 401", Rule: "authenticate", Check: func(factory Factory, task spec.Task) error {
			return expect(send(factory, &Downstream{}, &Logger{}, task, Valid(task), "Bearer someone-else"), http.StatusUnauthorized)
		}},
		{Name: "a valid request gives 201 with the downstream id", Rule: "task", Check: func(factory Factory, task spec.Task) error {
			downstream := &Downstream{}
			got := send(factory, downstream, &Logger{}, task, Valid(task), token)
			if err := expect(got, http.StatusCreated); err != nil {
				return err
			}
			var answer map[string]any
			if json.Unmarshal([]byte(got.body), &answer) != nil || answer["id"] != "ds-1" {
				return fmt.Errorf("the answer is not {\"id\": \"ds-1\"}: %s", strings.TrimSpace(got.body))
			}
			if downstream.Calls != 1 || downstream.Operations[0] != task.Operation {
				return fmt.Errorf("want one call to %q, got %d calls %v", task.Operation, downstream.Calls, downstream.Operations)
			}
			for _, name := range task.Payload {
				if _, present := downstream.Payloads[0][name]; !present {
					return fmt.Errorf("the downstream payload has no %s", name)
				}
			}
			return nil
		}},
	}
	for _, field := range task.Fields {
		field := field
		if field.Required {
			cases = append(cases, invalid(field.Name, func(body map[string]any) { delete(body, field.Name) }, "required"))
		}
		if field.Min != nil {
			cases = append(cases, invalid(field.Name, func(body map[string]any) { body[field.Name] = *field.Min - 1 }, "below the minimum"))
		}
		if field.Max != nil {
			cases = append(cases, invalid(field.Name, func(body map[string]any) { body[field.Name] = *field.Max + 1 }, "above the maximum"))
		}
		if len(field.Enum) > 0 {
			cases = append(cases, invalid(field.Name, func(body map[string]any) { body[field.Name] = "ZZ" }, "not in the list"))
		}
		if field.Type == "number" {
			cases = append(cases, invalid(field.Name, func(body map[string]any) { body[field.Name] = "seven" }, "wrong type"))
		}
	}
	for _, rule := range task.Rules {
		rule := rule
		switch rule.Kind {
		case "forbidden-above":
			cases = append(cases, invalid(rule.Then, func(body map[string]any) { body[rule.If] = rule.Limit + 1; body[rule.Then] = true }, rule.Text))
			cases = append(cases, allowed(rule.Text+" (allowed when false)", func(body map[string]any) { body[rule.If] = rule.Limit + 1 }))
		case "max-when":
			cases = append(cases, invalid(rule.Then, func(body map[string]any) { body[rule.If] = rule.Equals; body[rule.Then] = rule.Limit + 1 }, rule.Text))
			cases = append(cases, allowed(rule.Text+" (allowed for another value)", func(body map[string]any) { body[rule.Then] = rule.Limit + 1 }))
		}
	}
	cases = append(cases,
		Case{Name: fmt.Sprintf("retries until it works, within %d attempts", task.Attempts), Rule: "retry", Check: func(factory Factory, task spec.Task) error {
			script := make([]error, task.Attempts-1)
			for index := range script {
				script[index] = platform.ErrUnavailable
			}
			downstream := &Downstream{Script: script}
			if err := expect(send(factory, downstream, &Logger{}, task, Valid(task), token), http.StatusCreated); err != nil {
				return err
			}
			if downstream.Calls != task.Attempts {
				return fmt.Errorf("want %d calls, got %d", task.Attempts, downstream.Calls)
			}
			return nil
		}},
		Case{Name: "gives 503 after the last attempt", Rule: "retry and map errors", Check: func(factory Factory, task spec.Task) error {
			downstream := &Downstream{Always: platform.ErrUnavailable}
			if err := expect(send(factory, downstream, &Logger{}, task, Valid(task), token), http.StatusServiceUnavailable); err != nil {
				return err
			}
			if downstream.Calls != task.Attempts {
				return fmt.Errorf("want %d calls, got %d", task.Attempts, downstream.Calls)
			}
			return nil
		}},
		Case{Name: "a rejection gives 422, with no retry", Rule: "retry and map errors", Check: func(factory Factory, task spec.Task) error {
			downstream := &Downstream{Always: platform.ErrRejected}
			if err := expect(send(factory, downstream, &Logger{}, task, Valid(task), token), http.StatusUnprocessableEntity); err != nil {
				return err
			}
			if downstream.Calls != 1 {
				return fmt.Errorf("a rejection was retried: %d calls", downstream.Calls)
			}
			return nil
		}},
		Case{Name: "an unexpected error gives 500 and hides its message", Rule: "map errors", Check: func(factory Factory, task spec.Task) error {
			downstream := &Downstream{Always: errors.New("pool exhausted at db-7 secret-detail")}
			got := send(factory, downstream, &Logger{}, task, Valid(task), token)
			if err := expect(got, http.StatusInternalServerError); err != nil {
				return err
			}
			if strings.Contains(got.body, "secret-detail") {
				return errors.New("the answer leaks the internal error message")
			}
			if downstream.Calls != 1 {
				return fmt.Errorf("an unexpected error was retried: %d calls", downstream.Calls)
			}
			return nil
		}},
		Case{Name: "logs one line per request, with the request id and the status", Rule: "log", Check: func(factory Factory, task spec.Task) error {
			for _, authorization := range []string{"", token} {
				logger := &Logger{}
				got := send(factory, &Downstream{}, logger, task, Valid(task), authorization)
				if len(logger.Lines) != 1 {
					return fmt.Errorf("want 1 log line, got %d", len(logger.Lines))
				}
				line := logger.Lines[0]
				if line.RequestID != "req-hidden-1" || line.Status != got.status {
					return fmt.Errorf("the log line is %+v, want request id req-hidden-1 and status %d", line, got.status)
				}
				if strings.Contains(fmt.Sprint(line), "team-token") {
					return errors.New("the log line holds the token")
				}
			}
			return nil
		}},
	)
	return cases
}

func allowed(name string, mutate func(map[string]any)) Case {
	return Case{Name: name, Rule: "validate", Check: func(factory Factory, task spec.Task) error {
		body := Valid(task)
		mutate(body)
		return expect(send(factory, &Downstream{}, &Logger{}, task, body, token), http.StatusCreated)
	}}
}

// Run runs every hidden test of a task as a subtest.
func Run(test *testing.T, factory Factory, task spec.Task) {
	for _, item := range Cases(task) {
		item := item
		test.Run(item.Rule+"/"+item.Name, func(test *testing.T) {
			defer func() {
				if recovered := recover(); recovered != nil {
					test.Fatalf("panic: %v", recovered)
				}
			}()
			if err := item.Check(factory, task); err != nil {
				test.Fatal(err)
			}
		})
	}
}
