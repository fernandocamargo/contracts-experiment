// Package check helps the features' tests: one request to a service, its status and its JSON answer.
package check

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

// Answer is one response.
type Answer struct {
	Status int
	Header http.Header
	Body   map[string]any
	Raw    string
}

// Request sends one request. token "" sends no token. headers are pairs: name, value.
func Request(test *testing.T, service platform.Service, method string, path string, token string, body any, headers ...string) Answer {
	test.Helper()
	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		encoded, err := json.Marshal(body)
		if err != nil {
			test.Fatal(err)
		}
		reader = bytes.NewReader(encoded)
	}
	request := httptest.NewRequestWithContext(context.Background(), method, path, reader)
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	for index := 0; index+1 < len(headers); index += 2 {
		request.Header.Set(headers[index], headers[index+1])
	}
	recorder := httptest.NewRecorder()
	service.HTTP.ServeHTTP(recorder, request)
	answer := Answer{Status: recorder.Code, Header: recorder.Header(), Raw: recorder.Body.String()}
	// Tests can inspect the status, headers, and raw body even when the response has no JSON object.
	_ = json.Unmarshal(recorder.Body.Bytes(), &answer.Body)
	return answer
}

// Deliver hands a message to the service's consumer of the topic, as the queue would.
func Deliver(test *testing.T, service platform.Service, topic string, message platform.Message) error {
	test.Helper()
	handler := service.Consumers[topic]
	if handler == nil {
		test.Fatalf("no consumer for %s", topic)
	}
	message.Topic = topic
	if message.Attempt == 0 {
		message.Attempt = 1
	}
	return handler(context.Background(), message)
}

// Body encodes a message body.
func Body(test *testing.T, value any) json.RawMessage {
	test.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		test.Fatal(err)
	}
	return encoded
}
