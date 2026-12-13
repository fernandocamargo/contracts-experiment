// Command perfect writes a work order from the task generator's data and text.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/c/driver"
	"github.com/fernandocamargo/contracts-experiment/checkout/tasks"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

const featuresPath = "checkout/arms/b/features"

func main() {
	if err := execute(context.Background(), os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func execute(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("perfect", flag.ContinueOnError)
	root := flags.String("root", "", "task workspace; without it, use the generated feature settings")
	taskPath := flags.String("task", "", "identify the generated task by its exact text instead of its id")
	if err := flags.Parse(args); err != nil {
		return err
	}
	var task tasks.Task
	var found bool
	paths := flags.Args()
	if *taskPath != "" {
		raw, err := os.ReadFile(*taskPath)
		if err != nil {
			return err
		}
		for _, candidate := range tasks.All() {
			if candidate.Text == string(raw) {
				task, found = candidate, true
				break
			}
		}
	} else if len(paths) > 0 {
		task, found = tasks.Find(paths[0])
		paths = paths[1:]
	} else {
		return fmt.Errorf("usage: perfect [-root workspace] task-id [folder ...] > order.json")
	}
	if !found {
		return fmt.Errorf("no generated task matches the supplied id or exact task text")
	}
	expected := taskPaths(task)
	if len(paths) == 0 {
		paths = expected
	}
	if !samePaths(paths, expected) {
		return fmt.Errorf("task %s owns %v, got %v", task.ID, expected, paths)
	}
	var folders []driver.Folder
	var err error
	if *root != "" {
		folders, err = driver.Manifest(ctx, *root, paths)
	} else {
		folders, err = generatedManifest(ctx, task)
	}
	if err != nil {
		return err
	}
	order, _, err := makeOrder(task, folders)
	if err != nil {
		return err
	}
	if err := checkOrder(task.Text, folders, order); err != nil {
		return err
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(order)
}

func taskPaths(task tasks.Task) []string {
	paths := []string{featuresPath + "/" + task.Name}
	for name := range task.Extra {
		paths = append(paths, featuresPath+"/"+name)
	}
	sort.Strings(paths)
	return paths
}

func samePaths(left, right []string) bool {
	left = append([]string{}, left...)
	sort.Strings(left)
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func repository() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "checkout/tasks/tasks.go")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("run perfect from the repository or one of its subdirectories")
		}
		dir = parent
	}
}

func generatedManifest(ctx context.Context, task tasks.Task) ([]driver.Folder, error) {
	repo, err := repository()
	if err != nil {
		return nil, err
	}
	root, err := os.MkdirTemp("", "perfect-manifest-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(root)
	settings := map[string]map[string]any{task.Name: task.Feature}
	if task.Request() {
		settings[task.Name] = nil
	}
	for name, feature := range task.Extra {
		settings[name] = feature
	}
	for name, feature := range settings {
		dir := filepath.Join(root, featuresPath, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		if feature == nil {
			continue
		}
		raw, err := json.Marshal(feature)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(dir, "feature.json"), raw, 0o644); err != nil {
			return nil, err
		}
	}
	args := []string{"run", "./cmd/generate", "-slots"}
	for _, path := range taskPaths(task) {
		args = append(args, filepath.Join(root, path))
	}
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = filepath.Join(repo, "checkout/arms/b")
	raw, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("generated manifest: %w: %s", err, raw)
	}
	var folders []driver.Folder
	if err := json.Unmarshal(raw, &folders); err != nil {
		return nil, err
	}
	for i := range folders {
		folders[i].Folder = featuresPath + "/" + filepath.Base(folders[i].Folder)
	}
	return folders, nil
}

func checkOrder(text string, folders []driver.Folder, order driver.Order) error {
	raw, err := json.Marshal(order)
	if err != nil {
		return err
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	raw, err = json.Marshal(driver.OrderSchema(folders))
	if err != nil {
		return err
	}
	var schema any
	if err := json.Unmarshal(raw, &schema); err != nil {
		return err
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("order.json", schema); err != nil {
		return err
	}
	compiled, err := compiler.Compile("order.json")
	if err != nil {
		return err
	}
	if err := compiled.Validate(value); err != nil {
		return err
	}
	for _, section := range order.Folders {
		quotes := append(append([]string{}, section.Declarations...), section.Need...)
		for _, assigned := range section.Slots {
			quotes = append(quotes, assigned...)
		}
		for _, quote := range quotes {
			if quote == "" || !strings.Contains(text, quote) {
				// The perfect order is the adapter's own: a quote absent from the task is a fault in it, so it stops (#1541).
				return fmt.Errorf("quote absent from task: %q", quote)
			}
		}
	}
	return nil
}
