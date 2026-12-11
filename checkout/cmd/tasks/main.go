// Command tasks prints the experiment's tasks.
//
//	go run ./checkout/cmd/tasks list           every task: id, folder, title
//	go run ./checkout/cmd/tasks text <id>      the task's text, for the agent
//	go run ./checkout/cmd/tasks feature <id>   way B's feature.json
//	go run ./checkout/cmd/tasks json <id>      the whole task
//	go run ./checkout/cmd/tasks folders <id>   way B's folders of the task, one a line
//	go run ./checkout/cmd/tasks write-b <id> <features dir>       write way B's feature.json files
//	go run ./checkout/cmd/tasks reference-b <id> <features dir>   write way B's reference contracts (dry runs)
//	go run ./checkout/cmd/tasks glue <a|b> <id> <file>            write the test that runs the hidden tests
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/fernandocamargo/contracts-experiment/checkout/hidden/reference"
	"github.com/fernandocamargo/contracts-experiment/checkout/tasks"
)

const module = "github.com/fernandocamargo/contracts-experiment"

// folders returns way B's folders of a task: the main one first.
func folders(task tasks.Task) []string {
	extra := make([]string, 0, len(task.Extra))
	for name := range task.Extra {
		extra = append(extra, name)
	}
	sort.Strings(extra)
	return append([]string{task.Name}, extra...)
}

func write(path string, content string) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		fail(err.Error())
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		fail(err.Error())
	}
}

func main() {
	if len(os.Args) < 2 {
		fail("usage: tasks list | text <id> | feature <id> | json <id>")
	}
	if os.Args[1] == "list" {
		for _, task := range tasks.All() {
			fmt.Printf("%-16s %-24s %s\n", task.ID, task.Name, task.Title)
		}
		return
	}
	if len(os.Args) < 3 {
		fail("which task?")
	}
	id, arm := os.Args[2], ""
	if os.Args[1] == "glue" {
		id, arm = argument(3), os.Args[2]
		os.Args = append(os.Args[:2], os.Args[3:]...)
	}
	task, found := tasks.Find(id)
	if !found {
		fail("no task " + os.Args[2])
	}
	switch os.Args[1] {
	case "text":
		fmt.Print(task.Text)
	case "feature":
		print(task.Feature)
	case "json":
		print(task)
	case "folders":
		fmt.Println(strings.Join(folders(task), "\n"))
	case "write-b":
		for _, name := range folders(task) {
			spec := task.Feature
			if name != task.Name {
				spec = task.Extra[name]
			}
			if spec == nil {
				// The team cannot express the feature with the factory's kinds yet: the folder starts empty.
				if err := os.MkdirAll(filepath.Join(argument(3), name), 0o755); err != nil {
					fail(err.Error())
				}
				continue
			}
			encoded, _ := json.MarshalIndent(spec, "", "  ")
			write(filepath.Join(argument(3), name, "feature.json"), string(encoded)+"\n")
		}
	case "reference-b":
		solution, err := reference.B(task)
		if err != nil {
			fail(err.Error())
		}
		for name, source := range solution {
			write(filepath.Join(argument(3), name, "contracts.go"), source)
		}
	case "glue":
		write(argument(3), glue(arm, task))
	default:
		fail("unknown command " + os.Args[1])
	}
}

func print(value any) {
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		fail(err.Error())
	}
	fmt.Println(string(encoded))
}

func fail(message string) {
	fmt.Fprintln(os.Stderr, message)
	os.Exit(1)
}

func argument(index int) string {
	if len(os.Args) <= index {
		fail("missing argument")
	}
	return os.Args[index]
}

// glue is the test the runner adds after the agent's work: it builds the task's service and runs its hidden tests.
func glue(arm string, task tasks.Task) string {
	imports, build := "", ""
	switch arm {
	case "a":
		imports = fmt.Sprintf("\tfeature %q\n", module+"/arms/a/features/"+task.Name)
		build = "feature.NewService"
	case "b", "bp":
		mounts := []string{}
		for index, name := range folders(task) {
			imports += fmt.Sprintf("\tfeature%d %q\n", index, module+"/checkout/arms/b/features/"+name)
			mounts = append(mounts, fmt.Sprintf("feature%d.Mount", index))
		}
		imports += fmt.Sprintf("\t%q\n", module+"/checkout/arms/b/factory")
		build = "func(deps platform.Dependencies) platform.Service { return factory.Build(deps, " + strings.Join(mounts, ", ") + ") }"
	default:
		fail("the arm is a or b")
	}
	return fmt.Sprintf("package zzcheck\n\nimport (\n\t\"testing\"\n\n%s\t%q\n\t%q\n)\n\nvar _ platform.Service\n\nfunc TestHidden(test *testing.T) { hidden.Run(test, %q, %s) }\n",
		imports, module+"/checkout/hidden", module+"/checkout/platform", task.ID, build)
}
