package container

import (
	"os"

	"github.com/clearml/clearml-server/internal/application/platformapi/login"
	"github.com/clearml/clearml-server/internal/application/platformapi/pipelines"
	"github.com/clearml/clearml-server/internal/application/platformapi/port"
	"github.com/clearml/clearml-server/internal/application/platformapi/server"
	"github.com/clearml/clearml-server/internal/application/platformapi/serving"
	"github.com/clearml/clearml-server/internal/application/platformapi/settings"
	"github.com/clearml/clearml-server/internal/application/platformapi/storage"
	"github.com/clearml/clearml-server/internal/config"
	"github.com/clearml/clearml-server/internal/infrastructure/clock"
	"github.com/clearml/clearml-server/internal/infrastructure/elastic/elasticstats"
	"github.com/clearml/clearml-server/internal/infrastructure/mongo/launchstore"
	mongostore "github.com/clearml/clearml-server/internal/infrastructure/mongo/platformapi"
	redisstore "github.com/clearml/clearml-server/internal/infrastructure/redis/platformapi"
	"github.com/clearml/clearml-server/internal/model"
)

func platformSettings(cfg config.Config) settings.Settings {
	api := cfg.APIServer
	return settings.Load(settings.APIServer{
		ListenIP: api.ListenIP, ListenPort: api.ListenPort, MaxVersion: api.MaxVersion, DefaultCompany: api.DefaultCompany,
		SessionCookieName: api.SessionCookieName, CORSOrigins: api.CORSOrigins, ReturnStack: api.ReturnStack,
	}, nil)
}

// registerPlatformAPIs wires the platform API services to their infrastructure adapters.
func registerPlatformAPIs(registry model.Registry, deps Dependencies, tasks port.TaskOperations) error {
	register := []func(model.Registry, Dependencies) error{
		registerLogin,
		registerServer,
		registerStorage,
		registerServing,
	}
	for _, fn := range register {
		if err := fn(registry, deps); err != nil {
			return err
		}
	}
	return registerPipelines(registry, deps, tasks)
}

func registerLogin(registry model.Registry, deps Dependencies) error {
	svc := &login.Service{Settings: platformSettings(deps.Config), Auth: deps.Authenticator, Now: deps.Now}
	if deps.Redis != nil {
		svc.Revoker = redisstore.NewTokenRevoker(deps.Redis)
	}
	return svc.Register(registry)
}

func registerServer(registry model.Registry, deps Dependencies) error {
	svc := &server.Service{Settings: platformSettings(deps.Config), Now: deps.Now, Sampler: server.NewProcSampler()}
	if deps.Mongo != nil {
		backend, auth := deps.Backend, deps.Auth
		svc.Repo = mongostore.NewServerRepository(backend, auth, clock.NowFunc(deps.Now))
	}
	return svc.Register(registry)
}

func registerStorage(registry model.Registry, deps Dependencies) error {
	svc := &storage.Service{Settings: platformSettings(deps.Config), Getenv: os.Getenv}
	if deps.Mongo != nil {
		db := deps.Backend
		svc.Repo = mongostore.NewStorageRepository(db, deps.Now)
	}
	return svc.Register(registry)
}

func registerServing(registry model.Registry, deps Dependencies) error {
	svc := &serving.Service{Settings: platformSettings(deps.Config), Now: deps.Now}
	if deps.WorkersRedis != nil {
		svc.Store = redisstore.NewServingStore(deps.WorkersRedis, deps.Now, deps.Logger)
	}
	if deps.WorkersElastic != nil {
		svc.Stats = elasticstats.New(deps.WorkersElastic, elasticstats.Options{
			ServingMinChartIntervalSec: svc.Settings.ServingMinChartInterval, Now: deps.Now,
		}).Serving()
	}
	return svc.Register(registry)
}

func registerPipelines(registry model.Registry, deps Dependencies, tasks port.TaskOperations) error {
	svc := &pipelines.Service{Tasks: tasks}
	if deps.Mongo != nil {
		db := deps.Backend
		svc.Repo = mongostore.NewPipelineRepository(db)
		svc.Workers = launchstore.New(db, clock.NowFunc(deps.Now))
	}
	return svc.Register(registry)
}
