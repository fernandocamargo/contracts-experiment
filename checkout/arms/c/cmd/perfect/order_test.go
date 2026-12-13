package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/c/driver"
	"github.com/fernandocamargo/contracts-experiment/checkout/tasks"
	"github.com/ollama/ollama/api"
)

func auditWithInterpreter(t *testing.T, task tasks.Task, folders []driver.Folder, order driver.Order) {
	t.Helper()
	if err := checkOrder(task.Text, folders, order); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(order)
	if err != nil {
		t.Fatal(err)
	}
	// An in-memory response exercises the interpreter's actual schema and quote audit.
	checker := driver.Model{MaxCalls: 1, Record: io.Discard}
	checker.Chat = func(_ context.Context, _ *api.ChatRequest, receive api.ChatResponseFunc) error {
		return receive(api.ChatResponse{Message: api.Message{Content: string(raw)}})
	}
	if _, err := checker.Interpret(context.Background(), task.Text, folders); err != nil {
		t.Fatal(err)
	}
	if checker.Calls != 1 {
		t.Fatalf("expected one local validation response, got %d", checker.Calls)
	}
}

func TestEveryFamilyOrder(t *testing.T) {
	families := map[string]int{}
	for _, task := range tasks.All() {
		t.Run(task.ID, func(t *testing.T) {
			folders, err := generatedManifest(context.Background(), task)
			if err != nil {
				t.Fatal(err)
			}
			order, empty, err := makeOrder(task, folders)
			if err != nil {
				t.Fatal(err)
			}
			auditWithInterpreter(t, task, folders, order)
			for _, folder := range folders {
				section := order.Folders[folder.Folder]
				missing := len(folder.Feature) == 0 || string(folder.Feature) == "null"
				if missing != (section.Outcome == "request") {
					t.Fatalf("%s: wrong outcome %s", folder.Folder, section.Outcome)
				}
				for _, slot := range folder.Slots {
					if len(section.Slots[slot.Name]) == 0 {
						reason := empty[folder.Folder][slot.Name]
						if reason == "" {
							t.Fatalf("%s/%s has no quote or explanation", folder.Folder, slot.Name)
						}
						t.Logf("%s/%s: %s", filepath.Base(folder.Folder), slot.Name, reason)
					}
				}
			}
			assertDataDestinations(t, task, order)
			families[task.Family]++
		})
	}
	if len(families) != 15 {
		t.Fatalf("tested %d families, want 15", len(families))
	}
}

func assertDataDestinations(t *testing.T, task tasks.Task, order driver.Order) {
	t.Helper()
	main := order.Folders[featuresPath+"/"+task.Name]
	has := func(section driver.Section, slot, quote string) {
		t.Helper()
		if !strings.Contains(strings.Join(section.Slots[slot], "\n"), quote) {
			t.Fatalf("%s lacks %q", slot, quote)
		}
	}
	switch task.Family {
	case "optimistic", "pessimistic", "backpressure":
		work := task.Feature["work"].(string)
		slot := strings.ToUpper(work[:1]) + work[1:]
		if len(main.Slots[slot]) == 0 {
			t.Fatalf("feature work %q did not choose %s", work, slot)
		}
	case "degradation":
		params := tasks.Decode[tasks.Degrade](task)
		steps := items(section(task.Text, "What it does"), numberedItem)
		optional := 1
		if params.Required != "" {
			optional++
			has(main, "Steps", steps[1])
		}
		has(main, "Optional", steps[optional])
		for _, quote := range main.Slots["Steps"] {
			if strings.Contains(quote, steps[optional]) {
				t.Fatal("optional service call was routed to Steps")
			}
		}
	case "views":
		params := tasks.Decode[tasks.Projected](task)
		read, exists := order.Folders[featuresPath+"/"+params.Read]
		if !exists {
			t.Fatalf("data's read folder %s is missing", params.Read)
		}
		has(main, "Order", params.Key)
		has(main, "Project", params.Entry)
		has(read, "Steps", `Answer 200 with {"entries": [...]}`)
		if _, exists := main.Slots["Steps"]; exists {
			t.Fatal("read work leaked into projection slots")
		}
	case "sagas":
		params := tasks.Decode[tasks.Flow](task)
		for _, step := range params.Steps {
			name := strings.ToUpper(step.Name[:1]) + step.Name[1:]
			has(main, "Step"+name, "**"+step.Name+"**")
			_, undo := main.Slots["Undo"+name]
			if undo != tasks.Undoes(step.Name) {
				t.Fatalf("wrong undo destination for %s", step.Name)
			}
			if undo && (len(main.Slots["Undo"+name]) == 0 || strings.Contains(main.Slots["Step"+name][0], "Its undo:")) {
				t.Fatalf("step and undo text were not separated for %s", step.Name)
			}
		}
	case "tracing":
		params := tasks.Decode[tasks.Trace](task)
		if params.Variant == "quote" && !strings.Contains(strings.Join(main.Declarations, "\n"), `"total": <price plus tax>`) {
			t.Fatal("quote output shape is missing from declarations")
		}
	}
}

