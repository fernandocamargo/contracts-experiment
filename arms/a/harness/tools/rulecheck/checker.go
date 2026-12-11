// Package rulecheck implements a zero-dependency Go AST static analyzer for checkout/TEAM-RULES.md.
// Every finding reports file:line, rule number, violation, and a concrete fix hint.
package rulecheck

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Finding is one team-rule violation found by static analysis.
type Finding struct {
	File    string
	Line    int
	Rule    string
	Message string
	Fix     string
}

func (f Finding) String() string {
	return fmt.Sprintf("%s:%d: [%s] %s | FIX: %s", f.File, f.Line, f.Rule, f.Message, f.Fix)
}

var sensitiveKeys = map[string]bool{
	"token":         true,
	"authorization": true,
	"card":          true,
	"cardnumber":    true,
	"card_number":   true,
	"pan":           true,
	"cvv":           true,
	"secret":        true,
	"password":      true,
	"apikey":        true,
	"api_key":       true,
}

var txMethods = map[string]bool{
	"Get":     true,
	"Put":     true,
	"Delete":  true,
	"Lock":    true,
	"Scan":    true,
	"Publish": true,
}

var downstreamMethods = map[string]bool{
	"Authorize":       true,
	"Void":            true,
	"Capture":         true,
	"Refund":          true,
	"Label":           true,
	"Cancel":          true,
	"Track":           true,
	"Reserve":         true,
	"Release":         true,
	"Price":           true,
	"Recommendations": true,
	"Tax":             true,
	"Score":           true,
}

var sagaMutatingMethods = map[string]bool{
	"Reserve":   true,
	"Authorize": true,
	"Label":     true,
}

var sagaStepMutatingMethods = map[string]bool{
	"Reserve":   true,
	"Authorize": true,
	"Capture":   true,
	"Label":     true,
}

var sagaUndoMethods = map[string]bool{
	"Release": true,
	"Void":    true,
	"Cancel":  true,
	"Refund":  true,
}

// CheckDir recursively inspects all non-test Go feature packages under root.
func CheckDir(root string) ([]Finding, error) {
	byDir := map[string][]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			base := d.Name()
			if base == ".git" || base == "vendor" || base == "node_modules" || base == ".opencode" {
				return filepath.SkipDir
			}
			rel, _ := filepath.Rel(root, p)
			relSlash := filepath.ToSlash(rel)
			if relSlash == "checkout/platform" || strings.HasPrefix(relSlash, "checkout/platform/") ||
				relSlash == "arms/a/harness/kit" || strings.HasPrefix(relSlash, "arms/a/harness/kit/") ||
				relSlash == "arms/a/harness/tools" || strings.HasPrefix(relSlash, "arms/a/harness/tools/") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		dir := filepath.Dir(p)
		byDir[dir] = append(byDir[dir], p)
		return nil
	})
	if err != nil {
		return nil, err
	}

	var dirs []string
	for d := range byDir {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)

	var all []Finding
	for _, dir := range dirs {
		files := byDir[dir]
		sort.Strings(files)
		findings, err := CheckFiles(files)
		if err != nil {
			return nil, err
		}
		all = append(all, findings...)
	}
	return all, nil
}

// CheckFiles inspects one Go package's non-test source files.
func CheckFiles(files []string) ([]Finding, error) {
	fset := token.NewFileSet()
	var parsed []*ast.File
	var sources [][]string

	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		file, err := parser.ParseFile(fset, path, raw, parser.ParseComments)
		if err != nil {
			return nil, err
		}
		parsed = append(parsed, file)
		sources = append(sources, strings.Split(string(raw), "\n"))
	}

	return analyzePackage(fset, files, parsed, sources), nil
}

// CheckSource analyzes a single in-memory Go file (useful for unit tests).
func CheckSource(filename string, src string) ([]Finding, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	return analyzePackage(fset, []string{filename}, []*ast.File{file}, [][]string{strings.Split(src, "\n")}), nil
}

type pkgSignals struct {
	hasHTTPHandler      bool
	firstHTTPFile       string
	firstHTTPLine       int
	hasAuth             bool
	hasTrace            bool
	hasLog              bool
	hasTransaction      bool
	firstTxFile         string
	firstTxLine         int
	hasScoped           bool
	hasSharedDirective  bool
	hasUnscopedFinding  bool
	hasTxLock           bool
	hasIdempotencyKey   bool
	firstIdemFile       string
	firstIdemLine       int
	hasIdempotencyRun   bool
	hasDownstreamCall   bool
	firstDownstreamFile string
	firstDownstreamLine int
	hasTimeout          bool
	hasConsumer         bool
	firstConsumerFile   string
	firstConsumerLine   int
	hasProcessOnce      bool
	hasDLQ              bool
	hasPoolOrStop       bool
	usesSagaRunner      bool
	mutatingServices    map[string]bool
	firstMutatingFile   string
	firstMutatingLine   int
	hasUndoCall         bool
	hasServiceLiteral   bool
	serviceLiteralFile  string
	serviceLiteralLine  int
	serviceHasRecover   bool
}

