package container

import (
	"fmt"
	"log/slog"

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
	authmongo "github.com/clearml/clearml-server/internal/infrastructure/mongo/auth"
	eventmetricmongo "github.com/clearml/clearml-server/internal/infrastructure/mongo/eventmetric"
	"github.com/clearml/clearml-server/internal/infrastructure/mongo/launchstore"
	modelfamilystore "github.com/clearml/clearml-server/internal/infrastructure/mongo/modelfamily"
	mongoorg "github.com/clearml/clearml-server/internal/infrastructure/mongo/organization"
	mongoproject "github.com/clearml/clearml-server/internal/infrastructure/mongo/project"
	mongoreport "github.com/clearml/clearml-server/internal/infrastructure/mongo/report"
	"github.com/clearml/clearml-server/internal/infrastructure/mongo/sharedstate"
	mongotaskedit "github.com/clearml/clearml-server/internal/infrastructure/mongo/taskedit"
	mongotasklifecycle "github.com/clearml/clearml-server/internal/infrastructure/mongo/tasklifecycle"
	mongotaskread "github.com/clearml/clearml-server/internal/infrastructure/mongo/taskread"
	"github.com/clearml/clearml-server/internal/model"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func newModelRegistration(deps Dependencies) model.Registration {
	return model.Registration{Register: func(registry model.Registry) error {
		stores := modelfamily.Stores{Events: newEventAdapter(deps)}
		var refs modelfamily.RefChecker
		if deps.Mongo != nil {
			st := modelfamilystore.New(deps.Backend, deps.Cache, clock.NowFunc(deps.Now))
			stores.Models, stores.Tasks, stores.Projects, stores.Tags = st, st, st, st
			refs = st
		}
		svc := modelfamily.NewService(stores, refs, modelfamily.Options{DisableURLsDelete: !deps.Config.AsyncDel.Enabled})
		svc.Access = accessPolicy(deps)
		return modelfamily.RegisterService(registry, svc)
	}}
}

func newAuthRegistration(deps Dependencies) model.Registration {
	return model.Registration{Register: func(registry model.Registry) error {
		svc, err := newAuthService(deps)
		if err != nil {
			return err
		}
		if deps.Identity != nil {
			svc.Switcher = deps.Identity.Switcher
		}
		return auth.RegisterWithService(registry, svc)
	}}
}

func newAuthService(deps Dependencies) (*auth.Service, error) {
	settings, err := infraauth.LoadSettings()
	if err != nil {
		return nil, err
	}
	cookie := deps.Config.APIServer.SessionCookieName
	if cookie == "" {
		cookie = "clearml_token_basic"
	}
	return &auth.Service{
		Users:     authmongo.NewUsers(deps.Auth, clock.NowFunc(deps.Now)),
		Companies: authmongo.NewCompanies(deps.Backend),
		Backend:   authmongo.NewBackendUsers(deps.Backend, clock.NowFunc(deps.Now)),
		Tokens: &infraauth.Tokens{
			Settings: settings, Revocations: infraauth.Revocations{Store: sharedstate.New(deps.Backend, deps.Now)},
			APIVersion: deps.Config.APIServer.MaxVersion, Now: deps.Now,
		},
		Settings:   settings,
		CookieName: cookie,
	}, nil
}

func newAuthenticator(deps Dependencies) (model.Authenticator, error) {
	svc, err := newAuthService(deps)
	if err != nil {
		return nil, err
	}
	tokens, ok := svc.Tokens.(*infraauth.Tokens)
	if !ok {
		return nil, fmt.Errorf("unexpected token service %T", svc.Tokens)
	}
	a := &infraauth.Authenticator{
		Users: svc.Users, Companies: svc.Companies, Tokens: tokens, Settings: svc.Settings, Now: deps.Now,
	}
	if deps.Identity != nil {
		a.Gate = deps.Identity.Gate
	}
	return a, nil
}

func newUserRegistration(deps Dependencies) model.Registration {
	return model.Registration{Register: func(registry model.Registry) error {
		settings, err := infraauth.LoadSettings()
		if err != nil {
			return err
		}
		svc := &userapp.Service{
			Backend:         authmongo.NewBackendUsers(deps.Backend, clock.NowFunc(deps.Now)),
			Auth:            authmongo.NewUsers(deps.Auth, clock.NowFunc(deps.Now)),
			Companies:       authmongo.NewCompanies(deps.Backend),
			ServerVersion:   settings.ServerVersion,
			MaxDownloadRows: settings.MaxDownloadItems,
			RBACEnabled:     deps.Config.APIServer.RBAC.Enabled,
		}
		return userapp.RegisterWithService(registry, svc)
	}}
}

func newTaskReadRegistration(deps Dependencies) model.Registration {
	return model.Registration{Register: func(registry model.Registry) error {
		var repo contract.Repository
		if deps.Mongo != nil {
			repo = mongotaskread.NewRepository(deps.Backend, mongotaskread.Options{})
		}
		return taskread.RegisterWithRepository(registry, deps.Logger, repo, taskread.WithAccess(accessPolicy(deps)))
	}}
}

func newTaskEditRegistration(deps Dependencies) model.Registration {
	return model.Registration{Register: func(registry model.Registry) error {
		svc := &taskedit.Service{DisableAsyncURLsDelete: !deps.Config.AsyncDel.Enabled}
		if repos := mongotaskedit.New(deps.Backend, deps.Cache, deps.Elastic, taskEditURLs(deps), clock.NowFunc(deps.Now)); repos != nil {
			svc.Tasks, svc.Models, svc.Projects = repos.Tasks, repos.Models, repos.Projects
			svc.Launches = repos.Launches
			svc.Tags, svc.Events = repos.Tags, repos.Events
		}
		return taskedit.RegisterService(registry, svc)
	}}
}

func taskEditURLs(deps Dependencies) mongotaskedit.URLs {
	if deps.Mongo == nil {
		return mongotaskedit.URLs{}
	}
	return mongotaskedit.URLs{Collector: newEventAdapter(deps), Scheduler: newURLScheduler(deps)}
}

func newOrganizationRegistration(deps Dependencies) model.Registration {
	return model.Registration{Register: func(registry model.Registry) error {
		var repo organization.Repository
		var kv organization.KV
		if deps.Mongo != nil {
			r := mongoorg.NewRepository(deps.Backend, deps.Cache, deps.Now)
			repo, kv = r, r
		}
		svc := organization.NewService(repo, kv, organization.DefaultConfig())
		svc.Access = accessPolicy(deps)
		if deps.Identity != nil {
			svc.Memberships = deps.Identity.Memberships
		}
		return organization.RegisterService(registry, svc)
	}}
}

func newEventMetricRegistration(deps Dependencies) model.Registration {
	svc := newEventMetricService(deps)
	return model.Registration{Register: func(registry model.Registry) error {
		return svc.Register(registry)
	}}
}

func newEventMetricService(deps Dependencies) *eventmetric.Service {
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	var backend *mongo.Database
	if deps.Mongo != nil {
		backend = deps.Backend
	}
	svc := eventmetric.NewService(
		eventmetricinfra.NewAdapter(deps.Elastic),
		eventmetricmongo.NewEntities(backend),
		sharedstate.New(backend, deps.Now),
		eventmetric.DefaultSettings(),
		logger,
	)
	svc.Access = accessPolicy(deps)
	return svc
}

func newReportRegistration(deps Dependencies) model.Registration {
	events := report.ServiceEventsProvider{Service: newEventMetricService(deps)}
	return model.Registration{Register: func(registry model.Registry) error {
		svc := &report.Service{Events: events, Access: accessPolicy(deps)}
		if deps.Mongo != nil {
			svc.Repo = mongoreport.NewRepository(deps.Backend, deps.Now)
		}
		return report.RegisterService(registry, svc)
	}}
}

func newProjectRegistration(deps Dependencies) model.Registration {
	cleaner := projectEventCleaner{events: newEventAdapter(deps)}
	scheduler := newURLScheduler(deps)
	return model.Registration{Register: func(registry model.Registry) error {
		return registerProject(registry, deps, cleaner, scheduler)
	}}
}

func registerProject(registry model.Registry, deps Dependencies, cleaner projectdomain.ContentCleaner, scheduler projectdomain.URLScheduler) error {
	var opts []project.Option
	var repo projectdomain.Repository
	if deps.Mongo != nil {
		repo = mongoproject.New(deps.Backend, clock.NowFunc(deps.Now))
	}
	opts = append(opts, project.WithKV(deps.Cache), project.WithStateStore(sharedstate.New(deps.Backend, deps.Now)))
	if cleaner != nil {
		opts = append(opts, project.WithCleaner(cleaner))
	}
	// Without a scheduler projects.delete keeps external urls, as Python does when async_urls_delete is disabled.
	if scheduler != nil && deps.Config.AsyncDel.Enabled {
		opts = append(opts, project.WithURLScheduler(scheduler))
	}
	if deps.Now != nil {
		opts = append(opts, project.WithClock(deps.Now))
	}
	opts = append(opts, project.WithAccess(accessPolicy(deps)))
	return project.NewService(repo, opts...).Register(registry)
}

func newTaskLifecycleRegistration(deps Dependencies) model.Registration {
	events := newEventAdapter(deps)
	return model.Registration{Register: func(registry model.Registry) error {
		cfg := tasklifecycle.DefaultConfig()
		cfg.AsyncURLsDelete = deps.Config.AsyncDel.Enabled
		d := tasklifecycle.Deps{
			Config: cfg,
			Clock:  deps.Now,
			Logger: deps.Logger,
			Events: events,
		}
		if deps.Mongo != nil {
			repos := mongotasklifecycle.NewRepositories(deps.Backend, deps.Config.AsyncDel.FileserverPrefixes(), clock.NowFunc(deps.Now))
			d.Tasks, d.Models, d.Projects, d.URLs = repos.Tasks, repos.Models, repos.Projects, repos.URLs
			d.Queues, d.Launches = repos.Queues, repos.Launches
		}
		return tasklifecycle.RegisterWithDeps(registry, d)
	}}
}

func newQueueRegistration(deps Dependencies) model.Registration {
	return model.Registration{Register: func(registry model.Registry) error {
		svc := &queue.Service{}
		if deps.Mongo != nil {
			store := launchstore.New(deps.Backend, clock.NowFunc(deps.Now))
			svc.Catalog, svc.Counts = store, store
		}
		return svc.Register(registry)
	}}
}
