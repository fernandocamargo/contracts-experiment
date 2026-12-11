// Command rules checks the agent's own files for calls that the team rules forbid in every feature, the same for
// both ways of working: the clock (rules 13, 23), logging (rule 22) and direct HTTP calls (rule 11). It prints one
// line per finding, and nothing when the files are clean. Generated files and tests are not the agent's work.
//
//	rules <folder> [folder ...]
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
	"time.Now": "time outside the Clock", "time.Sleep": "a wait outside the Clock", "time.After": "a wait outside the Clock",
	"time.Tick": "time outside the Clock", "time.NewTicker": "time outside the Clock", "time.NewTimer": "time outside the Clock", "time.Since": "time outside the Clock",
	"http.Get": "a direct HTTP call", "http.Post": "a direct HTTP call", "http.DefaultClient": "a direct HTTP client", "http.Client": "a new HTTP client",
	"log.Print": "logging outside the Logger", "log.Printf": "logging outside the Logger", "log.Println": "logging outside the Logger",
	"fmt.Print": "printing outside the Logger", "fmt.Printf": "printing outside the Logger", "fmt.Println": "printing outside the Logger",
	"slog.Info": "logging outside the Logger", "slog.Error": "logging outside the Logger", "slog.Warn": "logging outside the Logger",
}

func main() {
	set := token.NewFileSet()
	for _, folder := range os.Args[1:] {
		files, _ := filepath.Glob(filepath.Join(folder, "*.go"))
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") || strings.HasSuffix(path, "zz_generated.go") {
				continue
			}
			file, err := parser.ParseFile(set, path, nil, 0)
			if err != nil {
				fmt.Printf("%s: does not parse\n", path)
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
}
