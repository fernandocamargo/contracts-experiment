// Package reference holds a correct way B solution of each task: the contracts that an agent would write. The
// self-check runs the hidden tests against them, so a task never reaches an agent unless it can be solved, and its
// hidden tests pass on a correct solution. No agent sees this package.
package reference

import (
	"bytes"
	"fmt"
	"strings"
	"text/template"

	"github.com/fernandocamargo/contracts-experiment/checkout/tasks"
)

// Package is the Go package name of a feature folder.
func Package(name string) string { return strings.ReplaceAll(name, "-", "") }

var templates = map[string]*template.Template{}

func define(family string, source string) {
	templates[family] = template.Must(template.New(family).Funcs(template.FuncMap{
		"title": func(text string) string { return strings.ToUpper(text[:1]) + text[1:] },
	}).Parse(source))
}

// B returns the contracts.go of way B's solution of a task.
func B(task tasks.Task) (string, error) {
	source := templates[task.Family]
	if source == nil {
		return "", fmt.Errorf("no reference for the family %s", task.Family)
	}
	var params any
	switch task.Family {
	case "idempotency":
		params = tasks.Decode[tasks.Money](task)
	default:
		return "", fmt.Errorf("no params for the family %s", task.Family)
	}
	var out bytes.Buffer
	err := source.Execute(&out, map[string]any{"Package": Package(task.Name), "Task": task, "P": params})
	return out.String(), err
}

func init() {
	define("idempotency", `package {{.Package}}

import (
	"context"
	"regexp"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

type Input struct {
	ID       string `+"`json:\"-\" path:\"id\"`"+`
	Amount   int64  `+"`json:\"amount\"`"+`
	Currency string `+"`json:\"currency\"`"+`
}

type Resource struct {
	ID     string         `+"`json:\"id\"`"+`
	Owner  string         `+"`json:\"owner\"`"+`
	Amount platform.Money `+"`json:\"amount\"`"+`
	Status string         `+"`json:\"status\"`"+`
}

type Output struct {
	ID      string `+"`json:\"{{.P.IDField}}\"`"+`
	Receipt string `+"`json:\"receipt\"`"+`
	Status  string `+"`json:\"status\"`"+`
}

type event struct {
	ID     string `+"`json:\"{{.P.IDField}}\"`"+`
	Amount int64  `+"`json:\"amount\"`"+`
}

var currency = regexp.MustCompile("^[A-Z]{3}$")

func Validate(input Input) error {
	if input.Amount <= 0 {
		return platform.FieldError{Field: "amount", Message: "must be more than 0"}
	}
	if !currency.MatchString(input.Currency) {
		return platform.FieldError{Field: "currency", Message: "must be three capital letters"}
	}
	return nil
}

func Authorize(caller platform.Identity, resource Resource, input Input) error {
{{- if .P.OwnerOnly}}
	if caller.Has("customer") && !caller.Has("support") && resource.Owner != caller.UserID {
		return factory.Forbidden("you may act only on your own {{.P.Noun}}")
	}
{{- end}}
	return nil
}

func Same(input Input) any { return input }

func Steps(ctx context.Context, env factory.Env, resource Resource, input Input) (Output, error) {
	if resource.Status != "{{.P.From}}" {
		return Output{}, factory.Conflict("the {{.P.Noun}} is not {{.P.From}}")
	}
	if input.Currency != resource.Amount.Currency || input.Amount > resource.Amount.Amount {
		return Output{}, factory.Unprocessable("the amount is more than the {{.P.Noun}}'s amount")
	}
	receipt, err := env.Provider.{{title .P.Operation}}(ctx, resource.ID, platform.Money{Amount: input.Amount, Currency: input.Currency})
	if err != nil {
		return Output{}, err
	}
	resource.Status = "{{.P.To}}"
	if _, err := env.Tx.Put("{{.P.Table}}", resource.ID, resource, platform.Any); err != nil {
		return Output{}, err
	}
	if err := env.Publish("{{.P.Topic}}", event{resource.ID, input.Amount}); err != nil {
		return Output{}, err
	}
	return Output{ID: resource.ID, Receipt: receipt.ID, Status: "{{.P.To}}"}, nil
}
`)
}
