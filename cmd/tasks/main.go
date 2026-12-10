// Command tasks prints the task list, or one task as the agent reads it.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"

	"github.com/fernandocamargo/contracts-experiment/spec"
)

func main() {
	all := spec.All()
	if len(os.Args) > 1 {
		index, err := strconv.Atoi(os.Args[1])
		if err != nil || index < 0 || index >= len(all) {
			fmt.Fprintln(os.Stderr, "usage: tasks [index]")
			os.Exit(2)
		}
		if len(os.Args) > 2 && os.Args[2] == "json" {
			encoded, _ := json.MarshalIndent(all[index], "", "  ")
			fmt.Println(string(encoded))
			return
		}
		fmt.Print(all[index].Text())
		return
	}
	for index, task := range all {
		kind := "main"
		switch {
		case index < spec.Examples:
			kind = "example"
		case index < spec.Examples+spec.Pilot:
			kind = "pilot"
		}
		fmt.Printf("%2d %-8s %-28s %s %d attempts\n", index, kind, task.Name, task.Path, task.Attempts)
	}
}
