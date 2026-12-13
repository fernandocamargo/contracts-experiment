package driver

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestPlatformAPIForPublicExampleStubs(t *testing.T) {
	root := exampleWorkspace(t, "capture-payment")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	var paths []string
	for _, key := range sortedKeys(exampleTable) {
		paths = append(paths, bPath+"/features/"+exampleTable[key])
	}
	folders, err := Manifest(ctx, root, paths)
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range folders {
		if err := os.Remove(filepath.Join(root, folder.Folder, "contracts.go")); err != nil {
			t.Fatal(err)
		}
	}
	if output, err := Generate(ctx, root); err != nil {
		t.Fatalf("generate stubs: %v\n%s", err, output)
	}
	r := run{config: Config{Root: root, Variant: "C-repaired"}}
	for _, folder := range folders {
		t.Run(filepath.Base(folder.Folder), func(t *testing.T) {
			text, err := r.platformAPI(ctx, folder)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("API characters: %d", utf8.RuneCountInString(text))
			if folder.Kind == "projection" {
				if text != "" {
					t.Fatal("projection stub and example import no platform packages")
				}
				return
			}
			for _, want := range []string{
				"package factory (" + modulePath + "/" + bPath + "/factory)",
				"package platform (" + modulePath + "/checkout/platform)",
				"type Env struct{Tx platform.Tx; Caller platform.Identity; Services}",
				"Capture(ctx context.Context, paymentID string, amount Money) (Receipt, error)",
				"func (Env).Publish(topic string, body any) error",
				"Put(table string, key string, value any, expected int64) (version int64, err error)",
				"var ErrTimeout error",
			} {
				if !strings.Contains(text, want) {
					t.Errorf("API lacks %q", want)
				}
			}
			for _, unwanted := range []string{"package context", "//", "return ", "mutex sync.Mutex", "func (view scoped)"} {
				if strings.Contains(text, unwanted) {
					t.Errorf("API contains documentation, bodies, private members or unselected packages: %q", unwanted)
				}
			}
			if len(text) > 25000 {
				t.Fatalf("API grew beyond a short signature listing: %d characters", len(text))
			}
			// Repairs must keep the original package set even after imports change.
			if err := os.WriteFile(filepath.Join(root, folder.Folder, "contracts.go"), []byte("package feature\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if again, err := r.platformAPI(ctx, folder); err != nil || again != text {
				t.Fatalf("API changed after declarations: %v", err)
			}
		})
	}
}

func TestPlatformAPIUsesTheUnionOfStubAndExampleImports(t *testing.T) {
	root := exampleWorkspace(t, "capture-payment")
	folder := fixtureFolder()
	folder.Folder = bPath + "/features/capture-payment"
	source := "package capturepayment\nimport _ \"" + modulePath + "/checkout/platform/memory\"\n"
	if err := os.WriteFile(filepath.Join(root, folder.Folder, "contracts.go"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	r := run{config: Config{Root: root}}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	text, err := r.platformAPI(ctx, folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"factory", "platform", "memory"} {
		if !strings.Contains(text, "package "+name+" (") {
			t.Errorf("API lacks %s from the stub/example union", name)
		}
	}
}
