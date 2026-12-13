package driver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ollama/ollama/api"
)

const sourceFixture = `package demo
type Input struct { Value string }
type Output struct{}
func Steps() error { return nil }
func Transient(err error) bool { return false }
`

func TestSplicePreservesContractsAndRejectsForbiddenDeclarations(t *testing.T) {
	folder := fixtureFolder()
	path := filepath.Join(t.TempDir(), "contracts.go")
	answer := decodeAnswer(t, `{"types":{"Input":{"fields":[{"name":"Name","type":"string","tags":{}}]},"Output":{"fields":[]}},"helpers":"var pattern = 1"}`)
	got, err := splice(path, sourceFixture, folder, answer, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "func Steps() error") || !strings.Contains(got, "var pattern = 1") || strings.Contains(got, "Value string") {
		t.Fatal(got)
	}
	whole := "func Steps() error { return nil }"
	got, err = splice(path, got, folder, Answer{Functions: map[string]*string{"Steps": &whole, "Transient": nil}, Helpers: "var helper = 2"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "func Transient") || !strings.Contains(got, "var helper = 2") {
		t.Fatal(got)
	}
	// A helper that repeats a manifest type or a slot function is dropped: types and functions own those names.
	for _, helpers := range []string{"type Input struct{}", "func Steps() error { return nil }\n\nvar kept = 3"} {
		for _, declare := range []bool{false, true} {
			answer.Helpers = helpers
			got, err := splice(path, sourceFixture, folder, answer, declare)
			if err != nil {
				t.Fatalf("refused helpers %q in declare=%v: %v", helpers, declare, err)
			}
			if strings.Count(got, "type Input ") != 1 || strings.Count(got, "func Steps(") != 1 {
				t.Fatalf("helpers %q in declare=%v left a repeated declaration:\n%s", helpers, declare, got)
			}
			if strings.Contains(helpers, "kept") && !strings.Contains(got, "var kept = 3") {
				t.Fatalf("helpers %q in declare=%v dropped a helper of its own:\n%s", helpers, declare, got)
			}
		}
	}
	if got := RepeatedHelpers("type Input struct{}\nfunc Steps() error { return nil }\nvar kept = 3", folder); strings.Join(got, ",") != "Input,Steps" {
		t.Fatalf("repeated helpers: %v", got)
	}
	// A value that takes a slot's name, and helpers that do not parse, are still refused.
	for _, helpers := range []string{"var Steps=1", "type Input struct{"} {
		for _, declare := range []bool{false, true} {
			answer.Helpers = helpers
			_, err := splice(path, sourceFixture, folder, answer, declare)
			if err == nil {
				t.Fatalf("accepted helpers %q in declare=%v", helpers, declare)
			}
		}
	}
	broken := "func Steps() error { return ( }"
	_, err = splice(path, sourceFixture, folder, Answer{Functions: map[string]*string{"Steps": &broken}}, false)
	var refusal *failure
	if !errors.As(err, &refusal) || refusal.kind != GoParse {
		t.Fatalf("parse failure: %v", err)
	}
}

func decodeAnswer(t *testing.T, source string) Answer {
	t.Helper()
	var answer Answer
	if err := json.Unmarshal([]byte(source), &answer); err != nil {
		t.Fatal(err)
	}
	return answer
}

func TestWholeFunctionAnswersSpliceAndRecordRejectionCauses(t *testing.T) {
	for _, test := range []struct {
		name, source, kind, cause string
	}{
		{"same signature", "func Steps(input Input, count int) (Output, error) { return Output{}, nil }", "", ""},
		{"renamed parameters", "// Steps handles a value.\nfunc Steps(value Input, n int) (Output, error) { _ = value; _ = n; return Output{}, nil }", "", ""},
		{"named results", "func Steps(value Input, n int) (out Output, err error) { return }", "", ""},
		{"wrong name", "func Other(input Input, count int) (Output, error) { return Output{}, nil }", Refused, "function name is Other"},
		{"wrong parameter", "func Steps(input string, count int) (Output, error) { return Output{}, nil }", Refused, "wrong parameter types"},
		{"parameter order", "func Steps(count int, input Input) (Output, error) { return Output{}, nil }", Refused, "wrong parameter types"},
		{"parameter count", "func Steps(input Input) (Output, error) { return Output{}, nil }", Refused, "wrong parameter types"},
		{"wrong result", "func Steps(input Input, count int) (string, error) { return \"\", nil }", Refused, "wrong result types"},
		{"result order", "func Steps(input Input, count int) (error, Output) { return nil, Output{} }", Refused, "wrong result types"},
		{"two functions", "func Steps(input Input, count int) (Output, error) { return Output{}, nil }; func Other() {}", Refused, "exactly one function declaration"},
		{"extra variable", "func Steps(input Input, count int) (Output, error) { return Output{}, nil }; var extra = 1", Refused, "exactly one function declaration"},
		{"non function", "var Steps = 1", Refused, "expected one function"},
		{"method", "func (i Input) Steps(input Input, count int) (Output, error) { return Output{}, nil }", Refused, "no receiver"},
		{"generic", "func Steps[T any](input Input, count int) (Output, error) { return Output{}, nil }", Refused, "no receiver or type parameters"},
		{"no body", "func Steps(input Input, count int) (Output, error)", Refused, "with a body"},
		{"parse", "func Steps(input Input, count int) (Output, error) { return ( }", GoParse, "expected"},
		{"old body", "return nil", GoParse, "expected declaration"},
	} {
		t.Run(test.name, func(t *testing.T) {
			folder := fixtureFolder()
			folder.Slots[0].Signature = "func Steps(input Input, count int) (Output, error)"
			path := filepath.Join(t.TempDir(), "contracts.go")
			var record bytes.Buffer
			model := &Model{MaxCalls: 1, Record: &record}
			answer := Answer{Functions: map[string]*string{"Steps": &test.source}}
			model.Chat = func(ctx context.Context, request *api.ChatRequest, receive api.ChatResponseFunc) error {
				raw, err := json.Marshal(answer)
				if err != nil {
					t.Fatal(err)
				}
				return receive(api.ChatResponse{Message: api.Message{Content: string(raw)}})
			}
			var candidate string
			_, err := model.call(context.Background(), "fill", owner(folder, "Steps"), Document{}, FillSchema(folder.Slots[:1]), false, func(raw []byte) error {
				var err error
				candidate, err = splice(path, sourceFixture, folder, decodeAnswer(t, string(raw)), false)
				return err
			})
			var call Call
			if e := json.Unmarshal(bytes.TrimSpace(record.Bytes()), &call); e != nil {
				t.Fatal(e)
			}
			if test.kind != "" {
				if err == nil || call.FailureKind != test.kind || !strings.Contains(call.Error, "slot Steps:") || !strings.Contains(call.Error, test.cause) {
					t.Fatalf("expected %s / %s, got %+v: %v", test.kind, test.cause, call, err)
				}
				return
			}
			if err != nil || call.FailureKind != "" {
				t.Fatalf("%+v: %v", call, err)
			}
			_, parsed, err := parseSource(candidate)
			if err != nil {
				t.Fatal(err)
			}
			count := 0
			for _, decl := range parsed.Decls {
				if contractDecl(decl, map[string]bool{"Steps": true}) {
					count++
				}
			}
			if count != 1 {
				t.Fatal(candidate)
			}
			if test.name == "renamed parameters" && (!strings.Contains(candidate, "value Input, n int") || !strings.Contains(candidate, "// Steps handles a value.")) {
				t.Fatal(candidate)
			}
		})
	}
	grouped := Slot{Name: "Pair", Signature: "func Pair(first Input, second Input) (Output, Output)"}
	if _, err := functionSource("func Pair(a, b Input) (x, y Output) { return }", grouped); err != nil {
		t.Fatal(err)
	}
}

func TestDataTypesPreserveHelperImports(t *testing.T) {
	answer := decodeAnswer(t, `{"types":{"Input":{"fields":[]},"Output":{"fields":[]}},"helpers":"import \"strings\"\nvar helper = strings.TrimSpace(\" value \")"}`)
	path := filepath.Join(t.TempDir(), "contracts.go")
	got, err := splice(path, sourceFixture, fixtureFolder(), answer, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `"strings"`) || !strings.Contains(got, "type Input struct") || !strings.Contains(got, "strings.TrimSpace") {
		t.Fatal(got)
	}
}

func TestOwnersAndChangedDeclarationUsers(t *testing.T) {
	folder := fixtureFolder()
	root := t.TempDir()
	path := filepath.Join(folder.Folder, "contracts.go")
	if err := os.MkdirAll(filepath.Dir(filepath.Join(root, path)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, path), []byte(sourceFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ownerAt(root, path, 4, folder); got != owner(folder, "Steps") {
		t.Fatal(got)
	}
	if got := ownerAt(root, filepath.Join(folder.Folder, "zz_generated.go"), 4, folder); got != owner(folder, "") {
		t.Fatal(got)
	}
	before := strings.Replace(sourceFixture, "return nil", "var input Input; _ = input.Value; return nil", 1)
	after := strings.Replace(before, "Value string", "Name string", 1)
	if _, ok := changedUsers(before, after, folder)["Steps"]; !ok {
		t.Fatal("changed field user not marked")
	}
	if _, ok := changedUsers(before, after, folder)["Transient"]; ok {
		t.Fatal("unrelated slot marked")
	}
	if !sameFinding([]Finding{{Check: "build", Message: "wrong"}}, []Finding{{Check: "build", Message: "wrong"}}) || sameFinding([]Finding{{Check: "build", Message: "wrong"}}, []Finding{{Check: "build", Message: "new"}}) {
		t.Fatal("stall comparison")
	}
}

func TestTextVariantUsesParserAndPreservesSignature(t *testing.T) {
	folder := fixtureFolder()
	answer, err := textAnswer("func Steps() error { return nil }", folder, folder.Slots, false)
	if err != nil {
		t.Fatal(err)
	}
	if answer.Functions["Steps"] == nil || answer.Functions["Transient"] != nil {
		t.Fatalf("%+v", answer)
	}
	if _, err := textAnswer("func Steps(x int) error { return nil }", folder, folder.Slots, false); err == nil {
		t.Fatal("changed signature accepted")
	}
	answer, err = textAnswer("type Input struct { Name string }; type Output []string; var helper = 1", folder, folder.Slots, true)
	if err != nil {
		t.Fatal(err)
	}
	got, err := splice(filepath.Join(t.TempDir(), "contracts.go"), sourceFixture, folder, answer, true)
	if err != nil || !strings.Contains(got, "type Output []string") || !strings.Contains(got, "var helper = 1") {
		t.Fatalf("%s: %v", got, err)
	}
}