func analyzePackage(fset *token.FileSet, paths []string, files []*ast.File, sources [][]string) []Finding {
	var findings []Finding
	sig := pkgSignals{mutatingServices: map[string]bool{}}

	for i, file := range files {
		filename := paths[i]
		lines := sources[i]
		imports := importAliases(file)

		for _, line := range lines {
			if strings.Contains(line, "rulecheck:shared-table") {
				sig.hasSharedDirective = true
				break
			}
		}

		add := func(pos token.Pos, rule, msg, fix string) {
			p := fset.Position(pos)
			findings = append(findings, Finding{
				File:    filename,
				Line:    p.Line,
				Rule:    rule,
				Message: msg,
				Fix:     fix,
			})
		}

		// Track imports for stdlib log/slog bans.
		for _, imp := range file.Imports {
			pkgPath := strings.Trim(imp.Path.Value, `"`)
			if pkgPath == "log" || pkgPath == "log/slog" {
				add(imp.Pos(), "R22", fmt.Sprintf("imports %q directly", pkgPath), "Use deps.Logger.Log or httpkit.LogOutcome instead (Rule 22).")
			}
		}

		rawTxScopes := map[*ast.FuncLit]string{}
		var httpHandlerBodies []*ast.BlockStmt

		ast.Inspect(file, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.FuncDecl:
				if checkFuncParams(fset, filename, node.Type, &sig) && node.Body != nil {
					httpHandlerBodies = append(httpHandlerBodies, node.Body)
				}
				checkRetryRejected(node.Body, add)
				checkNotFoundAs403(node.Body, add)
			case *ast.FuncLit:
				if checkFuncParams(fset, filename, node.Type, &sig) && node.Body != nil {
					httpHandlerBodies = append(httpHandlerBodies, node.Body)
				}
				checkRetryRejected(node.Body, add)
				checkNotFoundAs403(node.Body, add)
			case *ast.BasicLit:
				if node.Kind == token.STRING && strings.EqualFold(strings.Trim(node.Value, `"`), "Idempotency-Key") {
					if !sig.hasIdempotencyKey {
						sig.hasIdempotencyKey = true
						sig.firstIdemFile = filename
						sig.firstIdemLine = fset.Position(node.Pos()).Line
					}
				}
			case *ast.CallExpr:
				if sel, ok := node.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Transaction" && len(node.Args) >= 2 {
					if !sig.hasTransaction {
						sig.hasTransaction = true
						sig.firstTxFile = filename
						sig.firstTxLine = fset.Position(node.Pos()).Line
					}
					if fn, ok := node.Args[1].(*ast.FuncLit); ok && fn.Type.Params != nil && len(fn.Type.Params.List) == 1 {
						field := fn.Type.Params.List[0]
						if len(field.Names) == 1 && isPlatformTxType(field.Type) {
							rawTxScopes[fn] = field.Names[0].Name
						}
					}
				}
				checkCall(fset, filename, node, imports, &sig, add)
			case *ast.CompositeLit:
				// Handle slice literals []saga.Step{ {Name: ..., Do: ..., Undo: ...}, ... } where element Type is elided.
				if arr, ok := node.Type.(*ast.ArrayType); ok {
					if sel, ok := arr.Elt.(*ast.SelectorExpr); ok && sel.Sel.Name == "Step" {
						for _, elt := range node.Elts {
							if stepLit, ok := elt.(*ast.CompositeLit); ok {
								checkSagaStepLit(stepLit, imports, add)
							}
						}
					}
				}
				if sel, ok := node.Type.(*ast.SelectorExpr); ok {
					if ident, ok := sel.X.(*ast.Ident); ok && imports[ident.Name] == "net/http" && sel.Sel.Name == "Client" {
						add(node.Pos(), "R11", "constructs http.Client directly", "Use shared platform clients on deps (Provider, Carrier, Catalogue, Fraud, Inventory) (Rule 11).")
					}
					if sel.Sel.Name == "RetryPolicy" {
						sig.hasTimeout = true
						checkRetryPolicyClock(node, add)
					}
					if sel.Sel.Name == "Step" {
						checkSagaStepLit(node, imports, add)
					}
					if sel.Sel.Name == "Service" {
						sig.hasServiceLiteral = true
						sig.serviceLiteralFile = filename
						sig.serviceLiteralLine = fset.Position(node.Pos()).Line
						for _, elt := range node.Elts {
							if kv, ok := elt.(*ast.KeyValueExpr); ok {
								if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "Recover" {
									if v, isIdent := kv.Value.(*ast.Ident); !isIdent || v.Name != "nil" {
										sig.serviceHasRecover = true
									}
								}
							}
						}
					}
				}
			case *ast.SelectorExpr:
				if ident, ok := node.X.(*ast.Ident); ok && imports[ident.Name] == "net/http" && node.Sel.Name == "DefaultClient" {
					add(node.Pos(), "R11", "uses http.DefaultClient", "Use shared platform clients on deps instead (Rule 11).")
				}
			case *ast.Ident:
				if node.Name == "Stop" {
					sig.hasPoolOrStop = true
				}
			}
			return true
		})

		// Check stateful primitives accidentally instantiated per HTTP request (Rules 14, 16, 17).
		for _, body := range httpHandlerBodies {
			checkStatefulInHandler(body, imports, add)
		}

		// Check unscoped tx usage inside each Store.Transaction callback (Rule 3).
		// Respects idiomatic `tx = platform.Scoped(tx, tenant)` / `tx := platform.Scoped(tx, tenant)`.
		for fn, txName := range rawTxScopes {
			if txName == "_" || fn.Body == nil {
				continue
			}
			scopedAfter := earliestScopedAssignment(fn.Body, txName)
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				ident, ok := sel.X.(*ast.Ident)
				if !ok || ident.Name != txName || !txMethods[sel.Sel.Name] {
					return true
				}
				if scopedAfter.IsValid() && call.Pos() > scopedAfter {
					return true
				}
				line := fset.Position(call.Pos()).Line
				if hasDirective(lines, line, "rulecheck:shared-table") {
					return true
				}
				sig.hasUnscopedFinding = true
				add(call.Pos(), "R03",
					fmt.Sprintf("calls unscoped %s.%s directly inside Transaction", txName, sel.Sel.Name),
					fmt.Sprintf("Wrap with tx := platform.Scoped(%s, tenant) before calling %s.%s(...) (or add // rulecheck:shared-table for shared catalogue tables).", txName, txName, sel.Sel.Name),
				)
				return true
			})
		}

		// Check unbounded `go func(` in HTTP handler files (Rule 17).
		if sig.hasHTTPHandler && !sig.hasPoolOrStop {
			ast.Inspect(file, func(n ast.Node) bool {
				goStmt, ok := n.(*ast.GoStmt)
				if !ok {
					return true
				}
				add(goStmt.Pos(), "R17", "spawns unbounded goroutine without backpressure pool or Service.Stop", "Use kit/backpressure.New(...) and expose Service.Stop (Rule 17).")
				return true
			})
		}
	}

	// Package-level completeness checks.
	if sig.hasTransaction && !sig.hasScoped && !sig.hasSharedDirective && !sig.hasUnscopedFinding {
		findings = append(findings, Finding{
			File:    sig.firstTxFile,
			Line:    sig.firstTxLine,
			Rule:    "R03",
			Message: "calls Store.Transaction without platform.Scoped(tx, tenant)",
			Fix:     "Wrap every tenant transaction with tx := platform.Scoped(rawTx, tenant) (or add // rulecheck:shared-table for shared catalogue tables) (Rule 3).",
		})
	}

	if sig.hasIdempotencyKey && !sig.hasIdempotencyRun && !sig.hasTxLock {
		findings = append(findings, Finding{
			File:    sig.firstIdemFile,
			Line:    sig.firstIdemLine,
			Rule:    "R09",
			Message: "reads Idempotency-Key without concurrency lock (idempotency.Run or tx.Lock)",
			Fix:     "Use kit/idempotency.Run(ctx, deps.Store, caller.Tenant, scope, key, bodyHash, ...) so concurrent identical keys execute once (Rule 9).",
		})
	}

	if sig.hasHTTPHandler {
		if !sig.hasAuth {
			findings = append(findings, Finding{
				File:    sig.firstHTTPFile,
				Line:    sig.firstHTTPLine,
				Rule:    "R01",
				Message: "HTTP handler package does not authenticate requests",
				Fix:     "Call httpkit.RequireAuth(...) or deps.Tokens.Lookup(...) and return 401 on invalid token (Rule 1).",
			})
		}
		if !sig.hasTrace {
			findings = append(findings, Finding{
				File:    sig.firstHTTPFile,
				Line:    sig.firstHTTPLine,
				Rule:    "R21",
				Message: "HTTP handler package does not propagate X-Trace-Id",
				Fix:     "Call ctx := httpkit.EnsureTrace(w, r, deps.Clock) at the start of the handler (Rule 21).",
			})
		}
		if !sig.hasLog {
			findings = append(findings, Finding{
				File:    sig.firstHTTPFile,
				Line:    sig.firstHTTPLine,
				Rule:    "R22",
				Message: "HTTP handler package does not emit a structured log line",
				Fix:     "Call httpkit.LogOutcome(ctx, deps.Logger, ...) or deps.Logger.Log(...) once per request (Rule 22).",
			})
		}
	}

	if sig.hasDownstreamCall && !sig.hasTimeout {
		findings = append(findings, Finding{
			File:    sig.firstDownstreamFile,
			Line:    sig.firstDownstreamLine,
			Rule:    "R11",
			Message: "calls downstream service without a context timeout",
			Fix:     "Wrap downstream calls with context.WithTimeout(ctx, ...), resilience.NewRetry(...), or kit/saga.NewRunner (Rule 11).",
		})
	}

	isSagaPkg := sig.usesSagaRunner || len(sig.mutatingServices) >= 2
	if len(sig.mutatingServices) >= 2 && !sig.usesSagaRunner && !sig.hasUndoCall {
		findings = append(findings, Finding{
			File:    sig.firstMutatingFile,
			Line:    sig.firstMutatingLine,
			Rule:    "R24",
			Message: "orchestrates multiple services without compensation (Release/Void/Cancel or kit/saga)",
			Fix:     "Use kit/saga.NewRunner with an Undo function on every mutating step so failures compensate in reverse order (Rule 24).",
		})
	}
	if isSagaPkg && sig.hasServiceLiteral && !sig.serviceHasRecover {
		findings = append(findings, Finding{
			File:    sig.serviceLiteralFile,
			Line:    sig.serviceLiteralLine,
			Rule:    "R27",
			Message: "saga service omits Service.Recover for crash recovery",
			Fix:     "Wire Recover: runner.Recover on platform.Service so unfinished sagas finish or compensate on restart (Rule 27).",
		})
	}

	if sig.hasConsumer {
		if !sig.hasProcessOnce && !sig.hasTxLock {
			findings = append(findings, Finding{
				File:    sig.firstConsumerFile,
				Line:    sig.firstConsumerLine,
				Rule:    "R10",
				Message: "queue consumer does not deduplicate events by sender event ID under lock",
				Fix:     "Use consumer.ProcessOnce(ctx, deps, name, msg, evt.EventID, ...) or tx.Lock on a processed-events table keyed by the sender's event ID inside Store.Transaction (Rule 10).",
			})
		}
		if !sig.hasDLQ {
			findings = append(findings, Finding{
				File:    sig.firstConsumerFile,
				Line:    sig.firstConsumerLine,
				Rule:    "R18",
				Message: "queue consumer package does not wire DeadLetter handling",
				Fix:     "Use consumer.ProcessOnce(...) or call deps.Queue.DeadLetter(ctx, msg, reason) on poison/exhausted messages (Rule 18).",
			})
		}
		if !sig.hasTrace {
			findings = append(findings, Finding{
				File:    sig.firstConsumerFile,
				Line:    sig.firstConsumerLine,
				Rule:    "R21",
				Message: "queue consumer package does not attach message TraceID to context",
				Fix:     "Use consumer.ProcessOnce(...) or consumer.EnsureTrace(ctx, msg, deps.Clock) (Rule 21).",
			})
		}
		if !sig.hasLog {
			findings = append(findings, Finding{
				File:    sig.firstConsumerFile,
				Line:    sig.firstConsumerLine,
				Rule:    "R22",
				Message: "queue consumer package does not log message outcome via Logger",
				Fix:     "Use consumer.ProcessOnce(...) or call deps.Logger.Log(ctx, event, fields) (Rule 22).",
			})
		}
	}

	sort.Slice(findings, func(i, j int) bool {
		if findings[i].File != findings[j].File {
			return findings[i].File < findings[j].File
		}
		if findings[i].Line != findings[j].Line {
			return findings[i].Line < findings[j].Line
		}
		return findings[i].Rule < findings[j].Rule
	})
	return findings
}

