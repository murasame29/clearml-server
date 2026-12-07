package project

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/project/domain"
	"github.com/clearml/clearml-server/internal/model"
)

const (
	// tagsCacheTTL is short because only this process drops its tags when they change.
	tagsCacheTTL   = time.Minute
	valuesCacheTTL = 24 * time.Hour
	dummyTag       = "__dummy__"
)

// escapeKey ports ParameterKeyEscaper.escape.
func escapeKey(value string) (string, *apiError) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", errValidation("Empty key is not allowed")
	}
	value = strings.ReplaceAll(value, "%", "%%")
	value = strings.ReplaceAll(value, ".", "%2E")
	value = strings.ReplaceAll(value, "$", "%24")
	value = strings.ReplaceAll(value, "__", "%_%_")
	if strings.HasPrefix(value, "_") {
		value = "%_" + value[1:]
	}
	return value, nil
}

// unescapeKey ports ParameterKeyEscaper.unescape.
func unescapeKey(value string) string {
	parts := strings.Split(value, "%%")
	for i, p := range parts {
		p = strings.ReplaceAll(p, "%2E", ".")
		p = strings.ReplaceAll(p, "%24", "$")
		parts[i] = strings.ReplaceAll(p, "%_%_", "__")
	}
	value = strings.Join(parts, "%")
	if strings.HasPrefix(value, "%_") {
		value = "_" + value[2:]
	}
	return value
}

// singleProjectScope builds the scope for endpoints taking one optional project.
func (s *Service) singleProjectScope(ctx context.Context, company, project string, include bool, vis visibility) (domain.Scope, error) {
	scope := domain.Scope{Company: company, AllowPublic: true, DeniedProjects: vis.entities}
	if project == "" {
		scope.NoProjectFilter = include
		scope.NullProject = !include
		return scope, nil
	}
	scope.Projects = []string{project}
	if include {
		ids, err := s.idsWithChildren(ctx, scope.Projects)
		if err != nil {
			return scope, err
		}
		scope.Projects = ids
	}
	return scope, nil
}

func (s *Service) listScope(company string, allowPublic bool, sel projectsSel, vis visibility) domain.Scope {
	return domain.Scope{Company: company, AllowPublic: allowPublic, NoProjectFilter: !sel.any, Projects: sel.ids, NullProject: sel.null,
		DeniedProjects: vis.entities}
}

func (s *Service) getUniqueMetricVariants(ctx context.Context, req *model.Request) (any, error) {
	r := newReader(req.Data)
	project := r.str("project")
	include := r.boolean("include_subprojects", true)
	modelMetrics := r.boolean("model_metrics", false)
	ids := r.strings("ids")
	if r.err != nil {
		return nil, r.err
	}
	vis, err := s.visibility(ctx, req.Identity)
	if err != nil {
		return nil, err
	}
	scope, err := s.singleProjectScope(ctx, req.Identity.CompanyID, project, include, vis)
	if err != nil {
		return nil, err
	}
	kind := domain.KindTask
	if modelMetrics {
		kind = domain.KindModel
	}
	metrics, err := s.repo.MetricVariants(ctx, kind, scope, ids)
	if err != nil {
		return nil, err
	}
	if metrics == nil {
		metrics = []map[string]any{}
	}
	return map[string]any{"metrics": metrics}, nil
}

func pageArgs(r *reader) (page, size int) {
	page = r.integer("page", 0)
	size = r.integer("page_size", 500)
	if page < 0 {
		page = 0
	}
	if size < 1 {
		size = 1
	}
	return page, size
}

