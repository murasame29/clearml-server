package eventmetric

import (
	"context"
	"log/slog"

	"github.com/clearml/clearml-server/internal/model"
)

// Service implements the events.* read endpoints on top of the repositories.
type Service struct {
	store    EventStore
	entities EntityRepository
	states   StateStore
	settings Settings
	logger   *slog.Logger
}

// NewService builds a Service. A nil logger discards logs.
func NewService(store EventStore, entities EntityRepository, states StateStore, settings Settings, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	if settings.MaxWorkers < 1 {
		settings.MaxWorkers = 1
	}
	return &Service{store: store, entities: entities, states: states, settings: settings, logger: logger}
}

// NewRegistration returns the registration of the event metric endpoints.
func NewRegistration() model.Registration {
	return model.Registration{Register: Register}
}

// NewServiceFromDependencies builds the service from the shared clients. The optional
// event store is supplied by the infrastructure wiring.
func NewServiceFromDependencies(deps model.Dependencies, stores ...EventStore) *Service {
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	var store EventStore
	if len(stores) > 0 {
		store = stores[0]
	}
	return NewService(
		store,
		NewMongoEntities(deps.Mongo),
		NewRedisStates(deps.Redis),
		DefaultSettings(),
		logger,
	)
}

// Register registers the endpoints using the clients from the dependencies.
func Register(registry model.Registry, deps model.Dependencies) error {
	return NewServiceFromDependencies(deps).Register(registry)
}

type endpointFunc func(ctx context.Context, company string, r *reader) (any, error)

func (s *Service) wrap(fn endpointFunc) model.Handler {
	return func(ctx context.Context, req *model.Request) *model.Response {
		company := ""
		if req.Identity != nil {
			company = req.Identity.CompanyID
		}
		r := newReader(req.Data)
		data, err := fn(ctx, company, r)
		if err == nil && r.err != nil {
			err = r.err
		}
		if err != nil {
			return toResponse(err)
		}
		return model.OK(data)
	}
}

type endpointDef struct {
	name    string
	version model.Version
	fn      endpointFunc
}

// Register registers every endpoint of the service.
func (s *Service) Register(registry model.Registry) error {
	v := func(major, minor int) model.Version { return model.Version{Major: major, Minor: minor} }
	defs := []endpointDef{
		{"events.get_vector_metrics_and_variants", v(1, 0), s.metricsAndVariants(EventTypeVector)},
		{"events.get_scalar_metrics_and_variants", v(1, 0), s.metricsAndVariants(EventTypeScalar)},
		{"events.vector_metrics_iter_histogram", v(1, 0), s.vectorMetricsIterHistogram},
		{"events.get_task_events", v(1, 0), s.getTaskEventsEndpoint},
		{"events.get_scalar_metric_data", v(1, 0), s.getScalarMetricData},
		{"events.get_task_latest_scalar_values", v(1, 0), s.getTaskLatestScalarValuesEndpoint},
		{"events.scalar_metrics_iter_histogram", v(1, 0), s.scalarMetricsIterHistogram},
		{"events.multi_task_scalar_metrics_iter_histogram", v(1, 0), s.multiTaskScalarHistogram},
		{"events.get_task_single_value_metrics", v(1, 0), s.taskSingleValueMetricsEndpoint},
		{"events.get_multi_task_plots", v(1, 0), s.multiTaskPlotsLegacy},
		{"events.get_multi_task_plots", v(1, 8), s.multiTaskPlots},
		{"events.get_task_plots", v(1, 0), s.taskPlotsLegacy},
		{"events.get_task_plots", v(1, 8), s.taskPlots},
		{"events.plots", v(1, 0), s.metricEventsEndpoint(plotsKind)},
		{"events.debug_images", v(1, 0), s.debugImagesV17},
		{"events.debug_images", v(1, 8), s.debugImagesV18},
		{"events.debug_images", v(2, 7), s.metricEventsEndpoint(debugImagesKind)},
		{"events.get_debug_image_sample", v(2, 12), s.debugImageSample},
		{"events.next_debug_image_sample", v(2, 12), s.nextDebugImageSample},
		{"events.get_plot_sample", v(1, 0), s.plotSample},
		{"events.next_plot_sample", v(1, 0), s.nextPlotSample},
		{"events.get_task_metrics", v(1, 0), s.getTaskMetricsEndpoint},
		{"events.get_multi_task_metrics", v(1, 0), s.getMultiTaskMetricsEndpoint},
		{"events.scalar_metrics_iter_raw", v(2, 16), s.scalarMetricsIterRaw},
	}
	for _, def := range defs {
		err := registry.Register(model.Endpoint{
			Name:       def.name,
			MinVersion: def.version,
			Handler:    s.wrap(def.fn),
			Authorize:  true,
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// assertExists verifies that all the tasks or models are visible to the company.
func (s *Service) assertExists(ctx context.Context, company string, ids []string, modelEvents bool) ([]Entity, error) {
	unique := uniqueStrings(ids)
	found, err := s.entities.Find(ctx, company, unique, modelEvents)
	if err != nil {
		return nil, err
	}
	if len(found) != len(unique) {
		if modelEvents {
			return nil, invalidModelIDError(kv{"ids", ids})
		}
		return nil, invalidTaskIDError(kv{"ids", ids})
	}
	return found, nil
}

// indexCompanies returns the entities grouped by their index company, keeping request order.
func (s *Service) indexCompanies(ctx context.Context, company string, ids []string, modelEvents bool) (map[string][]Entity, error) {
	entities, err := s.assertExists(ctx, company, ids, modelEvents)
	if err != nil {
		return nil, err
	}
	out := map[string][]Entity{}
	for _, e := range entities {
		out[e.IndexCompany()] = append(out[e.IndexCompany()], e)
	}
	return out, nil
}

func (s *Service) singleEntity(ctx context.Context, company, id string, modelEvents bool) (Entity, error) {
	entities, err := s.assertExists(ctx, company, []string{id}, modelEvents)
	if err != nil {
		return Entity{}, err
	}
	return entities[0], nil
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