func earliestScopedAssignment(body *ast.BlockStmt, txName string) token.Pos {
	var pos token.Pos
	ast.Inspect(body, func(n ast.Node) bool {
		assign, ok := n.(*ast.AssignStmt)
		if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
			return true
		}
		lhs, ok := assign.Lhs[0].(*ast.Ident)
		if !ok || lhs.Name != txName {
			return true
		}
		call, ok := assign.Rhs[0].(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Scoped" {
			return true
		}
		if !pos.IsValid() || assign.End() < pos {
			pos = assign.End()
		}
		return true
	})
	return pos
}

func importAliases(file *ast.File) map[string]string {
	m := map[string]string{}
	for _, imp := range file.Imports {
		pkgPath := strings.Trim(imp.Path.Value, `"`)
		var alias string
		if imp.Name != nil {
			alias = imp.Name.Name
		} else {
			parts := strings.Split(pkgPath, "/")
			alias = parts[len(parts)-1]
		}
		m[alias] = pkgPath
	}
	return m
}

// checkFuncParams inspects function parameters and returns true if this function is an HTTP handler.
func checkFuncParams(fset *token.FileSet, filename string, ft *ast.FuncType, sig *pkgSignals) bool {
	if ft == nil || ft.Params == nil {
		return false
	}
	isHTTP := false
	for _, field := range ft.Params.List {
		sel, ok := field.Type.(*ast.SelectorExpr)
		if !ok {
			continue
		}
		if sel.Sel.Name == "ResponseWriter" {
			isHTTP = true
			if !sig.hasHTTPHandler {
				sig.hasHTTPHandler = true
				sig.firstHTTPFile = filename
				sig.firstHTTPLine = fset.Position(ft.Pos()).Line
			}
		}
		if sel.Sel.Name == "Message" {
			if !sig.hasConsumer {
				sig.hasConsumer = true
				sig.firstConsumerFile = filename
				sig.firstConsumerLine = fset.Position(ft.Pos()).Line
			}
		}
	}
	return isHTTP
}

