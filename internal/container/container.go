package container

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	authapp "github.com/clearml/clearml-server/internal/application/auth"
	"github.com/clearml/clearml-server/internal/application/debug"
	"github.com/clearml/clearml-server/internal/application/eventingest"
	"github.com/clearml/clearml-server/internal/application/eventmetric"
	modelapp "github.com/clearml/clearml-server/internal/application/modelfamily"
	"github.com/clearml/clearml-server/internal/application/organization"
	"github.com/clearml/clearml-server/internal/application/platformapi"
	"github.com/clearml/clearml-server/internal/application/platformapi/taskops"
	"github.com/clearml/clearml-server/internal/application/project"
	"github.com/clearml/clearml-server/internal/application/queue"
	"github.com/clearml/clearml-server/internal/application/registry"
	"github.com/clearml/clearml-server/internal/application/report"
	"github.com/clearml/clearml-server/internal/application/taskedit"
	"github.com/clearml/clearml-server/internal/application/tasklifecycle"
	"github.com/clearml/clearml-server/internal/application/taskread"
	userapp "github.com/clearml/clearml-server/internal/application/user"
	"github.com/clearml/clearml-server/internal/config"
	infraauth "github.com/clearml/clearml-server/internal/infrastructure/auth"
	"github.com/clearml/clearml-server/internal/infrastructure/database"
	esbootstrap "github.com/clearml/clearml-server/internal/infrastructure/elastic/bootstrap"
	esevent "github.com/clearml/clearml-server/internal/infrastructure/elastic/eventingest"
	eventadapter "github.com/clearml/clearml-server/internal/infrastructure/elastic/tasklifecycle"
	httpapi "github.com/clearml/clearml-server/internal/infrastructure/http"
	eventmongo "github.com/clearml/clearml-server/internal/infrastructure/mongo/eventingest"
	"github.com/clearml/clearml-server/internal/infrastructure/mongo/migration"
	"github.com/clearml/clearml-server/internal/infrastructure/mongo/prepopulate"
	tasklifecyclemongo "github.com/clearml/clearml-server/internal/infrastructure/mongo/tasklifecycle"
	redisqueue "github.com/clearml/clearml-server/internal/infrastructure/redis/queue"
	workeradapter "github.com/clearml/clearml-server/internal/infrastructure/redis/tasklifecycle"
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
		newDependencies,
		httpapi.NewServer,
	}
	for _, provider := range providers {
		if err := container.Provide(provider); err != nil {
			return nil, err
		}
	}
	registrations := registrationProviders()
	for _, registration := range registrations {
		if err := container.Provide(registration, dig.Group("registrations")); err != nil {
			return nil, err
		}
	}
	return container, nil
}

func registrationProviders() []any {
	return []any{
		func() model.Registration { return debug.NewRegistration() },
		newEventRegistration,
		authapp.NewRegistration,
		userapp.NewRegistration,
		taskread.NewRegistration,
		newTaskLifecycleRegistration,
		taskedit.NewRegistration,
		queue.NewRegistration,
		eventmetric.NewRegistration,
		newProjectRegistration,
		newModelRegistration,
		organization.NewRegistration,
		newReportRegistration,
		newPlatformRegistration,
	}
}

func newEventService(deps model.Dependencies) *eventingest.Service {
	service := &eventingest.Service{Now: deps.Now, SkipIterationMetrics: metricSet(deps.Config.EventsIgnoreIterationMetrics)}
	if deps.Elastic != nil {
		service.Store = esevent.NewStore(deps.Elastic)
	}
	if deps.Mongo != nil {
		service.Repo = eventmongo.NewRepository(deps.Mongo.Database("backend"))
	}
	return service
}

func metricSet(csv string) map[string]struct{} {
	set := map[string]struct{}{}
	for _, item := range strings.Split(csv, ",") {
		if item = strings.TrimSpace(item); item != "" {
			set[item] = struct{}{}
		}
	}
	return set
}

func newEventRegistration(deps model.Dependencies) model.Registration {
	return eventingest.NewRegistrationWithService(newEventService(deps))
}

func newURLScheduler(deps model.Dependencies) *tasklifecyclemongo.URLScheduler {
	if deps.Mongo == nil {
		return nil
	}
	return tasklifecyclemongo.NewRepositories(deps.Mongo).URLs
}

func newEventAdapter(deps model.Dependencies) *eventadapter.EventService {
	scheduler := newURLScheduler(deps)
	if deps.Elastic != nil {
		return eventadapter.NewEventService(deps.Elastic, newEventService(deps), scheduler)
	}
	return eventadapter.NewEventService(nil, nil, scheduler)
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
	return tasklifecycle.NewRegistrationWithServices(events, workers, metrics)
}

