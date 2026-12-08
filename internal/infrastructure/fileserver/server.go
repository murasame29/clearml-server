package fileserver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	app "github.com/clearml/clearml-server/internal/application/fileserver"
	"github.com/clearml/clearml-server/internal/infrastructure/memcache"
)

// maxCachedTokens bounds the validated tokens kept in memory.
const maxCachedTokens = 10000

// Build assembles the fileserver handler.
func Build(s app.Settings, logger *slog.Logger) http.Handler {
	h := &Handler{Settings: s, Logger: logger}
	if s.Auth.Enabled {
		h.Auth = &app.Authenticator{
			Validator:   &APIValidator{Host: s.Auth.APIServer, UserKey: s.Auth.UserKey, UserSecret: s.Auth.UserSecret},
			Cache:       tokenCache{cache: memcache.New(maxCachedTokens)},
			CookieNames: s.Auth.CookieNames,
			CacheTTL:    time.Duration(s.Auth.TokensCacheSec) * time.Second,
			Logger:      logger,
		}
	}
	return NewHandler(h)
}

// Serve runs handler on addr until ctx is cancelled, then shuts down gracefully.
func Serve(ctx context.Context, addr string, handler http.Handler, logger *slog.Logger) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		logger.Info("starting fileserver", slog.String("address", addr))
		errCh <- srv.ListenAndServe()
	}()
	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
		logger.Info("stopping fileserver")
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("serve: shutdown: %w", err)
	}
	if err := <-errCh; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
