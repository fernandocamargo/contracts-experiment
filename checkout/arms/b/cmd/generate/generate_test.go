package main

import (
	"bytes"
	"go/format"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// feature writes one feature folder: feature.json and, when given, contracts.go.
func feature(test *testing.T, root string, name string, spec string, contracts string) {
	test.Helper()
	dir := filepath.Join(root, "features", name)
	if err := os.MkdirAll(filepath.Clean(dir), 0o750); err != nil {
		test.Fatal(err)
	}
	if err := os.WriteFile(filepath.Clean(filepath.Join(dir, "feature.json")), []byte(spec), 0o600); err != nil {
		test.Fatal(err)
	}
	if contracts != "" {
		if err := os.WriteFile(filepath.Clean(filepath.Join(dir, "contracts.go")), []byte(contracts), 0o600); err != nil {
			test.Fatal(err)
		}
	}
}

func run(test *testing.T, root string) error {
	test.Helper()
	// The service needs a go.mod above it to name the features' packages.
	if err := os.WriteFile(filepath.Clean(filepath.Join(root, "go.mod")), []byte("module example.com/checkout\n"), 0o600); err != nil {
		test.Fatal(err)
	}
	return generate(filepath.Join(root, "features"), filepath.Join(root, "service"))
}

func expect(test *testing.T, err error, wants ...string) {
	test.Helper()
	if err == nil {
		test.Fatal("the build passed")
	}
	for _, want := range wants {
		if !strings.Contains(err.Error(), want) {
			test.Errorf("the message lacks %q:\n%s", want, err)
		}
	}
}

const head = "package pay\n\nimport (\n\t\"context\"\n\n\t\"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory\"\n\t\"github.com/fernandocamargo/contracts-experiment/checkout/platform\"\n)\n\n"

const good = head + `type Input struct {
	ID string ` + "`json:\"-\" path:\"id\"`" + `
}
type Output struct{}
type Resource struct{}

func Validate(input Input) error { return nil }
func Authorize(caller platform.Identity, resource Resource, input Input) error { return nil }
func Steps(ctx context.Context, env factory.Env, resource Resource, input Input) (Output, error) { return Output{}, nil }
`

const spec = `{"route": "GET /payments/{id}", "resource": {"table": "payments", "param": "id"}}`

func TestAGoodFeatureIsWired(test *testing.T) {
	root := test.TempDir()
	feature(test, root, "show-payment", spec, good)
	if err := run(test, root); err != nil {
		test.Fatal(err)
	}
	wired, wiringError := os.ReadFile(filepath.Clean(filepath.Join(root, "features", "show-payment", "zz_generated.go")))
	if wiringError != nil {
		test.Fatal(wiringError)
	}
	for _, want := range []string{"DO NOT EDIT", `Resource: &factory.Source{Table: "payments", Param: "id"}`, `input.ID = factory.Text(request, "id", "")`, "Steps:     Steps"} {
		if !strings.Contains(string(wired), want) {
			test.Errorf("the wiring lacks %q:\n%s", want, wired)
		}
	}
	service, serviceError := os.ReadFile(filepath.Clean(filepath.Join(root, "service", "zz_generated.go")))
	if serviceError != nil {
		test.Fatal(serviceError)
	}
	if !strings.Contains(string(service), `pay "example.com/checkout/features/show-payment"`) || !strings.Contains(string(service), "pay.Mount") {
		test.Errorf("the service:\n%s", service)
	}
}

func TestAMissingContractNamesItsDecisionAndItsSignature(test *testing.T) {
	root := test.TempDir()
	feature(test, root, "show-payment", spec, strings.Replace(good, "func Validate(input Input) error { return nil }\n", "", 1))
	expect(test, run(test, root), "Validate is missing", "the first wrong argument", "Declare it as: func Validate(input Input) error")
}

func TestAWrongSignatureNamesTheRightOne(test *testing.T) {
	root := test.TempDir()
	feature(test, root, "show-payment", spec, strings.Replace(good,
		"func Authorize(caller platform.Identity, resource Resource, input Input) error", "func Authorize(caller platform.Identity, input Input) error", 1))
	expect(test, run(test, root), "Authorize has the wrong signature", "func Authorize(caller platform.Identity, resource Resource, input Input) error")
}

func TestAMissingTypeAndABadParameterAreNamed(test *testing.T) {
	root := test.TempDir()
	contracts := strings.Replace(good, "type Resource struct{}\n", "", 1)
	contracts = strings.Replace(contracts, `path:\"id\"`, `path:\"payment\"`, 1)
	contracts = strings.Replace(contracts, "`json:\"-\" path:\"id\"`", "`json:\"-\" path:\"payment\"`", 1)
	feature(test, root, "show-payment", spec, contracts)
	expect(test, run(test, root), "type Resource is missing", `Input.ID: "payment" is not a parameter of the route`)
}

func TestEveryMistakeInFeatureJSONIsListedAtOnce(test *testing.T) {
	root := test.TempDir()
	feature(test, root, "bad-one", `{"route": "FETCH /x", "work": "apply", "calls": {"bank": {"base": "soon"}}, "topic": "t"}`, "")
	expect(test, run(test, root), "route must be a method and a path", `work "apply" changes a resource`, `calls names "bank"`, `"soon" is not a duration`, "topic, view and attempts are for consumers")
	root = test.TempDir()
	feature(test, root, "bad-two", `{"route": "GET /x", "colour": "red"}`, "")
	expect(test, run(test, root), `unknown field "colour"`)
	root = test.TempDir()
	feature(test, root, "bad-saga", `{"kind": "saga", "route": "POST /o", "steps": [{"name": "pay", "after": ["ship"], "calls": "provider"}]}`, "")
	expect(test, run(test, root), "a saga needs a deadline", `step "pay" comes after "ship", which is not a step`)
}

func TestTwoFeaturesCannotShareARouteOrATopic(test *testing.T) {
	root := test.TempDir()
	feature(test, root, "one", spec, good)
	feature(test, root, "two", spec, strings.Replace(good, "package pay", "package two", 1))
	expect(test, run(test, root), "one already answers GET /payments/{id}")
	root = test.TempDir()
	feature(test, root, "one", `{"kind": "consumer", "topic": "t"}`, "")
	feature(test, root, "two", `{"kind": "consumer", "topic": "t"}`, "")
	expect(test, run(test, root), "one already consumes t")
}

func TestANewFeatureGetsAStubOfEveryContract(test *testing.T) {
	root := test.TempDir()
	feature(test, root, "place-order", `{"kind": "saga", "route": "POST /orders", "deadline": "5s", "steps": [{"name": "authorize", "calls": "provider", "undo": true}]}`, "")
	if err := run(test, root); err != nil {
		test.Fatal(err)
	}
	stub, readError := os.ReadFile(filepath.Clean(filepath.Join(root, "features", "place-order", "contracts.go")))
	if readError != nil {
		test.Fatal(readError)
	}
	for _, want := range []string{"package placeorder", "type State struct{}", "func Authorize(caller platform.Identity, input Input) error",
		"func StepAuthorize(ctx context.Context, services factory.Services, key string, state *State) error",
		"func UndoAuthorize(ctx context.Context, services factory.Services, key string, state State) error", "func Finish("} {
		if !strings.Contains(string(stub), want) {
			test.Errorf("the stub lacks %q", want)
		}
	}
	if strings.Contains(string(stub), "func Transient") {
		test.Error("the stub holds an optional contract")
	}
	manifest, err := slotsManifest([]string{filepath.Join(root, "features")})
	if err != nil {
		test.Fatal(err)
	}
	for _, slot := range manifest[0].Slots {
		if slot.Optional {
			continue
		}
		function, err := format.Source([]byte("package x\n" + slot.Signature + " {\n" + slot.Stub + "\n}\n"))
		if err != nil {
			test.Fatal(err)
		}
		if !bytes.Contains(stub, bytes.TrimPrefix(function, []byte("package x\n\n"))) {
			test.Errorf("generated %s differs from its manifest body", slot.Name)
		}
	}
}

func TestATypeNamedLikeAContractIsNamed(test *testing.T) {
	root := test.TempDir()
	feature(test, root, "show-payment", spec, good+"\ntype Steps struct{}\n")
	expect(test, run(test, root), "type Steps has the name of the contract Steps")
}
