package modelfamily

import (
	"context"
	"errors"
	"net/http"
	"time"

	store "github.com/clearml/clearml-server/internal/infrastructure/mongo/modelfamily"
	"github.com/clearml/clearml-server/internal/model"
)

// RefChecker verifies that referenced documents exist.
type RefChecker interface {
	ReferenceExists(ctx context.Context, kind, id string) (bool, error)
}

// Service implements the models.* endpoints on top of the persistence ports.
type Service struct {
	models   ModelStore
	tasks    TaskStore
	projects ProjectStore
	tags     TagsCache
	events   EventCleaner
	refs     RefChecker
	now      func() time.Time
	newID    func() string
	urlsGC   bool
}

// NewService builds a Service. Stores.Events defaults to a no-op cleaner.
func NewService(s Stores, refs RefChecker, opts Options) *Service {
	svc := &Service{models: s.Models, tasks: s.Tasks, projects: s.Projects, tags: s.Tags, events: s.Events,
		refs: refs, now: opts.Now, newID: opts.NewID, urlsGC: !opts.DisableURLsDelete}
	if svc.events == nil {
		svc.events = nopEvents{}
	}
	if svc.now == nil {
		svc.now = time.Now
	}
	if svc.newID == nil {
		svc.newID = store.NewID
	}
	return svc
}

func (s *Service) ready() bool {
	return s.models != nil && s.tasks != nil && s.projects != nil && s.tags != nil && s.refs != nil
}

// NewRegistration returns the registration of the models.* endpoints.
func NewRegistration() model.Registration {
	return model.Registration{Register: Register}
}

// NewRegistrationWithEvents returns the registration with an external event cleaner.
func NewRegistrationWithEvents(events EventCleaner) model.Registration {
	return model.Registration{Register: func(registry model.Registry, deps model.Dependencies) error {
		return registerWithEvents(registry, deps, events)
	}}
}

// Register registers the models.* endpoints. Handlers fail at call time when no database is configured.
func Register(registry model.Registry, deps model.Dependencies) error {
	return registerWithEvents(registry, deps, nil)
}

func registerWithEvents(registry model.Registry, deps model.Dependencies, events EventCleaner) error {
	stores := Stores{Events: events}
	if deps.Mongo != nil {
		st := store.New(deps.Mongo, deps.Redis)
		stores.Models, stores.Tasks, stores.Projects, stores.Tags = st, st, st, st
	}
	svc := NewService(stores, refChecker(deps), Options{Now: deps.Now})
	for _, endpoint := range svc.Endpoints() {
		if err := registry.Register(endpoint); err != nil {
			return err
		}
	}
	return nil
}

func refChecker(deps model.Dependencies) RefChecker {
	if deps.Mongo == nil {
		return nil
	}
	return store.New(deps.Mongo, deps.Redis)
}

// call carries the parsed request of a single endpoint invocation.
type call struct {
	ctx     context.Context
	req     *model.Request
	company string
	user    string
	data    map[string]any
	version model.Version
}

type handler func(c *call) (any, error)

func v(major, minor int) model.Version { return model.Version{Major: major, Minor: minor} }

// Endpoints lists the models.* endpoints with the minimal versions of the Python implementation.
func (s *Service) Endpoints() []model.Endpoint {
	table := []struct {
		name string
		min  model.Version
		fn   handler
	}{
		{"models.get_by_id", v(1, 0), s.getByID},
		{"models.get_by_task_id", v(1, 0), s.getByTaskID},
		{"models.get_all_ex", v(1, 0), s.getAllEx},
		{"models.get_by_id_ex", v(1, 0), s.getByIDEx},
		{"models.get_all", v(1, 0), s.getAll},
		{"models.get_frameworks", v(1, 0), s.getFrameworks},
		{"models.update_for_task", v(1, 0), s.updateForTask},
		{"models.create", v(1, 0), s.create},
		{"models.edit", v(1, 0), s.edit},
		{"models.update", v(1, 0), s.update},
		{"models.set_ready", v(1, 0), s.setReady},
		{"models.publish_many", v(1, 0), s.publishMany},
		{"models.delete", v(1, 0), s.delete},
		{"models.delete_many", v(1, 0), s.deleteMany},
		{"models.archive_many", v(1, 0), s.archiveMany},
		{"models.unarchive_many", v(1, 0), s.unarchiveMany},
		{"models.make_public", v(2, 9), s.makePublic},
		{"models.make_private", v(2, 9), s.makePrivate},
		{"models.move", v(1, 0), s.move},
		{"models.update_tags", v(1, 0), s.updateTags},
		{"models.add_or_update_metadata", v(2, 13), s.addOrUpdateMetadata},
		{"models.delete_metadata", v(2, 13), s.deleteMetadata},
	}
	endpoints := make([]model.Endpoint, 0, len(table))
	for _, e := range table {
		endpoints = append(endpoints, model.Endpoint{Name: e.name, MinVersion: e.min, Authorize: true, Handler: s.wrap(e.fn)})
	}
	return endpoints
}

func (s *Service) wrap(fn handler) model.Handler {
	return func(ctx context.Context, req *model.Request) *model.Response {
		if req.Identity == nil {
			return model.Error(http.StatusUnauthorized, 0, "missing identity", nil)
		}
		if !s.ready() {
			return errorResponse(store.InternalError("database is not configured"))
		}
		data := req.Data
		if data == nil {
			data = map[string]any{}
		}
		c := &call{ctx: ctx, req: req, company: req.Identity.CompanyID, user: req.Identity.UserID, data: data, version: req.RequestedVersion}
		result, err := fn(c)
		if err != nil {
			return errorResponse(err)
		}
		return model.OK(result)
	}
}

func errorResponse(err error) *model.Response {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return model.Error(apiErr.Code, apiErr.Subcode, apiErr.Msg, apiErr.Data)
	}
	return errorResponse(store.InternalError("", "err", err.Error()))
}

func (c *call) atLeast(major, minor int) bool { return c.version.Compare(v(major, minor)) >= 0 }
