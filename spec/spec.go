// Package spec describes one task of the experiment: one new endpoint, its fields, its rules, its
// downstream call and its retry policy. The generator writes the tasks from a seed, so anyone can rebuild them.
package spec

import (
	"fmt"
	"math/rand"
	"sort"
	"strings"
)

// Field is one argument of the request body.
type Field struct {
	Name     string   `json:"name"`
	Type     string   `json:"type"` // string, number, integer or boolean
	Required bool     `json:"required"`
	Min      *float64 `json:"min,omitempty"`
	Max      *float64 `json:"max,omitempty"`
	Enum     []string `json:"enum,omitempty"`
}

// Rule is a combination of arguments that the endpoint must refuse. The error names the Then field.
//   - Kind "forbidden-above": when the number If is more than Limit, the boolean Then must not be true.
//   - Kind "max-when": when the string If equals Equals, the number Then must be at most Limit.
type Rule struct {
	Text   string  `json:"text"`
	Kind   string  `json:"kind"`
	If     string  `json:"if"`
	Equals string  `json:"equals,omitempty"`
	Then   string  `json:"then"`
	Limit  float64 `json:"limit"`
}

// Task is one new endpoint.
type Task struct {
	Name      string   `json:"name"`
	Method    string   `json:"method"`
	Path      string   `json:"path"`
	Fields    []Field  `json:"fields"`
	Rules     []Rule   `json:"rules"`
	Operation string   `json:"operation"`
	Payload   []string `json:"payload"`
	Attempts  int      `json:"attempts"`
}

var resources = []string{
	"shipments", "invoices", "refunds", "coupons", "subscriptions", "tickets", "bookings", "transfers",
	"reviews", "payouts", "orders", "returns", "deliveries", "quotes", "claims", "reservations",
	"memberships", "donations", "rentals", "appointments", "vouchers", "pickups", "deposits", "repairs",
	"inspections", "enrolments", "licences", "permits", "contracts", "estimates", "leases", "transfers-abroad",
	"gift-cards", "loyalty-points", "parcels", "tours", "seminars", "trials", "warranties", "adjustments",
	"chargebacks", "allocations", "assignments", "batches", "campaigns", "credits", "disputes", "exports",
	"imports", "invitations", "settlements", "renewals", "upgrades",
}

// The task list: 8 examples that every arm starts with, 5 pilot tasks, then 40 main tasks.
const (
	Seed     = 20261210
	Examples = 8
	Pilot    = 5
	Main     = 40
)

// All returns every task, in order: examples, pilot, main.
func All() []Task { return Generate(Seed, Examples+Pilot+Main) }

var verbs = []string{"create", "request", "schedule", "register", "issue"}

var countries = []string{"DE", "BR", "PT", "FR", "ES", "IT", "NL"}

func number(value float64) *float64 { return &value }

// Generate writes count tasks from a seed. The same seed gives the same tasks.
func Generate(seed int64, count int) []Task {
	random := rand.New(rand.NewSource(seed))
	tasks := make([]Task, 0, count)
	for index := 0; index < count; index++ {
		resource := resources[index%len(resources)]
		verb := verbs[random.Intn(len(verbs))]
		tasks = append(tasks, generateTask(random, verb, resource))
	}
	return tasks
}

func generateTask(random *rand.Rand, verb string, resource string) Task {
	singular := Singular(resource)
	identifier := Field{Name: camel(singular) + "Reference", Type: "string", Required: true}
	amountMax := float64(50 * (1 + random.Intn(20)))
	amount := Field{Name: pick(random, []string{"amount", "weightKg", "quantity", "durationHours", "seats"}), Type: "number", Required: true, Min: number(1), Max: number(amountMax)}
	flag := Field{Name: pick(random, []string{"express", "priority", "insured", "recurring", "international"}), Type: "boolean"}
	shuffled := append([]string(nil), countries...)
	random.Shuffle(len(shuffled), func(left, right int) { shuffled[left], shuffled[right] = shuffled[right], shuffled[left] })
	enum := shuffled[:3+random.Intn(3)]
	sort.Strings(enum)
	country := Field{Name: pick(random, []string{"country", "region", "market"}), Type: "string", Required: true, Enum: enum}
	fields := []Field{identifier, amount, flag, country}
	if random.Intn(2) == 0 {
		fields = append(fields, Field{Name: "notes", Type: "string"})
	}
	limit := float64(int(amountMax * (0.3 + 0.4*random.Float64())))
	if limit < 2 {
		limit = 2
	}
	rules := []Rule{
		{Text: fmt.Sprintf("%s must not be true when %s is more than %v", flag.Name, amount.Name, limit), Kind: "forbidden-above", If: amount.Name, Then: flag.Name, Limit: limit},
		{Text: fmt.Sprintf("when %s is %s, %s must be at most %v", country.Name, enum[0], amount.Name, limit), Kind: "max-when", If: country.Name, Equals: enum[0], Then: amount.Name, Limit: limit},
	}
	operation := fmt.Sprintf("%s.%s", camel(resource), verb)
	return Task{
		Name:      verb + "-" + singular,
		Method:    "POST",
		Path:      "/" + resource,
		Fields:    fields,
		Rules:     rules,
		Operation: operation,
		Payload:   []string{identifier.Name, amount.Name, flag.Name, country.Name},
		Attempts:  1 + random.Intn(4),
	}
}

// Singular turns a resource name into one item of it.
func Singular(resource string) string {
	switch {
	case strings.HasSuffix(resource, "ies"):
		return strings.TrimSuffix(resource, "ies") + "y"
	case strings.HasSuffix(resource, "ches"), strings.HasSuffix(resource, "shes"), strings.HasSuffix(resource, "sses"):
		return strings.TrimSuffix(resource, "es")
	default:
		return strings.TrimSuffix(resource, "s")
	}
}

// Package is the Go package name of a task's endpoint.
func (task Task) Package() string { return strings.ReplaceAll(task.Name, "-", "") }

func pick(random *rand.Rand, options []string) string { return options[random.Intn(len(options))] }

func camel(text string) string {
	parts := strings.Split(text, "-")
	for index := 1; index < len(parts); index++ {
		parts[index] = strings.ToUpper(parts[index][:1]) + parts[index][1:]
	}
	return strings.Join(parts, "")
}

// Text renders a task the way the agent reads it, in plain words.
func (task Task) Text() string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "task: %s\nendpoint: %s %s\nfields (JSON body):\n", task.Name, task.Method, task.Path)
	for _, field := range task.Fields {
		var details []string
		if field.Required {
			details = append(details, "required")
		}
		if field.Min != nil {
			details = append(details, fmt.Sprintf("min %v", *field.Min))
		}
		if field.Max != nil {
			details = append(details, fmt.Sprintf("max %v", *field.Max))
		}
		if len(field.Enum) > 0 {
			details = append(details, "one of "+strings.Join(field.Enum, ", "))
		}
		fmt.Fprintf(&builder, "  %s: %s %s\n", field.Name, field.Type, strings.Join(details, ", "))
	}
	builder.WriteString("rules:\n")
	for _, rule := range task.Rules {
		fmt.Fprintf(&builder, "  - %s\n", rule.Text)
	}
	fmt.Fprintf(&builder, "downstream: operation %q with %s\n", task.Operation, strings.Join(task.Payload, ", "))
	fmt.Fprintf(&builder, "retry: up to %d attempts in total, only when the downstream service is unavailable\n", task.Attempts)
	builder.WriteString("answer: 201 with {\"id\": <the id the downstream service returns>}\n")
	return builder.String()
}
