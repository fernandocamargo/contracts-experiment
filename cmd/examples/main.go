// Command examples writes the eight example endpoints that each arm starts with, in each arm's own style.
// Way A: a full handler per endpoint, and the route table by hand. Way B: task.json and the three contracts;
// way B's build then writes the rest. The examples follow every team rule.
package main

import (
	"encoding/json"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"strings"

	"github.com/fernandocamargo/contracts-experiment/spec"
)

func goName(name string) string { return strings.ToUpper(name[:1]) + name[1:] }

func goType(kind string) string {
	switch kind {
	case "number":
		return "*float64"
	case "boolean":
		return "*bool"
	default:
		return "*string"
	}
}

// validation writes the checks of a task, on a variable named input, returning platform.FieldError.
func validation(task spec.Task) string {
	var builder strings.Builder
	for _, field := range task.Fields {
		name := "input." + goName(field.Name)
		if field.Required {
			fmt.Fprintf(&builder, "\tif %s == nil {\n\t\treturn platform.FieldError{Field: %q, Message: \"is required\"}\n\t}\n", name, field.Name)
		}
		if field.Min != nil {
			fmt.Fprintf(&builder, "\tif %s != nil && *%s < %v {\n\t\treturn platform.FieldError{Field: %q, Message: \"must be at least %v\"}\n\t}\n", name, name, *field.Min, field.Name, *field.Min)
		}
		if field.Max != nil {
			fmt.Fprintf(&builder, "\tif %s != nil && *%s > %v {\n\t\treturn platform.FieldError{Field: %q, Message: \"must be at most %v\"}\n\t}\n", name, name, *field.Max, field.Name, *field.Max)
		}
		if len(field.Enum) > 0 {
			quoted := make([]string, len(field.Enum))
			for index, value := range field.Enum {
				quoted[index] = fmt.Sprintf("%q", value)
			}
			fmt.Fprintf(&builder, "\tif %s != nil && !slices.Contains([]string{%s}, *%s) {\n\t\treturn platform.FieldError{Field: %q, Message: \"must be one of %s\"}\n\t}\n", name, strings.Join(quoted, ", "), name, field.Name, strings.Join(field.Enum, ", "))
		}
	}
	for _, rule := range task.Rules {
		switch rule.Kind {
		case "forbidden-above":
			fmt.Fprintf(&builder, "\tif input.%s != nil && *input.%s > %v && input.%s != nil && *input.%s {\n\t\treturn platform.FieldError{Field: %q, Message: %q}\n\t}\n", goName(rule.If), goName(rule.If), rule.Limit, goName(rule.Then), goName(rule.Then), rule.Then, rule.Text)
		case "max-when":
			fmt.Fprintf(&builder, "\tif input.%s != nil && *input.%s == %q && input.%s != nil && *input.%s > %v {\n\t\treturn platform.FieldError{Field: %q, Message: %q}\n\t}\n", goName(rule.If), goName(rule.If), rule.Equals, goName(rule.Then), goName(rule.Then), rule.Limit, rule.Then, rule.Text)
		}
	}
	builder.WriteString("\treturn nil\n")
	return builder.String()
}

func payload(task spec.Task) string {
	var builder strings.Builder
	builder.WriteString("map[string]any{")
	for index, name := range task.Payload {
		if index > 0 {
			builder.WriteString(", ")
		}
		fmt.Fprintf(&builder, "%q: input.%s", name, goName(name))
	}
	builder.WriteString("}")
	return builder.String()
}

func inputType(task spec.Task, exported bool) string {
	var builder strings.Builder
	name := "input"
	if exported {
		name = "Input"
	}
	fmt.Fprintf(&builder, "type %s struct {\n", name)
	for _, field := range task.Fields {
		fmt.Fprintf(&builder, "\t%s %s `json:%q`\n", goName(field.Name), goType(field.Type), field.Name)
	}
	builder.WriteString("}\n")
	return builder.String()
}

