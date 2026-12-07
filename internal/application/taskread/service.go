// Package taskread implements the read-only tasks.* endpoints.
package taskread

import (
	"context"
	"errors"
	"fmt"
	"github.com/clearml/clearml-server/internal/model/apierr"
	"log/slog"
	"maps"
	"sort"

	"github.com/clearml/clearml-server/internal/application/access"
	"github.com/clearml/clearml-server/internal/application/taskread/contract"
	"github.com/clearml/clearml-server/internal/model"
)

type handlerFunc func(s *service, ctx context.Context, req *model.Request, schema model.Version) (any, error)

type endpointSpec struct {
	name     string
	versions []model.Version
	handle   handlerFunc
}

// Versions follow the "tasks" schema definitions (assets/schema/services/tasks.conf).
var endpointSpecs = []endpointSpec{
	{"tasks.get_by_id", []model.Version{v(2, 1)}, (*service).getByID},
	{"tasks.get_by_id_ex", []model.Version{v(2, 11)}, (*service).getByIDEx},
	{"tasks.get_all_ex", []model.Version{v(2, 1), v(2, 13), v(2, 14), v(2, 15), v(2, 23), v(2, 27)}, (*service).getAllEx},
	{"tasks.get_all", []model.Version{v(2, 1), v(2, 14), v(2, 15), v(2, 26)}, (*service).getAll},
	{"tasks.get_types", []model.Version{v(2, 8)}, (*service).getTypes},
	{"tasks.get_hyper_params", []model.Version{v(2, 9)}, (*service).getHyperParams},
	{"tasks.get_configurations", []model.Version{v(2, 9)}, (*service).getConfigurations},
	{"tasks.get_configuration_names", []model.Version{v(2, 9)}, (*service).getConfigurationNames},
}

type service struct {
	repo   contract.Repository
	logger *slog.Logger
	access access.Policy
}

// Option customizes RegisterWithRepository.
type Option func(*service)

// WithAccess hides tasks of projects the caller cannot read; nil keeps RBAC off.
func WithAccess(p access.Policy) Option {
	return func(s *service) {
		if p != nil {
			s.access = p
		}
	}
}

// denied returns the project IDs hidden from the caller (nil when RBAC is off).
func (s *service) denied(ctx context.Context, req *model.Request) ([]string, error) {
	if !s.access.Enabled() {
		return nil, nil
	}
	return s.access.DeniedProjects(ctx, req.Identity)
}

// RegisterWithRepository registers the endpoints on top of the given repository (nil is allowed).
func RegisterWithRepository(registry model.Registry, logger *slog.Logger, repo contract.Repository, opts ...Option) error {
	if logger == nil {
		logger = slog.Default()
	}
	s := &service{repo: repo, logger: logger, access: access.Disabled{}}
	for _, opt := range opts {
		opt(s)
	}
	for _, spec := range endpointSpecs {
		for _, minVersion := range spec.versions {
			spec, minVersion := spec, minVersion
			err := registry.Register(model.Endpoint{
				Name:       spec.name,
				MinVersion: minVersion,
				Authorize:  true,
				Handler: func(ctx context.Context, req *model.Request) *model.Response {
					return s.dispatch(ctx, req, spec.handle, minVersion)
				},
			})
			if err != nil {
				return fmt.Errorf("register %s %s: %w", spec.name, minVersion, err)
			}
		}
	}
	return nil
}

func (s *service) dispatch(ctx context.Context, req *model.Request, h handlerFunc, schema model.Version) *model.Response {
	if s.repo == nil {
		return toResponse(apierr.DatabaseUnavailable.New(""))
	}
	if req.Identity == nil {
		return toResponse(contract.InternalError("missing identity"))
	}
	if req.Data == nil {
		req.Data = map[string]any{}
	}
	data, err := h(s, ctx, req, schema)
	if err != nil {
		return toResponse(err)
	}
	return model.OK(data)
}

func toResponse(err error) *model.Response {
	if apiErr, ok := errors.AsType[*contract.Error](err); ok {
		return model.Error(apiErr.Code, apiErr.Subcode, apiErr.Msg, apiErr.Data)
	}
	e := contract.InternalError("", contract.KV{Key: "err", Value: err.Error()})
	return model.Error(e.Code, e.Subcode, e.Msg, e.Data)
}

func company(req *model.Request) string { return req.Identity.CompanyID }

