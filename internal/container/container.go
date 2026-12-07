package container

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/access"
	"github.com/clearml/clearml-server/internal/application/debug"
	"github.com/clearml/clearml-server/internal/application/eventingest"
	"github.com/clearml/clearml-server/internal/application/platformapi/taskops"
	"github.com/clearml/clearml-server/internal/application/registry"
	"github.com/clearml/clearml-server/internal/config"
	infraauth "github.com/clearml/clearml-server/internal/infrastructure/auth"
	"github.com/clearml/clearml-server/internal/infrastructure/clock"
	"github.com/clearml/clearml-server/internal/infrastructure/database"
	esbootstrap "github.com/clearml/clearml-server/internal/infrastructure/elastic/bootstrap"
	esevent "github.com/clearml/clearml-server/internal/infrastructure/elastic/eventingest"
	eventadapter "github.com/clearml/clearml-server/internal/infrastructure/elastic/tasklifecycle"
	httpapi "github.com/clearml/clearml-server/internal/infrastructure/http"
	"github.com/clearml/clearml-server/internal/infrastructure/memcache"
	eventmongo "github.com/clearml/clearml-server/internal/infrastructure/mongo/eventingest"
	identitymongo "github.com/clearml/clearml-server/internal/infrastructure/mongo/identity"
	"github.com/clearml/clearml-server/internal/infrastructure/mongo/migration"
	"github.com/clearml/clearml-server/internal/infrastructure/mongo/prepopulate"
	"github.com/clearml/clearml-server/internal/infrastructure/mongo/sharedstate"
	tasklifecyclemongo "github.com/clearml/clearml-server/internal/infrastructure/mongo/tasklifecycle"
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
		func() model.Registry { return registry.NewAnnotated(access.Annotate) },
		newDependencies,
		newServerOptions,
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
		newAuthRegistration,
		newUserRegistration,
		newTaskReadRegistration,
		newTaskLifecycleRegistration,
		newTaskEditRegistration,
		newQueueRegistration,
		newEventMetricRegistration,
		newProjectRegistration,
		newModelRegistration,
		newOrganizationRegistration,
		newReportRegistration,
		newPlatformRegistration,
		newAccessRegistration,
	}
}

func newEventService(deps Dependencies) *eventingest.Service {
	service := &eventingest.Service{Now: deps.Now, SkipIterationMetrics: metricSet(deps.Config.EventsIgnoreIterationMetrics)}
	if deps.Elastic != nil {
		service.Store = esevent.NewStore(deps.Elastic, clock.NowFunc(deps.Now))
	}
	if deps.Mongo != nil {
		service.Repo = eventmongo.NewRepository(deps.Backend, clock.NowFunc(deps.Now))
	}
	return service
}

func metricSet(csv string) map[string]struct{} {
	set := map[string]struct{}{}
	for item := range strings.SplitSeq(csv, ",") {
		if item = strings.TrimSpace(item); item != "" {
			set[item] = struct{}{}
		}
	}
	return set
}

func newEventRegistration(deps Dependencies) model.Registration {
	svc := newEventService(deps)
	return model.Registration{Register: func(registry model.Registry) error {
		return eventingest.RegisterService(registry, svc)
	}}
}

func newURLScheduler(deps Dependencies) *tasklifecyclemongo.URLScheduler {
	if deps.Mongo == nil {
		return nil
	}
	return tasklifecyclemongo.NewRepositories(deps.Backend, deps.Config.AsyncDel.FileserverPrefixes(), clock.NowFunc(deps.Now)).URLs
}