func write(path string, source string) {
	formatted, err := format.Source([]byte(source))
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n%s", path, err, source)
		os.Exit(1)
	}
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, formatted, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func wayA(task spec.Task) string {
	return fmt.Sprintf(`// Package %[1]s is the %[2]s %[3]s endpoint.
package %[1]s

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/fernandocamargo/contracts-experiment/platform"
)

%[4]s
type result struct {
	ID string `+"`json:\"id\"`"+`
}

const attempts = %[5]d

func validate(input input) error {
%[6]s}

// Handler handles %[2]s %[3]s.
func Handler(dependencies platform.Dependencies) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		status := http.StatusInternalServerError
		defer func() { dependencies.Logger.Request(platform.RequestID(request), request.Method, request.URL.Path, status) }()
		answer := func(code int, body any) { status = code; platform.WriteJSON(writer, code, body) }
		if !platform.Authenticate(request) {
			answer(http.StatusUnauthorized, map[string]string{"error": "missing or invalid token"})
			return
		}
		var input input
		if err := json.NewDecoder(request.Body).Decode(&input); err != nil {
			answer(http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if err := validate(input); err != nil {
			answer(http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		var answerFromDownstream result
		var err error
		for attempt := 1; attempt <= attempts; attempt++ {
			err = dependencies.Downstream.Call(request.Context(), %[7]q, %[8]s, &answerFromDownstream)
			if err == nil || !errors.Is(err, platform.ErrUnavailable) {
				break
			}
		}
		switch {
		case err == nil:
			answer(http.StatusCreated, map[string]string{"id": answerFromDownstream.ID})
		case errors.Is(err, platform.ErrUnavailable):
			answer(http.StatusServiceUnavailable, map[string]string{"error": "the downstream service is unavailable"})
		case errors.Is(err, platform.ErrRejected):
			answer(http.StatusUnprocessableEntity, map[string]string{"error": "the downstream service rejected the request"})
		default:
			answer(http.StatusInternalServerError, map[string]string{"error": "internal error"})
		}
	}
}
`, task.Package(), task.Method, task.Path, inputType(task, false), task.Attempts, validation(task), task.Operation, payload(task))
}

func wayB(task spec.Task) string {
	return fmt.Sprintf(`package %[1]s

import (
	"context"
	"errors"
	"slices"

	"github.com/fernandocamargo/contracts-experiment/platform"
)

// Validate returns a platform.FieldError for the first argument, or combination of arguments, that breaks a rule.
func Validate(input Input) error {
%[2]s}

// Call calls the downstream service once, through the shared client, and returns its answer.
func Call(ctx context.Context, downstream platform.Downstream, input Input) (Result, error) {
	var result Result
	err := downstream.Call(ctx, %[3]q, %[4]s, &result)
	return result, err
}

// Retry reports whether the build should call the downstream service again after this failed attempt.
func Retry(attempt int, err error) bool {
	return attempt < %[5]d && errors.Is(err, platform.ErrUnavailable)
}
`, task.Package(), validation(task), task.Operation, payload(task), task.Attempts)
}

func main() {
	examples := spec.All()[:spec.Examples]
	var imports, routes strings.Builder
	for _, task := range examples {
		write(filepath.Join("arms/a/endpoints", task.Package(), "handler.go"), wayA(task))
		fmt.Fprintf(&imports, "\t%q\n", "github.com/fernandocamargo/contracts-experiment/arms/a/endpoints/"+task.Package())
		fmt.Fprintf(&routes, "\tmux.Handle(%q, %s.Handler(dependencies))\n", task.Method+" "+task.Path, task.Package())
		folder := filepath.Join("arms/b/endpoints", task.Package())
		encoded, _ := json.MarshalIndent(task, "", "  ")
		os.MkdirAll(folder, 0o755)
		os.WriteFile(filepath.Join(folder, "task.json"), append(encoded, '\n'), 0o644)
		write(filepath.Join(folder, "contracts.go"), wayB(task))
	}
	write("arms/a/service/service.go", fmt.Sprintf(`// Package service builds the HTTP service. Every endpoint is registered here, by hand.
package service

import (
	"net/http"

	"github.com/fernandocamargo/contracts-experiment/platform"
%s)

// New builds the service with every endpoint.
func New(dependencies platform.Dependencies) http.Handler {
	mux := http.NewServeMux()
%s	return mux
}
`, imports.String(), routes.String()))
	fmt.Printf("wrote %d examples for each arm\n", len(examples))
}