func (s *service) getByID(ctx context.Context, req *model.Request, _ model.Version) (any, error) {
	if err := requireFields(req.Data, "task"); err != nil {
		return nil, err
	}
	if err := checkRule(req.Data, rule{name: "task", kind: kString}); err != nil {
		return nil, err
	}
	id := req.Data["task"].(string)
	denied, err := s.denied(ctx, req)
	if err != nil {
		return nil, err
	}
	docs, err := s.repo.FindTasksByID(ctx, company(req), denied, []string{id}, true, nil)
	if err != nil {
		return nil, err
	}
	if len(docs) == 0 {
		return nil, contract.InvalidTaskID([]string{id})
	}
	conformTaskData(req.RequestedVersion, docs[:1])
	return map[string]any{"task": docs[0]}, nil
}

func (s *service) getAllEx(ctx context.Context, req *model.Request, schema model.Version) (any, error) {
	return s.list(ctx, req, schema, listMode{ex: true, join: true, hidden: true, allowPublicFromRequest: true})
}

func (s *service) getByIDEx(ctx context.Context, req *model.Request, schema model.Version) (any, error) {
	if _, ok := req.Data["id"]; !ok {
		return nil, contract.MissingRequiredFields([]string{"id"})
	}
	return s.list(ctx, req, schema, listMode{ex: true, join: true})
}

func (s *service) getAll(ctx context.Context, req *model.Request, schema model.Version) (any, error) {
	return s.list(ctx, req, schema, listMode{hidden: true})
}

type listMode struct {
	ex                     bool
	join                   bool
	hidden                 bool
	allowPublicFromRequest bool
}

func (s *service) list(ctx context.Context, req *model.Request, schema model.Version, mode listMode) (any, error) {
	if err := validateRules(req.Data, getAllRules(mode.ex), schema); err != nil {
		return nil, err
	}
	allowPublic := true
	if mode.allowPublicFromRequest {
		for _, name := range []string{"allow_public", "search_hidden"} {
			if err := checkRule(req.Data, rule{name: name, kind: kBoolean}); err != nil {
				return nil, err
			}
		}
		if b, ok := req.Data["allow_public"].(bool); ok {
			allowPublic = b
		}
	}

	data := make(map[string]any, len(req.Data))
	maps.Copy(data, req.Data)
	conformTagFields(req.RequestedVersion, data)
	data, err := escapeExecutionParameters(data)
	if err != nil {
		return nil, err
	}
	if mode.hidden {
		if err := s.processIncludeSubprojects(ctx, data); err != nil {
			return nil, err
		}
	}

	denied, err := s.denied(ctx, req)
	if err != nil {
		return nil, err
	}
	res, err := s.repo.ListTasks(ctx, contract.ListRequest{
		DeniedProjects: denied,
		Company:        company(req),
		Params:         data,
		AllowPublic:    allowPublic,
		ExcludeHidden:  mode.hidden && !(truthy(data["search_hidden"]) || truthy(data["id"])),
		Join:           mode.join,
	})
	if err != nil {
		return nil, err
	}
	conformTaskData(req.RequestedVersion, res.Tasks)
	out := map[string]any{"tasks": nonNilDocs(res.Tasks)}
	if res.ScrollID != "" {
		out["scroll_id"] = res.ScrollID
	}
	return out, nil
}

func nonNilDocs(docs []doc) []doc {
	if docs == nil {
		return []doc{}
	}
	return docs
}

// processIncludeSubprojects ports services.utils.process_include_subprojects.
func (s *service) processIncludeSubprojects(ctx context.Context, data map[string]any) error {
	include := data["include_subprojects"]
	delete(data, "include_subprojects")
	projects := data["project"]
	if !truthy(projects) || !truthy(include) {
		return nil
	}
	ids, ok := asStringList(projects)
	if !ok {
		if single, isStr := projects.(string); isStr {
			ids = []string{single}
		} else {
			return contract.FieldsValueError("project must be a list of strings")
		}
	}
	all, err := s.repo.ProjectsWithChildren(ctx, ids)
	if err != nil {
		return err
	}
	data["project"] = toAnyList(all)
	return nil
}

func (s *service) getTypes(ctx context.Context, req *model.Request, _ model.Version) (any, error) {
	if err := checkRule(req.Data, rule{name: "projects", kind: kStringArray}); err != nil {
		return nil, err
	}
	projects, _ := asStringList(req.Data["projects"])
	denied, err := s.denied(ctx, req)
	if err != nil {
		return nil, err
	}
	types, err := s.repo.TaskTypes(ctx, company(req), denied, projects)
	if err != nil {
		return nil, err
	}
	if types == nil {
		types = []string{}
	}
	return map[string]any{"types": types}, nil
}

