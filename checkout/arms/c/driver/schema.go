package driver

import (
	"embed"
	"encoding/json"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

//go:embed schemas/*.json
var schemas embed.FS

type Type struct {
	Name    string `json:"name"`
	Comment string `json:"comment"`
}

type Slot struct {
	Name      string `json:"name"`
	Signature string `json:"signature"`
	Comment   string `json:"comment"`
	Optional  bool   `json:"optional"`
}

type Folder struct {
	Folder  string          `json:"folder"`
	Kind    string          `json:"kind"`
	Feature json.RawMessage `json:"feature"`
	Types   []Type          `json:"types"`
	Slots   []Slot          `json:"slots"`
	Groups  [][]string      `json:"groups"`
}

type Section struct {
	Outcome      string              `json:"outcome"`
	Declarations []string            `json:"declarations,omitempty"`
	Slots        map[string][]string `json:"slots,omitempty"`
	Need         []string            `json:"need,omitempty"`
	Why          string              `json:"why,omitempty"`
	Decision     string              `json:"decision,omitempty"`
	Signature    string              `json:"signature,omitempty"`
	Guarantees   string              `json:"guarantees,omitempty"`
}

func (s Section) MarshalJSON() ([]byte, error) {
	if s.Outcome == "request" {
		need := s.Need
		if need == nil {
			need = []string{}
		}
		return json.Marshal(map[string]any{"outcome": s.Outcome, "need": need, "why": s.Why, "decision": s.Decision, "signature": s.Signature, "guarantees": s.Guarantees})
	}
	quotes := s.Declarations
	if quotes == nil {
		quotes = []string{}
	}
	slots := s.Slots
	if slots == nil {
		slots = map[string][]string{}
	}
	return json.Marshal(map[string]any{"outcome": s.Outcome, "declarations": quotes, "slots": slots})
}

type Order struct {
	Version    int                `json:"version"`
	Folders    map[string]Section `json:"folders"`
	Unassigned []string           `json:"unassigned,omitempty"`
	// Dropped lists the quotes absent from the task. The driver dropped them from the order and counts them.
	Dropped []string `json:"dropped,omitempty"`
}

type Answer struct {
	Types     map[string]TypeDefinition `json:"types,omitempty"`
	Helpers   string                    `json:"helpers"`
	Functions map[string]*string        `json:"functions,omitempty"`

	goDeclarations *string
}

type TypeDefinition struct {
	Fields     *[]TypeField `json:"fields,omitempty"`
	Underlying *string      `json:"underlying,omitempty"`
}

type TypeField struct {
	Name string            `json:"name"`
	Type string            `json:"type"`
	Tags map[string]string `json:"tags"`
}

func schema(name string) map[string]any {
	raw, err := schemas.ReadFile("schemas/" + name + ".schema.json")
	if err != nil {
		panic(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		panic(err)
	}
	return doc
}

func closed(properties map[string]any, required []string) map[string]any {
	return map[string]any{"type": "object", "additionalProperties": false, "properties": properties, "required": required}
}

func OrderSchema(folders []Folder) map[string]any {
	doc := schema("order")
	defs := doc["$defs"].(map[string]any)
	props, names := map[string]any{}, []string{}
	for _, folder := range folders {
		names = append(names, folder.Folder)
		if len(folder.Feature) == 0 || string(folder.Feature) == "null" {
			props[folder.Folder] = map[string]any{"$ref": "#/$defs/request"}
			continue
		}
		// Each folder gets a separate ready schema; optional contracts still need quotes.
		raw, _ := json.Marshal(defs["ready"])
		var ready map[string]any
		_ = json.Unmarshal(raw, &ready)
		slots, required := map[string]any{}, []string{}
		for _, slot := range folder.Slots {
			slots[slot.Name] = map[string]any{"$ref": "#/$defs/quotes"}
			required = append(required, slot.Name)
		}
		ready["properties"].(map[string]any)["slots"] = closed(slots, required)
		props[folder.Folder] = ready
	}
	doc["properties"].(map[string]any)["folders"] = closed(props, names)
	return doc
}

func FillSchema(slots []Slot) map[string]any {
	doc := schema("fill")
	props, required := map[string]any{}, []string{}
	for _, slot := range slots {
		var typ any = "string"
		if slot.Optional {
			typ = []string{"string", "null"}
		}
		props[slot.Name] = map[string]any{"type": typ}
		required = append(required, slot.Name)
	}
	doc["properties"].(map[string]any)["functions"] = closed(props, required)
	return doc
}

func DeclarationsSchema(types []Type) map[string]any {
	doc := schema("declarations")
	props, required := map[string]any{}, []string{}
	for _, typ := range types {
		props[typ.Name] = map[string]any{"$ref": "#/$defs/type"}
		required = append(required, typ.Name)
	}
	doc["properties"].(map[string]any)["types"] = closed(props, required)
	return doc
}

func validate(doc map[string]any, value any) error {
	// The validator accepts JSON's native values, including []any rather than []string.
	raw, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	var normalized any
	if err := json.Unmarshal(raw, &normalized); err != nil {
		return err
	}
	raw, err = json.Marshal(value)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("answer.json", normalized); err != nil {
		return err
	}
	s, err := c.Compile("answer.json")
	if err != nil {
		return err
	}
	return s.Validate(value)
}

// auditOrder drops each quote that is absent from the task, lists it in order.Dropped, and keeps the rest of the order (#1520).
func auditOrder(task string, order *Order) {
	covered := make([]bool, len(task))
	cover := func(quotes []string) []string {
		kept := []string{}
		for _, quote := range quotes {
			if quote == "" || !strings.Contains(task, quote) {
				order.Dropped = append(order.Dropped, quote)
				continue
			}
			kept = append(kept, quote)
			for offset := 0; offset < len(task); {
				i := strings.Index(task[offset:], quote)
				if i < 0 {
					break
				}
				i += offset
				for n := i; n < i+len(quote); n++ {
					covered[n] = true
				}
				offset = i + 1
			}
		}
		return kept
	}
	for _, name := range sortedKeys(order.Folders) {
		section := order.Folders[name]
		section.Declarations = cover(section.Declarations)
		section.Need = cover(section.Need)
		if section.Slots != nil {
			slots := map[string][]string{}
			for _, slot := range sortedKeys(section.Slots) {
				slots[slot] = cover(section.Slots[slot])
			}
			section.Slots = slots
		}
		order.Folders[name] = section
	}
	order.Unassigned = []string{}
	for i := 0; i < len(task); {
		if covered[i] {
			i++
			continue
		}
		start := i
		for i < len(task) && !covered[i] {
			i++
		}
		order.Unassigned = append(order.Unassigned, task[start:i])
	}
}

func NullOrder(task string, folders []Folder) Order {
	order := Order{Version: 1, Folders: map[string]Section{}}
	for _, folder := range folders {
		section := Section{Outcome: "ready", Declarations: []string{task}, Slots: map[string][]string{}}
		for _, slot := range folder.Slots {
			section.Slots[slot.Name] = []string{task}
		}
		if len(folder.Feature) == 0 || string(folder.Feature) == "null" {
			section = Section{Outcome: "request", Need: []string{task}}
		}
		order.Folders[folder.Folder] = section
	}
	return order
}
