package container

import (
	"log/slog"
	"os"
	"time"

	"github.com/clearml/clearml-server/internal/application/debug"
	"github.com/clearml/clearml-server/internal/application/registry"
	"github.com/clearml/clearml-server/internal/config"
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
		func(cfg config.Config, logger *slog.Logger) model.Dependencies {
			return model.Dependencies{
				Config: cfg,
				Logger: logger,
				Now:    time.Now,
			}
		},
		func() model.Registration { return debug.NewRegistration() },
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

func newLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
}
