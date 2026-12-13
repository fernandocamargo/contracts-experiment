package driver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/ollama/ollama/api"
)

func TestEveryFailedAnswerIsRecordedAndConsumesBudget(t *testing.T) {
	cases := []struct {
		kind, answer, reason string
		transport            bool
		accept               func([]byte) error
	}{
		{kind: Transport, transport: true},
		{kind: OutputLimit, answer: `{"types":{"Input":{"fields":[]},"Output":{"fields":[]}},"helpers":""}`, reason: "length"},
		{kind: NotJSON, answer: "```json"},
		{kind: SchemaFailure, answer: `{"invented":1}`},
		{kind: GoParse, answer: `{"types":{"Input":{"fields":[]},"Output":{"fields":[]}},"helpers":"var x = ("}`, accept: func([]byte) error { return fail(GoParse, errors.New("syntax")) }},
		{kind: Refused, answer: `{"types":{"Input":{"fields":[]},"Output":{"fields":[]}},"helpers":"type Steps struct{}"}`, accept: func([]byte) error { return fail(Refused, errors.New("reserved name")) }},
	}
	for _, test := range cases {
		t.Run(test.kind, func(t *testing.T) {
			var record bytes.Buffer
			model := Model{Name: "alias", MaxCalls: 1, Record: &record, Chat: func(ctx context.Context, request *api.ChatRequest, receive api.ChatResponseFunc) error {
				if len(request.Messages) != 1 || !strings.HasPrefix(request.Messages[0].Content, `{"job":`) || len(request.Format) == 0 || request.Think != nil || request.Options["num_predict"] != 8192 {
					t.Fatalf("request: %+v", request)
				}
				if test.transport {
					return errors.New("connection failed")
				}
				return receive(api.ChatResponse{Message: api.Message{Content: test.answer, Thinking: "reasoning"}, DoneReason: test.reason, Metrics: api.Metrics{PromptEvalCount: 12, EvalCount: 3}})
			}}
			_, err := model.call(context.Background(), "declare", "demo", Document{"Declare.", map[string]any{}}, DeclarationsSchema(fixtureFolder().Types), false, test.accept)
			if err == nil {
				t.Fatal("answer accepted")
			}
			var call Call
			if err := json.Unmarshal(record.Bytes(), &call); err != nil {
				t.Fatal(err)
			}
			if call.FailureKind != test.kind || model.Calls != 1 {
				t.Fatalf("%+v", call)
			}
			_, err = model.call(context.Background(), "declare", "demo", Document{}, DeclarationsSchema(fixtureFolder().Types), false, nil)
			if !errors.Is(err, ErrBudget) || bytes.Count(record.Bytes(), []byte("\n")) != 1 {
				t.Fatalf("budget: %v", err)
			}
		})
	}
}

func TestInterpreterRetriesNonQuotesWithoutFallback(t *testing.T) {
	folder := fixtureFolder()
	var record bytes.Buffer
	model := Model{MaxCalls: 2, Record: &record}
	model.Chat = func(ctx context.Context, request *api.ChatRequest, receive api.ChatResponseFunc) error {
		quote := "invented"
		if model.Calls == 2 {
			quote = "task"
			if !strings.Contains(request.Messages[0].Content, "refused") {
				t.Fatal("missing refusal data")
			}
		}
		answer := map[string]any{"version": 1, "folders": map[string]any{folder.Folder: map[string]any{"outcome": "ready", "declarations": []string{quote}, "slots": map[string][]string{"Steps": {}, "Transient": {}}}}}
		raw, _ := json.Marshal(answer)
		return receive(api.ChatResponse{Message: api.Message{Content: string(raw)}})
	}
	order, err := model.Interpret(context.Background(), "task remaining", []Folder{folder})
	if err != nil {
		t.Fatal(err)
	}
	if model.Calls != 2 || strings.Join(order.Unassigned, "") != " remaining" {
		t.Fatalf("%+v", order)
	}
}

func TestTextVariantOmitsFormat(t *testing.T) {
	model := Model{MaxCalls: 1, Record: &bytes.Buffer{}, Chat: func(ctx context.Context, request *api.ChatRequest, receive api.ChatResponseFunc) error {
		if len(request.Format) != 0 {
			t.Fatal("C-text sent format")
		}
		return receive(api.ChatResponse{Message: api.Message{Content: "type Input struct{}"}})
	}}
	if _, err := model.call(context.Background(), "declare", "demo", Document{}, nil, true, nil); err != nil {
		t.Fatal(err)
	}
}
