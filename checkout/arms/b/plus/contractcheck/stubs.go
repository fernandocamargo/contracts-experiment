package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
)

type stubSlot struct {
	Name     string `json:"name"`
	Optional bool   `json:"optional"`
	Stub     string `json:"stub"`
}

func generatedStubs(dir string, folders []os.DirEntry) (map[string][]stubSlot, error) {
	args := []string{"run", "github.com/fernandocamargo/contracts-experiment/checkout/arms/b/cmd/generate", "-slots"}
	for _, folder := range folders {
		if !folder.IsDir() || folder.Name() == "check" {
			continue
		}
		path := filepath.Join(dir, folder.Name())
		if _, err := os.Stat(filepath.Join(path, "REQUEST.md")); err == nil {
			continue
		}
		args = append(args, path)
	}
	stubs := map[string][]stubSlot{}
	if len(args) == 3 {
		return stubs, nil
	}
	var output, stderr bytes.Buffer
	command := exec.Command("go", args...)
	command.Stdout, command.Stderr = &output, &stderr
	if err := command.Run(); err != nil {
		return nil, fmt.Errorf("generator stub manifest: %w: %s", err, stderr.String())
	}
	var manifest []struct {
		Folder string     `json:"folder"`
		Slots  []stubSlot `json:"slots"`
	}
	if err := json.Unmarshal(output.Bytes(), &manifest); err != nil {
		return nil, fmt.Errorf("generator stub manifest: %w", err)
	}
	for _, folder := range manifest {
		stubs[filepath.FromSlash(folder.Folder)] = folder.Slots
	}
	return stubs, nil
}

func unfinishedBodies(slots []stubSlot) (map[string]string, error) {
	bodies := map[string]string{}
	for _, slot := range slots {
		if slot.Optional {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), "", "package stub\nfunc _() {\n"+slot.Stub+"\n}", parser.SkipObjectResolution)
		if err != nil {
			return nil, fmt.Errorf("generator stub for %s: %w", slot.Name, err)
		}
		body := file.Decls[0].(*ast.FuncDecl).Body
		// Single-value no-op and identity returns are finished decisions in the examples.
		if len(body.List) == 1 {
			if returned, ok := body.List[0].(*ast.ReturnStmt); ok && len(returned.Results) == 1 {
				if _, ok := returned.Results[0].(*ast.Ident); ok {
					continue
				}
			}
		}
		bodies[slot.Name] = bodySyntax(body)
	}
	return bodies, nil
}

func errorMessage(node ast.Node) *ast.BasicLit {
	call, ok := node.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return nil
	}
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "New" {
		return nil
	}
	pkg, ok := selector.X.(*ast.Ident)
	if !ok || pkg.Name != "errors" {
		return nil
	}
	message, ok := call.Args[0].(*ast.BasicLit)
	if !ok || message.Kind != token.STRING {
		return nil
	}
	return message
}

func bodySyntax(body *ast.BlockStmt) string {
	ast.Inspect(body, func(node ast.Node) bool {
		if message := errorMessage(node); message != nil {
			message.Value = `""`
		}
		return true
	})
	var syntax bytes.Buffer
	_ = ast.Fprint(&syntax, nil, body, func(name string, value reflect.Value) bool {
		return value.Type() != reflect.TypeFor[token.Pos]() && name != "Obj"
	})
	return syntax.String()
}
