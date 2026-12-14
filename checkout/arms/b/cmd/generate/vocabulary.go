package main

import (
	"fmt"
	"strings"
)

// The vocabulary: every contract the build can ask for. One table feeds the checks, the stubs and the reference.

type param struct {
	name string
	typ  string
}

type contract struct {
	name     string
	params   []param
	results  []string
	required bool
	doc      string // the decision, for the stub and the error messages
	stub     string // the body of the stub
}

// signature is how the contract must be declared.
func (contract contract) signature() string {
	var text strings.Builder
	text.WriteString("func " + contract.name + "(")
	for index, each := range contract.params {
		if index > 0 {
			text.WriteString(", ")
		}
		text.WriteString(each.name + " " + each.typ)
	}
	text.WriteByte(')')
	switch len(contract.results) {
	case 0:
	case 1:
		text.WriteString(" " + contract.results[0])
	default:
		text.WriteString(" (" + strings.Join(contract.results, ", ") + ")")
	}
	return text.String()
}

// kind is a type the contracts declare.
type kind struct {
	name string
	doc  string
}

func p(name string, typ string) param { return param{name, typ} }

var (
	ctxParam      = p("ctx", "context.Context")
	envParam      = p("env", "factory.Env")
	servicesParam = p("services", "factory.Services")
	callerParam   = p("caller", "platform.Identity")
	inputParam    = p("input", "Input")
	resourceParam = p("resource", "Resource")
)

const undecided = `return errors.New("not decided yet")`

func transient() contract {
	return contract{name: "Transient", params: []param{p("err", "error")}, results: []string{"bool"},
		doc:  "Transient decides which failures of another service may be retried. Without it, only platform.ErrUnavailable and platform.ErrTimeout are.",
		stub: "return errors.Is(err, platform.ErrUnavailable) || errors.Is(err, platform.ErrTimeout)"}
}

func poison() contract {
	return contract{name: "Poison", params: []param{p("err", "error")}, results: []string{"bool"},
		doc:  "Poison decides which failures will never succeed, so the message goes to the dead letter queue at once. Without it: malformed messages, invalid fields, refusals and 4xx errors.",
		stub: "return errors.Is(err, platform.ErrRejected)"}
}