func isPlatformTxType(expr ast.Expr) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "Tx"
}

func checkCall(
	fset *token.FileSet,
	filename string,
	call *ast.CallExpr,
	imports map[string]string,
	sig *pkgSignals,
	add func(token.Pos, string, string, string),
) {
	// Builtins print / println
	if ident, ok := call.Fun.(*ast.Ident); ok {
		if ident.Name == "print" || ident.Name == "println" {
			add(call.Pos(), "R22", "uses builtin "+ident.Name, "Use deps.Logger.Log instead (Rule 22).")
		}
		return
	}

	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return
	}
	method := sel.Sel.Name

	// Package-qualified calls (pkg.Func)
	if ident, ok := sel.X.(*ast.Ident); ok {
		pkg := imports[ident.Name]
		switch pkg {
		case "time":
			switch method {
			case "Now":
				add(call.Pos(), "R23", "calls time.Now()", "Use deps.Clock.Now() instead (Rule 23).")
			case "Sleep", "After", "NewTimer", "NewTicker":
				add(call.Pos(), "R13", "calls time."+method, "Use deps.Clock.Sleep(ctx, duration) instead (Rules 13, 23).")
			}
		case "fmt":
			if strings.HasPrefix(method, "Print") {
				add(call.Pos(), "R22", "calls fmt."+method, "Use deps.Logger.Log instead (Rule 22).")
			}
		case "net/http":
			if method == "Get" || method == "Post" || method == "PostForm" || method == "Head" {
				add(call.Pos(), "R11", "calls http."+method, "Use shared platform clients on deps instead (Rule 11).")
			}
		case "context":
			if method == "WithTimeout" || method == "WithDeadline" {
				sig.hasTimeout = true
			}
		}
		if strings.HasSuffix(pkg, "/kit/resilience") && method == "NewRetry" {
			sig.hasTimeout = true
		}
		if strings.HasSuffix(pkg, "/kit/saga") {
			if method == "NewRunner" {
				sig.usesSagaRunner = true
				sig.hasTimeout = true
				sig.hasScoped = true
				sig.hasTxLock = true
				sig.hasIdempotencyRun = true
			}
			if method == "Retry" {
				sig.hasTimeout = true
			}
		}
		if strings.HasSuffix(pkg, "/kit/idempotency") && method == "Run" {
			sig.hasIdempotencyRun = true
			sig.hasScoped = true
			sig.hasTxLock = true
		}
		if strings.HasSuffix(pkg, "/kit/backpressure") && method == "New" {
			sig.hasPoolOrStop = true
		}
	}

	// Track positive rule compliance signals across platform & kit helpers.
	switch method {
	case "Lookup", "RequireAuth", "Authenticate":
		sig.hasAuth = true
	case "Scoped":
		sig.hasScoped = true
	case "Lock":
		sig.hasTxLock = true
	case "WithTrace", "EnsureTrace":
		sig.hasTrace = true
	case "Log":
		sig.hasLog = true
		checkLogFields(call, true, add)
	case "LogOutcome":
		sig.hasLog = true
		checkLogFields(call, false, add)
	case "DeadLetter":
		sig.hasDLQ = true
	case "ProcessOnce":
		sig.hasProcessOnce = true
		sig.hasScoped = true
		sig.hasTxLock = true
		sig.hasDLQ = true
		sig.hasTrace = true
		sig.hasLog = true
		if len(call.Args) >= 5 {
			if msgIdent, ok := call.Args[3].(*ast.Ident); ok {
				if idSel, ok := call.Args[4].(*ast.SelectorExpr); ok && idSel.Sel.Name == "ID" {
					if xIdent, ok := idSel.X.(*ast.Ident); ok && xIdent.Name == msgIdent.Name {
						add(call.Args[4].Pos(), "R10",
							fmt.Sprintf("passes %s.ID as eventID to consumer.ProcessOnce", msgIdent.Name),
							"Pass the sender's event ID from the decoded message payload (not msg.ID) so resending the event in a new message still executes once (Rule 10).",
						)
					}
				}
			}
		}
	}

	// Direct Queue.Publish(...) check (Rule 6: must use tx.Publish outbox instead).
	if method == "Publish" {
		if inner, ok := sel.X.(*ast.SelectorExpr); ok && inner.Sel.Name == "Queue" {
			add(call.Pos(), "R06", "calls Queue.Publish directly instead of tx.Publish outbox", "Publish inside Store.Transaction via scopedTx.Publish(topic, msg) (Rule 6).")
		} else if ident, ok := sel.X.(*ast.Ident); ok && strings.EqualFold(ident.Name, "queue") {
			add(call.Pos(), "R06", "calls queue.Publish directly instead of tx.Publish outbox", "Publish inside Store.Transaction via scopedTx.Publish(topic, msg) (Rule 6).")
		}
	}

	// Downstream client calls (Rules 11, 24).
	if downstreamMethods[method] {
		if !sig.hasDownstreamCall {
			sig.hasDownstreamCall = true
			sig.firstDownstreamFile = filename
			sig.firstDownstreamLine = fset.Position(call.Pos()).Line
		}
	}
	if sagaMutatingMethods[method] {
		sig.mutatingServices[method] = true
		if sig.firstMutatingFile == "" {
			sig.firstMutatingFile = filename
			sig.firstMutatingLine = fset.Position(call.Pos()).Line
		}
	}
	if sagaUndoMethods[method] {
		sig.hasUndoCall = true
	}

	// Rule 20: platform.WriteError(w, code, err.Error()) or fmt.Sprintf(..., err)
	if method == "WriteError" && len(call.Args) == 3 {
		if leaksError(call.Args[2]) {
			add(call.Args[2].Pos(), "R20", "passes internal error text to WriteError", "Use httpkit.WriteError(w, err) or a static safe message, never err.Error() (Rule 20).")
		}
	}
}