func (s *Service) getHyperParameters(ctx context.Context, req *model.Request) (any, error) {
	r := newReader(req.Data)
	project := r.str("project")
	include := r.boolean("include_subprojects", true)
	page, size := pageArgs(r)
	if r.err != nil {
		return nil, r.err
	}
	vis, err := s.visibility(ctx, req.Identity)
	if err != nil {
		return nil, err
	}
	scope, err := s.singleProjectScope(ctx, req.Identity.CompanyID, project, include, vis)
	if err != nil {
		return nil, err
	}
	total, pairs, err := s.repo.HyperparamKeys(ctx, scope, int64(page*size), int64(size))
	if err != nil {
		return nil, err
	}
	params := make([]map[string]any, 0, len(pairs))
	for _, p := range pairs {
		params = append(params, map[string]any{"section": unescapeKey(p.Section), "name": unescapeKey(p.Name)})
	}
	return map[string]any{"total": total, "remaining": remaining(total, len(params), page, size), "parameters": params}, nil
}

func remaining(total int64, got, page, size int) int64 {
	if left := total - int64(got+page*size); left > 0 {
		return left
	}
	return 0
}

func (s *Service) getModelMetadataKeys(ctx context.Context, req *model.Request) (any, error) {
	r := newReader(req.Data)
	project := r.str("project")
	include := r.boolean("include_subprojects", true)
	page, size := pageArgs(r)
	if r.err != nil {
		return nil, r.err
	}
	vis, err := s.visibility(ctx, req.Identity)
	if err != nil {
		return nil, err
	}
	scope, err := s.singleProjectScope(ctx, req.Identity.CompanyID, project, include, vis)
	if err != nil {
		return nil, err
	}
	total, keys, err := s.repo.ModelMetadataKeys(ctx, scope, int64(page*size), int64(size))
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, unescapeKey(k))
	}
	return map[string]any{"total": total, "remaining": remaining(total, len(out), page, size), "keys": out}, nil
}

type cachedValues struct {
	LastUpdate float64 `json:"last_update"`
	Total      int64   `json:"total"`
	Values     []any   `json:"values"`
}

func pyBool(b bool) string {
	if b {
		return "True"
	}
	return "False"
}

// distinctValues returns cached or freshly computed distinct values of an entity key.
func (s *Service) distinctValues(ctx context.Context, kind domain.Kind, scope domain.Scope, keyPath, cacheKey, pattern string,
	page, size int, allowedDelta time.Duration) (int64, []any, error) {
	last, found, err := s.repo.LastUpdate(ctx, kind, scope, keyPath)
	if err != nil {
		return 0, nil, err
	}
	if !found {
		return 0, []any{}, nil
	}
	if last.IsZero() {
		last = s.now()
	}
	// The cache key has no caller in it, so a filtered result must not be shared.
	cacheable := len(scope.DeniedProjects) == 0
	if raw, ok, err := s.kv.Get(ctx, cacheKey); cacheable && err == nil && ok {
		var c cachedValues
		if json.Unmarshal([]byte(raw), &c) == nil {
			cachedAt := time.Unix(0, int64(c.LastUpdate*1e9))
			if last.Sub(cachedAt) <= allowedDelta {
				return c.Total, c.Values, nil
			}
		}
	}
	total, values, err := s.repo.DistinctValues(ctx, kind, scope, keyPath, pattern, int64(page*size), int64(size))
	if err != nil {
		return 0, nil, mapRegexErr(err)
	}
	if values == nil {
		values = []any{}
	}
	if cacheable {
		raw, _ := json.Marshal(cachedValues{LastUpdate: float64(last.UnixNano()) / 1e9, Total: total, Values: values})
		_ = s.kv.SetEx(ctx, cacheKey, string(raw), valuesCacheTTL)
	}
	return total, values, nil
}

