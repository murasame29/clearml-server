package container

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/clearml/clearml-server/internal/application/debug"
	"github.com/clearml/clearml-server/internal/application/registry"
	"github.com/clearml/clearml-server/internal/config"
	"github.com/clearml/clearml-server/internal/infrastructure/database"
	httpapi "github.com/clearml/clearml-server/internal/infrastructure/http"
	"github.com/clearml/clearml-server/internal/model"
	"go.uber.org/dig"
)

type Registrations struct {
	dig.In

	Items []model.Registration `group:"registrations"`
}

func BuildAPI() (*dig.Container, error) {
	container := dig.New()
	providers := []any{
		config.Load,
		newLogger,
		func() model.Registry { return registry.New() },
		func() model.Registration { return debug.NewRegistration() },
		newDependencies,
		httpapi.NewServer,
	}
	for _, provider := range providers {
		options := []dig.ProvideOption{}
		if _, ok := provider.(func() model.Registration); ok {
			options = append(options, dig.Group("registrations"))
		}
		if err := container.Provide(provider, options...); err != nil {
			return nil, err
		}
	}
	return container, nil
}

func newDependencies(cfg config.Config, logger *slog.Logger) (model.Dependencies, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	deps := model.Dependencies{
		Config: cfg,
		Logger: logger,
		Now:    time.Now,
	}
	var err error
	if deps.Mongo, err = database.ConnectMongo(ctx, cfg.Mongo.BackendURI); err != nil {
		return model.Dependencies{}, err
	}
	if deps.AuthMongo, err = database.ConnectMongo(ctx, cfg.Mongo.AuthURI); err != nil {
		_ = deps.Mongo.Disconnect(ctx)
		return model.Dependencies{}, err
	}
	if deps.Redis, err = database.ConnectRedis(ctx, cfg.Redis.Host, cfg.Redis.Port, cfg.Redis.APIServerDB); err != nil {
		_ = deps.Mongo.Disconnect(ctx)
		_ = deps.AuthMongo.Disconnect(ctx)
		return model.Dependencies{}, err
	}
	if deps.WorkersRedis, err = database.ConnectRedis(ctx, cfg.Redis.Host, cfg.Redis.Port, cfg.Redis.WorkersDB); err != nil {
		_ = deps.Mongo.Disconnect(ctx)
		_ = deps.AuthMongo.Disconnect(ctx)
		_ = deps.Redis.Close()
		return model.Dependencies{}, err
	}
	if deps.Elastic, err = database.NewElastic(cfg.Elastic.EventsURL); err != nil {
		return model.Dependencies{}, fmt.Errorf("create events elasticsearch client: %w", err)
	}
	if deps.WorkersElastic, err = database.NewElastic(cfg.Elastic.WorkersURL); err != nil {
		return model.Dependencies{}, fmt.Errorf("create workers elasticsearch client: %w", err)
	}
	return deps, nil
}

func newLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
}