func checkStatefulInHandler(body *ast.BlockStmt, imports map[string]string, add func(token.Pos, string, string, string)) {
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		// Handle generic call backpressure.New[Job](...) where Fun is *ast.IndexExpr.
		var pkgIdent *ast.Ident
		method := sel.Sel.Name
		if ident, ok := sel.X.(*ast.Ident); ok {
			pkgIdent = ident
		}
		if pkgIdent == nil {
			return true
		}
		pkg := imports[pkgIdent.Name]
		switch {
		case strings.HasSuffix(pkg, "/kit/resilience") && method == "NewBreaker":
			add(call.Pos(), "R14", "creates resilience.NewBreaker inside HTTP handler (resets on every request)", "Construct breaker once in NewService(deps) outside HandleFunc (Rule 14).")
		case strings.HasSuffix(pkg, "/kit/ratelimit") && method == "New":
			add(call.Pos(), "R16", "creates ratelimit.New inside HTTP handler (resets on every request)", "Construct limiter once in NewService(deps) outside HandleFunc (Rule 16).")
		case strings.HasSuffix(pkg, "/kit/backpressure") && method == "New":
			add(call.Pos(), "R17", "creates backpressure.New inside HTTP handler (leaks workers on every request)", "Construct pool once in NewService(deps) and wire Service.Stop: pool.Stop (Rule 17).")
		case strings.HasSuffix(pkg, "/kit/saga") && method == "NewRunner":
			add(call.Pos(), "R27", "creates saga.NewRunner inside HTTP handler (breaks startup recovery)", "Construct runner once in NewService(deps) and wire Service.Recover: runner.Recover (Rule 27).")
		}
		return true
	})
	// Also catch generic backpressure.New[T](...) where call.Fun is *ast.IndexExpr.
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		idx, ok := call.Fun.(*ast.IndexExpr)
		if !ok {
			return true
		}
		sel, ok := idx.X.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		ident, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		if strings.HasSuffix(imports[ident.Name], "/kit/backpressure") && sel.Sel.Name == "New" {
			add(call.Pos(), "R17", "creates backpressure.New inside HTTP handler (leaks workers on every request)", "Construct pool once in NewService(deps) and wire Service.Stop: pool.Stop (Rule 17).")
		}
		return true
	})
}

