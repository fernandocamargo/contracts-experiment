// Package tasks makes the experiment's tasks from a seed: real checkout features, the same for both ways of
// working. Each task has the text that the agent reads, and way B's feature.json, which says the same facts in the
// factory's form. The hidden tests (package hidden) read the same task to know what to check.
//
// A family is a kind of feature with one main concern. Its variants differ in their domain, their rules and their
// numbers, as features of one kind differ in a real team.
package tasks

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"sort"
	"strings"
)

// Task is one feature to build.
type Task struct {
	ID       string         `json:"id"`     // family-n
	Family   string         `json:"family"` // the main concern
	Name     string         `json:"name"`   // the feature's folder
	Title    string         `json:"title"`
	Concerns []string       `json:"concerns"`
	Text     string         `json:"text"`    // task.md, for the agent
	Feature  map[string]any `json:"feature"` // way B's feature.json
	// Extra holds way B's other feature folders of the task, by folder name: a projection's read route, for example.
	// Way A writes the whole task in one package.
	Extra  map[string]map[string]any `json:"extra,omitempty"`
	Params json.RawMessage           `json:"params"` // the family's numbers and names, for the hidden tests
}

// Family makes its tasks.
type Family struct {
	Name  string
	Make  func(random *rand.Rand) []Task
	Order int
}

var families = map[string]Family{}

func register(family Family) { families[family.Name] = family }

// Seed is the experiment's seed. Anyone can rebuild every task from it.
const Seed = 20261211

// All returns every task, in a fixed order.
func All() []Task {
	names := make([]string, 0, len(families))
	for name := range families {
		names = append(names, name)
	}
	sort.Slice(names, func(left, right int) bool {
		if families[names[left]].Order != families[names[right]].Order {
			return families[names[left]].Order < families[names[right]].Order
		}
		return names[left] < names[right]
	})
	var all []Task
	for _, name := range names {
		random := rand.New(rand.NewSource(Seed + int64(families[name].Order)))
		for index, task := range families[name].Make(random) {
			task.ID = fmt.Sprintf("%s-%d", name, index+1)
			task.Family = name
			all = append(all, task)
		}
	}
	return all
}

// Find returns one task by its id.
func Find(id string) (Task, bool) {
	for _, task := range All() {
		if task.ID == id {
			return task, true
		}
	}
	return Task{}, false
}

// Decode reads a task's params.
func Decode[P any](task Task) P {
	var params P
	if err := json.Unmarshal(task.Params, &params); err != nil {
		panic(fmt.Sprintf("task %s: %v", task.ID, err))
	}
	return params
}

func encode(value any) json.RawMessage {
	encoded, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return encoded
}

func pretty(value any) string {
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		panic(err)
	}
	return string(encoded)
}

// ---- Settings shared by families -----------------------------------------------------------------------------------

// Policy is how a feature calls one service: the same numbers go to the text and to feature.json.
type Policy struct {
	Service  string `json:"service"`
	Attempts int    `json:"attempts"`
	BaseMS   int    `json:"baseMs"`
	MaxMS    int    `json:"maxMs"`
	Timeout  int    `json:"timeoutMs"`
	Failures int    `json:"failures"`
	Cooldown int    `json:"cooldownS"`
}

func policy(random *rand.Rand, service string) Policy {
	return Policy{Service: service, Attempts: 2 + random.Intn(3), BaseMS: []int{50, 100, 200}[random.Intn(3)], MaxMS: 1000,
		Timeout: 2000, Failures: 3 + random.Intn(4), Cooldown: []int{10, 30, 60}[random.Intn(3)]}
}

func (policy Policy) feature() map[string]any {
	return map[string]any{policy.Service: map[string]any{
		"attempts": policy.Attempts, "base": fmt.Sprintf("%dms", policy.BaseMS), "max": fmt.Sprintf("%dms", policy.MaxMS),
		"timeout": fmt.Sprintf("%dms", policy.Timeout), "failures": policy.Failures, "cooldown": fmt.Sprintf("%ds", policy.Cooldown),
	}}
}

func (policy Policy) text() string {
	return fmt.Sprintf("Call the %s with at most %d attempts in total. Retry only `platform.ErrUnavailable` and `platform.ErrTimeout`. "+
		"Wait %d ms before the first retry, and double each wait up to %d ms. Add jitter to each wait: a random part of up to half the wait. Give each attempt %d ms. "+
		"After %d failures in a row, open the circuit breaker for %d s: calls fail at once with 503, then one trial call decides. "+
		"Every failed attempt counts toward the breaker, so it can open before the last attempt.",
		policy.Service, policy.Attempts, policy.BaseMS, policy.MaxMS, policy.Timeout, policy.Failures, policy.Cooldown)
}

// who describes the roles that may call.
func who(roles []string) string {
	switch len(roles) {
	case 0:
		return "any signed-in caller"
	case 1:
		return "callers with the role `" + roles[0] + "`"
	}
	quoted := make([]string, len(roles))
	for index, role := range roles {
		quoted[index] = "`" + role + "`"
	}
	return "callers with the role " + strings.Join(quoted[:len(quoted)-1], ", ") + " or " + quoted[len(quoted)-1]
}

// common is the part of every HTTP task's text that both ways share: where the code goes, and the rules that apply.
const common = `
## Where it goes

Write the feature as one Go package in the feature's folder. The package exports:

    func NewService(deps platform.Dependencies) platform.Service

Follow every rule in checkout/TEAM-RULES.md. The rules about identity, tenants, errors, traces and logs apply to
every feature, also when this text does not repeat them. In particular:

- An error answer is JSON: {"error": "<a message for the caller>"}.
- A body that is not valid JSON, or a field of the wrong type, gets 400.
- A failure of the store gets an answer of 500 or more, and changes nothing.
- The one log line of a request has the trace id, and the tenant in the field "tenant".
`

// an puts "a" or "an" before a noun.
func an(noun string) string {
	if strings.ContainsRune("aeiou", rune(noun[0])) {
		return "an " + noun
	}
	return "a " + noun
}

func capital(text string) string { return strings.ToUpper(text[:1]) + text[1:] }
