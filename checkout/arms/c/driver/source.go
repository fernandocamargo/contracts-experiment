package driver

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/tools/imports"
)

func parseSource(source string) (*token.FileSet, *ast.File, error) {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, "contracts.go", source, parser.ParseComments|parser.AllErrors)
	if err != nil {
		return nil, nil, fail(GoParse, err)
	}
	return files, file, nil
}

func withPackage(source string) string {
	if _, err := parser.ParseFile(token.NewFileSet(), "contracts.go", source, parser.PackageClauseOnly); err == nil {
		return source
	}
	return "package feature\n" + source
}

func render(files *token.FileSet, node any) string {
	var out bytes.Buffer
	_ = format.Node(&out, files, node)
	return out.String()
}

func names(decl ast.Decl) []string {
	var result []string
	switch decl := decl.(type) {
	case *ast.FuncDecl:
		result = append(result, decl.Name.Name)
	case *ast.GenDecl:
		for _, spec := range decl.Specs {
			switch spec := spec.(type) {
			case *ast.TypeSpec:
				result = append(result, spec.Name.Name)
			case *ast.ValueSpec:
				for _, name := range spec.Names {
					result = append(result, name.Name)
				}
			}
		}
	}
	return result
}

func contractNames(folder Folder) map[string]bool {
	result := map[string]bool{}
	for _, slot := range folder.Slots {
		result[slot.Name] = true
	}
	return result
}

func contractDecl(decl ast.Decl, contracts map[string]bool) bool {
	function, ok := decl.(*ast.FuncDecl)
	return ok && function.Recv == nil && contracts[function.Name.Name]
}

func typeSource(definitions map[string]TypeDefinition, folder Folder) (string, error) {
	if len(definitions) != len(folder.Types) {
		return "", fail(Refused, fmt.Errorf("types must contain exactly the manifest types"))
	}
	var result bytes.Buffer
	for _, typ := range folder.Types {
		definition, ok := definitions[typ.Name]
		if !ok || (definition.Fields == nil) == (definition.Underlying == nil) {
			return "", fail(Refused, fmt.Errorf("type %s needs either fields or underlying", typ.Name))
		}
		var expr ast.Expr
		if definition.Underlying != nil {
			var err error
			expr, err = parser.ParseExpr(*definition.Underlying)
			if err != nil {
				return "", fail(GoParse, fmt.Errorf("type %s: %w", typ.Name, err))
			}
			if _, ok := ast.Unparen(expr).(*ast.StructType); ok {
				return "", fail(Refused, fmt.Errorf("struct type %s must use fields", typ.Name))
			}
		} else {
			fields := &ast.FieldList{}
			for _, field := range *definition.Fields {
				if !token.IsIdentifier(field.Name) {
					return "", fail(Refused, fmt.Errorf("type %s: invalid field name %q", typ.Name, field.Name))
				}
				fieldType, err := parser.ParseExpr(field.Type)
				if err != nil {
					return "", fail(GoParse, fmt.Errorf("type %s field %s: %w", typ.Name, field.Name, err))
				}
				node := &ast.Field{Names: []*ast.Ident{ast.NewIdent(field.Name)}, Type: fieldType}
				var tags []string
				for _, key := range sortedKeys(field.Tags) {
					if key == "" || strings.ContainsAny(key, ":\"") || strings.ContainsFunc(key, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
						return "", fail(Refused, fmt.Errorf("type %s field %s: invalid tag key %q", typ.Name, field.Name, key))
					}
					tags = append(tags, key+":"+strconv.Quote(field.Tags[key]))
				}
				if len(tags) > 0 {
					node.Tag = &ast.BasicLit{Kind: token.STRING, Value: strconv.Quote(strings.Join(tags, " "))}
				}
				fields.List = append(fields.List, node)
			}
			expr = &ast.StructType{Fields: fields}
		}
		decl := &ast.GenDecl{Tok: token.TYPE, Specs: []ast.Spec{&ast.TypeSpec{Name: ast.NewIdent(typ.Name), Type: expr}}}
		if err := format.Node(&result, token.NewFileSet(), decl); err != nil {
			return "", fail(GoParse, err)
		}
		result.WriteString("\n\n")
	}
	return result.String(), nil
}

