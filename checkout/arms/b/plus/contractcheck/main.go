// Command contractcheck is way B+'s linter. Each rule is one "mistake to avoid" of REFERENCE.md, so it knows the
// framework's contracts and no task. It reads each feature folder's contracts (every .go file except the generated
// wiring and tests) and prints one line per finding:
//
//	file:line: [Bnn] the mistake | FIX: what to do (REFERENCE.md part)
//
// It exits 1 when it finds anything.
//
//	contractcheck <features dir>
package main

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Finding is one mistake.
type Finding struct {
	Position token.Position
	Rule     string
	Message  string
	Fix      string
}

func (finding Finding) String() string {
	return fmt.Sprintf("%s: [%s] %s | FIX: %s", finding.Position, finding.Rule, finding.Message, finding.Fix)
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: contractcheck <features dir>")
		os.Exit(2)
	}
	findings, err := Check(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	for _, finding := range findings {
		fmt.Println(finding)
	}
	if len(findings) > 0 {
		os.Exit(1)
	}
}

// Check reads every feature folder under dir.
func Check(dir string) ([]Finding, error) {
	folders, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	stubs, err := generatedStubs(abs, folders)
	if err != nil {
		return nil, err
	}
	var findings []Finding
	for _, folder := range folders {
		if !folder.IsDir() {
			continue
		}
		more, err := checkFolder(filepath.Join(dir, folder.Name()), stubs[filepath.Join(abs, folder.Name())])
		if err != nil {
			return nil, err
		}
		findings = append(findings, more...)
	}
	sort.SliceStable(findings, func(left, right int) bool {
		return findings[left].Position.String() < findings[right].Position.String()
	})
	return findings, nil
}

type feature struct {
	Resource *struct {
		Table string `json:"table"`
	} `json:"resource"`
}

func checkFolder(dir string, slots []stubSlot) ([]Finding, error) {
	var spec feature
	if raw, err := os.ReadFile(filepath.Join(dir, "feature.json")); err == nil {
		_ = json.Unmarshal(raw, &spec)
	}
	table := ""
	if spec.Resource != nil {
		table = spec.Resource.Table
	}
	stubs, err := unfinishedBodies(slots)
	if err != nil {
		return nil, err
	}
	paths, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	files := token.NewFileSet()
	var findings []Finding
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") || strings.HasSuffix(path, "zz_generated.go") {
			continue
		}
		file, err := parser.ParseFile(files, path, nil, 0)
		if err != nil {
			continue // the compiler reports it
		}
		findings = append(findings, checkFile(files, file, table)...)
		for _, decl := range file.Decls {
			function, ok := decl.(*ast.FuncDecl)
			if !ok || function.Recv != nil || function.Body == nil {
				continue
			}
			if stub, ok := stubs[function.Name.Name]; ok && bodySyntax(function.Body) == stub {
				findings = append(findings, Finding{files.Position(function.Pos()), "B07",
					"a contract is still a stub ('not decided yet')", "write its decision (REFERENCE.md)."})
			}
		}
	}
	return findings, nil
}

var plumbing = map[string]string{
	"time.Now": "time outside the Clock", "time.Since": "time outside the Clock", "time.Sleep": "a wait outside the Clock",
	"time.After": "a wait outside the Clock", "time.NewTimer": "a timer", "time.NewTicker": "a timer", "time.Tick": "a timer",
	"http.Get": "a direct HTTP call", "http.Post": "a direct HTTP call", "http.NewRequest": "a direct HTTP call",
	"http.DefaultClient": "a direct HTTP client", "http.Client": "an HTTP client",
	"log.Print": "a log call", "log.Printf": "a log call", "log.Println": "a log call", "fmt.Print": "printing",
	"fmt.Printf": "printing", "fmt.Println": "printing", "slog.Info": "a log call", "slog.Error": "a log call", "slog.Warn": "a log call",
	"platform.Scoped": "a second tenant scope", "sync.Mutex": "a lock of your own", "sync.RWMutex": "a lock of your own",
	"sync.WaitGroup": "goroutines of your own",
}

var services = map[string]bool{"Provider": true, "Carrier": true, "Catalogue": true, "Fraud": true, "Inventory": true}