func newModelRegistration(deps model.Dependencies) model.Registration {
	return modelapp.NewRegistrationWithEvents(newEventAdapter(deps))
}

type projectEventCleaner struct {
	events *eventadapter.EventService
}

type prePopulateEvents struct {
	service *eventingest.Service
}

func (p prePopulateEvents) AddEvents(ctx context.Context, companyID string, identity *model.Identity, events []map[string]any, worker string) error {
	_, err := p.service.AddEvents(ctx, companyID, identity, events, worker)
	return err
}

func (p prePopulateEvents) DeleteTaskEvents(ctx context.Context, companyID string, ids []string) error {
	_, err := p.service.DeleteTaskEvents(ctx, companyID, ids)
	return err
}

func (c projectEventCleaner) DeleteEvents(ctx context.Context, company string, ids []string, model bool) error {
	return c.events.DeleteEvents(ctx, company, ids, model, true)
}

func (c projectEventCleaner) CollectURLs(ctx context.Context, company string, ids []string) ([]string, error) {
	return c.events.CollectURLs(ctx, company, ids)
}

func newProjectRegistration(deps model.Dependencies) model.Registration {
	return project.NewRegistrationWithServices(projectEventCleaner{events: newEventAdapter(deps)}, newURLScheduler(deps))
}

func newReportRegistration(deps model.Dependencies) model.Registration {
	return report.NewRegistrationWithEvents(report.ServiceEventsProvider{
		Service: eventmetric.NewServiceFromDependencies(deps),
	})
}

func newPlatformRegistration(registry model.Registry) model.Registration {
	return platformapi.NewRegistrationWithTasks(taskops.New(registry))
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
	if err := esbootstrap.Apply(ctx, cfg.Elastic.EventsURL, cfg.Elastic.WorkersURL); err != nil {
		return model.Dependencies{}, fmt.Errorf("initialize elasticsearch: %w", err)
	}
	if err := bootstrapDatabase(deps, logger); err != nil {
		return model.Dependencies{}, err
	}
	if deps.Authenticator, err = authapp.NewAuthenticator(deps); err != nil {
		return model.Dependencies{}, fmt.Errorf("create authenticator: %w", err)
	}
	return deps, nil
}

func bootstrapDatabase(deps model.Dependencies, logger *slog.Logger) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	settings, err := infraauth.LoadSettings()
	if err != nil {
		return fmt.Errorf("load auth settings: %w", err)
	}
	fixedUsers, err := settings.FixedUsers()
	if err != nil {
		return fmt.Errorf("load fixed users: %w", err)
	}
	accounts := make([]migration.FixedAccount, 0, len(fixedUsers))
	stepUsers := make([]migration.FixedUser, 0, len(fixedUsers))
	for _, user := range fixedUsers {
		accounts = append(accounts, migration.FixedAccount{
			Username: user.Username,
			Name:     user.Name,
			Company:  user.Company,
			IsGuest:  user.IsGuest,
		})
		stepUsers = append(stepUsers, migration.FixedUser{
			Username: user.Username,
			Password: user.Password,
			ID:       user.ID,
		})
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	steps := migration.StepOptions{Logger: logger, FixedUsers: stepUsers, Now: now}
	init := migration.InitOptions{
		Logger:                        logger,
		DefaultCompany:                deps.Config.APIServer.DefaultCompany,
		ServerVersion:                 settings.ServerVersion,
		Credentials:                   migration.DefaultCredentials(),
		FixedMode:                     settings.FixedUsersEnabled,
		FixedUsers:                    accounts,
		GuestCompany:                  settings.GuestCompany,
		DeleteMissingAutocreatedUsers: true,
		Now:                           now,
	}
	backend := deps.Mongo.Database("backend")
	auth := deps.AuthMongo.Database("auth")
	state := &migration.MongoState{Auth: auth, Backend: backend}
	empty, err := state.IsEmpty(ctx)
	if err != nil {
		return fmt.Errorf("check database state: %w", err)
	}
	if err := migration.Apply(ctx, backend, auth, steps, init); err != nil {
		return fmt.Errorf("initialize database: %w", err)
	}
	prePopulate := deps.Config.APIServer.PrePopulate
	if empty && prePopulate.Enabled {
		opts := prepopulate.Options{
			ZipFiles:       strings.Split(prePopulate.ZipFiles, ","),
			ArtifactsPath:  prePopulate.ArtifactsPath,
			DefaultCompany: deps.Config.APIServer.DefaultCompany,
			FailOnError:    prePopulate.FailOnError,
			Logger:         logger,
			Now:            now,
		}
		if err := prepopulate.Run(ctx, backend, auth, prePopulateEvents{service: newEventService(deps)}, opts); err != nil {
			return fmt.Errorf("pre-populate database: %w", err)
		}
	}
	return nil
}

func newLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
}
