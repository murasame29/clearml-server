package container

import (
	"github.com/clearml/clearml-server/internal/application/eventmetric"
	"github.com/clearml/clearml-server/internal/application/modelfamily"
	"github.com/clearml/clearml-server/internal/application/organization"
	"github.com/clearml/clearml-server/internal/application/project"
	projectdomain "github.com/clearml/clearml-server/internal/application/project/domain"
	"github.com/clearml/clearml-server/internal/application/queue"
	"github.com/clearml/clearml-server/internal/application/report"
	"github.com/clearml/clearml-server/internal/application/taskedit"
	"github.com/clearml/clearml-server/internal/application/tasklifecycle"
	"github.com/clearml/clearml-server/internal/application/taskread"
	"github.com/clearml/clearml-server/internal/application/taskread/contract"
	eventmetricinfra "github.com/clearml/clearml-server/internal/infrastructure/elastic/eventmetric"
	queuemetrics "github.com/clearml/clearml-server/internal/infrastructure/elastic/queuemetrics"
	eventadapter "github.com/clearml/clearml-server/internal/infrastructure/elastic/tasklifecycle"
	modelfamilystore "github.com/clearml/clearml-server/internal/infrastructure/mongo/modelfamily"
	mongoorg "github.com/clearml/clearml-server/internal/infrastructure/mongo/organization"
	mongoproject "github.com/clearml/clearml-server/internal/infrastructure/mongo/project"
	mongoqueue "github.com/clearml/clearml-server/internal/infrastructure/mongo/queue"
	mongoreport "github.com/clearml/clearml-server/internal/infrastructure/mongo/report"
	mongotaskedit "github.com/clearml/clearml-server/internal/infrastructure/mongo/taskedit"
	mongotasklifecycle "github.com/clearml/clearml-server/internal/infrastructure/mongo/tasklifecycle"
	mongotaskread "github.com/clearml/clearml-server/internal/infrastructure/mongo/taskread"
	redisqueue "github.com/clearml/clearml-server/internal/infrastructure/redis/queue"
	workeradapter "github.com/clearml/clearml-server/internal/infrastructure/redis/tasklifecycle"
	"github.com/clearml/clearml-server/internal/model"
)

func newModelRegistration(deps model.Dependencies) model.Registration {
	return model.Registration{Register: func(registry model.Registry, _ model.Dependencies) error {
		stores := modelfamily.Stores{Events: newEventAdapter(deps)}
		var refs modelfamily.RefChecker
		if deps.Mongo != nil {
			st := modelfamilystore.New(deps.Mongo, deps.Redis)
			stores.Models, stores.Tasks, stores.Projects, stores.Tags = st, st, st, st
			refs = st
		}
		svc := modelfamily.NewService(stores, refs, modelfamily.Options{Now: deps.Now})
		return modelfamily.RegisterService(registry, svc)
	}}
}

func newTaskReadRegistration(deps model.Dependencies) model.Registration {
	return model.Registration{Register: func(registry model.Registry, _ model.Dependencies) error {
		var repo contract.Repository
		if deps.Mongo != nil {
			repo = mongotaskread.NewRepository(deps.Mongo, deps.Redis, mongotaskread.Options{})
		}
		return taskread.RegisterWithRepository(registry, deps, repo)
	}}
}

func newTaskEditRegistration(deps model.Dependencies) model.Registration {
	return model.Registration{Register: func(registry model.Registry, _ model.Dependencies) error {
		svc := &taskedit.Service{Now: deps.Now}
		if repos := mongotaskedit.New(deps.Mongo, deps.Redis, deps.Elastic); repos != nil {
			svc.Tasks, svc.Models, svc.Projects = repos.Tasks, repos.Models, repos.Projects
			svc.Queues, svc.Tags, svc.Events = repos.Queues, repos.Tags, repos.Events
		}
		return taskedit.RegisterService(registry, svc)
	}}
}

func newOrganizationRegistration(deps model.Dependencies) model.Registration {
	return model.Registration{Register: func(registry model.Registry, _ model.Dependencies) error {
		var repo organization.Repository
		var kv organization.KV
		if deps.Mongo != nil {
			r := mongoorg.NewRepository(deps.Mongo, deps.Redis, deps.Now)
			repo, kv = r, r
		}
		return organization.RegisterService(registry, organization.NewService(repo, kv, organization.DefaultConfig()))
	}}
}

