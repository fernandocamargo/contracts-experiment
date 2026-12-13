package driver

import (
	"embed"
	"encoding/json"
	"strings"
)

//go:embed data skills
var knowledge embed.FS

// Inclusive line ranges in the frozen reference, shared by every stage.
var referenceTable = map[string][2]int{
	"common":   {15, 152},
	"Validate": {204, 227}, "Authorize": {228, 252}, "Same": {253, 272},
	"Steps": {273, 308}, "Apply": {309, 332}, "Claim": {333, 361},
	"Process": {362, 386}, "Optional": {387, 413}, "Transient": {414, 433},
	"saga": {478, 534}, "consumer": {566, 601}, "projection": {620, 651},
}

var exampleTable = map[string]string{
	"saga": "place-order", "consumer": "payment-events", "projection": "customer-orders",
	"apply": "change-address", "claim": "hold-seats", "process": "import-catalogue",
	"optional": "show-product", "view": "list-customer-orders", "steps": "capture-payment",
}

func skill(folder Folder) string {
	name := map[string]string{
		"http": "http-features", "saga": "sagas", "consumer": "consumers", "projection": "projections",
	}[folder.Kind]
	if name == "" {
		return ""
	}
	raw, _ := knowledge.ReadFile("skills/" + name + "/SKILL.md")
	return string(raw)
}

func reference(folder Folder, slots []Slot) string {
	raw, _ := knowledge.ReadFile("data/REFERENCE.md")
	lines := strings.SplitAfter(string(raw), "\n")
	keys := []string{"common"}
	if folder.Kind != "http" {
		keys = append(keys, folder.Kind)
	} else {
		for _, slot := range slots {
			keys = append(keys, slot.Name)
		}
	}
	var parts []string
	for _, key := range keys {
		span, ok := referenceTable[key]
		if ok {
			parts = append(parts, strings.Join(lines[span[0]-1:span[1]], ""))
		}
	}
	return strings.Join(parts, "\n")
}

type Example struct {
	Feature   json.RawMessage `json:"feature"`
	Contracts string          `json:"contracts"`
}

func example(folder Folder) Example {
	key := folder.Kind
	if key == "http" {
		var feature struct {
			Work     string `json:"work"`
			Optional bool   `json:"optional"`
			Resource *struct {
				View string `json:"view"`
			} `json:"resource"`
		}
		_ = json.Unmarshal(folder.Feature, &feature)
		switch {
		case feature.Resource != nil && feature.Resource.View != "":
			key = "view"
		case feature.Optional:
			key = "optional"
		case feature.Work != "":
			key = feature.Work
		default:
			key = "steps"
		}
	}
	name := exampleTable[key]
	raw, _ := knowledge.ReadFile("data/" + name + "/feature.json")
	source, _ := knowledge.ReadFile("data/" + name + "/contracts.go.txt")
	return Example{raw, string(source)}
}
