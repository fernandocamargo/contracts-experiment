package main

import (
	"os"
	"strings"
	"testing"
)

// Every contract the build can ask for is in REFERENCE.md, with the exact signature the build checks, and every
// type the build names is described there. A change to the vocabulary fails here until the reference follows.
func TestTheReferenceHoldsEveryContractWithItsSignature(test *testing.T) {
	raw, err := os.ReadFile("../../REFERENCE.md")
	if err != nil {
		test.Fatal(err)
	}
	reference := string(raw)
	features := []*Feature{
		{Kind: "http", Work: "steps"},
		{Kind: "http", Work: "steps", Resource: &Resource{Table: "t", Param: "id"}, Idempotent: true},
		{Kind: "http", Work: "steps", Optional: true},
		{Kind: "http", Work: "steps", Optional: true, Resource: &Resource{Table: "t", Param: "id"}},
		{Kind: "http", Work: "apply", Resource: &Resource{Table: "t", Param: "id"}},
		{Kind: "http", Work: "claim", Resource: &Resource{Table: "t", Param: "id"}},
		{Kind: "http", Work: "process"},
		{Kind: "saga", Steps: []SagaStep{{Name: "reserve", Undo: true}}},
		{Kind: "consumer"},
		{Kind: "projection"},
	}
	seen := map[string]bool{}
	for _, feature := range features {
		kinds, contracts := feature.contracts()
		for _, each := range contracts {
			signature := each.signature()
			if seen[signature] {
				continue
			}
			seen[signature] = true
			if !strings.Contains(reference, signature) {
				test.Errorf("REFERENCE.md lacks the signature: %s", signature)
			}
		}
		for _, each := range kinds {
			if !strings.Contains(reference, "| `"+each.name+"` |") {
				test.Errorf("REFERENCE.md does not describe the type %s", each.name)
			}
		}
	}
	for _, field := range []string{"route", "roles", "status", "resource", "work", "idempotent", "optional", "allowance", "capacity", "calls", "deadline", "topic", "attempts", "view"} {
		if !strings.Contains(reference, `"`+field+`"`) {
			test.Errorf("REFERENCE.md does not show the feature.json field %q", field)
		}
	}
}
