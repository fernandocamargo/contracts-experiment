// Command selfcheck proves each task before an agent gets it. For each task it makes a fresh workspace, as the
// runner does, puts way B's reference solution in the feature's folder, runs the build, copies the hidden tests in,
// and runs them. A task passes only when its hidden tests pass on a correct solution.
//
//	go run ./checkout/cmd/selfcheck [-v] [task id ...]
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/fernandocamargo/contracts-experiment/checkout/hidden/reference"
	"github.com/fernandocamargo/contracts-experiment/checkout/tasks"
)

const module = "github.com/fernandocamargo/contracts-experiment"

func main() {
	verbose := flag.Bool("v", false, "print the output of every task")
	record := flag.Bool("record", false, "write checkout/hidden/expected.json: the hidden checks of each task, from its reference run")
	flag.Parse()
	root, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		fail("run it from the repository's root")
	}
	chosen := map[string]bool{}
	for _, id := range flag.Args() {
		chosen[id] = true
	}
	failed := 0
	expected := map[string][]string{}
	for _, task := range tasks.All() {
		if len(chosen) > 0 && !chosen[task.ID] {
			continue
		}
		output, err := check(root, task)
		status := "pass"
		if err != nil {
			status, failed = "FAIL: "+err.Error(), failed+1
		}
		expected[task.ID] = passed(output)
		fmt.Printf("%-16s %-22s %s (%d checks)\n", task.ID, task.Name, status, len(expected[task.ID]))
		if err != nil || *verbose {
			fmt.Println(indent(output))
		}
	}
	if failed > 0 {
		os.Exit(1)
	}
	if *record {
		encoded, _ := json.MarshalIndent(expected, "", " ")
		if err := os.WriteFile(filepath.Join(root, "checkout/hidden/expected.json"), append(encoded, '\n'), 0o644); err != nil {
			fail(err.Error())
		}
	}
}

// passed returns the hidden checks that passed, from go test -v output: the subtests of TestHidden.
func passed(output string) []string {
	var names []string
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if name, ok := strings.CutPrefix(line, "--- PASS: TestHidden/"); ok {
			names = append(names, strings.Fields(name)[0])
		}
	}
	return names
}

func check(root string, task tasks.Task) (string, error) {
	work, err := os.MkdirTemp("", "selfcheck-"+task.ID+"-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	for _, path := range []string{"go.mod", "checkout/platform", "checkout/TEAM-RULES.md", "checkout/arms/b", "checkout/tasks", "checkout/hidden"} {
		if err := os.MkdirAll(filepath.Join(work, filepath.Dir(path)), 0o755); err != nil {
			return "", err
		}
		if output, err := exec.Command("cp", "-R", filepath.Join(root, path), filepath.Join(work, path)).CombinedOutput(); err != nil {
			return string(output), err
		}
	}
	if plain, ok, err := reference.A(task); ok || err != nil {
		if err != nil {
			return "", err
		}
		return checkPlain(work, task, plain)
	}
	solution, err := reference.B(task)
	if err != nil {
		return "", err
	}
	specs := map[string]map[string]any{task.Name: task.Feature}
	for name, spec := range task.Extra {
		specs[name] = spec
	}
	imports, mounts := "", ""
	for name, spec := range specs {
		folder := filepath.Join(work, "checkout/arms/b/features", name)
		if _, err := os.Stat(folder); err == nil {
			return "", fmt.Errorf("an example already uses the folder %s", name)
		}
		if err := os.MkdirAll(folder, 0o755); err != nil {
			return "", err
		}
		encoded, _ := json.MarshalIndent(spec, "", "  ")
		for file, content := range map[string]string{"feature.json": string(encoded) + "\n", "contracts.go": solution[name]} {
			if err := os.WriteFile(filepath.Join(folder, file), []byte(content), 0o644); err != nil {
				return "", err
			}
		}
		imports += fmt.Sprintf("\t%s %q\n", reference.Package(name), module+"/checkout/arms/b/features/"+name)
		mounts += reference.Package(name) + ".Mount, "
	}
	folder := filepath.Join(work, "checkout/arms/b/features", task.Name)
	// The glue: the hidden tests build the task's folders into one service.
	glue := fmt.Sprintf("package %s_test\n\nimport (\n\t\"testing\"\n\n%s\t%q\n\t%q\n\t%q\n)\n\nfunc TestHidden(test *testing.T) {\n\thidden.Run(test, %q, func(deps platform.Dependencies) platform.Service { return factory.Build(deps, %s) })\n}\n",
		reference.Package(task.Name), imports, module+"/checkout/arms/b/factory", module+"/checkout/hidden", module+"/checkout/platform", task.ID, mounts)
	generate := exec.Command("go", "run", "./cmd/generate")
	generate.Dir = filepath.Join(work, "checkout/arms/b")
	if output, err := generate.CombinedOutput(); err != nil {
		return string(output), fmt.Errorf("the build stopped")
	}
	if err := os.WriteFile(filepath.Join(folder, "zz_hidden_test.go"), []byte(glue), 0o644); err != nil {
		return "", err
	}
	run := exec.Command("go", "test", "-race", "-count=1", "-run", "TestHidden", "-v", "./checkout/arms/b/features/"+task.Name+"/")
	run.Dir = work
	output, err := run.CombinedOutput()
	if err != nil {
		return string(output), fmt.Errorf("the hidden tests failed")
	}
	return string(output), nil
}

func indent(text string) string {
	return "    " + strings.ReplaceAll(strings.TrimSpace(text), "\n", "\n    ")
}

func fail(message string) {
	fmt.Fprintln(os.Stderr, message)
	os.Exit(1)
}

// checkPlain runs the hidden tests on a plain Go solution in way A's layout.
func checkPlain(work string, task tasks.Task, source string) (string, error) {
	folder := filepath.Join(work, "arms/a/features", task.Name)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return "", err
	}
	glue := fmt.Sprintf("package zzcheck\n\nimport (\n\t\"testing\"\n\n\tfeature %q\n\t%q\n)\n\nfunc TestHidden(test *testing.T) { hidden.Run(test, %q, feature.NewService) }\n",
		module+"/arms/a/features/"+task.Name, module+"/checkout/hidden", task.ID)
	if err := os.MkdirAll(filepath.Join(work, "checkout/zzcheck"), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(folder, "feature.go"), []byte(source), 0o644); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(work, "checkout/zzcheck/hidden_test.go"), []byte(glue), 0o644); err != nil {
		return "", err
	}
	vet := exec.Command("go", "vet", "./arms/a/features/"+task.Name+"/")
	vet.Dir = work
	if output, err := vet.CombinedOutput(); err != nil {
		return string(output), fmt.Errorf("the plain solution does not pass go vet")
	}
	run := exec.Command("go", "test", "-race", "-count=1", "-run", "TestHidden", "-v", "./checkout/zzcheck/")
	run.Dir = work
	output, err := run.CombinedOutput()
	if err != nil {
		return string(output), fmt.Errorf("the hidden tests failed")
	}
	return string(output), nil
}
