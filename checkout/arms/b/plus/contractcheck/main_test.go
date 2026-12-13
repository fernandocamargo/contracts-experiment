package main

import (
	"os"
	"path/filepath"
	"regexp"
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
		"apply writes its resource": {`{"route":"PATCH /orders/{id}", "resource": {"table": "orders", "param": "id"}}`, `package x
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
	if got := rules(test, folder(test, `{"route":"PATCH /orders/{id}", "resource": {"table": "orders", "param": "id"}}`, code)); got != "" {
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

// No skill may teach what the reference does not. Since 1047f66 the skills are
// digests, so check their vocabulary and sources rather than word-for-word text.
func TestTheSkillsAreDigestsOfTheReference(test *testing.T) {
	const root = "../../../../.."
	const features = "checkout/arms/b/features"
	reference, err := os.ReadFile("../../REFERENCE.md")
	if err != nil {
		test.Fatal(err)
	}
	skills, err := filepath.Glob("../.opencode/skills/*/SKILL.md")
	if err != nil {
		test.Fatal(err)
	}
	if len(skills) != 5 {
		test.Fatalf("%d skills, want 5", len(skills))
	}
	code := regexp.MustCompile("`([^`]+)`")
	part := regexp.MustCompile(`\bPart ([1-9][0-9]*)\b`)
	examples := map[string]bool{}
	for _, match := range regexp.MustCompile("(?m)^\\| `([a-z]+(?:-[a-z]+)+)` \\|").FindAllStringSubmatch(string(reference), -1) {
		examples[match[1]] = true
	}
	for _, path := range skills {
		test.Run(filepath.Base(filepath.Dir(path)), func(test *testing.T) {
			raw, err := os.ReadFile(path)
			if err != nil {
				test.Fatal(err)
			}
			text := string(raw)
			parts := part.FindAllStringSubmatch(text, -1)
			if len(parts) == 0 {
				test.Errorf("%s names no Part n of the reference", path)
			}
			for _, match := range parts {
				heading := regexp.MustCompile(`(?m)^## Part ` + match[1] + `\. `)
				if !heading.Match(reference) {
					test.Errorf("%s names %s, which has no heading in REFERENCE.md", path, match[0])
				}
			}
			sources := string(reference)
			paths := map[string]bool{}
			for index, line := range strings.Split(text, "\n") {
				for _, match := range code.FindAllStringSubmatch(line, -1) {
					name := match[1]
					candidate := strings.TrimPrefix(name, "./")
					if examples[name] {
						candidate = filepath.Join(features, name)
					} else if !strings.Contains(name, "/") {
						if _, err := os.Stat(filepath.Join(root, name)); err == nil {
							paths[name] = true
						}
						continue
					}
					if !filepath.IsLocal(candidate) {
						test.Errorf("%s:%d: path %q is not within the repository", path, index+1, name)
						continue
					}
					info, err := os.Stat(filepath.Join(root, candidate))
					if err != nil {
						test.Errorf("%s:%d: path %q: %v", path, index+1, name, err)
						continue
					}
					paths[name] = true
					if info.IsDir() && strings.HasPrefix(candidate, features+"/") && strings.TrimSuffix(candidate, "/") != features {
						for _, file := range []string{"contracts.go", "feature.json"} {
							example, err := os.ReadFile(filepath.Join(root, candidate, file))
							if err != nil {
								test.Fatal(err)
							}
							sources += "\n" + string(example)
						}
					}
				}
			}
			for index, line := range strings.Split(text, "\n") {
				for _, match := range code.FindAllStringSubmatch(line, -1) {
					name := match[1]
					if !paths[name] && !skillNameIn(sources, name) {
						test.Errorf("%s:%d: name %q is absent from REFERENCE.md and this skill's examples", path, index+1, name)
					}
				}
			}
		})
	}
}

func skillNameIn(source, name string) bool {
	pattern := regexp.QuoteMeta(name)
	placeholder := regexp.MustCompile(`<[A-Za-z][A-Za-z0-9_]*>`)
	pattern = placeholder.ReplaceAllString(pattern, `(?:<[A-Za-z][A-Za-z0-9_]*>|[A-Za-z][A-Za-z0-9_]*)`)
	return regexp.MustCompile(`(^|[^A-Za-z0-9_])` + pattern + `($|[^A-Za-z0-9_])`).MatchString(source)
}
