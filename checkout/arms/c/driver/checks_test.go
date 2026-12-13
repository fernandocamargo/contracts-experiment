package driver

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ollama/ollama/api"
)

func copyTree(t *testing.T, source, target string) {
	t.Helper()
	err := filepath.WalkDir(source, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		dst := filepath.Join(target, rel)
		if entry.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.Create(dst)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		closeErr := out.Close()
		if err != nil {
			return err
		}
		return closeErr
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRepairStopsAfterTwoUnchangedOwnerRepairs(t *testing.T) {
	for _, test := range []struct {
		name   string
		reject bool
	}{{"unchanged", false}, {"rejected", true}} {
		t.Run(test.name, func(t *testing.T) {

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
			answer, err := textAnswer(string(raw), folder, folder.Slots, false)
			if err != nil {
				t.Fatal(err)
			}
			whole := strings.Replace(*answer.Functions["Steps"], "{", "{\n_ = time.Now()\n", 1)
			broken, err := splice(path, string(raw), folder, Answer{Functions: map[string]*string{"Steps": &whole}}, false)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(broken), 0o644); err != nil {
				t.Fatal(err)
			}
			model := &Model{MaxCalls: 10, Record: &bytes.Buffer{}}
			model.Chat = func(ctx context.Context, request *api.ChatRequest, receive api.ChatResponseFunc) error {
				var input map[string]any
				if err := json.Unmarshal([]byte(request.Messages[0].Content), &input); err != nil {
					t.Fatal(err)
				}
				if model.Calls == 2 && len(input["attempts"].([]any)) != 1 {
					t.Fatal("previous repair not supplied")
				}
				reply := whole
				if test.reject {
					reply = "func Steps() error { return ( }"
				}
				raw, _ := json.Marshal(Answer{Helpers: "", Functions: map[string]*string{"Steps": &reply}})
				return receive(api.ChatResponse{Message: api.Message{Content: string(raw)}})
			}
			r := run{config: Config{Root: root}, model: model, folders: folders, order: NullOrder("example", folders), attempts: map[string][]Attempt{}, marks: map[string]DeclarationChange{}}
			findings, err := r.repair(ctx)
			if err == nil || !strings.Contains(err.Error(), "stalled:") || model.Calls != 2 || len(findings) == 0 {
				t.Fatalf("calls=%d, findings=%+v, err=%v", model.Calls, findings, err)
			}

			if test.reject {
				raw, e := os.ReadFile(path)
				if e != nil || string(raw) != broken {
					t.Fatal("rejected repair changed source")
				}
				for _, prior := range r.attempts[owner(folder, "Steps")] {
					if prior.FailureKind != GoParse {
						t.Fatalf("missing rejection in history: %+v", prior)
					}
				}
			}

		})
	}
}

// Copies only public examples and their build dependencies, never task or hidden-test folders.
func exampleWorkspace(t *testing.T, name string) string {
	t.Helper()
	root := t.TempDir()
	repo, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"checkout/platform", bPath} {
		copyTree(t, filepath.Join(repo, path), filepath.Join(root, path))
	}
	raw, err := os.ReadFile(filepath.Join(repo, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestWholeFunctionsPassChecksAndBPlusOnNineExamples(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	for _, name := range sortedKeys(exampleTable) {
		example := exampleTable[name]
		t.Run(example, func(t *testing.T) {
			root := exampleWorkspace(t, example)
			folders, err := Manifest(ctx, root, []string{bPath + "/features/" + example})
			if err != nil {
				t.Fatal(err)
			}
			folder := folders[0]
			path := filepath.Join(root, folder.Folder, "contracts.go")
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			original, err := textAnswer(string(raw), folder, folder.Slots, false)
			if err != nil {
				t.Fatal(err)
			}
			answer := Answer{Functions: original.Functions}
			if err := validate(FillSchema(folder.Slots), answer); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if output, err := Generate(ctx, root); err != nil {
				t.Fatalf("generate stubs: %v\n%s", err, output)
			}
			raw, err = os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			declared, err := splice(path, string(raw), folder, exampleTypeAnswer(t, example), true)
			if err != nil {
				t.Fatal(err)
			}
			candidate, err := splice(path, declared, folder, answer, false)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(candidate), 0o644); err != nil {
				t.Fatal(err)
			}
			findings, err := Check(ctx, root, folders)
			if err != nil {
				t.Fatal(err)
			}
			output, scriptErr := command(ctx, root, "bash", bPath+"/plus/scripts/check.sh")
			if (len(findings) == 0) != (scriptErr == nil) {
				t.Fatalf("driver=%+v; script=%v\n%s", findings, scriptErr, output)
			}
			if len(findings) > 0 {
				t.Fatalf("example does not pass: %+v\n%s", findings, output)
			}
			if example == "capture-payment" {
				path := filepath.Join(root, folders[0].Folder, "contracts.go")
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				broken := strings.Replace(string(raw), "return nil", "return (", 1)
				if err := os.WriteFile(path, []byte(broken), 0o644); err != nil {
					t.Fatal(err)
				}
				findings, err = Check(ctx, root, folders)
				if err != nil {
					t.Fatal(err)
				}
				_, scriptErr = command(ctx, root, "bash", bPath+"/plus/scripts/check.sh")
				if len(findings) == 0 || scriptErr == nil {
					t.Fatal("broken example accepted")
				}
			}
		})
	}
}

func TestStructuredFindingsKeepOwnerAndRule(t *testing.T) {
	folder := fixtureFolder()
	root := t.TempDir()
	path := folder.Folder + "/contracts.go"
	if err := os.MkdirAll(filepath.Dir(filepath.Join(root, path)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, path), []byte(sourceFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	got := positioned("contractcheck", root, path+":4: [B01] forbidden | FIX: remove", []Folder{folder})
	if len(got) != 1 || got[0].Owner != owner(folder, "Steps") || got[0].Code == nil || *got[0].Code != "B01" {
		t.Fatalf("%+v", got)
	}
	got = positioned("vet", root, "vet: "+path+":4:1: bad type", []Folder{folder})
	if len(got) != 1 || got[0].File == nil || *got[0].File != path || got[0].Owner != owner(folder, "Steps") {
		t.Fatalf("%+v", got)
	}
	got = generatorFindings(root, "features/demo (feature demo):\n  - Steps has the wrong signature.\n      Declare it as: func Steps() error\n  - Input.ID: bad tag", []Folder{folder})
	if len(got) != 2 || got[0].Owner != owner(folder, "Steps") || got[1].Owner != owner(folder, "") {
		t.Fatalf("%+v", got)
	}
	longer := folder
	longer.Folder += "-reader"
	got = generatorFindings(root, "features/demo-reader (feature demo-reader):\n  - Steps has the wrong signature.", []Folder{folder, longer})
	if len(got) != 1 || got[0].Folder != longer.Folder {
		t.Fatalf("folder prefix collision: %+v", got)
	}
	got = vetFindings(root, []byte(`# package
{"package":{"printf":[{"posn":"`+filepath.Join(root, path)+`:4:1","message":"bad format"}]}}`), []Folder{folder})
	if len(got) != 1 || got[0].Code == nil || *got[0].Code != "printf" || got[0].Owner != owner(folder, "Steps") {
		t.Fatalf("%+v", got)
	}
}

func TestTestFindingIgnoresElapsedTime(t *testing.T) {
	folder := fixtureFolder()
	makeOutput := func(timing string) []byte {
		var result bytes.Buffer
		for _, event := range []map[string]string{
			{"Action": "output", "Package": folder.Folder, "Output": "    example_test.go:5: wrong result\n"},
			{"Action": "output", "Package": folder.Folder, "Output": "--- FAIL: TestExample (" + timing + "s)\n"},
			{"Action": "output", "Package": folder.Folder, "Output": "FAIL\t" + folder.Folder + "\t" + timing + "s\n"},
			{"Action": "fail", "Package": folder.Folder},
		} {
			if err := json.NewEncoder(&result).Encode(event); err != nil {
				t.Fatal(err)
			}
		}
		return result.Bytes()
	}
	a := testFindings(".", makeOutput("0.10"), []Folder{folder})
	b := testFindings(".", makeOutput("0.20"), []Folder{folder})
	if len(a) != 1 || a[0].Owner != owner(folder, "") || !sameFinding(a, b) {
		t.Fatalf("%+v / %+v", a, b)
	}
}

func TestCommandDeadlineStopsChildren(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := command(ctx, t.TempDir(), "sh", "-c", "sleep 30 & wait")
	if err == nil || ctx.Err() == nil || time.Since(start) > 2*time.Second {
		t.Fatalf("deadline: %v after %v", err, time.Since(start))
	}
}