func newEventMetricRegistration(deps model.Dependencies) model.Registration {
	svc := eventmetric.NewServiceFromDependencies(deps, eventmetricinfra.NewAdapter(deps.Elastic))
	return model.Registration{Register: func(registry model.Registry, _ model.Dependencies) error {
		return svc.Register(registry)
	}}
}

func newReportRegistration(deps model.Dependencies) model.Registration {
	events := report.ServiceEventsProvider{Service: eventmetric.NewServiceFromDependencies(deps, eventmetricinfra.NewAdapter(deps.Elastic))}
	return model.Registration{Register: func(registry model.Registry, _ model.Dependencies) error {
		svc := &report.Service{Events: events, Now: deps.Now}
		if deps.Mongo != nil {
			svc.Repo = mongoreport.NewRepository(deps.Mongo, deps.Redis, deps.Now)
		}
		return report.RegisterService(registry, svc)
	}}
}

func newProjectRegistration(deps model.Dependencies) model.Registration {
	cleaner := projectEventCleaner{events: newEventAdapter(deps)}
	scheduler := newURLScheduler(deps)
	return model.Registration{Register: func(registry model.Registry, _ model.Dependencies) error {
		return registerProject(registry, deps, cleaner, scheduler)
	}}
}

func registerProject(registry model.Registry, deps model.Dependencies, cleaner projectdomain.ContentCleaner, scheduler projectdomain.URLScheduler) error {
	var opts []project.Option
	var repo projectdomain.Repository
	if deps.Mongo != nil {
		repo = mongoproject.New(deps.Mongo, deps.Config.Mongo.BackendURI)
	}
	if deps.Redis != nil {
		opts = append(opts, project.WithKV(project.NewRedisKV(deps.Redis)))
	}
	if cleaner != nil {
		opts = append(opts, project.WithCleaner(cleaner))
	} else if deps.Elastic != nil {
		opts = append(opts, project.WithCleaner(project.NewElasticCleaner(deps.Elastic)))
	}
	if scheduler != nil {
		opts = append(opts, project.WithURLScheduler(scheduler))
	}
	if deps.Now != nil {
		opts = append(opts, project.WithClock(deps.Now))
	}
	return project.NewService(repo, opts...).Register(registry)
}

func newQueueRegistration(deps model.Dependencies) model.Registration {
	return model.Registration{Register: func(registry model.Registry, _ model.Dependencies) error {
		svc := queue.NewService(deps)
		if deps.Mongo != nil {
			db := deps.Mongo.Database(queue.DatabaseName(deps.Config.Mongo.BackendURI))
			svc.Queues = mongoqueue.NewQueueRepository(db)
			svc.Tasks = mongoqueue.NewTaskRepository(db)
		}
		if deps.WorkersRedis != nil {
			svc.Workers = redisqueue.NewWorkerRepository(deps.WorkersRedis)
		}
		if deps.Redis != nil {
			svc.Scroll = redisqueue.NewScrollStore(deps.Redis)
			if deps.WorkersElastic != nil {
				svc.Metrics = queuemetrics.New(deps.WorkersElastic, redisqueue.NewMetricsCache(deps.Redis))
			}
		}
		for _, endpoint := range svc.Endpoints() {
			if err := registry.Register(endpoint); err != nil {
				return err
			}
		}
		return nil
	}}
}

func newTaskLifecycleRegistration(deps model.Dependencies) model.Registration {
	events := newEventAdapter(deps)
	var workers tasklifecycle.WorkerService
	if deps.WorkersRedis != nil {
		workers = workeradapter.NewWorkerService(deps.WorkersRedis)
	}
	var metrics tasklifecycle.QueueMetrics
	if deps.Mongo != nil && deps.WorkersElastic != nil && deps.Redis != nil {
		metrics = eventadapter.NewQueueMetrics(
			deps.Mongo.Database("backend"),
			deps.WorkersElastic,
			redisqueue.NewMetricsCache(deps.Redis),
			deps.Now,
		)
	}
	return model.Registration{Register: func(registry model.Registry, _ model.Dependencies) error {
		d := tasklifecycle.Deps{
			Config:  tasklifecycle.DefaultConfig(),
			Clock:   deps.Now,
			Logger:  deps.Logger,
			Events:  events,
			Workers: workers,
			Metrics: metrics,
		}
		if deps.Mongo != nil {
			repos := mongotasklifecycle.NewRepositories(deps.Mongo)
			d.Tasks, d.Queues, d.Models, d.Projects, d.URLs = repos.Tasks, repos.Queues, repos.Models, repos.Projects, repos.URLs
		}
		return tasklifecycle.RegisterWithDeps(registry, d)
	}}
}
