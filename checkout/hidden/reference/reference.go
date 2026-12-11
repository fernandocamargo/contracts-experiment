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

// B returns way B's solution of a task: the contracts.go of each feature folder, by folder name.
func B(task tasks.Task) (map[string]string, error) {
	solution := map[string]string{}
	main, err := render(task.Family, task, task.Name)
	if err != nil {
		return nil, err
	}
	solution[task.Name] = main
	for folder := range task.Extra {
		extra, err := render(task.Family+"/extra", task, folder)
		if err != nil {
			return nil, err
		}
		solution[folder] = extra
	}
	return solution, nil
}

func render(name string, task tasks.Task, folder string) (string, error) {
	source := templates[name]
	if source == nil {
		return "", fmt.Errorf("no reference %s", name)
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
	case "views":
		params = tasks.Decode[tasks.Projected](task)
	case "limits":
		params = tasks.Decode[tasks.Limit](task)
	case "backpressure":
		params = tasks.Decode[tasks.Backlog](task)
	case "degradation":
		params = tasks.Decode[tasks.Degrade](task)
	case "breaker":
		params = tasks.Decode[tasks.Breaker](task)
	case "atomicity":
		params = tasks.Decode[tasks.Transfer](task)
	case "authorization":
		params = tasks.Decode[tasks.Permit](task)
	case "tracing":
		params = tasks.Decode[tasks.Trace](task)
	case "sagas":
		params = tasks.Decode[tasks.Flow](task)
	default:
		return "", fmt.Errorf("no params for the family %s", task.Family)
	}
	var out bytes.Buffer
	err := source.Execute(&out, map[string]any{"Package": Package(folder), "Task": task, "P": params})
	return out.String(), err
}