func checkRetryPolicyClock(lit *ast.CompositeLit, add func(token.Pos, string, string, string)) {
	if len(lit.Elts) == 0 {
		return
	}
	hasKeyed := false
	hasClock := false
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		hasKeyed = true
		if ident, ok := kv.Key.(*ast.Ident); ok && ident.Name == "Clock" {
			hasClock = true
		}
	}
	if hasKeyed && !hasClock {
		add(lit.Pos(), "R13", "RetryPolicy literal omits Clock field", "Use resilience.NewRetry(deps.Clock, breaker, attempts) or set Clock: deps.Clock (Rules 13, 23).")
	}
}

// checkSagaStepLit enforces Rules 24 and 26 on saga.Step{...} literals:
//   - R24: a step whose Do performs a mutating downstream call (Reserve/Authorize/Capture/Label) must define Undo.
//   - R26: a step's Do must not create a fresh context.WithTimeout/WithDeadline; use the saga's shared deadline ctx.
func checkSagaStepLit(lit *ast.CompositeLit, imports map[string]string, add func(token.Pos, string, string, string)) {
	var doExpr ast.Expr
	hasUndo := false
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		k, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		switch k.Name {
		case "Do":
			doExpr = kv.Value
		case "Undo":
			if ident, isIdent := kv.Value.(*ast.Ident); !isIdent || ident.Name != "nil" {
				hasUndo = true
			}
		}
	}
	if doExpr == nil {
		return
	}

	mutatingMethod := ""
	ast.Inspect(doExpr, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if ident, ok := sel.X.(*ast.Ident); ok && imports[ident.Name] == "context" {
			if sel.Sel.Name == "WithTimeout" || sel.Sel.Name == "WithDeadline" {
				add(call.Pos(), "R26", "creates a fresh context timeout inside a saga step", "Use the step ctx directly (it already carries the saga's single remaining deadline) (Rule 26).")
			}
		}
		if sagaStepMutatingMethods[sel.Sel.Name] && mutatingMethod == "" {
			mutatingMethod = sel.Sel.Name
		}
		return true
	})

	if mutatingMethod != "" && !hasUndo {
		add(lit.Pos(), "R24",
			fmt.Sprintf("saga.Step performs mutating %s call without Undo compensation", mutatingMethod),
			"Add an Undo function on this saga.Step (e.g. Inventory.Release, Provider.Void, Carrier.Cancel) (Rule 24).",
		)
	}
}