func declarationSource(source string, folder Folder, requireTypes bool) (string, error) {
	source = withPackage(source)
	files, file, err := parseSource(source)
	if err != nil {
		return "", err
	}
	contracts, found := contractNames(folder), map[string]bool{}
	var result []string
	var forbidden []string
	for _, decl := range file.Decls {
		if !requireTypes {
			if decl = withoutRepeated(decl, folder); decl == nil {
				continue
			}
		}
		for _, name := range names(decl) {
			if contracts[name] {
				forbidden = append(forbidden, name)
			}
		}
		if gen, ok := decl.(*ast.GenDecl); ok && gen.Tok == token.TYPE {
			for _, spec := range gen.Specs {
				name := spec.(*ast.TypeSpec).Name.Name
				found[name] = true
				for _, typ := range folder.Types {
					if !requireTypes && name == typ.Name {
						return "", fail(Refused, fmt.Errorf("helpers must exclude manifest type %s", name))
					}
				}
			}
		}
		result = append(result, render(files, decl))
	}
	if len(forbidden) > 0 {
		return "", fail(Refused, fmt.Errorf("declarations must exclude every function or declaration named in slots; remove %s", strings.Join(forbidden, ", ")))
	}
	if requireTypes {
		for _, typ := range folder.Types {
			if !found[typ.Name] {
				return "", fail(Refused, fmt.Errorf("declarations miss type %s", typ.Name))
			}
		}
	}
	return strings.Join(result, "\n\n"), nil
}

// repeated reports whether helpers declare a name that another field owns: a manifest type (types) or a slot (functions).
func repeated(name string, folder Folder) bool {
	if contractNames(folder)[name] {
		return true
	}
	for _, typ := range folder.Types {
		if typ.Name == name {
			return true
		}
	}
	return false
}

// withoutRepeated drops from a helper declaration each name that another field owns. It returns nil when nothing stays.
// The field that owns the name stays the only source for it, and the checks still judge the result.
func withoutRepeated(decl ast.Decl, folder Folder) ast.Decl {
	switch decl := decl.(type) {
	case *ast.FuncDecl:
		if decl.Recv == nil && repeated(decl.Name.Name, folder) {
			return nil
		}
	case *ast.GenDecl:
		var specs []ast.Spec
		for _, spec := range decl.Specs {
			if typeSpec, ok := spec.(*ast.TypeSpec); ok && repeated(typeSpec.Name.Name, folder) {
				continue
			}
			specs = append(specs, spec)
		}
		if len(specs) == 0 {
			return nil
		}
		decl.Specs = specs
	}
	return decl
}

// RepeatedHelpers lists the names that a helpers answer repeats from another field. The driver drops them and counts them.
func RepeatedHelpers(source string, folder Folder) []string {
	_, file, err := parseSource(withPackage(source))
	if err != nil {
		return nil
	}
	var result []string
	for _, decl := range file.Decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			if decl.Recv == nil && repeated(decl.Name.Name, folder) {
				result = append(result, decl.Name.Name)
			}
		case *ast.GenDecl:
			for _, spec := range decl.Specs {
				if typeSpec, ok := spec.(*ast.TypeSpec); ok && repeated(typeSpec.Name.Name, folder) {
					result = append(result, typeSpec.Name.Name)
				}
			}
		}
	}
	return result
}

func declarations(source string, folder Folder) string {
	files, file, err := parseSource(source)
	if err != nil {
		return ""
	}
	var result []string
	for _, decl := range file.Decls {
		if !contractDecl(decl, contractNames(folder)) {
			result = append(result, render(files, decl))
		}
	}
	return strings.Join(result, "\n\n")
}

// textAnswer reads the same stage as Go source when C-text removes the format constraint.
func textAnswer(source string, folder Folder, slots []Slot, declare bool) (Answer, error) {
	if declare {
		decls, err := declarationSource(source, folder, true)
		return Answer{goDeclarations: &decls}, err
	}
	source = withPackage(source)
	files, file, err := parseSource(source)
	if err != nil {
		return Answer{}, err
	}
	allowed := map[string]Slot{}
	for _, slot := range slots {
		allowed[slot.Name] = slot
	}
	answer := Answer{Functions: map[string]*string{}}
	var helpers []string
	for _, decl := range file.Decls {
		function, ok := decl.(*ast.FuncDecl)
		if ok && function.Recv == nil {
			if slot, ok := allowed[function.Name.Name]; ok {
				if function.Body == nil || "func "+function.Name.Name+strings.TrimPrefix(render(files, function.Type), "func") != slot.Signature {
					return Answer{}, fail(Refused, fmt.Errorf("keep signature %s", slot.Signature))
				}
				if _, exists := answer.Functions[slot.Name]; exists {
					return Answer{}, fail(Refused, fmt.Errorf("duplicate contract %s", slot.Name))
				}
				whole := render(files, function)
				answer.Functions[slot.Name] = &whole
				continue
			}
		}
		helpers = append(helpers, render(files, decl))
	}
	for _, slot := range slots {
		if _, ok := answer.Functions[slot.Name]; !ok {
			if !slot.Optional {
				return Answer{}, fail(Refused, fmt.Errorf("missing contract %s", slot.Name))
			}
			answer.Functions[slot.Name] = nil
		}
	}
	answer.Helpers = strings.Join(helpers, "\n\n")
	return answer, nil
}

