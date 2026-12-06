package fileserver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/redis/go-redis/v9"

	app "github.com/clearml/clearml-server/internal/application/fileserver"
)

// Build assembles the fileserver handler; the returned func releases resources.
func Build(s app.Settings, logger *slog.Logger) (http.Handler, func()) {
	h := &Handler{Settings: s, Logger: logger}
	closeFn := func() {}
	if s.Auth.Enabled {
		rc := redis.NewClient(&redis.Options{Addr: s.Auth.RedisAddr, DB: s.Auth.RedisDB})
		closeFn = func() { _ = rc.Close() }
		h.Auth = &app.Authenticator{
			Validator:   &APIValidator{Host: s.Auth.APIServer, UserKey: s.Auth.UserKey, UserSecret: s.Auth.UserSecret},
			Cache:       RedisCache{Client: rc},
			CookieNames: s.Auth.CookieNames,
			CacheTTL:    time.Duration(s.Auth.TokensCacheSec) * time.Second,
			Logger:      logger,
		}
	}
	return NewHandler(h), closeFn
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