func leaksError(expr ast.Expr) bool {
	leaked := false
	ast.Inspect(expr, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
			if sel.Sel.Name == "Error" && len(call.Args) == 0 {
				leaked = true
				return false
			}
			if sel.Sel.Name == "Sprintf" {
				for _, arg := range call.Args[1:] {
					if ident, ok := arg.(*ast.Ident); ok && strings.Contains(strings.ToLower(ident.Name), "err") {
						leaked = true
						return false
					}
				}
			}
		}
		return true
	})
	return leaked
}

func checkLogFields(call *ast.CallExpr, requireTenant bool, add func(token.Pos, string, string, string)) {
	for _, arg := range call.Args {
		lit, ok := arg.(*ast.CompositeLit)
		if !ok {
			continue
		}
		hasTenant := false
		isUnauth := false
		for _, elt := range lit.Elts {
			kv, ok := elt.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			bl, ok := kv.Key.(*ast.BasicLit)
			if !ok || bl.Kind != token.STRING {
				continue
			}
			key := strings.Trim(bl.Value, `"`)
			lower := strings.ToLower(key)
			if sensitiveKeys[lower] {
				add(kv.Pos(), "R20", fmt.Sprintf("logs sensitive field %q", key), "Remove tokens, API keys, passwords, and card numbers from Logger fields (Rules 20, 22).")
			}
			if lower == "tenant" {
				hasTenant = true
			}
			if lower == "status" {
				if valLit, ok := kv.Value.(*ast.BasicLit); ok && valLit.Value == "401" {
					isUnauth = true
				}
				if sel, ok := kv.Value.(*ast.SelectorExpr); ok && sel.Sel.Name == "StatusUnauthorized" {
					isUnauth = true
				}
			}
		}
		if requireTenant && !hasTenant && !isUnauth {
			add(lit.Pos(), "R04", `Logger.Log fields omit "tenant"`, `Include "tenant": caller.Tenant in log fields or use httpkit.LogOutcome (Rules 4, 22).`)
		}
	}
}