func (s *Service) getHyperparamValues(ctx context.Context, req *model.Request) (any, error) {
	company := req.Identity.CompanyID
	r := newReader(req.Data)
	r.requireModel("section")
	r.requireModel("name")
	section, name, pattern := r.str("section"), r.str("name"), r.str("pattern")
	allowPublic := r.boolean("allow_public", true)
	page, size := pageArgs(r)
	sel, err := s.readProjects(ctx, r)
	if err != nil {
		return nil, err
	}
	if r.err != nil {
		return nil, r.err
	}
	vis, err := s.visibility(ctx, req.Identity)
	if err != nil {
		return nil, err
	}
	es, aerr := escapeKey(section)
	if aerr != nil {
		return nil, aerr
	}
	en, aerr := escapeKey(name)
	if aerr != nil {
		return nil, aerr
	}
	patternKey := "None"
	if pattern != "" {
		patternKey = pattern
	}
	projects, _ := asStringList(req.Data["projects"])
	key := strings.Join([]string{"hyperparam_values", company, strings.Join(projects, "_"), section, name,
		pyBool(allowPublic), patternKey, fmt.Sprint(page), fmt.Sprint(size)}, "_")
	total, values, err := s.distinctValues(ctx, domain.KindTask, s.listScope(company, allowPublic, sel, vis),
		"hyperparams."+es+"."+en, key, pattern, page, size, 60*time.Second)
	if err != nil {
		return nil, err
	}
	return map[string]any{"total": total, "values": values}, nil
}

func (s *Service) getModelMetadataValues(ctx context.Context, req *model.Request) (any, error) {
	company := req.Identity.CompanyID
	r := newReader(req.Data)
	r.requireModel("key")
	k := r.str("key")
	allowPublic := r.boolean("allow_public", true)
	page, size := pageArgs(r)
	sel, err := s.readProjects(ctx, r)
	if err != nil {
		return nil, err
	}
	if r.err != nil {
		return nil, r.err
	}
	vis, err := s.visibility(ctx, req.Identity)
	if err != nil {
		return nil, err
	}
	ek, aerr := escapeKey(k)
	if aerr != nil {
		return nil, aerr
	}
	projects, _ := asStringList(req.Data["projects"])
	key := fmt.Sprintf("modelmetadata_values_%s_%s_%s_%s_%d_%d", company, strings.Join(projects, "_"), k, pyBool(allowPublic), page, size)
	total, values, err := s.distinctValues(ctx, domain.KindModel, s.listScope(company, allowPublic, sel, vis),
		"metadata."+ek, key, "", page, size, 0)
	if err != nil {
		return nil, err
	}
	return map[string]any{"total": total, "values": values}, nil
}

// tagsKey builds the key of the cached tags (_TagsCache._get_tags_cache_key).
func tagsKey(company, field, project, entity string, filter map[string][]string) string {
	var parts []string
	parts = append(parts, field, company)
	if project != "" {
		parts = append(parts, project)
	}
	parts = append(parts, entity)
	if len(filter) > 0 {
		names := make([]string, 0, len(filter))
		for n := range filter {
			names = append(names, n)
		}
		sort.Strings(names)
		parts = append(parts, "filter")
		for _, n := range names {
			parts = append(parts, n)
			parts = append(parts, filter[n]...)
		}
	}
	return strings.Join(parts, "_")
}

// resetCachedTags drops the cached task and model tags of the projects.
func (s *Service) resetCachedTags(ctx context.Context, company string, projects []string) {
	for _, entity := range []string{"Task", "Model"} {
		for _, field := range []string{"tags", "system_tags"} {
			for _, p := range append(uniqueStrings(projects), "") {
				_ = s.kv.DeleteByPattern(ctx, tagsKey(company, field, p, entity, nil)+"*")
			}
		}
	}
}

func filterCond(filter map[string][]string) (domain.Cond, *apiError) {
	var conds []domain.Cond
	names := make([]string, 0, len(filter))
	for n := range filter {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if len(filter[n]) == 0 {
			continue
		}
		c, err := listFieldCond(n, toAny(filter[n]))
		if err != nil {
			return nil, err
		}
		if c != nil {
			conds = append(conds, c)
		}
	}
	return domain.AndOf(conds...), nil
}

func tagsFilter(r *reader) map[string][]string {
	f := r.dict("filter")
	out := map[string][]string{}
	for _, field := range []string{"tags", "system_tags"} {
		fr := newReader(f)
		if vals := fr.strings(field); len(vals) > 0 {
			out[field] = vals
		}
		if fr.err != nil && r.err == nil {
			r.err = fr.err
		}
	}
	return out
}