func checkFile(files *token.FileSet, file *ast.File, table string) []Finding {
	var findings []Finding
	add := func(node ast.Node, rule string, message string, fix string) {
		findings = append(findings, Finding{files.Position(node.Pos()), rule, message, fix})
	}
	// B01: no plumbing anywhere in the contracts.
	ast.Inspect(file, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.GoStmt:
			add(node, "B01", "a goroutine in a contract", "the build runs work in parallel and in the background (Part 1.1)")
		case *ast.SelectorExpr:
			if name, ok := node.X.(*ast.Ident); ok {
				if what, found := plumbing[name.Name+"."+node.Sel.Name]; found {
					add(node, "B01", what+" in a contract ("+name.Name+"."+node.Sel.Name+")", "remove it: the build does this; time comes from env.Clock (Part 1.1)")
				}
			}
			if node.Sel.Name == "Lock" {
				add(node, "B01", "a lock in a contract", `use "work": "claim"; the build holds the lock (Part 2.8)`)
			}
			if node.Sel.Name == "Publish" {
				if name, ok := node.X.(*ast.SelectorExpr); ok && name.Sel.Name == "Queue" {
					add(node, "B01", "Queue.Publish in a contract", "use env.Publish: the event goes out after the commit (Part 1.4)")
				}
			}
		}
		return true
	})
	for _, decl := range file.Decls {
		function, ok := decl.(*ast.FuncDecl)
		if !ok || function.Recv != nil || function.Body == nil {
			continue
		}
		name := function.Name.Name
		// B02: Apply and Claim return the resource; the build writes it.
		if (name == "Apply" || name == "Claim") && table != "" {
			ast.Inspect(function.Body, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if ok && method(call) == "Put" && len(call.Args) > 0 && literal(call.Args[0]) == table {
					add(call, "B02", name+" writes its own resource", "return the changed resource: the build writes it with the version check or the lock (Part 2.7, 2.8)")
				}
				return true
			})
		}
		// B03: Project reads and calls nothing.
		if name == "Project" {
			ast.Inspect(function.Body, func(node ast.Node) bool {
				if call, ok := node.(*ast.CallExpr); ok {
					switch method(call) {
					case "Get", "Put", "Delete", "Scan", "Publish", "Now":
						add(call, "B03", "Project reads, writes or asks the time", "use only the view and the event, so a replay gives the same view (Part 5.3)")
					}
				}
				return true
			})
		}
		// B04: a saga step gives its key to the service.
		if strings.HasPrefix(name, "Step") && len(function.Type.Params.List) == 4 && !uses(function.Body, keyName(function)) && callsEffect(function.Body) {
			add(function, "B04", name+" calls a service without its key", "give key to the service as the call's idempotency key, or it can charge twice after a crash (Part 3.3)")
		}
		// B05: no retry loop around a service call.
		ast.Inspect(function.Body, func(node ast.Node) bool {
			if loop, ok := node.(*ast.ForStmt); ok && callsService(loop.Body) && hasErrCheck(loop.Body) {
				add(loop, "B05", "a retry loop around a service call", `remove it: the build retries by "calls" in feature.json, with backoff and the breaker (Part 2.11)`)
			}
			return true
		})
		// B06: an answer never holds an internal error text.
		ast.Inspect(function.Body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			if selector, ok := call.Fun.(*ast.SelectorExpr); ok {
				if pkg, ok := selector.X.(*ast.Ident); ok && pkg.Name == "factory" {
					for _, argument := range call.Args {
						if mentionsErrorText(argument) {
							add(call, "B06", "an internal error text in an answer", "write the message for the caller; return the error itself when it is not the caller's (Part 1.3)")
						}
					}
				}
			}
			return true
		})
	}
	return findings
}

func method(call *ast.CallExpr) string {
	if selector, ok := call.Fun.(*ast.SelectorExpr); ok {
		return selector.Sel.Name
	}
	return ""
}

func literal(expr ast.Expr) string {
	if basic, ok := expr.(*ast.BasicLit); ok && basic.Kind == token.STRING {
		return strings.Trim(basic.Value, "\"`")
	}
	return ""
}

func keyName(function *ast.FuncDecl) string {
	field := function.Type.Params.List[2]
	if len(field.Names) == 1 {
		return field.Names[0].Name
	}
	return "key"
}

func uses(body *ast.BlockStmt, name string) bool {
	found := false
	ast.Inspect(body, func(node ast.Node) bool {
		if ident, ok := node.(*ast.Ident); ok && ident.Name == name {
			found = true
		}
		return !found
	})
	return found
}

// callsService reports a call like services.Provider.Authorize(...) or env.Carrier.Label(...).
func callsService(node ast.Node) bool {
	found := false
	ast.Inspect(node, func(node ast.Node) bool {
		if call, ok := node.(*ast.CallExpr); ok {
			if selector, ok := call.Fun.(*ast.SelectorExpr); ok {
				if inner, ok := selector.X.(*ast.SelectorExpr); ok && services[inner.Sel.Name] {
					found = true
				}
			}
		}
		return !found
	})
	return found
}

// effects are the service calls that change something: running one twice without its key charges or books twice.
var effects = map[string]bool{"Authorize": true, "Capture": true, "Refund": true, "Void": true, "Label": true, "Cancel": true, "Reserve": true, "Release": true}

func callsEffect(node ast.Node) bool {
	found := false
	ast.Inspect(node, func(node ast.Node) bool {
		if call, ok := node.(*ast.CallExpr); ok {
			if selector, ok := call.Fun.(*ast.SelectorExpr); ok && effects[selector.Sel.Name] {
				if inner, ok := selector.X.(*ast.SelectorExpr); ok && services[inner.Sel.Name] {
					found = true
				}
			}
		}
		return !found
	})
	return found
}

func hasErrCheck(node ast.Node) bool {
	found := false
	ast.Inspect(node, func(node ast.Node) bool {
		if binary, ok := node.(*ast.BinaryExpr); ok && binary.Op == token.NEQ {
			if ident, ok := binary.X.(*ast.Ident); ok && ident.Name == "err" {
				found = true
			}
		}
		return !found
	})
	return found
}

func mentionsErrorText(node ast.Node) bool {
	found := false
	ast.Inspect(node, func(node ast.Node) bool {
		if selector, ok := node.(*ast.SelectorExpr); ok && selector.Sel.Name == "Error" {
			found = true
		}
		if ident, ok := node.(*ast.Ident); ok && ident.Name == "err" {
			found = true
		}
		return !found
	})
	return found
}