// contracts returns the types and the contracts a feature needs.
func (feature *Feature) contracts() ([]kind, []contract) {
	switch feature.Kind {
	case "consumer":
		return []kind{{"Event", "Event is the body of one message."}}, []contract{
			{name: "Identify", params: []param{p("event", "Event")}, results: []string{"string"}, required: true,
				doc: "Identify returns the id that recognises a message delivered again, so each message is handled once.", stub: `return ""`},
			{name: "Handle", params: []param{ctxParam, envParam, p("event", "Event")}, results: []string{"error"}, required: true,
				doc: "Handle makes the change one message asks for, inside the transaction of the message's tenant. The message is acknowledged when the change commits.", stub: undecided},
			poison(), transient(),
		}
	case "projection":
		return []kind{{"Event", "Event is the body of one message."}, {"View", "View is the read model of one key."}}, []contract{
			{name: "Order", params: []param{p("event", "Event")}, results: []string{"string", "int64"}, required: true,
				doc: "Order returns the key of the view the event changes, and the event's sequence for that key, from 1.", stub: `return "", 0`},
			{name: "Project", params: []param{p("view", "View"), p("event", "Event")}, results: []string{"View", "error"}, required: true,
				doc: "Project returns the view after one event. The build applies each event once, in order of its sequence.", stub: "return view, nil"},
			poison(),
		}
	case "saga":
		kinds := []kind{{"Input", "Input is the request: its JSON body, and its path and query parameters (tags path:\"name\" and query:\"name\")."},
			{"State", "State is what the saga's steps know and remember. It is stored after each step."}, {"Output", "Output is the answer."}}
		list := []contract{
			{name: "Validate", params: []param{inputParam}, results: []string{"error"}, required: true,
				doc: "Validate returns a platform.FieldError for the first wrong argument. The build answers 400.", stub: "return nil"},
			{name: "Authorize", params: []param{callerParam, inputParam}, results: []string{"error"}, required: true,
				doc: "Authorize returns factory.Forbidden when the caller may not do this. The build answers 403.", stub: "return nil"},
			{name: "Same", params: []param{inputParam}, results: []string{"any"}, required: true,
				doc: "Same returns what makes two requests the same operation. A repeat with the same Idempotency-Key gets the first answer; a different request with that key gets 422.", stub: "return input"},
			{name: "Begin", params: []param{callerParam, inputParam}, results: []string{"State"}, required: true,
				doc: "Begin returns the saga's first state.", stub: "return State{}"},
		}
		for _, step := range feature.Steps {
			name := "Step" + pascal(step.Name)
			list = append(list, contract{name: name, params: []param{ctxParam, servicesParam, p("key", "string"), p("state", "*State")}, results: []string{"error"}, required: true,
				doc: fmt.Sprintf("%s is the step %q. Give key to the other service as the call's idempotency key. Write what later steps need into state.", name, step.Name), stub: undecided})
			if step.Undo {
				list = append(list, contract{name: "Undo" + pascal(step.Name), params: []param{ctxParam, servicesParam, p("key", "string"), p("state", "State")}, results: []string{"error"}, required: true,
					doc: fmt.Sprintf("Undo%s undoes the step %q when a later step fails. key is the step's key.", pascal(step.Name), step.Name), stub: undecided})
			}
		}
		list = append(list,
			contract{name: "Finish", params: []param{ctxParam, envParam, p("id", "string"), p("state", "State")}, results: []string{"Output", "error"}, required: true,
				doc: "Finish writes the result after the last step, in one transaction, and returns the answer. id is the saga's id. An error undoes every step.", stub: "return Output{}, errors.New(\"not decided yet\")"},
			transient())
		return kinds, list
	}
	// HTTP.
	kinds := []kind{{"Input", "Input is the request: its JSON body, and its path and query parameters (tags path:\"name\" and query:\"name\")."}}
	if feature.Work != "process" {
		kinds = append(kinds, kind{"Output", "Output is the answer."})
	}
	authorize := contract{name: "Authorize", params: []param{callerParam, inputParam}, results: []string{"error"}, required: true,
		doc: "Authorize returns factory.Forbidden when the caller may not do this. The build answers 403.", stub: "return nil"}
	if feature.Resource != nil {
		kinds = append(kinds, kind{"Resource", "Resource is the stored " + feature.Resource.describe() + " the request acts on."})
		authorize = contract{name: "Authorize", params: []param{callerParam, resourceParam, inputParam}, results: []string{"error"}, required: true,
			doc: "Authorize returns factory.Forbidden when the caller may not do this to this resource. The build answers 403. Another tenant's resource is never found: 404.", stub: "return nil"}
	}
	list := []contract{
		{name: "Validate", params: []param{inputParam}, results: []string{"error"}, required: true,
			doc: "Validate returns a platform.FieldError for the first wrong argument. The build answers 400.", stub: "return nil"},
		authorize,
	}
	if feature.Idempotent {
		list = append(list, contract{name: "Same", params: []param{inputParam}, results: []string{"any"}, required: true,
			doc: "Same returns what makes two requests the same operation. A repeat with the same Idempotency-Key gets the first answer; a different request with that key gets 422.", stub: "return input"})
	}
	withResource := func(params ...param) []param {
		if feature.Resource == nil {
			return params
		}
		return append([]param{params[0], params[1], resourceParam}, params[2:]...)
	}
	switch feature.Work {
	case "apply":
		list = append(list, contract{name: "Apply", params: []param{ctxParam, envParam, resourceParam, inputParam}, results: []string{"Resource", "Output", "error"}, required: true,
			doc: "Apply returns the resource after the change, and the answer. The build checks If-Match first (412 when stale) and writes the resource with its version.", stub: "return resource, Output{}, errors.New(\"not decided yet\")"})
	case "claim":
		list = append(list, contract{name: "Claim", params: []param{ctxParam, envParam, resourceParam, inputParam}, results: []string{"Resource", "Output", "error"}, required: true,
			doc: "Claim takes what one request may take from the shared resource, and returns the resource after it, and the answer. The build holds the resource's lock, so two requests never take the same thing.", stub: "return resource, Output{}, errors.New(\"not decided yet\")"})
	case "process":
		list = append(list, contract{name: "Process", params: []param{ctxParam, envParam, inputParam}, results: []string{"error"}, required: true,
			doc: "Process does one accepted item of work, in the background, in one transaction. The build answers 202 when it accepts the item, and 503 when the buffer is full.", stub: undecided})
	default:
		list = append(list, contract{name: "Steps", params: withResource(ctxParam, envParam, inputParam), results: []string{"Output", "error"}, required: true,
			doc: "Steps does the work in one transaction, and returns the answer. Everything it writes commits together, or none of it.", stub: "return Output{}, errors.New(\"not decided yet\")"})
	}
	if feature.Optional {
		list = append(list, contract{name: "Optional", params: withResource(ctxParam, servicesParam, inputParam, p("output", "*Output")), results: []string{"error"}, required: true,
			doc: "Optional adds the parts of the answer the feature can live without. When it fails, the build answers without them, with \"degraded\": true.", stub: "return nil"})
	}
	list = append(list, transient())
	return kinds, list
}
