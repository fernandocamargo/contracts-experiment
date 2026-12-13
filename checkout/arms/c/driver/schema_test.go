package driver

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixtureFolder() Folder {
	return Folder{Folder: bPath + "/features/demo", Kind: "http", Feature: json.RawMessage(`{"route":"GET /demo"}`), Types: []Type{{Name: "Input"}, {Name: "Output"}},
		Slots: []Slot{{Name: "Steps", Signature: "func Steps() error"}, {Name: "Transient", Signature: "func Transient(err error) bool", Optional: true}}, Groups: [][]string{{"Steps"}, {"Transient"}}}
}

func TestOrderClosesEveryDestinationAndChecksQuotes(t *testing.T) {
	folder := fixtureFolder()
	request := Folder{Folder: bPath + "/features/missing"}
	doc := OrderSchema([]Folder{folder, request})
	value := map[string]any{"version": 1, "folders": map[string]any{
		folder.Folder:  map[string]any{"outcome": "ready", "declarations": []any{"shape"}, "slots": map[string]any{"Steps": []any{"work"}, "Transient": []any{}}},
		request.Folder: map[string]any{"outcome": "request", "need": []any{"shape"}, "why": "", "decision": "", "signature": "", "guarantees": ""},
	}}
	if err := validate(doc, value); err != nil {
		t.Fatal(err)
	}
	ready := value["folders"].(map[string]any)[folder.Folder].(map[string]any)
	ready["slots"].(map[string]any)["Invented"] = []any{}
	if validate(doc, value) == nil {
		t.Fatal("invented slot accepted")
	}
	delete(ready["slots"].(map[string]any), "Invented")
	delete(ready["slots"].(map[string]any), "Transient")
	if validate(doc, value) == nil {
		t.Fatal("missing optional destination accepted")
	}
	ready["slots"].(map[string]any)["Transient"] = []any{}
	ready["outcome"] = "request"
	if validate(doc, value) == nil {
		t.Fatal("wrong outcome accepted")
	}
	order := Order{Folders: map[string]Section{"demo": {Declarations: []string{"shape"}, Slots: map[string][]string{"Steps": {"work"}}}}, Unassigned: []string{"invented"}}
	auditOrder("shape and work remain", &order)
	if len(order.Dropped) != 0 {
		t.Fatalf("dropped: %q", order.Dropped)
	}
	if strings.Join(order.Unassigned, "") != " and  remain" {
		t.Fatalf("unassigned: %q", order.Unassigned)
	}
	// A quote absent from the task is dropped and listed; the quotes beside it stay (#1520).
	order = Order{Folders: map[string]Section{"demo": {Declarations: []string{"paraphrase", "shape"}, Slots: map[string][]string{"Steps": {"func Steps() error", "work"}}}}}
	auditOrder("shape and work remain", &order)
	if strings.Join(order.Dropped, "|") != "paraphrase|func Steps() error" {
		t.Fatalf("dropped: %q", order.Dropped)
	}
	if section := order.Folders["demo"]; strings.Join(section.Declarations, "|") != "shape" || strings.Join(section.Slots["Steps"], "|") != "work" {
		t.Fatalf("kept: %+v", section)
	}
	if strings.Join(order.Unassigned, "") != " and  remain" {
		t.Fatalf("unassigned: %q", order.Unassigned)
	}
}

func TestFillClosesGroupAndOnlyOptionalSlotAllowsNull(t *testing.T) {
	folder := fixtureFolder()
	doc := FillSchema(folder.Slots)
	value := map[string]any{"helpers": "", "functions": map[string]any{"Steps": "func Steps() error { return nil }", "Transient": nil}}
	if err := validate(doc, value); err != nil {
		t.Fatal(err)
	}
	value["functions"].(map[string]any)["Steps"] = nil
	if validate(doc, value) == nil {
		t.Fatal("null required function accepted")
	}
	value["functions"].(map[string]any)["Steps"] = "func Steps() error { return nil }"
	value["functions"].(map[string]any)["Other"] = ""
	if validate(doc, value) == nil {
		t.Fatal("extra function accepted")
	}
	delete(value["functions"].(map[string]any), "Other")
	delete(value["functions"].(map[string]any), "Transient")
	if validate(doc, value) == nil {
		t.Fatal("missing optional function key accepted")
	}
	value["functions"].(map[string]any)["Transient"] = nil
	value["bodies"] = value["functions"]
	if validate(doc, value) == nil {
		t.Fatal("old bodies field accepted")
	}
}

