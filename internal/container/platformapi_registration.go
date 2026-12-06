package container

import (
	"os"

	"github.com/clearml/clearml-server/internal/application/platformapi/elasticstats"
	"github.com/clearml/clearml-server/internal/application/platformapi/login"
	"github.com/clearml/clearml-server/internal/application/platformapi/pipelines"
	"github.com/clearml/clearml-server/internal/application/platformapi/port"
	"github.com/clearml/clearml-server/internal/application/platformapi/server"
	"github.com/clearml/clearml-server/internal/application/platformapi/serving"
	"github.com/clearml/clearml-server/internal/application/platformapi/settings"
	"github.com/clearml/clearml-server/internal/application/platformapi/storage"
	"github.com/clearml/clearml-server/internal/application/platformapi/workers"
	"github.com/clearml/clearml-server/internal/infrastructure/clock"
	mongostore "github.com/clearml/clearml-server/internal/infrastructure/mongo/platformapi"
	redisstore "github.com/clearml/clearml-server/internal/infrastructure/redis/platformapi"
	"github.com/clearml/clearml-server/internal/model"
)

// registerPlatformAPIs wires the platform API services to their infrastructure adapters.
func registerPlatformAPIs(registry model.Registry, deps model.Dependencies, tasks port.TaskOperations) error {
	register := []func(model.Registry, model.Dependencies) error{
		registerLogin,
		registerServer,
		registerStorage,
		registerServing,
		registerWorkers,
	}
	for _, fn := range register {
		if err := fn(registry, deps); err != nil {
			return err
		}
	}
	return registerPipelines(registry, deps, tasks)
}

func registerLogin(registry model.Registry, deps model.Dependencies) error {
	svc := &login.Service{Settings: settings.Load(deps.Config, nil), Auth: deps.Authenticator, Now: deps.Now}
	if deps.Redis != nil {
		svc.Revoker = redisstore.NewTokenRevoker(deps.Redis)
	}
	return svc.Register(registry)
}

func registerServer(registry model.Registry, deps model.Dependencies) error {
	svc := &server.Service{Settings: settings.Load(deps.Config, nil), Now: deps.Now, Sampler: server.NewProcSampler()}
	if deps.Mongo != nil {
		backend := deps.Mongo.Database(mongostore.DatabaseName(deps.Config.Mongo.BackendURI, "backend"))
		authClient := deps.AuthMongo
		if authClient == nil {
			authClient = deps.Mongo
		}
		auth := authClient.Database(mongostore.DatabaseName(deps.Config.Mongo.AuthURI, "auth"))
		svc.Repo = mongostore.NewServerRepository(backend, auth)
	}
	if deps.WorkersElastic != nil {
		svc.Agents = elasticstats.New(deps.WorkersElastic, elasticstats.Options{Now: deps.Now}).Agents()
	}
	return svc.Register(registry)
}

func registerStorage(registry model.Registry, deps model.Dependencies) error {
	svc := &storage.Service{Settings: settings.Load(deps.Config, nil), Getenv: os.Getenv}
	if deps.Mongo != nil {
		db := deps.Mongo.Database(mongostore.DatabaseName(deps.Config.Mongo.BackendURI, "backend"))
		svc.Repo = mongostore.NewStorageRepository(db, deps.Now)
	}
	return svc.Register(registry)
}

func registerServing(registry model.Registry, deps model.Dependencies) error {
	svc := &serving.Service{Settings: settings.Load(deps.Config, nil), Now: deps.Now}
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

func registerWorkers(registry model.Registry, deps model.Dependencies) error {
	svc := &workers.Service{Settings: settings.Load(deps.Config, nil), Logger: deps.Logger, Now: deps.Now}
	if deps.WorkersRedis != nil {
		svc.Store = redisstore.NewWorkerStore(deps.WorkersRedis, deps.Now)
	}
	if deps.Mongo != nil {
		backend := deps.Mongo.Database(mongostore.DatabaseName(deps.Config.Mongo.BackendURI, "backend"))
		authClient := deps.AuthMongo
		if authClient == nil {
			authClient = deps.Mongo
		}
		auth := authClient.Database(mongostore.DatabaseName(deps.Config.Mongo.AuthURI, "auth"))
		svc.Dir = mongostore.NewWorkerDirectory(backend, auth, clock.NowFunc(deps.Now))
	}
	if deps.WorkersElastic != nil {
		svc.Stats = elasticstats.New(deps.WorkersElastic, elasticstats.Options{
			WorkersMinChartIntervalSec: svc.Settings.WorkersMinChartIntervalSec, Now: deps.Now,
		}).Workers()
	}
	return svc.Register(registry)
}

func registerPipelines(registry model.Registry, deps model.Dependencies, tasks port.TaskOperations) error {
	svc := &pipelines.Service{Tasks: tasks}
	if deps.Mongo != nil {
		db := deps.Mongo.Database(mongostore.DatabaseName(deps.Config.Mongo.BackendURI, "backend"))
		svc.Repo = mongostore.NewPipelineRepository(db)
	}
	if deps.WorkersRedis != nil {
		svc.Workers = redisstore.NewWorkerStore(deps.WorkersRedis, deps.Now)
	}
	return svc.Register(registry)
}
