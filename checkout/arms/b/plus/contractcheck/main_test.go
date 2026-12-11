package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func folder(test *testing.T, spec string, contracts string) string {
	test.Helper()
	root := test.TempDir()
	dir := filepath.Join(root, "feature")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		test.Fatal(err)
	}
	if spec != "" {
		os.WriteFile(filepath.Join(dir, "feature.json"), []byte(spec), 0o644)
	}
	os.WriteFile(filepath.Join(dir, "contracts.go"), []byte(contracts), 0o644)
	os.WriteFile(filepath.Join(dir, "zz_generated.go"), []byte("package x\n\nimport \"time\"\n\nvar _ = time.Now()\n"), 0o644)
	return root
}

func rules(test *testing.T, root string) string {
	test.Helper()
	findings, err := Check(root)
	if err != nil {
		test.Fatal(err)
	}
	var list []string
	for _, finding := range findings {
		list = append(list, finding.Rule)
	}
	return strings.Join(list, ",")
}

func TestEachMistakeIsFound(test *testing.T) {
	cases := map[string]struct{ spec, code, want string }{
		"plumbing": {"", `package x
import ("time"; "net/http")
func Steps() { _ = time.Now(); _ = http.Client{}; go func() {}() }`, "B01,B01,B01"},
		"a lock": {"", `package x
func Steps(tx T) { tx.Lock("t", "k") }`, "B01"},
		"apply writes its resource": {`{"resource": {"table": "orders", "param": "id"}}`, `package x
func Apply(env E) { env.Tx.Put("orders", "k", 1, 0); env.Tx.Put("journal", "k", 1, 0) }`, "B02"},
		"project reads": {"", `package x
func Project(view V, event E) { store.Get("t", "k", nil) }`, "B03"},
		"a step without its key": {"", `package x
func StepPay(ctx C, services S, key string, state *T) error { _, err := services.Provider.Authorize(ctx, "x", m); return err }`, "B04"},
		"a retry loop": {"", `package x
func Steps(env E) { for i := 0; i < 3; i++ { if _, err := env.Provider.Capture(ctx, "x", m); err != nil { continue } } }`, "B05"},
		"an error text in an answer": {"", `package x
func Steps(err error) error { return factory.Conflict("failed: " + err.Error()) }`, "B06"},
	}
	for name, each := range cases {
		if got := rules(test, folder(test, each.spec, each.code)); got != each.want {
			test.Errorf("%s: got %q, want %q", name, got, each.want)
		}
	}
}

func TestCorrectContractsPass(test *testing.T) {
	code := `package x
func Apply(ctx C, env E, resource R, input I) (R, O, error) { env.Tx.Put("journal", "k", 1, 0); return resource, O{}, nil }
func StepPay(ctx C, services S, key string, state *T) error { _, err := services.Provider.Authorize(ctx, key, m); return err }
func StepPrice(ctx C, services S, key string, state *T) error { _, err := services.Catalogue.Price(ctx, "sku"); return err }
func Project(view V, event E) (V, error) { view.N++; return view, nil }
func Steps(ctx C, env E) error { if err := env.Publish("t", 1); err != nil { return err }; return factory.Conflict("the order has shipped") }`
	if got := rules(test, folder(test, `{"resource": {"table": "orders", "param": "id"}}`, code)); got != "" {
		test.Errorf("correct contracts got findings: %s", got)
	}
}

// The examples of way B are correct: the linter must find nothing in them.
func TestTheExamplesPass(test *testing.T) {
	findings, err := Check("../../features")
	if err != nil {
		test.Fatal(err)
	}
	for _, finding := range findings {
		test.Errorf("an example: %s", finding)
	}
}

// Way B+'s skills are parts of REFERENCE.md, word for word: no skill may teach what the reference does not.
func TestTheSkillsAreTheReferencesParts(test *testing.T) {
	reference, err := os.ReadFile("../../REFERENCE.md")
	if err != nil {
		test.Fatal(err)
	}
	skills, _ := filepath.Glob("../.opencode/skills/*/SKILL.md")
	if len(skills) != 5 {
		test.Fatalf("%d skills, want 5", len(skills))
	}
	for _, path := range skills {
		raw, _ := os.ReadFile(path)
		text := string(raw)
		start := strings.Index(text, "## Part ")
		if start < 0 {
			test.Errorf("%s holds no part of the reference", path)
			continue
		}
		if body := strings.TrimSpace(text[start:]); !strings.Contains(string(reference), body) {
			test.Errorf("%s differs from the reference's part", path)
		}
	}
}
