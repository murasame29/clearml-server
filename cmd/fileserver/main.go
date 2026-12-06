package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/clearml/clearml-server/internal/config"
	infrafs "github.com/clearml/clearml-server/internal/infrastructure/fileserver"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	logger := slog.Default()
	handler, closeFn := infrafs.Build(infrafs.LoadSettings(cfg, os.Getenv), logger)
	defer closeFn()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return infrafs.Serve(ctx, cfg.FileserverListenAddress(), handler, logger)
}
