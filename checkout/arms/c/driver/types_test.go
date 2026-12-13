package driver

import (
	"context"
	"errors"
	"go/ast"
	"go/types"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

func exampleTypeAnswer(t *testing.T, name string) Answer {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata/types", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return decodeAnswer(t, string(raw))
}

func TestTypesAsDataCompileWithNineExamplesOwnContracts(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	for _, key := range sortedKeys(exampleTable) {
		name := exampleTable[key]
		t.Run(name, func(t *testing.T) {
			root := exampleWorkspace(t, name)
			folders, err := Manifest(ctx, root, []string{bPath + "/features/" + name})
			if err != nil {
				t.Fatal(err)
			}
			folder := folders[0]
			answer := exampleTypeAnswer(t, name)
			if err := validate(DeclarationsSchema(folder.Types), answer); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, folder.Folder, "contracts.go")
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			candidate, err := splice(path, string(raw), folder, answer, true)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(candidate), 0o644); err != nil {
				t.Fatal(err)
			}
			if output, err := Generate(ctx, root); err != nil {
				t.Fatalf("generate: %v\n%s", err, output)
			}
			if output, err := command(ctx, root, "go", "test", "./"+folder.Folder, "-count=1"); err != nil {
				t.Fatalf("example contracts and public tests: %v\n%s", err, output)
			}
		})
	}
}

func TestTypeExpressionsAndTagsRoundTrip(t *testing.T) {
	folder := fixtureFolder()
	answer := decodeAnswer(t, `{"types":{"Input":{"fields":[{"name":"Values","type":"map[string][]*Output","tags":{"path":"id","json":"-","note":"quote\" slash\\ tick`+"`"+`\n\t"}}]},"Output":{"underlying":"[]string"}},"helpers":""}`)
	source, err := typeSource(answer.Types, folder)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := typeSource(answer.Types, folder); err != nil || source != again {
		t.Fatal("types render nondeterministically")
	}
	files, file, err := parseSource("package demo\n" + source)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := new(types.Config).Check("demo", files, []*ast.File{file}, nil); err != nil {
		t.Fatalf("types do not compile: %v\n%s", err, source)
	}
	field := file.Decls[0].(*ast.GenDecl).Specs[0].(*ast.TypeSpec).Type.(*ast.StructType).Fields.List[0]
	tag, err := strconv.Unquote(field.Tag.Value)
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range (*answer.Types["Input"].Fields)[0].Tags {
		if got, ok := reflect.StructTag(tag).Lookup(key); !ok || got != value {
			t.Fatalf("tag %s = %q, want %q", key, got, value)
		}
	}
}

func TestInvalidTypeDataIsRejected(t *testing.T) {
	for _, test := range []struct {
		name, definition, kind string
	}{
		{"field type", `{"fields":[{"name":"Value","type":"map[","tags":{}}]}`, GoParse},
		{"underlying type", `{"underlying":"[]"}`, GoParse},
		{"underlying injection", `{"underlying":"int; var injected = 1"}`, GoParse},
		{"field injection", `{"fields":[{"name":"Value; Bad","type":"string","tags":{}}]}`, Refused},
		{"keyword field", `{"fields":[{"name":"type","type":"string","tags":{}}]}`, Refused},
		{"tag key", `{"fields":[{"name":"Value","type":"string","tags":{"json:bad":"x"}}]}`, Refused},
		{"underlying struct", `{"underlying":"(struct{})"}`, Refused},
	} {
		t.Run(test.name, func(t *testing.T) {
			answer := decodeAnswer(t, `{"types":{"Input":`+test.definition+`,"Output":{"fields":[]}},"helpers":""}`)
			_, err := typeSource(answer.Types, fixtureFolder())
			var failure *failure
			if !errors.As(err, &failure) || failure.kind != test.kind {
				t.Fatalf("want %s, got %v", test.kind, err)
			}
		})
	}
	answer := decodeAnswer(t, `{"types":{"Input":{"fields":[]}},"helpers":""}`)
	if _, err := typeSource(answer.Types, fixtureFolder()); err == nil || !strings.Contains(err.Error(), "manifest") {
		t.Fatalf("missing type accepted: %v", err)
	}
}