func TestDeclarationsCloseTypesAndRequireExactlyOneShape(t *testing.T) {
	doc := DeclarationsSchema(fixtureFolder().Types)
	for _, test := range []struct {
		name, answer string
		valid        bool
	}{
		{"structs", `{"types":{"Input":{"fields":[]},"Output":{"fields":[]}},"helpers":""}`, true},
		{"named", `{"types":{"Input":{"underlying":"[]string"},"Output":{"fields":[]}},"helpers":""}`, true},
		{"missing type", `{"types":{"Input":{"fields":[]}},"helpers":""}`, false},
		{"invented type", `{"types":{"Input":{"fields":[]},"Output":{"fields":[]},"Extra":{"fields":[]}},"helpers":""}`, false},
		{"both shapes", `{"types":{"Input":{"fields":[],"underlying":"string"},"Output":{"fields":[]}},"helpers":""}`, false},
		{"neither shape", `{"types":{"Input":{},"Output":{"fields":[]}},"helpers":""}`, false},
		{"missing helpers", `{"types":{"Input":{"fields":[]},"Output":{"fields":[]}}}`, false},
		{"old field", `{"types":{"Input":{"fields":[]},"Output":{"fields":[]}},"helpers":"","declarations":""}`, false},
		{"missing tags", `{"types":{"Input":{"fields":[{"name":"ID","type":"string"}]},"Output":{"fields":[]}},"helpers":""}`, false},
		{"tag value", `{"types":{"Input":{"fields":[{"name":"ID","type":"string","tags":{"json":1}}]},"Output":{"fields":[]}},"helpers":""}`, false},
		{"extra field key", `{"types":{"Input":{"fields":[{"name":"ID","type":"string","tags":{},"other":1}]},"Output":{"fields":[]}},"helpers":""}`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			var answer any
			if err := json.Unmarshal([]byte(test.answer), &answer); err != nil {
				t.Fatal(err)
			}
			if err := validate(doc, answer); (err == nil) != test.valid {
				t.Fatalf("valid=%v: %v", test.valid, err)
			}
		})
	}
}

func TestReferenceTableIsWordForWord(t *testing.T) {
	original, err := os.ReadFile("../../b/REFERENCE.md")
	if err != nil {
		t.Fatal(err)
	}
	copy, err := knowledge.ReadFile("data/REFERENCE.md")
	if err != nil {
		t.Fatal(err)
	}
	if string(original) != string(copy) {
		t.Fatal("embedded reference differs")
	}
	lines := strings.SplitAfter(string(copy), "\n")
	for name, span := range referenceTable {
		text := strings.Join(lines[span[0]-1:span[1]], "")
		if text == "" || !strings.Contains(string(original), text) {
			t.Fatalf("%s is not a verbatim reference section", name)
		}
		if !strings.HasPrefix(text, "##") {
			t.Fatalf("%s starts outside a section", name)
		}
	}
}

func TestExampleTableIsWordForWord(t *testing.T) {
	if len(exampleTable) != 9 {
		t.Fatal("missing example mapping")
	}
	for _, name := range exampleTable {
		for _, file := range []string{"feature.json", "contracts.go"} {
			original, err := os.ReadFile(filepath.Join("../../b/features", name, file))
			if err != nil {
				t.Fatal(err)
			}
			asset := file
			if file == "contracts.go" {
				asset += ".txt"
			}
			copy, err := knowledge.ReadFile("data/" + name + "/" + asset)
			if err != nil {
				t.Fatal(err)
			}
			if string(original) != string(copy) {
				t.Fatalf("%s/%s differs", name, file)
			}
		}
	}
}
