package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/pprof"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/clearml/clearml-server/internal/container"
	httpapi "github.com/clearml/clearml-server/internal/infrastructure/http"
	"github.com/clearml/clearml-server/internal/model"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	di, err := container.BuildAPI()
	if err != nil {
		return fmt.Errorf("build API container: %w", err)
	}

	var server *httpapi.Server
	var deps container.Dependencies
	if err := di.Invoke(func(api *httpapi.Server, registrations container.Registrations, registry model.Registry, dependencies container.Dependencies) error {
		for _, registration := range registrations.Items {
			if registration.Register == nil {
				continue
			}
			if err := registration.Register(registry); err != nil {
				return err
			}
		}
		server = api
		deps = dependencies
		return nil
	}); err != nil {
		return fmt.Errorf("initialize API: %w", err)
	}

	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	httpServer := &http.Server{
		Addr:              deps.Config.APIListenAddress(),
		Handler:           server,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	startPprof(deps.Config.APIServer.PprofListen, logger)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("starting API server", slog.String("address", httpServer.Addr))
		errCh <- httpServer.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve API: %w", err)
		}
		return nil
	case <-ctx.Done():
		logger.Info("stopping API server")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown API: %w", err)
	}
	if err := <-errCh; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve API: %w", err)
	}
	return nil
}

// startPprof serves net/http/pprof on its own listener; an empty address keeps it off (docs/performance/baseline.md).
func startPprof(addr string, logger *slog.Logger) {
	if addr == "" {
		return
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		logger.Warn("pprof enabled", slog.String("address", addr))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("pprof server stopped", slog.Any("error", err))
		}
	}()
}
