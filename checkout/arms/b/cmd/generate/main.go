// Command generate is way B's build. For every features/<name>/feature.json it checks the feature's contracts
// against the vocabulary and writes the feature's zz_generated.go; for a feature without contracts it writes a
// contracts.go to fill in. Then it writes service/zz_generated.go, the service with every feature.
//
//	go run ./cmd/generate [features directory] [service directory]
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

func main() {
	slots := flag.Bool("slots", false, "print the vocabulary manifest without generating files")
	flag.Parse()
	features, service := "features", "service"
	if flag.NArg() > 0 {
		features = flag.Arg(0)
	}
	if *slots {
		paths := flag.Args()
		if len(paths) == 0 {
			paths = []string{features}
		}
		manifest, err := slotsManifest(paths)
		if err == nil {
			err = json.NewEncoder(os.Stdout).Encode(manifest)
		}
		if err != nil {
			// A diagnostic write failure cannot change the exit status.
			_, _ = fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if flag.NArg() > 1 {
		service = flag.Arg(1)
	}
	if err := generate(features, service); err != nil {
		// A diagnostic write failure cannot change the exit status.
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// ---- feature.json ---------------------------------------------------------------------------------------------

// Feature is one feature.json.
type Feature struct {
	Kind       string            `json:"kind"`  // http (the default), saga, consumer, projection
	Route      string            `json:"route"` // "POST /payments/{id}/capture"
	Roles      []string          `json:"roles"`
	Status     int               `json:"status"`
	Resource   *Resource         `json:"resource"`
	Work       string            `json:"work"` // steps (the default), apply, claim, process
	Idempotent bool              `json:"idempotent"`
	Optional   bool              `json:"optional"`
	Allowance  *Allowance        `json:"allowance"`
	Capacity   *Capacity         `json:"capacity"`
	Calls      map[string]Policy `json:"calls"`
	Deadline   string            `json:"deadline"`
	Steps      []SagaStep        `json:"steps"`
	Topic      string            `json:"topic"`
	Attempts   int               `json:"attempts"`
	View       string            `json:"view"`

	name string // the folder
}

type Resource struct {
	Table string `json:"table"`
	View  string `json:"view"`
	Param string `json:"param"`
}

func (resource Resource) describe() string {
	if resource.View != "" {
		return "view " + resource.View
	}
	return "row of " + resource.Table
}

type Allowance struct {
	Rate  float64 `json:"rate"`
	Burst float64 `json:"burst"`
}

type Capacity struct {
	Waiting int `json:"waiting"`
	Workers int `json:"workers"`
}

type Policy struct {
	Attempts int    `json:"attempts"`
	Base     string `json:"base"`
	Max      string `json:"max"`
	Timeout  string `json:"timeout"`
	Failures int    `json:"failures"`
	Cooldown string `json:"cooldown"`
}

type SagaStep struct {
	Name  string   `json:"name"`
	After []string `json:"after"`
	Calls string   `json:"calls"`
	Undo  bool     `json:"undo"`
}

var (
	routePattern  = regexp.MustCompile(`^(GET|POST|PUT|PATCH|DELETE) (/[A-Za-z0-9_./{}-]*)$`)
	paramPattern  = regexp.MustCompile(`\{([A-Za-z_][A-Za-z0-9_]*)\}`)
	namePattern   = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	dependencies  = map[string]bool{"provider": true, "carrier": true, "catalogue": true, "fraud": true, "inventory": true}
	errorsInFiles = errors.New("the build stopped")
)

func read(path string) (*Feature, error) {
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	feature := &Feature{}
	if err := decoder.Decode(feature); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	feature.name = filepath.Base(filepath.Dir(path))
	if feature.Kind == "" {
		feature.Kind = "http"
	}
	if feature.Work == "" && (feature.Kind == "http") {
		feature.Work = "steps"
	}
	if problems := feature.check(); len(problems) > 0 {
		return nil, fmt.Errorf("%s:\n  - %s", path, strings.Join(problems, "\n  - "))
	}
	return feature, nil
}

// check finds every mistake in feature.json at once.
func (feature *Feature) check() []string {
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	if !namePattern.MatchString(feature.name) {
		add("the folder name %q must be lower case words joined by -", feature.name)
	}
	params := map[string]bool{}
	switch feature.Kind {
	case "http", "saga":
		match := routePattern.FindStringSubmatch(feature.Route)
		if match == nil {
			add(`route must be a method and a path, like "POST /payments/{id}/capture"`)
		} else {
			for _, each := range paramPattern.FindAllStringSubmatch(match[2], -1) {
				params[each[1]] = true
			}
		}
		if feature.Topic != "" || feature.View != "" || feature.Attempts != 0 {
			add("topic, view and attempts are for consumers and projections")
		}
	case "consumer", "projection":
		if feature.Topic == "" {
			add("a %s needs a topic", feature.Kind)
		}
		if feature.Kind == "projection" && feature.View == "" {
			add("a projection needs a view: the table of its read model")
		}
		if feature.Route != "" || feature.Resource != nil || feature.Roles != nil || feature.Idempotent || feature.Allowance != nil {
			add("route, resource, roles, idempotent and allowance are for HTTP features")
		}
	default:
		add("kind must be http, saga, consumer or projection, not %q", feature.Kind)
	}
	if feature.Kind == "http" {
		switch feature.Work {
		case "steps", "apply", "claim", "process":
		default:
			add("work must be steps, apply, claim or process, not %q", feature.Work)
		}
		if (feature.Work == "apply" || feature.Work == "claim") && (feature.Resource == nil || feature.Resource.Table == "") {
			add("work %q changes a resource: add \"resource\": {\"table\": ..., \"param\": ...}", feature.Work)
		}
		if feature.Work == "process" && (feature.Capacity == nil || feature.Capacity.Waiting < 1 || feature.Capacity.Workers < 1) {
			add("work \"process\" needs \"capacity\": {\"waiting\": n, \"workers\": n}")
		}
		if feature.Work == "process" && (feature.Resource != nil || feature.Idempotent || feature.Optional) {
			add("work \"process\" takes no resource, idempotent or optional")
		}
		if feature.Optional && feature.Idempotent {
			add("an idempotent feature stores its answer, so it cannot be optional")
		}
	} else if feature.Work != "" || feature.Capacity != nil || feature.Optional {
		add("work, capacity and optional are for HTTP features")
	}
	if resource := feature.Resource; resource != nil {
		if (resource.Table == "") == (resource.View == "") {
			add("resource needs a table or a view, not both")
		}
		if !params[resource.Param] {
			add("resource.param %q is not a parameter of the route", resource.Param)
		}
	}
	if feature.Kind == "saga" {
		if feature.Resource != nil {
			add("a saga takes no resource")
		}
		if _, err := time.ParseDuration(feature.Deadline); err != nil {
			add(`a saga needs a deadline, like "10s"`)
		}
		names := map[string]bool{}
		for _, step := range feature.Steps {
			if !namePattern.MatchString(step.Name) || names[step.Name] {
				add("step %q needs a new lower-case name", step.Name)
			}
			names[step.Name] = true
			if step.Calls != "" && !dependencies[step.Calls] {
				add("step %q calls %q, which is not a dependency", step.Name, step.Calls)
			}
		}
		for _, step := range feature.Steps {
			for _, first := range step.After {
				if !names[first] {
					add("step %q comes after %q, which is not a step", step.Name, first)
				}
			}
		}
		if len(feature.Steps) == 0 {
			add("a saga needs steps")
		}
	} else if feature.Deadline != "" || feature.Steps != nil {
		add("deadline and steps are for sagas")
	}
	for dependency, policy := range feature.Calls {
		if !dependencies[dependency] {
			add("calls names %q, which is not a dependency (provider, carrier, catalogue, fraud, inventory)", dependency)
		}
		for _, each := range []string{policy.Base, policy.Max, policy.Timeout, policy.Cooldown} {
			if each == "" {
				continue
			}
			if _, err := time.ParseDuration(each); err != nil {
				add("calls.%s: %q is not a duration, like \"100ms\"", dependency, each)
			}
		}
	}
	if allowance := feature.Allowance; allowance != nil && (allowance.Rate <= 0 || allowance.Burst < 1) {
		add("allowance needs a rate above 0 and a burst of 1 or more")
	}
	return problems
}

// ---- The contracts ------------------------------------------------------------------------------------------------

type declared struct {
	pkg       string
	functions map[string]*ast.FuncDecl
	types     map[string]*ast.TypeSpec
	files     int
}

func parse(dir string) (*declared, error) {
	found := &declared{functions: map[string]*ast.FuncDecl{}, types: map[string]*ast.TypeSpec{}}
	entries, err := os.ReadDir(filepath.Clean(dir))
	if err != nil {
		return nil, err
	}
	files := token.NewFileSet()
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || name == "zz_generated.go" {
			continue
		}
		file, err := parser.ParseFile(files, filepath.Clean(filepath.Join(dir, name)), nil, 0)
		if err != nil {
			return nil, err
		}
		found.files++
		found.pkg = file.Name.Name
		for _, decl := range file.Decls {
			switch decl := decl.(type) {
			case *ast.FuncDecl:
				if decl.Recv == nil {
					found.functions[decl.Name.Name] = decl
				}
			case *ast.GenDecl:
				for _, spec := range decl.Specs {
					if spec, ok := spec.(*ast.TypeSpec); ok {
						found.types[spec.Name.Name] = spec
					}
				}
			}
		}
	}
	return found, nil
}

func typesOf(fields *ast.FieldList) []string {
	var list []string
	if fields == nil {
		return list
	}
	for _, field := range fields.List {
		count := max(len(field.Names), 1)
		for range count {
			list = append(list, types.ExprString(field.Type))
		}
	}
	return list
}

// matches reports whether the declared function has the contract's parameter and result types.
func matches(function *ast.FuncDecl, contract contract) bool {
	want := make([]string, 0, len(contract.params))
	for _, each := range contract.params {
		want = append(want, each.typ)
	}
	return function.Type.TypeParams == nil && equal(typesOf(function.Type.Params), want) && equal(typesOf(function.Type.Results), contract.results)
}

func equal(left []string, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

// bound is one parameter of the request that a field of Input takes.
type bound struct {
	field  string
	path   string
	query  string
	number string // "", "int" or "int64"
}

func binds(spec *ast.TypeSpec, params map[string]bool) ([]bound, []string) {
	var list []bound
	var problems []string
	structure, ok := spec.Type.(*ast.StructType)
	if !ok {
		return nil, []string{"Input must be a struct"}
	}
	for _, field := range structure.Fields.List {
		if field.Tag == nil || len(field.Names) != 1 {
			continue
		}
		tag := reflect.StructTag(strings.Trim(field.Tag.Value, "`"))
		path, query := tag.Get("path"), tag.Get("query")
		if path == "" && query == "" {
			continue
		}
		each := bound{field: field.Names[0].Name, path: path, query: query}
		switch types.ExprString(field.Type) {
		case "string":
		case "int", "int64":
			each.number = types.ExprString(field.Type)
		default:
			problems = append(problems, fmt.Sprintf("Input.%s: a path or query parameter must be a string, an int or an int64", each.field))
			continue
		}
		if path != "" && !params[path] {
			problems = append(problems, fmt.Sprintf("Input.%s: %q is not a parameter of the route", each.field, path))
			continue
		}
		list = append(list, each)
	}
	return list, problems
}

// ---- Generating --------------------------------------------------------------------------------------------------

func generate(featuresDir string, serviceDir string) error {
	paths, err := filepath.Glob(filepath.Clean(filepath.Join(featuresDir, "*", "feature.json")))
	if err != nil {
		return err
	}
	sort.Strings(paths)
	var failures []string
	var mounted []mount
	topics, routes := map[string]string{}, map[string]string{}
	for _, path := range paths {
		feature, err := read(path)
		if err != nil {
			failures = append(failures, err.Error())
			continue
		}
		dir := filepath.Dir(path)
		if other := routes[feature.Route]; feature.Route != "" && other != "" {
			failures = append(failures, fmt.Sprintf("%s: %s already answers %s", path, other, feature.Route))
		}
		if other := topics[feature.Topic]; feature.Topic != "" && other != "" {
			failures = append(failures, fmt.Sprintf("%s: %s already consumes %s", path, other, feature.Topic))
		}
		routes[feature.Route], topics[feature.Topic] = feature.name, feature.name
		pkg, err := build(dir, feature)
		if err != nil {
			failures = append(failures, err.Error())
			continue
		}
		mounted = append(mounted, mount{dir: dir, pkg: pkg})
	}
	if len(failures) > 0 {
		return fmt.Errorf("%w:\n%s", errorsInFiles, strings.Join(failures, "\n"))
	}
	return writeService(serviceDir, mounted)
}

type mount struct {
	dir string
	pkg string
}

// build checks one feature's contracts and writes its zz_generated.go. Without contracts, it writes the stub.
func build(dir string, feature *Feature) (string, error) {
	kinds, contracts := feature.contracts()
	found, err := parse(dir)
	if err != nil {
		return "", err
	}
	if found.files == 0 {
		found.pkg = strings.ReplaceAll(feature.name, "-", "")
		if writeError := write(filepath.Join(dir, "contracts.go"), stub(found.pkg, feature, kinds, contracts)); writeError != nil {
			return "", writeError
		}
		if found, err = parse(dir); err != nil {
			return "", err
		}
	}
	var problems []string
	for _, each := range kinds {
		if found.types[each.name] == nil {
			problems = append(problems, fmt.Sprintf("type %s is missing. %s", each.name, each.doc))
		}
	}
	present := map[string]bool{}
	for _, each := range contracts {
		if found.types[each.name] != nil {
			problems = append(problems, fmt.Sprintf("type %s has the name of the contract %s. Give the type another name.", each.name, each.name))
			continue
		}
		function := found.functions[each.name]
		switch {
		case function == nil && each.required:
			problems = append(problems, fmt.Sprintf("%s is missing. %s\n      Declare it as: %s", each.name, each.doc, each.signature()))
		case function == nil:
		case !matches(function, each):
			problems = append(problems, fmt.Sprintf("%s has the wrong signature.\n      Declare it as: %s", each.name, each.signature()))
		default:
			present[each.name] = true
		}
	}
	var bounds []bound
	if input := found.types["Input"]; input != nil {
		params := map[string]bool{}
		for _, each := range paramPattern.FindAllStringSubmatch(feature.Route, -1) {
			params[each[1]] = true
		}
		var more []string
		bounds, more = binds(input, params)
		problems = append(problems, more...)
	}
	if len(problems) > 0 {
		return "", fmt.Errorf("%s (feature %s):\n  - %s", dir, feature.name, strings.Join(problems, "\n  - "))
	}
	return found.pkg, write(filepath.Join(dir, "zz_generated.go"), wiring(found.pkg, feature, present, bounds))
}

func write(path string, source string) error {
	formatted, err := format.Source([]byte(source))
	if err != nil {
		return fmt.Errorf("%s: the build wrote code that does not parse (a bug in the build): %w\n%s", path, err, source)
	}
	return os.WriteFile(filepath.Clean(path), formatted, 0o600)
}

const header = "// Code generated by cmd/generate from feature.json. DO NOT EDIT.\n\n"

// imports returns the import block that the code uses.
func imports(code string) string {
	all := []struct{ name, path string }{
		{"context", "context"}, {"errors", "errors"}, {"http", "net/http"}, {"time", "time"},
		{"factory", "github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory"},
		{"platform", "github.com/fernandocamargo/contracts-experiment/checkout/platform"},
	}
	text := []byte("import (\n")
	local := false
	for _, each := range all {
		if !strings.Contains(code, each.name+".") {
			continue
		}
		if strings.Contains(each.path, ".") && !local {
			local = true
			text = append(text, '\n')
		}
		text = fmt.Appendf(text, "\t%q\n", each.path)
	}
	return string(append(text, ")\n\n"...))
}

func duration(text string) string {
	if text == "" {
		return "0"
	}
	// Feature validation already checked each duration.
	value, _ := time.ParseDuration(text)
	switch {
	case value%time.Second == 0:
		return fmt.Sprintf("%d * time.Second", value/time.Second)
	case value%time.Millisecond == 0:
		return fmt.Sprintf("%d * time.Millisecond", value/time.Millisecond)
	}
	return fmt.Sprintf("time.Duration(%d)", value)
}

func policies(calls map[string]Policy) string {
	if len(calls) == 0 {
		return ""
	}
	names := make([]string, 0, len(calls))
	for name := range calls {
		names = append(names, name)
	}
	sort.Strings(names)
	text := []byte("Policies: map[string]factory.Policy{\n")
	for _, name := range names {
		policy := calls[name]
		text = fmt.Appendf(text, "%q: {Attempts: %d, Base: %s, Max: %s, Timeout: %s, Failures: %d, Cooldown: %s},\n", name,
			policy.Attempts, duration(policy.Base), duration(policy.Max), duration(policy.Timeout), policy.Failures, duration(policy.Cooldown))
	}
	return string(append(text, "},\n"...))
}

func strings_(list []string) string {
	if list == nil {
		return "nil"
	}
	quoted := make([]string, len(list))
	for index, each := range list {
		quoted[index] = fmt.Sprintf("%q", each)
	}
	return "[]string{" + strings.Join(quoted, ", ") + "}"
}

func bind(bounds []bound) string {
	if len(bounds) == 0 {
		return ""
	}
	text := []byte("Bind: func(input *Input, request *http.Request) error {\n")
	for _, each := range bounds {
		if each.number == "" {
			text = fmt.Appendf(text, "input.%s = factory.Text(request, %q, %q)\n", each.field, each.path, each.query)
			continue
		}
		text = fmt.Appendf(text, "if number, err := factory.Number(request, %q, %q); err != nil {\nreturn err\n} else {\ninput.%s = %s(number)\n}\n",
			each.path, each.query, each.field, each.number)
	}
	return string(append(text, "return nil\n},\n"...))
}

func common(feature *Feature) string {
	text := fmt.Sprintf("Name: %q,\nRoute: %q,\nRoles: %s,\n", feature.name, feature.Route, strings_(feature.Roles))
	if feature.Status != 0 {
		text += fmt.Sprintf("Status: %d,\n", feature.Status)
	}
	if allowance := feature.Allowance; allowance != nil {
		text += fmt.Sprintf("Allowance: &factory.Allowance{Rate: %v, Burst: %v},\n", allowance.Rate, allowance.Burst)
	}
	return text
}

// wiring is the feature's zz_generated.go: the settings of feature.json and the contracts, handed to the runtime.
func wiring(pkg string, feature *Feature, present map[string]bool, bounds []bound) string {
	var body string
	optional := func(name string) string {
		if present[name] {
			return fmt.Sprintf("%s: %s,\n", name, name)
		}
		return ""
	}
	switch feature.Kind {
	case "consumer":
		body = fmt.Sprintf("return factory.Subscribe(runtime, service, factory.Subscriber[Event]{\nName: %q,\nTopic: %q,\nAttempts: %d,\n%sIdentify: Identify,\nHandle: Handle,\n%s%s})\n",
			feature.name, feature.Topic, max(feature.Attempts, 1), policies(feature.Calls), optional("Poison"), optional("Transient"))
	case "projection":
		body = fmt.Sprintf("return factory.Follow(runtime, service, factory.Projection[Event, View]{\nName: %q,\nTopic: %q,\nView: %q,\nAttempts: %d,\nOrder: Order,\nProject: Project,\n%s})\n",
			feature.name, feature.Topic, feature.View, max(feature.Attempts, 1), optional("Poison"))
	case "saga":
		transient := "nil"
		if present["Transient"] {
			transient = "Transient"
		}
		var steps []byte
		for _, step := range feature.Steps {
			undo := "nil"
			if step.Undo {
				undo = "Undo" + pascal(step.Name)
			}
			dependency := step.Calls
			if dependency == "" {
				dependency = feature.name + "/" + step.Name // a step that calls no service gets its own breaker
			}
			steps = fmt.Appendf(steps, "factory.SagaStep(runtime, %q, %s, %q, policies, %s, %s, %s),\n", step.Name, strings_(step.After), dependency, transient, "Step"+pascal(step.Name), undo)
		}
		calls := strings.TrimSuffix(strings.TrimPrefix(policies(feature.Calls), "Policies: "), ",\n")
		if calls == "" {
			calls = "map[string]factory.Policy{}"
		}
		body = fmt.Sprintf("policies := %s\nreturn factory.ServeSaga(runtime, service, factory.SagaEndpoint[Input, State, Output]{\n%sDeadline: %s,\n%sValidate: Validate,\nAuthorize: Authorize,\nSame: Same,\nBegin: Begin,\nSteps: []factory.Step[State]{\n%s},\nFinish: Finish,\n})\n",
			calls, common(feature), duration(feature.Deadline), bind(bounds), steps)
	default:
		resource, output := "struct{}", "Output"
		if feature.Resource != nil {
			resource = "Resource"
		}
		if feature.Work == "process" {
			output = "struct{}"
		}
		text := common(feature)
		if source := feature.Resource; source != nil {
			if source.Table != "" {
				text += fmt.Sprintf("Resource: &factory.Source{Table: %q, Param: %q},\n", source.Table, source.Param)
			} else {
				text += fmt.Sprintf("Resource: &factory.Source{View: %q, Param: %q},\n", source.View, source.Param)
			}
		}
		if feature.Idempotent {
			text += "Idempotent: true,\nSame: Same,\n"
		}
		if capacity := feature.Capacity; capacity != nil {
			text += fmt.Sprintf("Capacity: &factory.Capacity{Waiting: %d, Workers: %d},\n", capacity.Waiting, capacity.Workers)
		}
		text += policies(feature.Calls) + bind(bounds) + "Validate: Validate,\n"
		if feature.Resource != nil {
			text += "Authorize: Authorize,\n"
		} else {
			text += "Authorize: func(caller platform.Identity, _ struct{}, input Input) error { return Authorize(caller, input) },\n"
		}
		text += optional("Transient")
		if present["Optional"] && feature.Resource == nil {
			text += "Optional: func(ctx context.Context, services factory.Services, _ struct{}, input Input, output *Output) error { return Optional(ctx, services, input, output) },\n"
		} else {
			text += optional("Optional")
		}
		switch feature.Work {
		case "apply":
			text += "Apply: Apply,\n"
		case "claim":
			text += "Claim: Claim,\n"
		case "process":
			text += "Process: Process,\n"
		default:
			if feature.Resource != nil {
				text += "Steps: Steps,\n"
			} else {
				text += "Steps: func(ctx context.Context, env factory.Env, _ struct{}, input Input) (Output, error) { return Steps(ctx, env, input) },\n"
			}
		}
		body = fmt.Sprintf("return factory.Serve(runtime, service, factory.Endpoint[Input, %s, %s]{\n%s})\n", resource, output, text)
	}
	code := fmt.Sprintf("// Mount adds the feature to a service.\nfunc Mount(runtime *factory.Runtime, service *factory.Service) error {\n%s}\n\n", body) +
		"// NewService is the feature alone, as its tests build it.\nfunc NewService(deps platform.Dependencies) platform.Service {\nreturn factory.Build(deps, Mount)\n}\n"
	return header + "package " + pkg + "\n\n" + imports(code) + code
}

// stub is the contracts.go of a new feature: every type and contract, with its decision, to fill in.
func stub(pkg string, feature *Feature, kinds []kind, contracts []contract) string {
	var code []byte
	for _, each := range kinds {
		code = fmt.Appendf(code, "// %s\ntype %s struct{}\n\n", each.doc, each.name)
	}
	for _, each := range contracts {
		if !each.required {
			continue
		}
		code = fmt.Appendf(code, "// %s\n%s {\n%s\n}\n\n", each.doc, each.signature(), each.stub)
	}
	intro := fmt.Sprintf("// Package %s holds the decisions of the feature %s. The build calls them (see REFERENCE.md).\n// Fill in every function, and keep the signatures.\n", pkg, feature.name)
	source := string(code)
	return intro + "package " + pkg + "\n\n" + imports(source) + source
}

func pascal(name string) string {
	var text strings.Builder
	upper := true
	for _, each := range name {
		if each == '-' {
			upper = true
			continue
		}
		if upper {
			each = unicode.ToUpper(each)
			upper = false
		}
		text.WriteRune(each)
	}
	return text.String()
}

// ---- The service ------------------------------------------------------------------------------------------------

func module(start string) (string, string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", "", err
	}
	for {
		raw, readError := os.ReadFile(filepath.Clean(filepath.Join(dir, "go.mod")))
		if readError == nil {
			for _, line := range strings.Split(string(raw), "\n") {
				if strings.HasPrefix(line, "module ") {
					return strings.TrimSpace(strings.TrimPrefix(line, "module ")), dir, nil
				}
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", "", errors.New("no go.mod above " + start)
		}
		dir = parent
	}
}

func writeService(serviceDir string, mounted []mount) error {
	if err := os.MkdirAll(filepath.Clean(serviceDir), 0o750); err != nil {
		return err
	}
	modulePath, root, err := module(serviceDir)
	if err != nil {
		return err
	}
	imported := []byte("import (\n\t\"github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory\"\n\t\"github.com/fernandocamargo/contracts-experiment/checkout/platform\"\n")
	var list []byte
	used := map[string]int{}
	for _, each := range mounted {
		absolute, err := filepath.Abs(each.dir)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, absolute)
		if err != nil {
			return err
		}
		alias := each.pkg
		if used[alias] > 0 {
			alias = fmt.Sprintf("%s%d", alias, used[each.pkg])
		}
		used[each.pkg]++
		imported = fmt.Appendf(imported, "\t%s %q\n", alias, modulePath+"/"+filepath.ToSlash(relative))
		list = fmt.Appendf(list, "\t\t%s.Mount,\n", alias)
	}
	code := header + "// Package service is the checkout service: every feature, on one runtime.\npackage service\n\n" + string(imported) + ")\n\n" +
		"// NewService returns the service with every feature.\nfunc NewService(deps platform.Dependencies) platform.Service {\n\treturn factory.Build(deps,\n" + string(list) + "\t)\n}\n"
	return write(filepath.Join(serviceDir, "zz_generated.go"), code)
}