func functionSource(source string, slot Slot) (string, error) {
	files, file, err := parseSource("package feature\n" + source)
	if err != nil {
		return "", fail(GoParse, fmt.Errorf("slot %s: %w", slot.Name, err))
	}
	if len(file.Decls) != 1 {
		return "", fail(Refused, fmt.Errorf("slot %s: expected exactly one function declaration", slot.Name))
	}
	function, ok := file.Decls[0].(*ast.FuncDecl)
	if !ok || function.Recv != nil || function.Type.TypeParams != nil || function.Body == nil {
		return "", fail(Refused, fmt.Errorf("slot %s: expected one function with a body, no receiver or type parameters", slot.Name))
	}
	if function.Name.Name != slot.Name {
		return "", fail(Refused, fmt.Errorf("slot %s: function name is %s", slot.Name, function.Name.Name))
	}
	_, expected, err := parseSource("package feature\n" + slot.Signature + " {}")
	if err != nil {
		return "", err
	}
	want := expected.Decls[0].(*ast.FuncDecl).Type
	typesInOrder := func(fields *ast.FieldList) string {
		var result []string
		if fields != nil {
			for _, field := range fields.List {
				count := len(field.Names)
				if count == 0 {
					count = 1
				}
				for range count {
					result = append(result, types.ExprString(field.Type))
				}
			}
		}
		return strings.Join(result, ", ")
	}
	for _, check := range []struct {
		name      string
		got, want *ast.FieldList
	}{
		{"parameter", function.Type.Params, want.Params},
		{"result", function.Type.Results, want.Results},
	} {
		if typesInOrder(check.got) != typesInOrder(check.want) {
			return "", fail(Refused, fmt.Errorf("slot %s: wrong %s types; keep signature %s", slot.Name, check.name, slot.Signature))
		}
	}
	return render(files, function), nil
}

