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
	for _, task := range tasks.All() {
		if len(chosen) > 0 && !chosen[task.ID] {
			continue
		}
		output, err := check(root, task)
		status := "pass"
		if err != nil {
			status, failed = "FAIL: "+err.Error(), failed+1
		}
		fmt.Printf("%-16s %-22s %s\n", task.ID, task.Name, status)
		if err != nil || *verbose {
			fmt.Println(indent(output))
		}
	}
	if failed > 0 {
		os.Exit(1)
	}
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
	folder := filepath.Join(work, "checkout/arms/b/features", task.Name)
	if _, err := os.Stat(folder); err == nil {
		return "", fmt.Errorf("an example already uses the folder %s", task.Name)
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return "", err
	}
	spec, _ := json.MarshalIndent(task.Feature, "", "  ")
	contracts, err := reference.B(task)
	if err != nil {
		return "", err
	}
	glue := fmt.Sprintf("package %s_test\n\nimport (\n\t\"testing\"\n\n\tfeature %q\n\t%q\n)\n\nfunc TestHidden(test *testing.T) { hidden.Run(test, %q, feature.NewService) }\n",
		reference.Package(task.Name), module+"/checkout/arms/b/features/"+task.Name, module+"/checkout/hidden", task.ID)
	for name, content := range map[string]string{"feature.json": string(spec) + "\n", "contracts.go": contracts} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o644); err != nil {
			return "", err
		}
	}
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