func newEventAdapter(deps Dependencies) *eventadapter.EventService {
	scheduler := newURLScheduler(deps)
	if deps.Elastic != nil {
		return eventadapter.NewEventService(deps.Elastic, newEventService(deps), scheduler)
	}
	return eventadapter.NewEventService(nil, nil, scheduler)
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

func newPlatformRegistration(registry model.Registry, deps Dependencies) model.Registration {
	tasks := taskops.New(registry)
	return model.Registration{Register: func(reg model.Registry) error {
		return registerPlatformAPIs(reg, deps, tasks)
	}}
}

func newServerOptions(deps Dependencies) httpapi.Options {
	opts := httpapi.Options{Config: deps.Config, Logger: deps.Logger, Authenticator: deps.Authenticator}
	if deps.Identity != nil {
		opts.Routes = deps.Identity.Routes
	}
	if deps.Access != nil && deps.Access.Guard != nil {
		opts.Guard = deps.Access.Guard
	}
	return opts
}

// cacheMaxEntries bounds the per-process cache; the oldest data is dropped beyond it.
const cacheMaxEntries = 10000

func newDependencies(cfg config.Config, logger *slog.Logger) (Dependencies, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	deps := Dependencies{
		Config: cfg,
		Logger: logger,
		Now:    time.Now,
		Cache:  memcache.New(cacheMaxEntries),
	}
	var err error
	database.ConfigureMongo(cfg.Mongo)
	if deps.Mongo, err = database.ConnectMongo(ctx, cfg.Mongo.BackendURI); err != nil {
		return Dependencies{}, err
	}
	if deps.AuthMongo, err = database.ConnectMongo(ctx, cfg.Mongo.AuthURI); err != nil {
		_ = deps.Mongo.Disconnect(ctx)
		return Dependencies{}, err
	}
	deps.Backend = deps.Mongo.Database(database.BackendName(cfg.Mongo.BackendURI))
	deps.Auth = deps.AuthMongo.Database(database.AuthName(cfg.Mongo.AuthURI))
	if deps.Elastic, err = database.NewElastic(elasticAuth(cfg), cfg.Elastic.EventsURL); err != nil {
		return Dependencies{}, fmt.Errorf("create events elasticsearch client: %w", err)
	}
	if err := bootstrapDatabase(ctx, deps, logger); err != nil {
		return Dependencies{}, err
	}
	authSvc, err := newAuthService(deps)
	if err != nil {
		return Dependencies{}, fmt.Errorf("create auth service: %w", err)
	}
	if deps.Access, err = newAccessStack(deps); err != nil {
		return Dependencies{}, err
	}
	if deps.Identity, err = newIdentityStack(deps, authSvc); err != nil {
		return Dependencies{}, err
	}
	if deps.Identity != nil {
		// Own deadline: pre-populate in bootstrapDatabase can use up most of ctx on a fresh database.
		idxCtx, idxCancel := context.WithTimeout(context.Background(), 20*time.Second)
		err := identitymongo.EnsureIndexes(idxCtx, deps.Auth)
		idxCancel()
		if err != nil {
			return Dependencies{}, err
		}
	}
	if deps.Authenticator, err = newAuthenticator(deps); err != nil {
		return Dependencies{}, fmt.Errorf("create authenticator: %w", err)
	}
	return deps, nil
}

// bootstrapDatabase initializes Elasticsearch and MongoDB under a MongoDB lock so that replicas starting together run once.
func bootstrapDatabase(ctx context.Context, deps Dependencies, logger *slog.Logger) error {
	cfg := deps.Config
	lockName := dbInitLockName(cfg.Mongo.BackendURI, cfg.Mongo.AuthURI)
	ttl := time.Duration(cfg.APIServer.DBInitTimeoutSec) * time.Second

	var empty bool
	err := sharedstate.WithLock(ctx, deps.Backend, lockName, ttl, 0, deps.Now, func(ctx context.Context) error {
		httpClient, err := database.NewElasticHTTPClient(ctx, elasticAuth(cfg), cfg.Elastic.EventsURL)
		if err != nil {
			return fmt.Errorf("create elasticsearch http client: %w", err)
		}
		if err := esbootstrap.Apply(ctx, httpClient, cfg.Elastic.EventsURL); err != nil {
			return fmt.Errorf("initialize elasticsearch: %w", err)
		}
		empty, err = initDatabase(ctx, deps, logger)
		return err
	})
	if err != nil {
		return err
	}
	if !empty || !cfg.APIServer.PrePopulate.Enabled {
		return nil
	}
	return prePopulateDatabase(deps, logger)
}

// dbInitLockName matches AppSequence._get_db_instance_key in the Python server so that mixed replicas exclude each other.
func dbInitLockName(mongoURIs ...string) string {
	hosts := slices.Sorted(slices.Values(mongoURIs))
	sum := md5.Sum([]byte(strings.Join(hosts, ";")))
	return "db_init_" + hex.EncodeToString(sum[:])
}

func initDatabase(ctx context.Context, deps Dependencies, logger *slog.Logger) (bool, error) {
	settings, err := infraauth.LoadSettings()
	if err != nil {
		return false, fmt.Errorf("load auth settings: %w", err)
	}
	fixedUsers, err := settings.FixedUsers()
	if err != nil {
		return false, fmt.Errorf("load fixed users: %w", err)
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
		Credentials:                   migration.CredentialsFromEnviron(os.Environ()),
		FixedMode:                     settings.FixedUsersEnabled,
		FixedUsers:                    accounts,
		GuestCompany:                  settings.GuestCompany,
		DeleteMissingAutocreatedUsers: settings.DeleteMissingAutocreatedUsers,
		Now:                           now,
	}
	backend := deps.Backend
	auth := deps.Auth
	state := &migration.MongoState{Auth: auth, Backend: backend}
	empty, err := state.IsEmpty(ctx)
	if err != nil {
		return false, fmt.Errorf("check database state: %w", err)
	}
	if err := migration.Apply(ctx, backend, auth, steps, init); err != nil {
		return false, fmt.Errorf("initialize database: %w", err)
	}
	if err := ensureExtraCompanies(ctx, deps, now(), logger); err != nil {
		return false, err
	}
	return empty, nil
}

func prePopulateDatabase(deps Dependencies, logger *slog.Logger) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	prePopulate := deps.Config.APIServer.PrePopulate
	featured := deps.Config.Featured
	order, err := prepopulate.ParseFeaturedOrder(featured.Order)
	if err != nil {
		return err
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	opts := prepopulate.Options{
		ZipFiles:              strings.Split(prePopulate.ZipFiles, ","),
		ArtifactsPath:         prePopulate.ArtifactsPath,
		DefaultCompany:        deps.Config.APIServer.DefaultCompany,
		FailOnError:           prePopulate.FailOnError,
		FeaturedOrder:         order,
		FeaturedPublicDefault: featured.PublicDefault,
		Logger:                logger,
		Now:                   now,
	}
	backend, auth := deps.Backend, deps.Auth
	if err := prepopulate.Run(ctx, backend, auth, prePopulateEvents{service: newEventService(deps)}, opts); err != nil {
		return fmt.Errorf("pre-populate database: %w", err)
	}
	return nil
}

func newLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
}

func elasticAuth(cfg config.Config) database.ElasticAuth {
	e := cfg.Elastic
	return database.ElasticAuth{Mode: e.AuthMode, Username: e.Username, Password: e.Password, Region: e.AWSRegion, Service: e.AWSService}
}
