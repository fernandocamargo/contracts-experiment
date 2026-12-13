package driver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ollama/ollama/api"
)

func TestEmbeddedSkillsAreByteForByte(t *testing.T) {
	paths, err := fs.Glob(knowledge, "skills/*/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 5 {
		t.Fatalf("embedded %d skills, want 5", len(paths))
	}
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			original, err := os.ReadFile(filepath.Join("../../b/plus/.opencode", path))
			if err != nil {
				t.Fatal(err)
			}
			embedded, err := knowledge.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(embedded, original) {
				t.Fatal("embedded skill differs from B+")
			}
		})
	}
}

func TestProseCallsAddOnlyTheMatchingSkill(t *testing.T) {
	for _, kind := range []struct{ name, skill string }{
		{"http", "http-features"}, {"saga", "sagas"}, {"consumer", "consumers"}, {"projection", "projections"},
		{"", ""}, {"unknown", ""},
	} {
		t.Run(kind.name, func(t *testing.T) {
			var wantSkill []byte
			if kind.skill != "" {
				var err error
				wantSkill, err = os.ReadFile(filepath.Join("../../b/plus/.opencode/skills", kind.skill, "SKILL.md"))
				if err != nil {
					t.Fatal(err)
				}
			}
			for _, stage := range []struct {
				name            string
				declare, repair bool
			}{
				{"declare", true, false}, {"fill", false, false},
				{"repair declarations", true, true}, {"repair fill", false, true},
			} {
				t.Run(stage.name, func(t *testing.T) {
					root := t.TempDir()
					folder := fixtureFolder()
					folder.Kind = kind.name
					path := filepath.Join(root, folder.Folder, "contracts.go")
					if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, []byte(sourceFixture), 0o644); err != nil {
						t.Fatal(err)
					}
					var baseline map[string]json.RawMessage
					var format json.RawMessage
					for _, variant := range []string{"", "C-prose"} {
						var record bytes.Buffer
						model := &Model{MaxCalls: 1, Record: &record}
						model.Chat = func(ctx context.Context, request *api.ChatRequest, receive api.ChatResponseFunc) error {
							if len(request.Messages) != 1 {
								t.Fatalf("%q: want one message", variant)
							}
							var input map[string]json.RawMessage
							if err := json.Unmarshal([]byte(request.Messages[0].Content), &input); err != nil {
								t.Fatal(err)
							}
							if raw, exists := input["skill"]; variant == "C-prose" && kind.skill != "" {
								var got string
								if err := json.Unmarshal(raw, &got); err != nil || got != string(wantSkill) {
									t.Fatalf("skill is not the verbatim %s skill: %v", kind.skill, err)
								}
							} else if exists {
								t.Fatalf("%q: unexpected skill field for kind %q", variant, kind.name)
							}
							delete(input, "skill")
							if variant == "" {
								baseline, format = input, request.Format
							} else if !reflect.DeepEqual(input, baseline) || !bytes.Equal(request.Format, format) {
								t.Fatal("C-prose changed fields or schema beyond skill")
							}
							// Reject the reply before any source edit or build subprocess.
							return receive(api.ChatResponse{Message: api.Message{Content: `{}`}})
						}
						r := run{config: Config{Root: root, Variant: variant}, model: model, folders: []Folder{folder}, order: NullOrder("public", []Folder{folder})}
						var findings []Finding
						if stage.repair {
							findings = []Finding{{Check: "build", Message: "repair this owner"}}
						}
						_, err := r.change(context.Background(), folder, folder.Slots, stage.declare, findings)
						var rejected *failure
						if !errors.As(err, &rejected) || rejected.kind != SchemaFailure || model.Calls != 1 {
							t.Fatalf("%q: calls=%d, error=%v", variant, model.Calls, err)
						}
						var call Call
						if err := json.Unmarshal(record.Bytes(), &call); err != nil {
							t.Fatal(err)
						}
						wantStage := stage.name
						if stage.repair {
							wantStage = "repair"
						}
						if call.Stage != wantStage {
							t.Fatalf("stage=%q, want %q", call.Stage, wantStage)
						}
					}
				})
			}
		})
	}
}

func TestProseVariantIsAccepted(t *testing.T) {
	t.Setenv("OLLAMA_HOST", "http://127.0.0.1:1")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Drive(ctx, Config{Root: t.TempDir(), RecordDir: t.TempDir(), Variant: "C-prose"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("want canceled manifest after variant acceptance, got %v", err)
	}
}
