// Command rules checks team rules 3 and 6 in an endpoint's code: no direct HTTP calls (only the shared client),
// and no logging outside the shared logger. It prints one line per finding, and nothing when the code is clean.
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
)

var forbidden = map[string]string{
	"http.Get": "direct HTTP call", "http.Post": "direct HTTP call", "http.Head": "direct HTTP call",
	"http.PostForm": "direct HTTP call", "http.DefaultClient": "direct HTTP client", "http.NewRequest": "direct HTTP request",
	"http.NewRequestWithContext": "direct HTTP request", "http.Client": "new HTTP client",
	"log.Print": "logging outside the shared logger", "log.Printf": "logging outside the shared logger",
	"log.Println": "logging outside the shared logger", "fmt.Print": "printing outside the shared logger",
	"fmt.Printf": "printing outside the shared logger", "fmt.Println": "printing outside the shared logger",
	"slog.Info": "logging outside the shared logger", "slog.Error": "logging outside the shared logger",
}

func main() {
	folder := os.Args[1]
	files, _ := filepath.Glob(filepath.Join(folder, "*.go"))
	set := token.NewFileSet()
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") || strings.HasSuffix(path, "zz_generated.go") {
			continue
		}
		file, err := parser.ParseFile(set, path, nil, 0)
		if err != nil {
			fmt.Printf("%s: does not parse: %v\n", path, err)
			continue
		}
		ast.Inspect(file, func(node ast.Node) bool {
			selector, ok := node.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if name, ok := selector.X.(*ast.Ident); ok {
				if reason, found := forbidden[name.Name+"."+selector.Sel.Name]; found {
					fmt.Printf("%s: %s (%s.%s)\n", set.Position(selector.Pos()), reason, name.Name, selector.Sel.Name)
				}
			}
			return true
		})
	}
}
