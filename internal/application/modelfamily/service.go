package modelfamily

import (
	"context"
	"errors"
	"net/http"

	"github.com/clearml/clearml-server/internal/application/access"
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
	newID    func() string
	urlsGC   bool
	// Access restricts listings to the projects the caller can see; nil means unrestricted.
	Access access.Policy
}

// NewService builds a Service. Stores.Events defaults to a no-op cleaner.
func NewService(s Stores, refs RefChecker, opts Options) *Service {
	svc := &Service{models: s.Models, tasks: s.Tasks, projects: s.Projects, tags: s.Tags, events: s.Events,
		refs: refs, newID: opts.NewID, urlsGC: !opts.DisableURLsDelete}
	if svc.events == nil {
		svc.events = nopEvents{}
	}
	if svc.newID == nil {
		svc.newID = NewID
	}
	return svc
}

func (s *Service) ready() bool {
	return s.models != nil && s.tasks != nil && s.projects != nil && s.tags != nil && s.refs != nil
}

// RegisterService registers the models.* endpoints of a prebuilt service.
func RegisterService(registry model.Registry, svc *Service) error {
	for _, endpoint := range svc.Endpoints() {
		if err := registry.Register(endpoint); err != nil {
			return err
		}
	}
	return nil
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
			return errorResponse(InternalError("database is not configured"))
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
	if apiErr, ok := errors.AsType[*APIError](err); ok {
		return model.Error(apiErr.Code, apiErr.Subcode, apiErr.Msg, apiErr.Data)
	}
	return errorResponse(InternalError("", "err", err.Error()))
}

// denied returns the projects hidden from the caller, nil when RBAC is off.
func (s *Service) denied(c *call) ([]string, error) {
	if s.Access == nil || !s.Access.Enabled() {
		return nil, nil
	}
	return s.Access.DeniedProjects(c.ctx, c.req.Identity)
}

func (c *call) atLeast(major, minor int) bool { return c.version.Compare(v(major, minor)) >= 0 }
