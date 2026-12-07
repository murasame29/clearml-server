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
	"github.com/clearml/clearml-server/internal/config"
	"github.com/clearml/clearml-server/internal/infrastructure/database"
)

// Build assembles the fileserver handler; the returned func releases resources.
func Build(ctx context.Context, s app.Settings, redisCfg config.Redis, logger *slog.Logger) (http.Handler, func(), error) {
	h := &Handler{Settings: s, Logger: logger}
	closeFn := func() {}
	if s.Auth.Enabled {
		opts, err := database.RedisOptions(ctx, redisCfg, s.Auth.RedisDB)
		if err != nil {
			return nil, nil, fmt.Errorf("fileserver auth redis: %w", err)
		}
		// No startup ping: Redis is only a token cache here, and an unreachable Redis must not keep the fileserver from starting.
		rc := redis.NewClient(opts)
		closeFn = func() { _ = rc.Close() }
		h.Auth = &app.Authenticator{
			Validator:   &APIValidator{Host: s.Auth.APIServer, UserKey: s.Auth.UserKey, UserSecret: s.Auth.UserSecret},
			Cache:       RedisCache{Client: rc},
			CookieNames: s.Auth.CookieNames,
			CacheTTL:    time.Duration(s.Auth.TokensCacheSec) * time.Second,
			Logger:      logger,
		}
	}
	return NewHandler(h), closeFn, nil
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
