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

func TestInterpreterDropsNonQuotesAndRetriesBadAnswers(t *testing.T) {
	folder := fixtureFolder()
	var record bytes.Buffer
	model := Model{MaxCalls: 2, Record: &record}
	model.Chat = func(ctx context.Context, request *api.ChatRequest, receive api.ChatResponseFunc) error {
		if model.Calls == 1 {
			return receive(api.ChatResponse{Message: api.Message{Content: "{"}})
		}
		if !strings.Contains(request.Messages[0].Content, "refused") {
			t.Fatal("missing refusal data")
		}
		// A quote absent from the task is dropped and counted, not refused (#1520).
		answer := map[string]any{"version": 1, "folders": map[string]any{folder.Folder: map[string]any{"outcome": "ready", "declarations": []string{"invented", "task"}, "slots": map[string][]string{"Steps": {"func Steps() error"}, "Transient": {}}}}}
		raw, _ := json.Marshal(answer)
		return receive(api.ChatResponse{Message: api.Message{Content: string(raw)}})
	}
	order, err := model.Interpret(context.Background(), "task remaining", []Folder{folder})
	if err != nil {
		t.Fatal(err)
	}
	if model.Calls != 2 || strings.Join(order.Unassigned, "") != " remaining" || strings.Join(order.Dropped, "|") != "invented|func Steps() error" {
		t.Fatalf("%+v", order)
	}
	if section := order.Folders[folder.Folder]; strings.Join(section.Declarations, "|") != "task" || len(section.Slots["Steps"]) != 0 {
		t.Fatalf("%+v", section)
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

func TestRequestsUseSharedAliasSettings(t *testing.T) {
	var table map[string]struct {
		Context int             `json:"context"`
		Think   json.RawMessage `json:"think"`
	}
	if err := json.Unmarshal(modelSettingsJSON, &table); err != nil {
		t.Fatal(err)
	}
	for alias, settings := range table {
		t.Run(alias, func(t *testing.T) {
			model := Model{Name: alias, MaxCalls: 1, Record: &bytes.Buffer{}}
			model.Chat = func(ctx context.Context, request *api.ChatRequest, receive api.ChatResponseFunc) error {
				if request.Options["num_ctx"] != settings.Context || request.Options["num_predict"] != 8192 {
					t.Fatalf("options: %+v", request.Options)
				}
				raw, err := json.Marshal(request)
				if err != nil {
					t.Fatal(err)
				}
				var transport map[string]json.RawMessage
				if err := json.Unmarshal(raw, &transport); err != nil {
					t.Fatal(err)
				}
				think, exists := transport["think"]
				if string(settings.Think) == "null" {
					if exists {
						t.Fatalf("unexpected reasoning control: %s", think)
					}
				} else if !bytes.Equal(think, settings.Think) {
					t.Fatalf("think = %s, want %s", think, settings.Think)
				}
				return receive(api.ChatResponse{Message: api.Message{Content: "text"}})
			}
			if _, err := model.call(context.Background(), "declare", "demo", Document{}, nil, true, nil); err != nil {
				t.Fatal(err)
			}
		})
	}
}
