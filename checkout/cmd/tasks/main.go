// Command tasks prints the experiment's tasks.
//
//	go run ./checkout/cmd/tasks list           every task: id, folder, title
//	go run ./checkout/cmd/tasks text <id>      the task's text, for the agent
//	go run ./checkout/cmd/tasks feature <id>   way B's feature.json
//	go run ./checkout/cmd/tasks json <id>      the whole task
package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/fernandocamargo/contracts-experiment/checkout/tasks"
)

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
	task, found := tasks.Find(os.Args[2])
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