func splice(path, source string, folder Folder, answer Answer, declare bool) (string, error) {
	files, file, err := parseSource(source)
	if err != nil {
		return "", err
	}
	helper, err := declarationSource(answer.Helpers, folder, false)
	if err != nil {
		return "", err
	}
	if declare {
		if answer.goDeclarations != nil {
			helper, err = declarationSource(*answer.goDeclarations, folder, true)
		} else {
			var types string
			types, err = typeSource(answer.Types, folder)
			helper += "\n" + types
		}
		if err != nil {
			return "", err
		}
	}
	contracts := contractNames(folder)
	var parts []string
	var importParts []string
	for _, decl := range file.Decls {
		if gen, ok := decl.(*ast.GenDecl); ok && gen.Tok == token.IMPORT {
			importParts = append(importParts, render(files, decl))
			continue
		}
		if contractDecl(decl, contracts) {
			function := decl.(*ast.FuncDecl)
			if _, replacing := answer.Functions[function.Name.Name]; replacing && !declare {
				continue
			}
			parts = append(parts, render(files, decl))
		} else if !declare {
			parts = append(parts, render(files, decl))
		}
	}
	helperFiles, helperFile, err := parseSource(withPackage(helper))
	if err != nil {
		return "", err
	}
	for _, decl := range helperFile.Decls {
		if gen, ok := decl.(*ast.GenDecl); ok && gen.Tok == token.IMPORT {
			importParts = append(importParts, render(helperFiles, decl))
		} else {
			parts = append(parts, render(helperFiles, decl))
		}
	}
	for _, slot := range folder.Slots {
		whole, ok := answer.Functions[slot.Name]
		if !ok || declare {
			continue
		}
		if whole == nil {
			if !slot.Optional {
				return "", fail(Refused, fmt.Errorf("required slot %s is null", slot.Name))
			}
			continue
		}
		contract, err := functionSource(*whole, slot)
		if err != nil {
			return "", err
		}
		parts = append(parts, "// "+slot.Comment+"\n"+contract)
	}
	// Seed the two framework imports: goimports resolves everything else from the workspace.
	importParts = append([]string{`import "github.com/fernandocamargo/contracts-experiment/checkout/arms/b/factory"`, `import "github.com/fernandocamargo/contracts-experiment/checkout/platform"`}, importParts...)
	parts = append(importParts, parts...)
	combined := "package " + file.Name.Name + "\n\n" + strings.Join(parts, "\n\n")
	fset, parsed, err := parseSource(combined)
	if err != nil {
		return "", err
	}
	// Merge imports before goimports; declarations can carry imports in their Go source.
	seen, declared := map[string]bool{}, map[string]bool{}
	var importsText []string
	parts = nil
	for _, decl := range parsed.Decls {
		if gen, ok := decl.(*ast.GenDecl); ok && gen.Tok == token.IMPORT {
			for _, spec := range gen.Specs {
				imp := spec.(*ast.ImportSpec)
				key, _ := strconv.Unquote(imp.Path.Value)
				if !seen[key] {
					importsText = append(importsText, "import "+render(fset, imp))
					seen[key] = true
				}
			}
			continue
		}
		for _, name := range names(decl) {
			if function, ok := decl.(*ast.FuncDecl); ok && function.Recv != nil {
				name = types.ExprString(function.Recv.List[0].Type) + "." + name
			}
			if name != "_" && declared[name] {
				return "", fail(Refused, fmt.Errorf("duplicate declaration %s", name))
			}
			declared[name] = true
		}
		parts = append(parts, render(fset, decl))
	}
	combined = "package " + file.Name.Name + "\n\n" + strings.Join(importsText, "\n") + "\n\n" + strings.Join(parts, "\n\n")
	formatted, err := imports.Process(filepath.Clean(path), []byte(combined), nil)
	if err != nil {
		return "", fail(GoParse, err)
	}
	return string(formatted), nil
}

type DeclarationChange struct {
	Old string `json:"old"`
	New string `json:"new"`
}

// changedUsers follows identifiers in the AST, including selectors of changed types.
func changedUsers(before, after string, folder Folder) map[string]DeclarationChange {
	decls := func(source string) map[string]string {
		result := map[string]string{}
		files, file, err := parseSource(source)
		if err != nil {
			return result
		}
		for _, decl := range file.Decls {
			if !contractDecl(decl, contractNames(folder)) {
				for _, name := range names(decl) {
					result[name] = render(files, decl)
				}
			}
		}
		return result
	}
	old, next := decls(before), decls(after)
	changed := map[string]bool{}
	mark := func(name, source string) {
		changed[name] = true
		_, file, err := parseSource("package feature\n" + source)
		if err != nil {
			return
		}
		ast.Inspect(file, func(node ast.Node) bool {
			if field, ok := node.(*ast.Field); ok {
				for _, name := range field.Names {
					changed[name.Name] = true
				}
			}
			return true
		})
	}
	for name, text := range old {
		if next[name] != text {
			mark(name, text)
		}
	}
	for name, text := range next {
		if old[name] != text {
			mark(name, text)
		}
	}
	marks := map[string]DeclarationChange{}
	_, file, err := parseSource(after)
	if err != nil {
		return marks
	}
	for _, decl := range file.Decls {
		if !contractDecl(decl, contractNames(folder)) {
			continue
		}
		function := decl.(*ast.FuncDecl)
		ast.Inspect(function.Body, func(node ast.Node) bool {
			if id, ok := node.(*ast.Ident); ok && changed[id.Name] {
				marks[function.Name.Name] = DeclarationChange{declarations(before, folder), declarations(after, folder)}
			}
			return true
		})
	}
	return marks
}

func groupSlots(folder Folder, group []string) []Slot {
	var slots []Slot
	for _, name := range group {
		for _, slot := range folder.Slots {
			if slot.Name == name {
				slots = append(slots, slot)
			}
		}
	}
	return slots
}

func owner(folder Folder, slot string) string {
	for _, group := range folder.Groups {
		for _, name := range group {
			if name == slot {
				return folder.Folder + "#" + strings.Join(group, ",")
			}
		}
	}
	return folder.Folder + "#declarations"
}

func sortedKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
