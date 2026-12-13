package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/fernandocamargo/contracts-experiment/checkout/arms/c/driver"
)

func main() {
	config := driver.Config{}
	flag.StringVar(&config.Root, "root", ".", "workspace root")
	flag.StringVar(&config.Model, "model", "", "Ollama model alias")
	flag.StringVar(&config.RecordDir, "record", "agent", "record directory outside the workspace")
	flag.IntVar(&config.Calls, "calls", 250, "model call budget")
	flag.DurationVar(&config.Timeout, "timeout", 60*time.Minute, "wall-clock budget")
	flag.StringVar(&config.OrderPath, "order", "", "use an externally supplied work order")
	flag.Parse()
	if flag.NArg() < 2 || config.Model == "" {
		fmt.Fprintln(os.Stderr, "usage: drive -model alias [flags] task.md checkout/arms/b/features/name [...]")
		os.Exit(2)
	}
	config.Task, config.Folders, config.Variant = flag.Arg(0), flag.Args()[1:], os.Getenv("VARIANT")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	_, err := driver.Drive(ctx, config)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