func TestCommandAndTaskTextLookup(t *testing.T) {
	task, _ := tasks.Find("idempotency-1")
	var byID, byText bytes.Buffer
	if err := execute(context.Background(), []string{task.ID}, &byID); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "task.md")
	if err := os.WriteFile(path, []byte(task.Text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := execute(context.Background(), []string{"-task", path}, &byText); err != nil {
		t.Fatal(err)
	}
	if byID.String() != byText.String() {
		t.Fatal("task path and identifier produced different orders")
	}
	for _, args := range [][]string{nil, {"unknown-1"}, {task.ID, featuresPath + "/another-folder"}, {task.ID, taskPaths(task)[0], taskPaths(task)[0]}} {
		if err := execute(context.Background(), args, io.Discard); err == nil {
			t.Fatalf("accepted invalid arguments: %v", args)
		}
	}
	if err := os.WriteFile(path, []byte(task.Text+"changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := execute(context.Background(), []string{"-task", path}, io.Discard); err == nil {
		t.Fatal("accepted task text that differs from the generator")
	}
}

func TestMissingFeatureAlwaysRequestsAndInvalidOrdersFail(t *testing.T) {
	task, _ := tasks.Find("idempotency-1")
	folders, err := generatedManifest(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	folders[0].Feature, folders[0].Slots = nil, nil
	order, _, err := makeOrder(task, folders)
	if err != nil {
		t.Fatal(err)
	}
	auditWithInterpreter(t, task, folders, order)
	section := order.Folders[folders[0].Folder]
	if section.Outcome != "request" || len(section.Need) == 0 {
		t.Fatal("missing feature did not produce a request")
	}
	section.Need = []string{"This sentence is not in the task."}
	order.Folders[folders[0].Folder] = section
	if err := checkOrder(task.Text, folders, order); err == nil {
		t.Fatal("accepted a fabricated quote")
	}
	order.Folders[folders[0].Folder] = driver.Section{Outcome: "ready", Slots: map[string][]string{}}
	if err := checkOrder(task.Text, folders, order); err == nil {
		t.Fatal("accepted ready without a feature")
	}
}

func TestRoutingFollowsDataDespiteDifferentCallWords(t *testing.T) {
	task, _ := tasks.Find("degradation-3")
	folders, err := generatedManifest(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	task.Text = strings.ReplaceAll(task.Text, "Catalogue.Price", "Required.Lookup")
	task.Text = strings.ReplaceAll(task.Text, "Catalogue.Recommendations", "Extra.Suggest")
	order, _, err := makeOrder(task, folders)
	if err != nil {
		t.Fatal(err)
	}
	auditWithInterpreter(t, task, folders, order)
	assertDataDestinations(t, task, order)
	section := order.Folders[featuresPath+"/"+task.Name]
	for slot, want := range map[string]string{"Steps": "Required.Lookup", "Optional": "Extra.Suggest"} {
		if !strings.Contains(strings.Join(section.Slots[slot], "\n"), want) {
			t.Fatalf("%s did not retain the data's assignment", slot)
		}
	}
}

func TestWorkspaceFeaturePresence(t *testing.T) {
	repo, err := repository()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	build := filepath.Join(root, "checkout/arms/b")
	if err := os.MkdirAll(build, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(repo, "checkout/arms/b/cmd"), filepath.Join(build, "cmd")); err != nil {
		t.Fatal(err)
	}
	module, err := os.ReadFile(filepath.Join(repo, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), module, 0o644); err != nil {
		t.Fatal(err)
	}
	task, _ := tasks.Find("idempotency-1")
	path := taskPaths(task)[0]
	if err := os.MkdirAll(filepath.Join(root, path), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, present := range []bool{false, true} {
		if present {
			raw, err := json.Marshal(task.Feature)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, path, "feature.json"), raw, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		var out bytes.Buffer
		if err := execute(context.Background(), []string{"-root", root, task.ID, path}, &out); err != nil {
			t.Fatal(err)
		}
		var order driver.Order
		if err := json.Unmarshal(out.Bytes(), &order); err != nil {
			t.Fatal(err)
		}
		if (order.Folders[path].Outcome == "ready") != present {
			t.Fatalf("feature present=%t: %s", present, out.String())
		}
		folders, err := driver.Manifest(context.Background(), root, []string{path})
		if err != nil {
			t.Fatal(err)
		}
		auditWithInterpreter(t, task, folders, order)
	}
}