func checkNotFoundAs403(body *ast.BlockStmt, add func(token.Pos, string, string, string)) {
	if body == nil {
		return
	}
	ast.Inspect(body, func(n ast.Node) bool {
		ifStmt, ok := n.(*ast.IfStmt)
		if !ok {
			return true
		}
		mentionsNotFound := false
		ast.Inspect(ifStmt.Cond, func(cn ast.Node) bool {
			if sel, ok := cn.(*ast.SelectorExpr); ok && sel.Sel.Name == "ErrNotFound" {
				mentionsNotFound = true
				return false
			}
			return true
		})
		if !mentionsNotFound {
			return true
		}
		ast.Inspect(ifStmt.Body, func(bn ast.Node) bool {
			if sel, ok := bn.(*ast.SelectorExpr); ok && sel.Sel.Name == "StatusForbidden" {
				add(sel.Pos(), "R03", "returns 403 Forbidden for platform.ErrNotFound", "Return 404 Not Found via httpkit.WriteError(w, platform.ErrNotFound) so foreign-tenant resources stay invisible (Rule 3).")
			}
			if bl, ok := bn.(*ast.BasicLit); ok && bl.Kind == token.INT && bl.Value == "403" {
				add(bl.Pos(), "R03", "returns 403 for platform.ErrNotFound", "Return 404 Not Found so foreign-tenant resources stay invisible (Rule 3).")
			}
			return true
		})
		return true
	})
}

func checkRetryRejected(body *ast.BlockStmt, add func(token.Pos, string, string, string)) {
	if body == nil {
		return
	}
	ast.Inspect(body, func(n ast.Node) bool {
		ifStmt, ok := n.(*ast.IfStmt)
		if !ok {
			return true
		}
		mentionsRejected := false
		negated := false
		ast.Inspect(ifStmt.Cond, func(cn ast.Node) bool {
			if unary, ok := cn.(*ast.UnaryExpr); ok && unary.Op == token.NOT {
				ast.Inspect(unary.X, func(un ast.Node) bool {
					if sel, ok := un.(*ast.SelectorExpr); ok && sel.Sel.Name == "ErrRejected" {
						negated = true
						return false
					}
					return true
				})
			}
			if sel, ok := cn.(*ast.SelectorExpr); ok && sel.Sel.Name == "ErrRejected" {
				mentionsRejected = true
			}
			return true
		})
		if !mentionsRejected || negated {
			return true
		}
		ast.Inspect(ifStmt.Body, func(bn ast.Node) bool {
			switch stmt := bn.(type) {
			case *ast.ReturnStmt:
				if len(stmt.Results) == 1 {
					if ident, ok := stmt.Results[0].(*ast.Ident); ok && ident.Name == "true" {
						add(stmt.Pos(), "R12", "retries platform.ErrRejected", "Never retry platform.ErrRejected; only retry ErrUnavailable and ErrTimeout (Rule 12).")
					}
				}
			case *ast.BranchStmt:
				if stmt.Tok == token.CONTINUE {
					add(stmt.Pos(), "R12", "continues retry loop on platform.ErrRejected", "Never retry platform.ErrRejected; return immediately (Rule 12).")
				}
			}
			return true
		})
		return true
	})
}

func hasDirective(lines []string, line int, directive string) bool {
	for _, idx := range []int{line - 1, line - 2} {
		if idx >= 0 && idx < len(lines) && strings.Contains(lines[idx], directive) {
			return true
		}
	}
	return false
}
