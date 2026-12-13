package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/c/driver"
)

func main() {
	model := flag.String("model", os.Getenv("MODEL"), "Ollama model alias")
	recordDir := flag.String("record", "agent", "record directory")
	calls := flag.Int("calls", 250, "model call budget")
	timeout := flag.Duration("timeout", 60*time.Minute, "wall-clock budget")
	flag.Parse()
	if flag.NArg() != 2 || *model == "" {
		fmt.Fprintln(os.Stderr, "usage: interpret -model alias task.md manifest.json > order.json")
		os.Exit(2)
	}
	if err := interpret(*model, *recordDir, *calls, *timeout, flag.Arg(0), flag.Arg(1)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func interpret(name, dir string, calls int, timeout time.Duration, taskPath, manifestPath string) error {
	task, err := os.ReadFile(taskPath)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return err
	}
	var folders []driver.Folder
	if err := json.Unmarshal(raw, &folders); err != nil {
		return err
	}
	record, err := driver.OpenRecord(dir)
	if err != nil {
		return err
	}
	defer record.Close()
	model, err := driver.NewModel(name, calls, record)
	if err != nil {
		return err
	}
	base, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(base, timeout)
	defer cancel()
	order, err := model.Interpret(ctx, string(task), folders)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(order)
}
