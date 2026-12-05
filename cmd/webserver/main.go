package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	appweb "github.com/clearml/clearml-server/internal/application/webserver"
	"github.com/clearml/clearml-server/internal/config"
	infraweb "github.com/clearml/clearml-server/internal/infrastructure/webserver"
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
	s := appweb.LoadSettings(cfg)
	handler, err := infraweb.NewHandlerWithWidgets(s.StaticRoot, s.WidgetsRoot, logger)
	if err != nil {
		return fmt.Errorf("open static root: %w", err)
	}
	defer handler.Close()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return infraweb.Serve(ctx, s.ListenAddress, handler, logger)
}
