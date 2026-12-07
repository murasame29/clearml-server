// Command perfctl seeds a ClearML server with benchmark data and measures API latency (see docs/performance/baseline.md).
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: perfctl seed|load|report|resources [flags]")
	}
	switch args[0] {
	case "seed":
		return runSeed(ctx, args[1:])
	case "load":
		return runLoad(ctx, args[1:])
	case "resources":
		return runResources(ctx, args[1:])
	case "report":
		return runReport(ctx, args[1:])
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}
