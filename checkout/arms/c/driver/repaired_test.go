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
	"time"

	"github.com/ollama/ollama/api"
)

var legacyVariants = []string{"", "C-bare", "C-prose", "C-text", "C-whole", "null", "perfect"}

func TestRepairedStageInputsAndUnchangedLegacyInputs(t *testing.T) {
	root := t.TempDir()
	folder := fixtureFolder()
	path := filepath.Join(root, folder.Folder, "contracts.go")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(sourceFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	const task = "Declare the shape. Do the work. Keep this unassigned requirement."
	order := Order{Folders: map[string]Section{folder.Folder: {
		Outcome: "ready", Declarations: []string{"Declare the shape."},
		Slots: map[string][]string{"Steps": {"Do the work."}},
	}}, Unassigned: []string{"Keep this unassigned requirement."}}
	for _, variant := range append(append([]string{}, legacyVariants...), "C-repaired") {
		for _, stage := range []struct {
			name            string
			declare, repair bool
		}{
			{"declare", true, false}, {"fill", false, false},
			{"repair declarations", true, true}, {"repair fill", false, true},
		} {
			t.Run(variant+"/"+stage.name, func(t *testing.T) {
				key := owner(folder, "Steps")
				if stage.declare {
					key = owner(folder, "")
				}
				findings := []Finding(nil)
				prior := []Attempt{{Answer: "previous answer"}}
				change := DeclarationChange{Old: "old shape", New: "new shape"}
				if stage.repair {
					findings = []Finding{{Check: "build", Message: "fix this", Owner: key}}
				}
				// These are the fields sent before the diagnostic variant was added.
				fields := map[string]any{"feature": folder.Feature, "slots": folder.Slots, "example": example(folder)}
				if variant != "C-bare" {
					fields["reference"] = reference(folder, folder.Slots)
				}
				if variant == "C-prose" {
					fields["skill"] = skill(folder)
				}
				job := FillJob(folder.Slots)
				if stage.declare {
					job = DeclareJob
					fields["types"], fields["quotes"], fields["unassigned"] = folder.Types, order.Folders[folder.Folder], order.Unassigned
					fields["views"] = map[string]string{}
				} else {
					fields["file"] = sourceFixture
					fields["quotes"] = map[string][]string{"Steps": {"Do the work."}, "Transient": nil}
				}
				if variant == "C-text" {
					job = "Write Go source with the supplied contract signatures and bodies plus any new package helpers; omit optional contracts to keep the default."
					if stage.declare {
						job = "Write Go source declaring every manifest type and package helper, without contracts."
					}
				}
				if stage.repair {
					job = RepairJob + FillJob(folder.Slots)
					if stage.declare {
						job = RepairJob + DeclareJob
					}
					if variant == "C-text" {
						job = "Repair this owner's Go source using its findings and earlier attempts, returning only Go source for the owner's declarations or supplied contracts and preserving contract signatures."
					}
					fields["file"], fields["findings"], fields["attempts"] = sourceFixture, findings, prior
					fields["declaration_changes"] = map[string]DeclarationChange{"Steps": change}
				}
				if variant == "C-repaired" {
					fields["api"] = "exported signatures"
					if !stage.declare || stage.repair {
						fields["task"], fields["unassigned"] = task, order.Unassigned
					}
				}
				whole := variant == "C-whole" && stage.declare && !stage.repair
				input := Document{job, fields}
				if whole {
					fields["file"] = ""
					input = Document{"Return types, helpers and one whole function per slot in functions with its name and signature, excluding manifest types and slot names from helpers.", map[string]any{"folders": map[string]any{folder.Folder: fields}}}
				}
				want, err := json.Marshal(input)
				if err != nil {
					t.Fatal(err)
				}
				model := &Model{MaxCalls: 1, Record: &bytes.Buffer{}}
				model.Chat = func(ctx context.Context, request *api.ChatRequest, receive api.ChatResponseFunc) error {
					if got := request.Messages[0].Content; got != string(want) {
						t.Fatalf("stage input changed:\ngot %s\nwant %s", got, want)
					}
					var wantFormat []byte
					if variant != "C-text" {
						doc := FillSchema(folder.Slots)
						if stage.declare {
							doc = DeclarationsSchema(folder.Types)
						}
						if whole {
							folderSchema := FillSchema(folder.Slots)
							folderSchema["properties"].(map[string]any)["types"] = DeclarationsSchema(folder.Types)["properties"].(map[string]any)["types"]
							folderSchema["required"] = []string{"types", "helpers", "functions"}
							delete(folderSchema, "$id")
							delete(folderSchema, "$schema")
							doc = closed(map[string]any{"folders": closed(map[string]any{folder.Folder: folderSchema}, []string{folder.Folder})}, []string{"folders"})
							doc["$defs"] = schema("declarations")["$defs"]
						}
						wantFormat, _ = json.Marshal(doc)
					}
					if !bytes.Equal(request.Format, wantFormat) {
						t.Fatal("stage schema changed")
					}
					return receive(api.ChatResponse{Message: api.Message{Content: `{}`}})
				}
				r := run{config: Config{Root: root, Variant: variant}, task: task, model: model,
					folders: []Folder{folder}, order: order, apis: map[string]string{folder.Folder: "exported signatures"},
					attempts: map[string][]Attempt{key: prior}, marks: map[string]DeclarationChange{folder.Folder + "#Steps": change}}
				if whole {
					err = r.whole(context.Background())
				} else {
					_, err = r.change(context.Background(), folder, folder.Slots, stage.declare, findings)
				}
				if err == nil || stageError(err) != nil || model.Calls != 1 {
					t.Fatalf("expected one rejected answer, got %d calls: %v", model.Calls, err)
				}
			})
		}
	}
}

func TestRepairedVariantIsAccepted(t *testing.T) {
	t.Setenv("OLLAMA_HOST", "http://127.0.0.1:1")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Drive(ctx, Config{Root: t.TempDir(), RecordDir: t.TempDir(), Variant: "C-repaired"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("wanted canceled manifest after variant acceptance, got %v", err)
	}
}

func TestSameFindingsComparesTheWholeSet(t *testing.T) {
	code := "B01"
	a := Finding{Check: "build", Message: "first"}
	b := Finding{Check: "build", Message: "second"}
	line, otherLine := 4, 8
	file, otherFile := "contracts.go", "other.go"
	positioned := Finding{Check: a.Check, Message: a.Message, File: &file, Line: &line}
	for _, test := range []struct {
		name          string
		before, after []Finding
		want          bool
	}{
		{"same", []Finding{a, b}, []Finding{a, b}, true},
		{"reordered", []Finding{a, b}, []Finding{b, a}, true},
		{"removed", []Finding{a, b}, []Finding{a}, false},
		{"added", []Finding{a}, []Finding{a, b}, false},
		{"changed", []Finding{a, b}, []Finding{a, {Check: "build", Message: "new"}}, false},
		{"different check", []Finding{a}, []Finding{{Check: "vet", Message: a.Message}}, false},
		{"different code", []Finding{a}, []Finding{{Check: a.Check, Code: &code, Message: a.Message}}, false},
		{"different line", []Finding{positioned}, []Finding{{Check: a.Check, Message: a.Message, File: &file, Line: &otherLine}}, false},
		{"different file", []Finding{positioned}, []Finding{{Check: a.Check, Message: a.Message, File: &otherFile, Line: &line}}, false},
		{"same text at two positions", []Finding{positioned, {Check: a.Check, Message: a.Message, File: &file, Line: &otherLine}}, []Finding{positioned}, false},
		{"duplicates", []Finding{a, b}, []Finding{a, b, b}, true},
		{"fixed", []Finding{a}, nil, false},
		{"empty", nil, nil, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := sameFindings(test.before, test.after); got != test.want {
				t.Fatalf("sameFindings = %v, want %v", got, test.want)
			}
		})
	}
}

func TestRepairedStallWaitsForTwoRepeatedWholeSets(t *testing.T) {
	for _, variant := range append(append([]string{}, legacyVariants...), "C-repaired") {
		t.Run(variant, func(t *testing.T) {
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
			// Each build removes one finding, then leaves one unchanged.
			script := `#!/bin/sh
if [ "$1" = build ]; then
  count=0
  [ ! -f "$STALL_COUNT" ] || read count < "$STALL_COUNT"
  count=$((count + 1))
  printf '%s\n' "$count" > "$STALL_COUNT"
  line=$(awk '/^func Steps/ { print NR; exit }' "$STALL_CONTRACTS")
  printf '%s:%s:1: persistent\n' "$STALL_SOURCE" "$line"
  [ "$count" -gt 1 ] || printf '%s:%s:1: first removable\n' "$STALL_SOURCE" "$line"
  [ "$count" -gt 2 ] || printf '%s:%s:1: second removable\n' "$STALL_SOURCE" "$line"
  exit 1
fi
`
			if err := os.WriteFile(filepath.Join(root, "bin/go"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", filepath.Join(root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Setenv("STALL_COUNT", filepath.Join(root, "build-count"))
			t.Setenv("STALL_SOURCE", folder.Folder+"/contracts.go")
			t.Setenv("STALL_CONTRACTS", filepath.Join(root, folder.Folder, "contracts.go"))
			model := &Model{MaxCalls: 10, Record: &bytes.Buffer{}}
			model.Chat = func(ctx context.Context, request *api.ChatRequest, receive api.ChatResponseFunc) error {
				if variant == "C-text" {
					return receive(api.ChatResponse{Message: api.Message{Content: "func Steps() error { return nil }"}})
				}
				return receive(api.ChatResponse{Message: api.Message{Content: `{"helpers":"","functions":{"Steps":"func Steps() error { return nil }"}}`}})
			}
			r := run{config: Config{Root: root, Variant: variant}, model: model, folders: []Folder{folder},
				order: NullOrder("public", []Folder{folder}), attempts: map[string][]Attempt{}, marks: map[string]DeclarationChange{},
				apis: map[string]string{folder.Folder: ""}}
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			findings, err := r.repair(ctx)
			wantCalls := 2
			if variant == "C-repaired" {
				wantCalls = 4
			}
			if err == nil || !strings.Contains(err.Error(), "stalled:") || model.Calls != wantCalls || len(findings) != 1 {
				t.Fatalf("calls=%d, findings=%+v: %v", model.Calls, findings, err)
			}
		})
	}
}