func (s *Service) getProjectTags(ctx context.Context, req *model.Request) (any, error) {
	company := req.Identity.CompanyID
	r := newReader(req.Data)
	includeSystem := r.boolean("include_system", false)
	projects := r.strings("projects")
	filter := tagsFilter(r)
	if r.err != nil {
		return nil, r.err
	}
	fc, aerr := filterCond(filter)
	if aerr != nil {
		return nil, aerr
	}
	vis, err := s.visibility(ctx, req.Identity)
	if err != nil {
		return nil, err
	}
	cond := domain.AndOf(eqCond("company", company), fc, vis.projectCond())
	if len(projects) > 0 {
		ids, err := s.idsWithChildren(ctx, projects)
		if err != nil {
			return nil, err
		}
		cond = domain.AndOf(cond, inCond("id", ids))
	}
	out := map[string]any{"tags": []string{}, "system_tags": []string{}}
	fields := []string{"tags"}
	if includeSystem {
		fields = append(fields, "system_tags")
	}
	for _, f := range fields {
		vals, err := s.repo.Distinct(ctx, domain.KindProject, cond, f)
		if err != nil {
			return nil, err
		}
		list := anyStrings(vals)
		sort.Strings(list)
		out[f] = list
	}
	return out, nil
}

func (s *Service) entityTags(kind domain.Kind, entity string) func(context.Context, *model.Request) (any, error) {
	return func(ctx context.Context, req *model.Request) (any, error) {
		company := req.Identity.CompanyID
		r := newReader(req.Data)
		includeSystem := r.boolean("include_system", false)
		projects := r.strings("projects")
		filter := tagsFilter(r)
		if r.err != nil {
			return nil, r.err
		}
		fields := []string{"tags"}
		if includeSystem {
			fields = append(fields, "system_tags")
		}
		vis, err := s.visibility(ctx, req.Identity)
		if err != nil {
			return nil, err
		}
		targets := projects
		if len(targets) == 0 {
			targets = []string{""}
		}
		acc := map[string]map[string]bool{}
		for _, f := range fields {
			acc[f] = map[string]bool{}
		}
		for _, p := range targets {
			for _, f := range fields {
				tags, err := s.cachedEntityTags(ctx, kind, entity, company, f, p, filter, vis)
				if err != nil {
					return nil, err
				}
				for _, t := range tags {
					acc[f][t] = true
				}
			}
		}
		out := map[string]any{}
		for _, f := range fields {
			list := make([]string, 0, len(acc[f]))
			for t := range acc[f] {
				list = append(list, t)
			}
			sort.Strings(list)
			out[f] = list
		}
		return out, nil
	}
}

func (s *Service) cachedEntityTags(ctx context.Context, kind domain.Kind, entity, company, field, project string, filter map[string][]string, vis visibility) ([]string, error) {
	key := tagsKey(company, field, project, entity, filter)
	// The cache key has no caller in it, so a filtered result must not be shared.
	cacheable := len(vis.entities) == 0
	if cached, err := s.kv.ListGet(ctx, key); cacheable && err == nil && len(cached) > 0 {
		return cached[1:], nil
	}
	fc, aerr := filterCond(filter)
	if aerr != nil {
		return nil, aerr
	}
	cond := domain.AndOf(eqCond("company", company), fc, vis.entityCond())
	if project != "" {
		ids, err := s.idsWithChildren(ctx, []string{project})
		if err != nil {
			return nil, err
		}
		cond = domain.AndOf(cond, inCond("project", ids))
	}
	vals, err := s.repo.Distinct(ctx, kind, cond, field)
	if err != nil {
		return nil, err
	}
	tags := anyStrings(vals)
	if cacheable {
		_ = s.kv.ListSet(ctx, key, append([]string{dummyTag}, tags...), tagsCacheTTL)
	}
	return tags, nil
}
