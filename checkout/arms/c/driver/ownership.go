package driver

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var missingMemberPatterns = []*regexp.Regexp{
	regexp.MustCompile(`\(type \*?([\w.]+)(?:\[[^]]+\])? has no field or method \w+\)`),
	regexp.MustCompile(`unknown field \w+ in struct literal of type \*?([\w.]+)`),
	regexp.MustCompile(`\*?([\w.]+)(?:\[[^]]+\])? does not implement .+ \(missing method \w+\)`),
}

// sharedTypeOwner routes missing members to the folder that declares the receiver type.
func sharedTypeOwner(root string, finding Finding, folders []Folder) string {
	if finding.Check != "build" || finding.File == nil {
		return ""
	}
	var typeName string
	for _, pattern := range missingMemberPatterns {
		if match := pattern.FindStringSubmatch(finding.Message); match != nil {
			typeName = match[1]
			break
		}
	}
	if typeName == "" {
		return ""
	}
	folder := folderAt(root, *finding.File, folders)
	if alias, name, qualified := strings.Cut(typeName, "."); qualified {
		filePath := *finding.File
		if !filepath.IsAbs(filePath) {
			filePath = filepath.Join(root, filePath)
		}
		file, err := parser.ParseFile(token.NewFileSet(), filePath, nil, parser.ImportsOnly)
		if err != nil {
			return ""
		}
		found := false
		for _, spec := range file.Imports {
			path, _ := strconv.Unquote(spec.Path.Value)
			for _, candidate := range folders {
				if path != modulePath+"/"+candidate.Folder {
					continue
				}
				declaration, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, candidate.Folder, "contracts.go"), nil, parser.PackageClauseOnly)
				if err != nil {
					continue
				}
				importName := declaration.Name.Name
				if spec.Name != nil {
					importName = spec.Name.Name
				}
				if alias == importName {
					folder, found = candidate, true
				}
			}
		}
		if !found {
			return ""
		}
		typeName = name
	}
	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, folder.Folder, "contracts.go"), nil, 0)
	if err != nil {
		return ""
	}
	for _, decl := range file.Decls {
		if gen, ok := decl.(*ast.GenDecl); ok && gen.Tok == token.TYPE {
			for _, spec := range gen.Specs {
				if spec.(*ast.TypeSpec).Name.Name == typeName {
					return owner(folder, "")
				}
			}
		}
	}
	return ""
}