func (s *service) getHyperParams(ctx context.Context, req *model.Request, _ model.Version) (any, error) {
	ids, err := requireIDList(req.Data, "tasks")
	if err != nil {
		return nil, err
	}
	denied, err := s.denied(ctx, req)
	if err != nil {
		return nil, err
	}
	docs, err := s.repo.FindTasksByID(ctx, company(req), denied, ids, true, []string{"id", "hyperparams"})
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(docs))
	for _, d := range docs {
		out = append(out, map[string]any{"task": d["id"], "hyperparams": paramsList(d["hyperparams"])})
	}
	return map[string]any{"params": out}, nil
}

var (
	paramItemKeys  = []string{"section", "name", "value", "type", "description"}
	configItemKeys = []string{"name", "value", "type", "description"}
)

func pickKeys(m map[string]any, keys []string) map[string]any {
	out := make(map[string]any, len(keys))
	for _, k := range keys {
		if val, ok := m[k]; ok && val != nil {
			out[k] = val
		}
	}
	return out
}

func str(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

// paramsList ports HyperParams._get_params_list (sorted by section and name).
func paramsList(raw any) []any {
	sections, _ := raw.(map[string]any)
	var items []map[string]any
	for _, sec := range sections {
		params, _ := sec.(map[string]any)
		for _, p := range params {
			if item, ok := p.(map[string]any); ok {
				items = append(items, pickKeys(item, paramItemKeys))
			}
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if si, sj := str(items[i], "section"), str(items[j], "section"); si != sj {
			return si < sj
		}
		return str(items[i], "name") < str(items[j], "name")
	})
	out := make([]any, len(items))
	for i, it := range items {
		out[i] = it
	}
	return out
}

func (s *service) getConfigurations(ctx context.Context, req *model.Request, _ model.Version) (any, error) {
	ids, err := requireIDList(req.Data, "tasks")
	if err != nil {
		return nil, err
	}
	if err := checkRule(req.Data, rule{name: "names", kind: kStringArray}); err != nil {
		return nil, err
	}
	names, _ := asStringList(req.Data["names"])
	only := []string{"id"}
	if len(names) > 0 {
		for _, n := range names {
			e, err := escapeKey(n)
			if err != nil {
				return nil, err
			}
			only = append(only, "configuration."+e)
		}
	} else {
		only = append(only, "configuration")
	}
	denied, err := s.denied(ctx, req)
	if err != nil {
		return nil, err
	}
	docs, err := s.repo.FindTasksByID(ctx, company(req), denied, ids, true, only)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(docs))
	for _, d := range docs {
		out = append(out, map[string]any{"task": d["id"], "configuration": configList(d["configuration"])})
	}
	return map[string]any{"configurations": out}, nil
}

func configList(raw any) []any {
	m, _ := raw.(map[string]any)
	var items []map[string]any
	for _, c := range m {
		if item, ok := c.(map[string]any); ok {
			items = append(items, pickKeys(item, configItemKeys))
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return str(items[i], "name") < str(items[j], "name") })
	out := make([]any, len(items))
	for i, it := range items {
		out[i] = it
	}
	return out
}

func (s *service) getConfigurationNames(ctx context.Context, req *model.Request, _ model.Version) (any, error) {
	ids, err := requireIDList(req.Data, "tasks")
	if err != nil {
		return nil, err
	}
	if err := checkRule(req.Data, rule{name: "skip_empty", kind: kBoolean}); err != nil {
		return nil, err
	}
	skipEmpty := true
	if b, ok := req.Data["skip_empty"].(bool); ok {
		skipEmpty = b
	}
	denied, err := s.denied(ctx, req)
	if err != nil {
		return nil, err
	}
	byTask, err := s.repo.ConfigurationNames(ctx, company(req), denied, ids, skipEmpty)
	if err != nil {
		return nil, err
	}
	taskIDs := make([]string, 0, len(byTask))
	for id := range byTask {
		taskIDs = append(taskIDs, id)
	}
	sort.Strings(taskIDs)
	out := make([]any, 0, len(taskIDs))
	for _, id := range taskIDs {
		names := make([]string, 0, len(byTask[id]))
		for _, n := range byTask[id] {
			names = append(names, unescapeKey(n))
		}
		sort.Strings(names)
		out = append(out, map[string]any{"task": id, "names": names})
	}
	return map[string]any{"configurations": out}, nil
}
