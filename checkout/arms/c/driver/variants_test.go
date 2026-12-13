package driver

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ollama/ollama/api"
)

func TestWholeVariantFillsTwoFoldersInOneCall(t *testing.T) {
	root := exampleWorkspace(t, "customer-orders")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	folders, err := Manifest(ctx, root, []string{bPath + "/features/list-customer-orders", bPath + "/features/customer-orders"})
	if err != nil {
		t.Fatal(err)
	}
	if folders[0].Kind != "projection" {
		t.Fatal("route preceded projection")
	}
	answers := map[string]Answer{}
	for _, folder := range folders {
		path := filepath.Join(root, folder.Folder, "contracts.go")
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		answer, err := textAnswer(string(raw), folder, folder.Slots, false)
		if err != nil {
			t.Fatal(err)
		}
		data := exampleTypeAnswer(t, filepath.Base(folder.Folder))
		data.Functions = answer.Functions
		answers[folder.Folder] = data
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	if raw, err := Generate(ctx, root); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	var record bytes.Buffer
	model := &Model{MaxCalls: 1, Record: &record}
	model.Chat = func(ctx context.Context, request *api.ChatRequest, receive api.ChatResponseFunc) error {
		var input struct {
			Folders map[string]any `json:"folders"`
		}
		if err := json.Unmarshal([]byte(request.Messages[0].Content), &input); err != nil {
			t.Fatal(err)
		}
		if len(input.Folders) != 2 {
			t.Fatal("whole call lost a folder")
		}
		raw, _ := json.Marshal(map[string]any{"folders": answers})
		return receive(api.ChatResponse{Message: api.Message{Content: string(raw)}})
	}
	r := run{config: Config{Root: root, Variant: "C-whole"}, model: model, folders: folders, order: NullOrder("public example", folders)}
	if err := r.whole(ctx); err != nil {
		var call Call
		_ = json.Unmarshal(bytes.TrimSpace(record.Bytes()), &call)
		t.Fatalf("%v: %s", err, call.Error)
	}
	if model.Calls != 1 {
		t.Fatalf("%d calls", model.Calls)
	}
	findings, err := Check(ctx, root, folders)
	if err != nil || len(findings) > 0 {
		t.Fatalf("%+v: %v", findings, err)
	}
}

func TestBareAndTextStageInputs(t *testing.T) {
	folder := fixtureFolder()
	r := run{config: Config{Variant: "C-bare"}, folders: []Folder{folder}, order: NullOrder("public", []Folder{folder})}
	input, err := r.input(folder, folder.Slots, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := input.Fields["reference"]; exists {
		t.Fatal("bare includes reference")
	}
	if input.Fields["example"] == nil || input.Fields["slots"] == nil {
		t.Fatal("bare removed other knowledge")
	}
	r.config.Variant = "C-text"
	input, err = r.input(folder, folder.Slots, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(input.Job, "Go source") || input.Fields["reference"] == nil {
		t.Fatal("text stage shape")
	}
}

func TestNullOrderAndPerfectOrder(t *testing.T) {
	folder := fixtureFolder()
	order := NullOrder("complete task", []Folder{folder})
	auditOrder("complete task", &order)
	if len(order.Unassigned) != 0 {
		t.Fatal("null order dropped text")
	}
	raw, err := json.Marshal(order)
	if err != nil {
		t.Fatal(err)
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	if err := validate(OrderSchema([]Folder{folder}), value); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, path := range []string{"bin", folder.Folder} {
		if err := os.MkdirAll(filepath.Join(root, path), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	taskPath := filepath.Join(root, "task.md")
	if err := os.WriteFile(taskPath, []byte("complete task"), 0o644); err != nil {
		t.Fatal(err)
	}
	request := Folder{Folder: strings.TrimPrefix(folder.Folder, bPath+"/")}
	manifest, err := json.Marshal([]Folder{request})
	if err != nil {
		t.Fatal(err)
	}
	// Stub the subprocess boundary, including the build tools; no transport is called.
	script := `#!/bin/sh
if [ "$1 $2 $3" = "run ./cmd/generate -slots" ]; then
  printf '%s\n' "$PERFECT_MANIFEST"
fi
`
	if err := os.WriteFile(filepath.Join(root, "bin/go"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	adapter := filepath.Join(filepath.Dir(executable), "perfect")
	script = `#!/bin/sh
[ "$PWD" = "$PERFECT_ROOT" ] && [ "$1" = "-root" ] && [ "$2" = "$PERFECT_ROOT" ] &&
  [ "$3" = "-task" ] && [ "$4" = "$PERFECT_TASK" ] && [ "$5" = "$PERFECT_FOLDER" ] || exit 3
[ "$PERFECT_FAIL" != "yes" ] || exit 4
printf '%s\n' "$PERFECT_ORDER"
`
	if err := os.WriteFile(adapter, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(adapter) })
	t.Setenv("PATH", filepath.Join(root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("PERFECT_ROOT", root)
	t.Setenv("PERFECT_TASK", taskPath)
	t.Setenv("PERFECT_FOLDER", folder.Folder)
	t.Setenv("PERFECT_MANIFEST", string(manifest))
	t.Setenv("OLLAMA_HOST", "http://127.0.0.1:1")
	for _, test := range []struct {
		name, quote, outcome, fail, wantError string
		dropped                               int
	}{
		{name: "request", quote: "complete task", outcome: "request"},
		{name: "quote audit", quote: "invented", outcome: "request", dropped: 1},
		{name: "schema audit", quote: "complete task", outcome: "ready", wantError: "jsonschema validation failed"},
		{name: "adapter failure", fail: "yes", wantError: "perfect order:"},
	} {
		t.Run(test.name, func(t *testing.T) {
			provided := Order{Version: 1, Folders: map[string]Section{folder.Folder: {Outcome: test.outcome, Need: []string{test.quote}}}}
			raw, err := json.Marshal(provided)
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("PERFECT_ORDER", string(raw))
			t.Setenv("PERFECT_FAIL", test.fail)
			record := t.TempDir()
			summary, err := Drive(context.Background(), Config{Root: root, Task: taskPath, Folders: []string{folder.Folder}, RecordDir: record, Variant: "perfect", Timeout: time.Minute})
			if test.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantError) {
					t.Fatalf("wanted %q, got %v", test.wantError, err)
				}
				return
			}
			if err != nil || summary.Calls != 0 || summary.Variant != "perfect" || summary.Status != "passed" || summary.DroppedQuotes != test.dropped {
				t.Fatalf("%+v: %v", summary, err)
			}
			if _, err := os.Stat(filepath.Join(root, folder.Folder, "REQUEST.md")); err != nil {
				t.Fatal(err)
			}
			raw, err = os.ReadFile(filepath.Join(record, "order.json"))
			if err != nil {
				t.Fatal(err)
			}
			var accepted Order
			if err := json.Unmarshal(raw, &accepted); err != nil || (len(accepted.Unassigned) != 0) != (test.dropped > 0) || len(accepted.Dropped) != test.dropped || accepted.Folders[folder.Folder].Outcome != "request" {
				t.Fatalf("accepted order: %s: %v", raw, err)
			}
		})
	}
}

func TestRejectedInitialStagesDoNotRetry(t *testing.T) {
	root := t.TempDir()
	folder := fixtureFolder()
	path := filepath.Join(root, folder.Folder, "contracts.go")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(sourceFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	model := &Model{MaxCalls: 10, Record: &bytes.Buffer{}}
	model.Chat = func(ctx context.Context, request *api.ChatRequest, receive api.ChatResponseFunc) error {
		answer := `{"types":{"Input":{"underlying":"["},"Output":{"fields":[]}},"helpers":""}`
		if model.Calls == 2 {
			answer = `{"functions":{"Steps":"func Steps() error { return ( }"},"helpers":""}`
		}
		return receive(api.ChatResponse{Message: api.Message{Content: answer}})
	}
	r := run{config: Config{Root: root}, model: model, folders: []Folder{folder}, order: NullOrder("public", []Folder{folder}), initial: map[string]Attempt{}}
	_, err := r.change(context.Background(), folder, folder.Slots, true, nil)
	if err == nil || stageError(err) != nil || model.Calls != 1 {
		t.Fatalf("declare: %d calls, %v", model.Calls, err)
	}
	_, err = r.change(context.Background(), folder, folder.Slots[:1], false, nil)
	if err == nil || stageError(err) != nil || model.Calls != 2 {
		t.Fatalf("fill: %d calls, %v", model.Calls, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != sourceFixture {
		t.Fatal("rejected stages changed source")
	}
	if len(r.initial) != 2 {
		t.Fatal("rejected initial answers missing from repair history")
	}
	if len(r.pending) != 2 || r.pending[owner(folder, "")].Check != "answer" {
		t.Fatal("rejected answer lost its owner finding")
	}
}

func TestRejectedDeclarationIsRepairedByItsOwnerEvenWhenToolsPass(t *testing.T) {
	root := exampleWorkspace(t, "capture-payment")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	folders, err := Manifest(ctx, root, []string{bPath + "/features/capture-payment"})
	if err != nil {
		t.Fatal(err)
	}
	folder := folders[0]
	good := exampleTypeAnswer(t, "capture-payment")
	model := &Model{MaxCalls: 5, Record: &bytes.Buffer{}}
	model.Chat = func(ctx context.Context, request *api.ChatRequest, receive api.ChatResponseFunc) error {
		answer := exampleTypeAnswer(t, "capture-payment")
		broken := "["
		answer.Types["Input"] = TypeDefinition{Underlying: &broken}
		if model.Calls == 2 {
			answer = good
			if !strings.Contains(request.Messages[0].Content, `"check":"answer"`) {
				t.Fatal("missing answer-validation finding")
			}
			var doc map[string]any
			if err := json.Unmarshal(request.Format, &doc); err != nil {
				t.Fatal(err)
			}
			if err := validate(doc, good); err != nil {
				t.Fatalf("repair did not use declarations schema: %v", err)
			}
			if validate(doc, map[string]any{"helpers": "", "functions": map[string]any{}}) == nil {
				t.Fatal("repair accepted fill schema")
			}
		}
		raw, _ := json.Marshal(answer)
		return receive(api.ChatResponse{Message: api.Message{Content: string(raw)}})
	}
	r := run{config: Config{Root: root}, model: model, folders: folders, order: NullOrder("public", folders), initial: map[string]Attempt{}, attempts: map[string][]Attempt{}, marks: map[string]DeclarationChange{}}
	if _, err := r.change(ctx, folder, folder.Slots, true, nil); err == nil || stageError(err) != nil {
		t.Fatalf("initial: %v", err)
	}
	findings, err := r.repair(ctx)
	if err != nil || len(findings) != 0 || model.Calls != 2 || len(r.pending) != 0 {
		t.Fatalf("calls %d, findings %+v: %v", model.Calls, findings, err)
	}
}

func TestRejectedWholeStageDoesNotRetry(t *testing.T) {
	folder := fixtureFolder()
	root := t.TempDir()
	path := filepath.Join(root, folder.Folder, "contracts.go")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(sourceFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	model := &Model{MaxCalls: 10, Record: &bytes.Buffer{}}
	model.Chat = func(ctx context.Context, request *api.ChatRequest, receive api.ChatResponseFunc) error {
		whole := "func Steps() error { return nil }"
		answer := decodeAnswer(t, `{"types":{"Input":{"underlying":"["},"Output":{"fields":[]}},"helpers":""}`)
		answer.Functions = map[string]*string{"Steps": &whole, "Transient": nil}
		raw, _ := json.Marshal(map[string]any{"folders": map[string]Answer{folder.Folder: answer}})
		return receive(api.ChatResponse{Message: api.Message{Content: string(raw)}})
	}
	r := run{config: Config{Root: root}, model: model, folders: []Folder{folder}, order: NullOrder("public", []Folder{folder}), initial: map[string]Attempt{}}
	err := r.whole(context.Background())
	if err == nil || stageError(err) != nil || model.Calls != 1 {
		t.Fatalf("whole: %d calls, %v", model.Calls, err)
	}
}
