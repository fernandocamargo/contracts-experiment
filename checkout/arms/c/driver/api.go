package driver

import (
	"context"
	"fmt"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

const modulePath = "github.com/fernandocamargo/contracts-experiment"

// platformAPI freezes the initial contracts and example imports before declarations change them.
func (r *run) platformAPI(ctx context.Context, folder Folder) (string, error) {
	if text, ok := r.apis[folder.Folder]; ok {
		return text, nil
	}
	stub, err := os.ReadFile(filepath.Join(r.config.Root, folder.Folder, "contracts.go"))
	if err != nil {
		return "", err
	}
	paths := map[string]bool{}
	for _, source := range []string{string(stub), example(folder).Contracts} {
		file, err := parser.ParseFile(token.NewFileSet(), "contracts.go", source, parser.ImportsOnly)
		if err != nil {
			return "", fmt.Errorf("API imports: %w", err)
		}
		for _, spec := range file.Imports {
			path, _ := strconv.Unquote(spec.Path.Value)
			for _, base := range []string{modulePath + "/checkout/platform", modulePath + "/" + bPath + "/factory"} {
				if path == base || strings.HasPrefix(path, base+"/") {
					paths[path] = true
				}
			}
		}
	}
	var text strings.Builder
	if len(paths) > 0 {
		loaded, err := packages.Load(&packages.Config{
			Context: ctx, Dir: r.config.Root,
			Mode: packages.NeedName | packages.NeedTypes | packages.NeedImports | packages.NeedDeps,
		}, sortedKeys(paths)...)
		if err != nil {
			return "", fmt.Errorf("platform API: %w", err)
		}
		byPath := map[string]*packages.Package{}
		for _, pkg := range loaded {
			if len(pkg.Errors) > 0 {
				return "", fmt.Errorf("platform API %s: %s", pkg.PkgPath, pkg.Errors[0])
			}
			byPath[pkg.PkgPath] = pkg
		}
		for _, path := range sortedKeys(paths) {
			pkg := byPath[path]
			if pkg == nil || pkg.Types == nil || pkg.IllTyped {
				return "", fmt.Errorf("platform API %s: missing type information", path)
			}
			fmt.Fprintf(&text, "package %s (%s)\n", pkg.Name, path)
			text.WriteString(exportedAPI(pkg.Types))
		}
	}
	if r.apis == nil {
		r.apis = map[string]string{}
	}
	r.apis[folder.Folder] = text.String()
	return text.String(), nil
}

// exportedAPI uses the tool's type information, with no source bodies or documentation.
func exportedAPI(pkg *types.Package) string {
	var text strings.Builder
	qualifier := func(other *types.Package) string {
		if other.Path() == pkg.Path() {
			return ""
		}
		return other.Name()
	}
	for _, name := range pkg.Scope().Names() {
		object := pkg.Scope().Lookup(name)
		if !object.Exported() {
			continue
		}
		named, ok := object.Type().(*types.Named)
		if _, isType := object.(*types.TypeName); !isType || !ok {
			fmt.Fprintln(&text, types.ObjectString(object, qualifier))
			continue
		}
		fmt.Fprintf(&text, "type %s", name)
		if params := named.TypeParams(); params.Len() > 0 {
			var parts []string
			for i := 0; i < params.Len(); i++ {
				param := params.At(i)
				parts = append(parts, param.Obj().Name()+" "+types.TypeString(param.Constraint(), qualifier))
			}
			fmt.Fprintf(&text, "[%s]", strings.Join(parts, ", "))
		}
		underlying := named.Underlying()
		if structure, ok := underlying.(*types.Struct); ok {
			var fields []*types.Var
			for i := 0; i < structure.NumFields(); i++ {
				if field := structure.Field(i); field.Exported() {
					fields = append(fields, field)
				}
			}
			underlying = types.NewStruct(fields, nil)
		}
		fmt.Fprintf(&text, " %s\n", types.TypeString(underlying, qualifier))
		for i := 0; i < named.NumMethods(); i++ {
			if method := named.Method(i); method.Exported() {
				fmt.Fprintln(&text, types.ObjectString(method, qualifier))
			}
		}
	}
	return text.String()
}
