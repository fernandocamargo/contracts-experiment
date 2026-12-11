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
	case "optimistic":
		params = tasks.Decode[tasks.Update](task)
	case "pessimistic":
		params = tasks.Decode[tasks.Claim](task)
	case "delivery":
		params = tasks.Decode[tasks.Delivery](task)
	case "dead-letters":
		params = tasks.Decode[tasks.Letters](task)
	default:
		return "", fmt.Errorf("no params for the family %s", task.Family)
	}
	var out bytes.Buffer
	err := source.Execute(&out, map[string]any{"Package": Package(task.Name), "Task": task, "P": params})
	return out.String(), err
}

func init() {
	define("optimistic", optimistic)
	define("pessimistic", pessimistic)
	define("delivery", delivery)
	define("dead-letters", letters)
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

const optimistic = `package {{.Package}}

import (
	"context"
	"unicode/utf8"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

type Input struct {
	ID    string ` + "`json:\"-\" path:\"id\"`" + `
	Value string ` + "`json:\"{{.P.Field}}\"`" + `
}

type Resource struct {
	ID     string ` + "`json:\"id\"`" + `
	Owner  string ` + "`json:\"owner\"`" + `
	Status string ` + "`json:\"status,omitempty\"`" + `
	Value  string ` + "`json:\"{{.P.Field}}\"`" + `
}

type Output struct {
	ID    string ` + "`json:\"id\"`" + `
	Value string ` + "`json:\"{{.P.Field}}\"`" + `
}

func Validate(input Input) error {
{{- if .P.Choices}}
	for _, choice := range []string{ {{- range .P.Choices}}"{{.}}", {{end -}} } {
		if input.Value == choice {
			return nil
		}
	}
	return platform.FieldError{Field: "{{.P.Field}}", Message: "is not one of the choices"}
{{- else}}
	if count := utf8.RuneCountInString(input.Value); count < 1 || count > {{.P.MaxLength}} {
		return platform.FieldError{Field: "{{.P.Field}}", Message: "must have 1 to {{.P.MaxLength}} characters"}
	}
	return nil
{{- end}}
}

var _ = utf8.RuneLen

func Authorize(caller platform.Identity, resource Resource, input Input) error {
{{- if .P.OwnerOnly}}
	if caller.Has("customer") && !caller.Has("support") && resource.Owner != caller.UserID {
		return factory.Forbidden("you may change only your own {{.P.Noun}}")
	}
{{- end}}
	return nil
}

func Apply(ctx context.Context, env factory.Env, resource Resource, input Input) (Resource, Output, error) {
{{- if .P.Open}}
	if resource.Status != "{{.P.Open}}" {
		return resource, Output{}, factory.Conflict("the {{.P.Noun}} is not {{.P.Open}}")
	}
{{- end}}
	resource.Value = input.Value
	return resource, Output{ID: resource.ID, Value: resource.Value}, nil
}
`

const pessimistic = `package {{.Package}}

import (
	"context"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

type Input struct {
	ID       string ` + "`json:\"-\" path:\"id\"`" + `
	Quantity int    ` + "`json:\"quantity\"`" + `
}

type Taken struct {
	ID       string ` + "`json:\"id\"`" + `
	Customer string ` + "`json:\"customer\"`" + `
	Quantity int    ` + "`json:\"quantity\"`" + `
}

type Resource struct {
	ID       string  ` + "`json:\"id\"`" + `
	Capacity int     ` + "`json:\"capacity\"`" + `
	Claims   []Taken ` + "`json:\"claims\"`" + `
}

type Output struct {
	ClaimID  string ` + "`json:\"claimId\"`" + `
	Quantity int    ` + "`json:\"quantity\"`" + `
	Left     int    ` + "`json:\"left\"`" + `
}

func Validate(input Input) error {
	if input.Quantity < 1 || input.Quantity > {{.P.MaxQuantity}} {
		return platform.FieldError{Field: "quantity", Message: "must be from 1 to {{.P.MaxQuantity}}"}
	}
	return nil
}

func Authorize(caller platform.Identity, resource Resource, input Input) error { return nil }

func Claim(ctx context.Context, env factory.Env, resource Resource, input Input) (Resource, Output, error) {
	taken, mine := 0, 0
	for _, claim := range resource.Claims {
		taken += claim.Quantity
		if claim.Customer == env.Caller.UserID {
			mine += claim.Quantity
		}
	}
	if resource.Capacity-taken < input.Quantity {
		return resource, Output{}, factory.Conflict("not enough are free")
	}
{{- if .P.PerCustomer}}
	if mine+input.Quantity > {{.P.PerCustomer}} {
		return resource, Output{}, factory.Conflict("you hold the most you may")
	}
{{- end}}
	_ = mine
	claim := Taken{ID: env.NewID(), Customer: env.Caller.UserID, Quantity: input.Quantity}
	resource.Claims = append(resource.Claims, claim)
	return resource, Output{ClaimID: claim.ID, Quantity: claim.Quantity, Left: resource.Capacity - taken - input.Quantity}, nil
}
`

const delivery = `package {{.Package}}

import (
	"context"
	"errors"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

type Event struct {
	EventID string ` + "`json:\"eventId\"`" + `
	Key     string ` + "`json:\"{{.P.Key}}\"`" + `
	Amount  int64  ` + "`json:\"{{.P.Amount}}\"`" + `
}

type row struct {
	Key   string ` + "`json:\"{{.P.Key}}\"`" + `
	Total int64  ` + "`json:\"{{.P.Total}}\"`" + `
}

func Identify(event Event) string { return event.EventID }

func Handle(ctx context.Context, env factory.Env, event Event) error {
	if event.Key == "" {
		return platform.FieldError{Field: "{{.P.Key}}", Message: "is required"}
	}
	if event.Amount < 1 || event.Amount > {{.P.MaxAmount}} {
		return platform.FieldError{Field: "{{.P.Amount}}", Message: "must be from 1 to {{.P.MaxAmount}}"}
	}
	var current row
	version, err := env.Tx.Get("{{.P.Table}}", event.Key, &current)
	if errors.Is(err, platform.ErrNotFound) {
		current, version = row{Key: event.Key}, platform.Absent
	} else if err != nil {
		return err
	}
	current.Total += event.Amount
	_, err = env.Tx.Put("{{.P.Table}}", event.Key, current, version)
	return err
}
`

const letters = `package {{.Package}}

import (
	"context"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

type Event struct {
	EventID string ` + "`json:\"eventId\"`" + `
	Key     string ` + "`json:\"{{.P.Key}}\"`" + `
{{- if .P.Choices}}
	Value string ` + "`json:\"{{.P.Field}}\"`" + `
{{- else}}
	Value int64 ` + "`json:\"{{.P.Field}}\"`" + `
{{- end}}
}

func Identify(event Event) string { return event.EventID }

func Handle(ctx context.Context, env factory.Env, event Event) error {
	if event.Key == "" {
		return platform.FieldError{Field: "{{.P.Key}}", Message: "is required"}
	}
{{- if .P.Choices}}
	valid := false
	for _, choice := range []string{ {{- range .P.Choices}}"{{.}}", {{end -}} } {
		valid = valid || event.Value == choice
	}
	if !valid {
		return platform.FieldError{Field: "{{.P.Field}}", Message: "is not one of the choices"}
	}
{{- else}}
	if event.Value < {{.P.Min}} || event.Value > {{.P.Max}} {
		return platform.FieldError{Field: "{{.P.Field}}", Message: "is out of range"}
	}
{{- end}}
	var record map[string]any
	version, err := env.Tx.Get("{{.P.Table}}", event.Key, &record)
	if err != nil {
		return err // a record that does not exist yet is retried
	}
	record["{{.P.Field}}"] = event.Value
	_, err = env.Tx.Put("{{.P.Table}}", event.Key, record, version)
	return err
}
`