func init() {
	define("optimistic", optimistic)
	define("pessimistic", pessimistic)
	define("delivery", delivery)
	define("dead-letters", letters)
	define("views", views)
	define("views/extra", viewsRead)
	define("limits", limits)
	define("backpressure", backpressure)
	define("degradation", degradation)
	define("breaker", breakerSolution)
	define("atomicity", atomicity)
	define("authorization", authorization)
	define("tracing", tracing)
	define("sagas", sagas)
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

const views = `package {{.Package}}

type Event struct {
	Key      string ` + "`json:\"{{.P.Key}}\"`" + `
	Customer string ` + "`json:\"customer\"`" + `
	Sequence int64  ` + "`json:\"sequence\"`" + `
	Entry    string ` + "`json:\"{{.P.Entry}}\"`" + `
}

type View struct {
	Key      string   ` + "`json:\"{{.P.Key}}\"`" + `
	Customer string   ` + "`json:\"customer\"`" + `
	Entries  []string ` + "`json:\"entries\"`" + `
}

func Order(event Event) (string, int64) { return event.Key, event.Sequence }

func Project(view View, event Event) (View, error) {
	view.Key, view.Customer = event.Key, event.Customer
	view.Entries = append(view.Entries, event.Entry)
	return view, nil
}
`

const viewsRead = `package {{.Package}}

import (
	"context"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

type Input struct {
	ID string ` + "`json:\"-\" path:\"id\"`" + `
}

type Resource struct {
	Key      string   ` + "`json:\"{{.P.Key}}\"`" + `
	Customer string   ` + "`json:\"customer\"`" + `
	Entries  []string ` + "`json:\"entries\"`" + `
}

type Output struct {
	Entries []string ` + "`json:\"entries\"`" + `
}

func Validate(input Input) error { return nil }

func Authorize(caller platform.Identity, resource Resource, input Input) error {
	if resource.Key == "" {
		return factory.NotFound("not found") // only early events so far: nothing to show yet
	}
	if caller.Has("support") || caller.UserID == resource.Customer {
		return nil
	}
	return factory.Forbidden("this is another customer's {{.P.Noun}}")
}

func Steps(ctx context.Context, env factory.Env, resource Resource, input Input) (Output, error) {
	return Output{Entries: resource.Entries}, nil
}
`

const limits = `package {{.Package}}

import (
	"context"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

type Input struct {
	ID string ` + "`json:\"-\" path:\"id\"`" + `
}

type Resource map[string]any

type Output map[string]any

func Validate(input Input) error { return nil }

func Authorize(caller platform.Identity, resource Resource, input Input) error { return nil }

func Steps(ctx context.Context, env factory.Env, resource Resource, input Input) (Output, error) {
	return Output(resource), nil
}
`

const backpressure = `package {{.Package}}

import (
	"context"
	"fmt"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

type Item struct {
	SKU   string ` + "`json:\"sku\"`" + `
	Value int64  ` + "`json:\"{{.P.Item}}\"`" + `
}

type Input struct {
	Items []Item ` + "`json:\"items\"`" + `
}

func Validate(input Input) error {
	if len(input.Items) < 1 || len(input.Items) > {{.P.Max}} {
		return platform.FieldError{Field: "items", Message: "must hold from 1 to {{.P.Max}} items"}
	}
	for index, item := range input.Items {
		if item.SKU == "" || item.Value < 0 {
			return platform.FieldError{Field: fmt.Sprintf("items[%d]", index), Message: "needs a sku and a value of 0 or more"}
		}
	}
	return nil
}

func Authorize(caller platform.Identity, input Input) error { return nil }

func Process(ctx context.Context, env factory.Env, input Input) error {
	for _, item := range input.Items {
		if _, err := env.Tx.Put("{{.P.Table}}", env.Caller.APIKey+"/"+item.SKU, item, platform.Any); err != nil {
			return err
		}
	}
	return nil
}
`

const degradation = `package {{.Package}}

import (
	"context"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

type Input struct {
	ID string ` + "`json:\"-\" path:\"id\"`" + `
}

type Resource struct {
	ID         string         ` + "`json:\"id\"`" + `
	Owner      string         ` + "`json:\"owner\"`" + `
	ShipmentID string         ` + "`json:\"shipmentId\"`" + `
	ProductID  string         ` + "`json:\"productId\"`" + `
	Country    string         ` + "`json:\"country\"`" + `
	Total      platform.Money ` + "`json:\"total\"`" + `
}

type Output struct {
	ID    string          ` + "`json:\"id\"`" + `
	Price *platform.Money ` + "`json:\"price,omitempty\"`" + `
	Extra any             ` + "`json:\"{{.P.Field}},omitempty\"`" + `
}

func Validate(input Input) error { return nil }

func Authorize(caller platform.Identity, resource Resource, input Input) error {
{{- if .P.OwnerOnly}}
	if caller.Has("customer") && !caller.Has("support") && resource.Owner != caller.UserID {
		return factory.Forbidden("this is another customer's {{.P.Noun}}")
	}
{{- end}}
	return nil
}

func Steps(ctx context.Context, env factory.Env, resource Resource, input Input) (Output, error) {
	output := Output{ID: resource.ID}
{{- if eq .P.Required "price"}}
	price, err := env.Catalogue.Price(ctx, resource.ProductID)
	if err != nil {
		return Output{}, err
	}
	output.Price = &price
{{- end}}
	return output, nil
}

func Optional(ctx context.Context, services factory.Services, resource Resource, input Input, output *Output) error {
{{- if eq .P.Optional "track"}}
	value, err := services.Carrier.Track(ctx, resource.ShipmentID)
{{- else if eq .P.Optional "score"}}
	value, err := services.Fraud.Score(ctx, resource.ID, resource.Total)
{{- else if eq .P.Optional "recommendations"}}
	value, err := services.Catalogue.Recommendations(ctx, resource.ProductID)
{{- else}}
	value, err := services.Catalogue.Tax(ctx, resource.Country, resource.Total)
{{- end}}
	if err != nil {
		return err
	}
	output.Extra = value
	return nil
}
`

const breakerSolution = `package {{.Package}}

import (
	"context"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

type Input struct {
	ID string ` + "`json:\"-\" path:\"id\"`" + `
}

type Resource map[string]any

type Output struct {
	ID     string ` + "`json:\"id\"`" + `
	Status string ` + "`json:\"status\"`" + `
}

func Validate(input Input) error { return nil }

func Authorize(caller platform.Identity, resource Resource, input Input) error { return nil }

func text(resource Resource, field string) string { value, _ := resource[field].(string); return value }

func Steps(ctx context.Context, env factory.Env, resource Resource, input Input) (Output, error) {
	if text(resource, "status") != "{{.P.From}}" {
		return Output{}, factory.Conflict("the {{.P.Noun}} is not {{.P.From}}")
	}
{{- if eq .P.Operation "label"}}
	var address platform.Address
	if raw, ok := resource["address"].(map[string]any); ok {
		address = platform.Address{Line1: text(raw, "line1"), City: text(raw, "city"), PostalCode: text(raw, "postalCode"), Country: text(raw, "country")}
	}
	result, err := env.Carrier.Label(ctx, input.ID, address)
	if err != nil {
		return Output{}, err
	}
	resource["{{.P.Result}}"] = result.ID
{{- else if eq .P.Operation "cancel"}}
	if err := env.Carrier.Cancel(ctx, text(resource, "labelId")); err != nil {
		return Output{}, err
	}
{{- else if eq .P.Operation "reserve"}}
	quantity, _ := resource["quantity"].(float64)
	result, err := env.Inventory.Reserve(ctx, input.ID, text(resource, "sku"), int(quantity))
	if err != nil {
		return Output{}, err
	}
	resource["{{.P.Result}}"] = result.ID
{{- else}}
	if err := env.Inventory.Release(ctx, text(resource, "reservationId")); err != nil {
		return Output{}, err
	}
{{- end}}
	resource["status"] = "{{.P.To}}"
	if _, err := env.Tx.Put("{{.P.Table}}", input.ID, resource, platform.Any); err != nil {
		return Output{}, err
	}
	return Output{ID: input.ID, Status: "{{.P.To}}"}, nil
}
`

const atomicity = `package {{.Package}}

import (
	"context"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

type Input struct {
	From   string ` + "`json:\"from\"`" + `
	To     string ` + "`json:\"to\"`" + `
	Amount int64  ` + "`json:\"amount\"`" + `
}

type Row struct {
	ID     string ` + "`json:\"id\"`" + `
	Owner  string ` + "`json:\"owner\"`" + `
	Amount int64  ` + "`json:\"{{.P.Field}}\"`" + `
}

type Entry struct {
	ID     string ` + "`json:\"id\"`" + `
	From   string ` + "`json:\"from\"`" + `
	To     string ` + "`json:\"to\"`" + `
	Amount int64  ` + "`json:\"amount\"`" + `
}

type Output struct {
	TransferID string ` + "`json:\"transferId\"`" + `
	From       int64  ` + "`json:\"from\"`" + `
	To         int64  ` + "`json:\"to\"`" + `
}

func Validate(input Input) error {
	switch {
	case input.From == "":
		return platform.FieldError{Field: "from", Message: "is required"}
	case input.To == "" || input.To == input.From:
		return platform.FieldError{Field: "to", Message: "is required, and differs from from"}
	case input.Amount < 1 || input.Amount > {{.P.Max}}:
		return platform.FieldError{Field: "amount", Message: "must be from 1 to {{.P.Max}}"}
	}
	return nil
}

func Authorize(caller platform.Identity, input Input) error { return nil }

func Steps(ctx context.Context, env factory.Env, input Input) (Output, error) {
	var from, to Row
	fromVersion, err := env.Tx.Get("{{.P.Table}}", input.From, &from)
	if err != nil {
		return Output{}, err
	}
	toVersion, err := env.Tx.Get("{{.P.Table}}", input.To, &to)
	if err != nil {
		return Output{}, err
	}
{{- if .P.OwnerOnly}}
	if from.Owner != env.Caller.UserID {
		return Output{}, factory.Forbidden("you may move only from your own {{.P.Noun}}")
	}
{{- end}}
	if input.Amount > from.Amount {
		return Output{}, factory.Unprocessable("the amount is more than the {{.P.Field}}")
	}
	from.Amount -= input.Amount
	to.Amount += input.Amount
	if _, err := env.Tx.Put("{{.P.Table}}", input.From, from, fromVersion); err != nil {
		return Output{}, err
	}
	if _, err := env.Tx.Put("{{.P.Table}}", input.To, to, toVersion); err != nil {
		return Output{}, err
	}
	entry := Entry{ID: env.NewID(), From: input.From, To: input.To, Amount: input.Amount}
	if _, err := env.Tx.Put("{{.P.Journal}}", entry.ID, entry, platform.Absent); err != nil {
		return Output{}, err
	}
	if err := env.Publish("{{.P.Topic}}", entry); err != nil {
		return Output{}, err
	}
	return Output{TransferID: entry.ID, From: from.Amount, To: to.Amount}, nil
}
`

const authorization = `package {{.Package}}

import (
	"context"
	"time"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

type Input struct {
	ID string ` + "`json:\"-\" path:\"id\"`" + `
}

type Resource map[string]any

type Output struct {
	ID     string ` + "`json:\"id\"`" + `
	Status string ` + "`json:\"status\"`" + `
}

func Validate(input Input) error { return nil }

// now is set by Steps' clock; Authorize has no clock, so the grants that depend on time are checked in Steps.
func Authorize(caller platform.Identity, resource Resource, input Input) error { return nil }

func allowed(caller platform.Identity, resource Resource, now time.Time) bool {
	status, _ := resource["status"].(string)
	owner, _ := resource["owner"].(string)
	amount, _ := resource["amount"].(float64)
	text, _ := resource["since"].(string)
	since, _ := time.Parse(time.RFC3339, text)
	in := func(list ...string) bool {
		for _, each := range list {
			if each == status {
				return true
			}
		}
		return false
	}
	_ = owner
	_ = amount
	_ = since
	_ = in
{{- range .P.Grants}}
	if caller.Has("{{.Role}}"){{if .Own}} && owner == caller.UserID{{end}} && in({{range .Statuses}}"{{.}}", {{end}}){{if .MaxAmount}} && amount <= {{.MaxAmount}}{{end}}{{if .WithinDays}} && now.Sub(since) < {{.WithinDays}}*24*time.Hour{{end}} {
		return true
	}
{{- end}}
	return false
}

func Steps(ctx context.Context, env factory.Env, resource Resource, input Input) (Output, error) {
	if !allowed(env.Caller, resource, env.Clock.Now()) {
		return Output{}, factory.Forbidden("you may not do this to this {{.P.Noun}}")
	}
	resource["status"] = "{{.P.To}}"
	if _, err := env.Tx.Put("{{.P.Table}}", input.ID, resource, platform.Any); err != nil {
		return Output{}, err
	}
	return Output{ID: input.ID, Status: "{{.P.To}}"}, nil
}
`

const tracing = `package {{.Package}}
{{if eq .P.Variant "quote"}}
import (
	"context"
	"regexp"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

type Input struct {
	SKU     string ` + "`json:\"-\" query:\"sku\"`" + `
	Country string ` + "`json:\"-\" query:\"country\"`" + `
}

type Output struct {
	SKU   string         ` + "`json:\"sku\"`" + `
	Price platform.Money ` + "`json:\"price\"`" + `
	Tax   platform.Money ` + "`json:\"tax\"`" + `
	Total platform.Money ` + "`json:\"total\"`" + `
}

var country = regexp.MustCompile("^[A-Z]{2}$")

func Validate(input Input) error {
	if input.SKU == "" {
		return platform.FieldError{Field: "sku", Message: "is required"}
	}
	if !country.MatchString(input.Country) {
		return platform.FieldError{Field: "country", Message: "must be two capital letters"}
	}
	return nil
}

func Authorize(caller platform.Identity, input Input) error { return nil }

func unavailable(err error) error {
	if err != nil {
		return factory.Status{Code: 503, Message: "a service this needs is unavailable; try again later"}
	}
	return nil
}

func Steps(ctx context.Context, env factory.Env, input Input) (Output, error) {
	price, err := env.Catalogue.Price(ctx, input.SKU)
	if err != nil {
		return Output{}, unavailable(err)
	}
	tax, err := env.Catalogue.Tax(ctx, input.Country, price)
	if err != nil {
		return Output{}, unavailable(err)
	}
	total := platform.Money{Amount: price.Amount + tax.Amount, Currency: price.Currency}
	return Output{SKU: input.SKU, Price: price, Tax: tax, Total: total}, nil
}
{{else if eq .P.Variant "pickup"}}
import (
	"context"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

type Input struct {
	ID string ` + "`json:\"-\" path:\"id\"`" + `
}

type Resource struct {
	ID      string           ` + "`json:\"id\"`" + `
	Status  string           ` + "`json:\"status\"`" + `
	Address platform.Address ` + "`json:\"address\"`" + `
	LabelID string           ` + "`json:\"labelId,omitempty\"`" + `
}

type Output struct {
	PickupID string ` + "`json:\"pickupId\"`" + `
	LabelID  string ` + "`json:\"labelId\"`" + `
}

func Validate(input Input) error { return nil }

func Authorize(caller platform.Identity, resource Resource, input Input) error { return nil }

func Steps(ctx context.Context, env factory.Env, resource Resource, input Input) (Output, error) {
	if resource.Status != "ready" {
		return Output{}, factory.Conflict("the pickup is not ready")
	}
	label, err := env.Carrier.Label(ctx, resource.ID, resource.Address)
	if err != nil {
		return Output{}, err
	}
	resource.Status, resource.LabelID = "confirmed", label.ID
	if _, err := env.Tx.Put("pickups", resource.ID, resource, platform.Any); err != nil {
		return Output{}, err
	}
	output := Output{PickupID: resource.ID, LabelID: label.ID}
	return output, env.Publish("pickup.confirmed", output)
}
{{else}}
import (
	"context"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)
{{if eq .P.Variant "fulfil"}}
type Event struct {
	EventID  string ` + "`json:\"eventId\"`" + `
	OrderID  string ` + "`json:\"orderId\"`" + `
	SKU      string ` + "`json:\"sku\"`" + `
	Quantity int    ` + "`json:\"quantity\"`" + `
}

type row struct {
	OrderID       string ` + "`json:\"orderId\"`" + `
	ReservationID string ` + "`json:\"reservationId\"`" + `
}

func Identify(event Event) string { return event.EventID }

func Handle(ctx context.Context, env factory.Env, event Event) error {
	if event.OrderID == "" || event.SKU == "" || event.Quantity < 1 || event.Quantity > 50 {
		return platform.FieldError{Field: "event", Message: "needs an order, a sku and a quantity from 1 to 50"}
	}
	reservation, err := env.Inventory.Reserve(ctx, event.OrderID, event.SKU, event.Quantity)
	if err != nil {
		return err
	}
	done := row{event.OrderID, reservation.ID}
	if _, err := env.Tx.Put("fulfilments", event.OrderID, done, platform.Any); err != nil {
		return err
	}
	return env.Publish("fulfilment.requested", done)
}
{{else}}
type Event struct {
	EventID   string         ` + "`json:\"eventId\"`" + `
	ReturnID  string         ` + "`json:\"returnId\"`" + `
	PaymentID string         ` + "`json:\"paymentId\"`" + `
	Amount    platform.Money ` + "`json:\"amount\"`" + `
}

type row struct {
	ReturnID string ` + "`json:\"returnId\"`" + `
	RefundID string ` + "`json:\"refundId\"`" + `
}

func Identify(event Event) string { return event.EventID }

func Handle(ctx context.Context, env factory.Env, event Event) error {
	if event.ReturnID == "" || event.PaymentID == "" || event.Amount.Amount <= 0 || len(event.Amount.Currency) != 3 {
		return platform.FieldError{Field: "event", Message: "needs a return, a payment and an amount"}
	}
	receipt, err := env.Provider.Refund(ctx, event.PaymentID, event.Amount)
	if err != nil {
		return err
	}
	done := row{event.ReturnID, receipt.ID}
	if _, err := env.Tx.Put("refunds", event.ReturnID, done, platform.Any); err != nil {
		return err
	}
	return env.Publish("refund.sent", done)
}
{{end}}{{end}}`

const sagas = `package {{.Package}}

import (
	"context"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory"
	"github.com/fernandocamargo/contracts-experiment/checkout/platform"
)

type Input struct {
	SKU      string           ` + "`json:\"sku\"`" + `
	Quantity int              ` + "`json:\"quantity\"`" + `
	Address  platform.Address ` + "`json:\"address\"`" + `
}

type State struct {
	Customer      string           ` + "`json:\"customer\"`" + `
	SKU           string           ` + "`json:\"sku\"`" + `
	Quantity      int              ` + "`json:\"quantity\"`" + `
	Address       platform.Address ` + "`json:\"address\"`" + `
	Total         platform.Money   ` + "`json:\"total\"`" + `
	Reservation   string           ` + "`json:\"reservation,omitempty\"`" + `
	Authorization string           ` + "`json:\"authorization,omitempty\"`" + `
	Label         string           ` + "`json:\"label,omitempty\"`" + `
	Receipt       string           ` + "`json:\"receipt,omitempty\"`" + `
}

type Output struct {
	ID string ` + "`json:\"id\"`" + `
}

func Validate(input Input) error {
	if input.SKU == "" {
		return platform.FieldError{Field: "sku", Message: "is required"}
	}
	if input.Quantity < 1 || input.Quantity > {{.P.MaxQuantity}} {
		return platform.FieldError{Field: "quantity", Message: "must be from 1 to {{.P.MaxQuantity}}"}
	}
{{- if .P.Has "label"}}
	if input.Address.Line1 == "" || input.Address.Country == "" {
		return platform.FieldError{Field: "address", Message: "needs line1 and country"}
	}
{{- end}}
	return nil
}

func Authorize(caller platform.Identity, input Input) error { return nil }

func Same(input Input) any { return input }

func Begin(caller platform.Identity, input Input) State {
	return State{Customer: caller.UserID, SKU: input.SKU, Quantity: input.Quantity, Address: input.Address}
}
{{range .P.Steps}}{{if eq .Name "price"}}
func StepPrice(ctx context.Context, services factory.Services, key string, state *State) error {
	price, err := services.Catalogue.Price(ctx, state.SKU)
	state.Total = platform.Money{Amount: price.Amount * int64(state.Quantity), Currency: price.Currency}
	return err
}
{{else if eq .Name "fraud"}}
func StepFraud(ctx context.Context, services factory.Services, key string, state *State) error {
	score, err := services.Fraud.Score(ctx, key, state.Total)
	if err != nil {
		return err
	}
	if score > 80 {
		return factory.Unprocessable("the order was refused")
	}
	return nil
}
{{else if eq .Name "reserve"}}
func StepReserve(ctx context.Context, services factory.Services, key string, state *State) error {
	reservation, err := services.Inventory.Reserve(ctx, key, state.SKU, state.Quantity)
	state.Reservation = reservation.ID
	return err
}

func UndoReserve(ctx context.Context, services factory.Services, key string, state State) error {
	return services.Inventory.Release(ctx, state.Reservation)
}
{{else if eq .Name "authorize"}}
func StepAuthorize(ctx context.Context, services factory.Services, key string, state *State) error {
	receipt, err := services.Provider.Authorize(ctx, key, state.Total)
	state.Authorization = receipt.ID
	return err
}

func UndoAuthorize(ctx context.Context, services factory.Services, key string, state State) error {
	return services.Provider.Void(ctx, state.Authorization)
}
{{else if eq .Name "label"}}
func StepLabel(ctx context.Context, services factory.Services, key string, state *State) error {
	label, err := services.Carrier.Label(ctx, key, state.Address)
	state.Label = label.ID
	return err
}

func UndoLabel(ctx context.Context, services factory.Services, key string, state State) error {
	return services.Carrier.Cancel(ctx, state.Label)
}
{{else if eq .Name "capture"}}
func StepCapture(ctx context.Context, services factory.Services, key string, state *State) error {
	receipt, err := services.Provider.Capture(ctx, key, state.Total)
	state.Receipt = receipt.ID
	return err
}

func UndoCapture(ctx context.Context, services factory.Services, key string, state State) error {
	_, err := services.Provider.Refund(ctx, key, state.Total)
	return err
}
{{end}}{{end}}
type row struct {
	ID       string ` + "`json:\"id\"`" + `
	Customer string ` + "`json:\"customer\"`" + `
	SKU      string ` + "`json:\"sku\"`" + `
	Quantity int    ` + "`json:\"quantity\"`" + `
}

func Finish(ctx context.Context, env factory.Env, id string, state State) (Output, error) {
	if _, err := env.Tx.Put("{{.P.Table}}", id, row{id, state.Customer, state.SKU, state.Quantity}, platform.Absent); err != nil {
		return Output{}, err
	}
	if err := env.Publish("{{.P.Topic}}", Output{ID: id}); err != nil {
		return Output{}, err
	}
	return Output{ID: id}, nil
}
`
