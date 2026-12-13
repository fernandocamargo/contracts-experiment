package driver

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ollama/ollama/api"
)

const (
	Transport     = "transport"
	OutputLimit   = "output_limit"
	NotJSON       = "not_json"
	SchemaFailure = "schema"
	GoParse       = "go_parse"
	Refused       = "refused"
)

var ErrBudget = errors.New("model call budget exhausted")

//go:embed model-settings.json
var modelSettingsJSON []byte

type modelSettings struct {
	Context int             `json:"context"`
	Think   *api.ThinkValue `json:"think"`
}

var settingsByAlias = func() map[string]modelSettings {
	var settings map[string]modelSettings
	if err := json.Unmarshal(modelSettingsJSON, &settings); err != nil {
		panic(err)
	}
	return settings
}()

type failure struct {
	kind string
	err  error
}

func (e *failure) Error() string        { return e.err.Error() }
func (e *failure) Unwrap() error        { return e.err }
func fail(kind string, err error) error { return &failure{kind, err} }

// Document preserves job as the first field of the single JSON message.
type Document struct {
	Job    string
	Fields map[string]any
}

func (d Document) MarshalJSON() ([]byte, error) {
	if d.Fields == nil {
		d.Fields = map[string]any{}
	}
	job, _ := json.Marshal(d.Job)
	fields, err := json.Marshal(d.Fields)
	if err != nil {
		return nil, err
	}
	prefix := `{"job":` + string(job)
	if len(fields) > 2 {
		prefix += "," + string(fields[1:])
	} else {
		prefix += "}"
	}
	return []byte(prefix), nil
}

type Call struct {
	Stage       string          `json:"stage"`
	Owner       string          `json:"owner"`
	Input       json.RawMessage `json:"input"`
	Answer      string          `json:"answer"`
	Reasoning   string          `json:"reasoning"`
	FailureKind string          `json:"failure_kind"`
	Error       string          `json:"error,omitempty"`
	Time        time.Time       `json:"time"`
	Seconds     float64         `json:"seconds"`
	Tokens      map[string]int  `json:"tokens"`
}

type ChatFunc func(context.Context, *api.ChatRequest, api.ChatResponseFunc) error

type Model struct {
	Name     string
	MaxCalls int
	Calls    int
	Record   io.Writer
	Chat     ChatFunc
}

func NewModel(name string, max int, record io.Writer) (*Model, error) {
	client, err := api.ClientFromEnvironment()
	if err != nil {
		return nil, err
	}
	return &Model{Name: strings.TrimPrefix(name, "ollama/"), MaxCalls: max, Record: record, Chat: client.Chat}, nil
}

func OpenRecord(dir string) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return os.OpenFile(filepath.Join(dir, "calls.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
}

// call validates the answer before recording it, so every refusal is counted once.
func (m *Model) call(ctx context.Context, stage, owner string, input Document, doc map[string]any, text bool, accept func([]byte) error) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if m.Calls >= m.MaxCalls {
		return nil, ErrBudget
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	var format json.RawMessage
	if !text {
		format, err = json.Marshal(doc)
		if err != nil {
			return nil, err
		}
	}
	stream := false
	request := &api.ChatRequest{Model: m.Name, Messages: []api.Message{{Role: "user", Content: string(raw)}}, Stream: &stream, Format: format, Options: map[string]any{"num_predict": 8192}}
	if settings, ok := settingsByAlias[m.Name]; ok {
		request.Options["num_ctx"] = settings.Context
		request.Think = settings.Think
	}
	start := time.Now()
	m.Calls++
	var response api.ChatResponse
	err = m.Chat(ctx, request, func(part api.ChatResponse) error { response = part; return nil })
	answer := []byte(response.Message.Content)
	if err != nil {
		err = fail(Transport, err)
	} else if response.DoneReason == "length" || response.EvalCount >= 8192 {
		err = fail(OutputLimit, errors.New("answer reached the output token limit"))
	} else if !text {
		var value any
		if e := json.Unmarshal(answer, &value); e != nil {
			err = fail(NotJSON, e)
		} else if e := validate(doc, value); e != nil {
			err = fail(SchemaFailure, e)
		}
	}
	if err == nil && accept != nil {
		err = accept(answer)
	}
	call := Call{Stage: stage, Owner: owner, Input: raw, Answer: string(answer), Reasoning: response.Message.Thinking,
		Time: start.UTC(), Seconds: time.Since(start).Seconds(), Tokens: map[string]int{"input": response.PromptEvalCount, "output": response.EvalCount}}
	if err != nil {
		var refusal *failure
		if errors.As(err, &refusal) {
			call.FailureKind = refusal.kind
		}
		call.Error = err.Error()
	}
	if e := json.NewEncoder(m.Record).Encode(call); e != nil {
		return nil, fmt.Errorf("record call: %w", e)
	}
	return answer, err
}

func (m *Model) Interpret(ctx context.Context, task string, folders []Folder) (Order, error) {
	input := Document{Job: "Produce the work order using only exact substrings copied from task in declarations, slots and need arrays, never quotes from the manifest, using an empty array when no task quote fits a destination.", Fields: map[string]any{"task": task, "folders": folders}}
	doc := OrderSchema(folders)
	var order Order
	for {
		_, err := m.call(ctx, "interpret", "order", input, doc, false, func(raw []byte) error {
			if err := json.Unmarshal(raw, &order); err != nil {
				return fail(NotJSON, err)
			}
			if err := auditOrder(task, &order); err != nil {
				return fail(Refused, err)
			}
			return nil
		})
		if err == nil {
			return order, nil
		}
		var refused *failure
		if !errors.As(err, &refused) {
			return Order{}, err
		}
		input.Fields["refused"] = map[string]any{"kind": refused.kind, "message": refused.Error()}
		var quotes *QuoteError
		if errors.As(refused, &quotes) {
			input.Fields["refused"].(map[string]any)["quotes"] = quotes.Quotes
		}
	}
}
