package container

import (
	"fmt"

	"github.com/clearml/clearml-server/internal/application/auth"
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
	userapp "github.com/clearml/clearml-server/internal/application/user"
	infraauth "github.com/clearml/clearml-server/internal/infrastructure/auth"
	"github.com/clearml/clearml-server/internal/infrastructure/clock"
	eventmetricinfra "github.com/clearml/clearml-server/internal/infrastructure/elastic/eventmetric"
	queuemetrics "github.com/clearml/clearml-server/internal/infrastructure/elastic/queuemetrics"
	eventadapter "github.com/clearml/clearml-server/internal/infrastructure/elastic/tasklifecycle"
	authmongo "github.com/clearml/clearml-server/internal/infrastructure/mongo/auth"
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
			st := modelfamilystore.New(deps.Mongo, deps.Redis, clock.NowFunc(deps.Now))
			stores.Models, stores.Tasks, stores.Projects, stores.Tags = st, st, st, st
			refs = st
		}
		svc := modelfamily.NewService(stores, refs, modelfamily.Options{Now: deps.Now, DisableURLsDelete: !deps.Config.AsyncDel.Enabled})
		return modelfamily.RegisterService(registry, svc)
	}}
}

func newAuthRegistration(deps model.Dependencies) model.Registration {
	return model.Registration{Register: func(registry model.Registry, _ model.Dependencies) error {
		svc, err := newAuthService(deps)
		if err != nil {
			return err
		}
		return auth.RegisterWithService(registry, svc)
	}}
}

func newAuthService(deps model.Dependencies) (*auth.Service, error) {
	settings, err := infraauth.LoadSettings()
	if err != nil {
		return nil, err
	}
	cookie := deps.Config.APIServer.SessionCookieName
	if cookie == "" {
		cookie = "clearml_token_basic"
	}
	return &auth.Service{
		Users:     authmongo.NewUsers(deps.AuthMongo, clock.NowFunc(deps.Now)),
		Companies: authmongo.NewCompanies(deps.Mongo),
		Backend:   authmongo.NewBackendUsers(deps.Mongo, clock.NowFunc(deps.Now)),
		Tokens: &infraauth.Tokens{
			Settings: settings, Revocations: infraauth.RedisRevocations{Client: deps.Redis},
			APIVersion: deps.Config.APIServer.MaxVersion, Now: deps.Now,
		},
		Settings:   settings,
		CookieName: cookie,
		Now:        deps.Now,
	}, nil
}

func newAuthenticator(deps model.Dependencies) (model.Authenticator, error) {
	svc, err := newAuthService(deps)
	if err != nil {
		return nil, err
	}
	tokens, ok := svc.Tokens.(*infraauth.Tokens)
	if !ok {
		return nil, fmt.Errorf("unexpected token service %T", svc.Tokens)
	}
	return &infraauth.Authenticator{
		Users: svc.Users, Companies: svc.Companies, Tokens: tokens, Settings: svc.Settings, Now: deps.Now,
	}, nil
}

func newUserRegistration(deps model.Dependencies) model.Registration {
	return model.Registration{Register: func(registry model.Registry, _ model.Dependencies) error {
		settings, err := infraauth.LoadSettings()
		if err != nil {
			return err
		}
		svc := &userapp.Service{
			Backend:         authmongo.NewBackendUsers(deps.Mongo, clock.NowFunc(deps.Now)),
			Auth:            authmongo.NewUsers(deps.AuthMongo, clock.NowFunc(deps.Now)),
			Companies:       authmongo.NewCompanies(deps.Mongo),
			ServerVersion:   settings.ServerVersion,
			MaxDownloadRows: settings.MaxDownloadItems,
			Now:             deps.Now,
		}
		return userapp.RegisterWithService(registry, svc)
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
		svc := &taskedit.Service{Now: deps.Now, DisableAsyncURLsDelete: !deps.Config.AsyncDel.Enabled}
		if repos := mongotaskedit.New(deps.Mongo, deps.Redis, deps.Elastic, taskEditURLs(deps), clock.NowFunc(deps.Now)); repos != nil {
			svc.Tasks, svc.Models, svc.Projects = repos.Tasks, repos.Models, repos.Projects
			svc.Queues, svc.Tags, svc.Events = repos.Queues, repos.Tags, repos.Events
		}
		return taskedit.RegisterService(registry, svc)
	}}
}

func taskEditURLs(deps model.Dependencies) mongotaskedit.URLs {
	if deps.Mongo == nil {
		return mongotaskedit.URLs{}
	}
	return mongotaskedit.URLs{Collector: newEventAdapter(deps), Scheduler: newURLScheduler(deps)}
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
		repo = mongoproject.New(deps.Mongo, deps.Config.Mongo.BackendURI, clock.NowFunc(deps.Now))
	}
	if deps.Redis != nil {
		opts = append(opts, project.WithKV(project.NewRedisKV(deps.Redis)))
	}
	if cleaner != nil {
		opts = append(opts, project.WithCleaner(cleaner))
	} else if deps.Elastic != nil {
		opts = append(opts, project.WithCleaner(project.NewElasticCleaner(deps.Elastic)))
	}
	// Without a scheduler projects.delete keeps external urls, as Python does when async_urls_delete is disabled.
	if scheduler != nil && deps.Config.AsyncDel.Enabled {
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
			svc.Queues = mongoqueue.NewQueueRepository(db, clock.NowFunc(deps.Now))
			svc.Tasks = mongoqueue.NewTaskRepository(db, clock.NowFunc(deps.Now))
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
		cfg := tasklifecycle.DefaultConfig()
		cfg.AsyncURLsDelete = deps.Config.AsyncDel.Enabled
		d := tasklifecycle.Deps{
			Config:  cfg,
			Clock:   deps.Now,
			Logger:  deps.Logger,
			Events:  events,
			Workers: workers,
			Metrics: metrics,
		}
		if deps.Mongo != nil {
			repos := mongotasklifecycle.NewRepositories(deps.Mongo, deps.Config.AsyncDel.FileserverPrefixes(), clock.NowFunc(deps.Now))
			d.Tasks, d.Queues, d.Models, d.Projects, d.URLs = repos.Tasks, repos.Queues, repos.Models, repos.Projects, repos.URLs
		}
		return tasklifecycle.RegisterWithDeps(registry, d)
	}}
}
