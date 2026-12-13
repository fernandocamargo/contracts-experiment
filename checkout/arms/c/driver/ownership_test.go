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

func TestSharedTypeOwnerForMissingMembers(t *testing.T) {
	root := t.TempDir()
	folder := fixtureFolder()
	other := folder
	other.Folder = bPath + "/features/other"
	for _, each := range []Folder{folder, other} {
		path := filepath.Join(root, each.Folder, "contracts.go")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		source := strings.Replace(sourceFixture, "package demo\n", "package demo\nimport shared \""+modulePath+"/"+other.Folder+"\"\n", 1) + "type Line struct{}\n"
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	file := folder.Folder + "/contracts.go"
	for _, test := range []struct{ message, want string }{
		{"input.Missing undefined (type Input has no field or method Missing)", owner(folder, "")},
		{"input.Missing undefined (type *Input has no field or method Missing)", owner(folder, "")},
		{"input.Missing undefined (type Input[string] has no field or method Missing)", owner(folder, "")},
		{"unknown field Missing in struct literal of type Output", owner(folder, "")},
		{"line.Missing undefined (type Line has no field or method Missing)", owner(folder, "")},
		{"cannot use input (variable of struct type Input) as error value: Input does not implement error (missing method Error)", owner(folder, "")},
		{"value.Missing undefined (type shared.Input has no field or method Missing)", owner(other, "")},
		{"unknown field Missing in struct literal of type shared.Input", owner(other, "")},
		{"env.Missing undefined (type factory.Env has no field or method Missing)", ""},
		{"input.Missing undefined (type platform.Input has no field or method Missing)", ""},
		{"local.Missing undefined (type Local has no field or method Missing)", ""},
		{"undefined: Missing", ""},
	} {
		t.Run(test.message, func(t *testing.T) {
			finding := Finding{Check: "build", Folder: folder.Folder, File: &file, Message: test.message, Owner: owner(folder, "Steps")}
			if got := sharedTypeOwner(root, finding, []Folder{folder, other}); got != test.want {
				t.Fatalf("owner = %q, want %q", got, test.want)
			}
			finding.Check = "contractcheck"
			if got := sharedTypeOwner(root, finding, []Folder{folder, other}); got != "" {
				t.Fatalf("rerouted a non-build finding: %q", got)
			}
		})
	}
}

func TestOnlyRepairedVariantRoutesSharedTypeBuildFindings(t *testing.T) {
	root := t.TempDir()
	folder := fixtureFolder()
	for _, dir := range []string{"bin", folder.Folder} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, folder.Folder, "contracts.go"), []byte(sourceFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nif [ \"$1\" = build ]; then\n  printf '%s:4:1: input.Missing undefined (type Input has no field or method Missing)\\n' \"$SHARED_SOURCE\"\n  exit 1\nfi\n"
	if err := os.WriteFile(filepath.Join(root, "bin/go"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Join(root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("SHARED_SOURCE", folder.Folder+"/contracts.go")
	for _, variant := range append(append([]string{}, legacyVariants...), "C-repaired") {
		r := run{config: Config{Root: root, Variant: variant}, folders: []Folder{folder}}
		findings, err := r.check(context.Background())
		want := owner(folder, "Steps")
		if variant == "C-repaired" {
			want = owner(folder, "")
		}
		if err != nil || len(findings) != 1 || findings[0].Owner != want {
			t.Fatalf("%q: findings=%+v: %v", variant, findings, err)
		}
	}
}

func TestRepairedMissingSharedFieldRepairsDeclarationsBeforeSlots(t *testing.T) {
	root := exampleWorkspace(t, "capture-payment")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	folders, err := Manifest(ctx, root, []string{bPath + "/features/capture-payment"})
	if err != nil {
		t.Fatal(err)
	}
	folder := folders[0]
	path := filepath.Join(root, folder.Folder, "contracts.go")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	broken := strings.Replace(string(raw), "\tAmount    int64  `json:\"amount\"`\n", "", 1)
	if broken == string(raw) {
		t.Fatal("fixture did not lose Input.Amount")
	}
	if err := os.WriteFile(path, []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	model := &Model{MaxCalls: 2, Record: &bytes.Buffer{}}
	model.Chat = func(ctx context.Context, request *api.ChatRequest, receive api.ChatResponseFunc) error {
		var doc map[string]any
		if err := json.Unmarshal(request.Format, &doc); err != nil {
			t.Fatal(err)
		}
		answer := exampleTypeAnswer(t, "capture-payment")
		if err := validate(doc, answer); err != nil {
			t.Fatalf("shared field was sent to a slot schema: %v", err)
		}
		raw, _ := json.Marshal(answer)
		return receive(api.ChatResponse{Message: api.Message{Content: string(raw)}})
	}
	r := run{config: Config{Root: root, Variant: "C-repaired"}, model: model, folders: folders,
		order: NullOrder("public", folders), attempts: map[string][]Attempt{}, marks: map[string]DeclarationChange{}}
	findings, err := r.repair(ctx)
	if err != nil || len(findings) != 0 || model.Calls != 1 || len(r.attempts[owner(folder, "")]) != 1 {
		t.Fatalf("calls=%d, findings=%+v: %v", model.Calls, findings, err)
	}
}
