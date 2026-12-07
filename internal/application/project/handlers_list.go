package project

import (
	"context"
	"maps"

	"github.com/clearml/clearml-server/internal/application/project/domain"
	"github.com/clearml/clearml-server/internal/model"
)

func truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != ""
	case []any:
		return len(t) > 0
	case map[string]any:
		return len(t) > 0
	}
	if n, ok := toInt(v); ok {
		return n != 0
	}
	return true
}

// adjustSearchParameters ports _adjust_search_parameters.
func adjustSearchParameters(data map[string]any, shallow bool) {
	delete(data, "path")
	if !shallow {
		if v, ok := data["parent"]; ok {
			data["path"] = v
			delete(data, "parent")
		}
		return
	}
	if _, ok := data["parent"]; !ok {
		data["parent"] = []any{nil}
	}
}

func hiddenCond(searchHidden bool, ids any) domain.Cond {
	if searchHidden || truthy(ids) {
		return nil
	}
	return domain.Field{Name: "system_tags", Op: domain.OpNe, Value: hiddenTag}
}

func emptyIfNil(docs []domain.Doc) []domain.Doc {
	if docs == nil {
		return []domain.Doc{}
	}
	return docs
}

func (s *Service) getAll(ctx context.Context, req *model.Request) (any, error) {
	data := copyMap(req.Data)
	if err := conformTagFields(req, data, false); err != nil {
		return nil, err
	}
	adjustSearchParameters(data, truthy(data["shallow_search"]))
	vis, err := s.visibility(ctx, req.Identity)
	if err != nil {
		return nil, err
	}
	ret := map[string]any{}
	docs, err := s.getMany(ctx, manyOpts{
		company: req.Identity.CompanyID, params: data, allowPublic: true, ret: ret,
		extra: hiddenCond(truthy(data["search_hidden"]), data["id"]), hidden: vis.projectCond(),
	})
	if err != nil {
		return nil, err
	}
	for _, d := range docs {
		conformOutputTags(req, d)
	}
	out := map[string]any{"projects": emptyIfNil(docs)}
	maps.Copy(out, ret)
	return jsonSafe(out), nil
}

type getAllExRequest struct {
	includeStats       bool
	includeStatsFilter map[string]any
	statsWithChildren  bool
	activeUsers        []string
	checkOwnContents   bool
	shallowSearch      bool
	searchHidden       bool
	allowPublic        bool
	childrenType       string
	childrenTags       []string
	childrenTagsFilter map[string]any
}

func parseGetAllEx(data map[string]any) (*getAllExRequest, *apiError) {
	r := newReader(data)
	q := &getAllExRequest{
		includeStats:       r.boolean("include_stats", false),
		includeStatsFilter: r.dict("include_stats_filter"),
		statsWithChildren:  r.boolean("stats_with_children", true),
		activeUsers:        r.strings("active_users"),
		checkOwnContents:   r.boolean("check_own_contents", false),
		shallowSearch:      r.boolean("shallow_search", false),
		searchHidden:       r.boolean("search_hidden", false),
		allowPublic:        r.boolean("allow_public", true),
		childrenType:       r.enum("children_type", []string{"pipeline", "report"}, ""),
		childrenTags:       r.strings("children_tags"),
		childrenTagsFilter: r.dict("children_tags_filter"),
	}
	r.enum("stats_for_state", []string{"active", "archived", "hidden"}, "active")
	r.boolean("non_public", false)
	return q, r.err
}

func (s *Service) getAllEx(ctx context.Context, req *model.Request) (any, error) {
	company := req.Identity.CompanyID
	data := copyMap(req.Data)
	q, aerr := parseGetAllEx(data)
	if aerr != nil {
		return nil, aerr
	}
	if err := conformTagFields(req, data, false); err != nil {
		return nil, err
	}
	allowPublic := q.allowPublic
	if v, ok := data["allow_public"]; ok {
		allowPublic = truthy(v)
	} else if v, ok := data["non_public"]; ok {
		allowPublic = !truthy(v)
	}
	var requested []string
	switch t := data["id"].(type) {
	case string:
		requested = []string{t}
	case []any:
		requested, _ = asStringList(t)
	}
	adjustSearchParameters(data, q.shallowSearch)
	vis, err := s.visibility(ctx, req.Identity)
	if err != nil {
		return nil, err
	}

	var selected []string
	if len(q.activeUsers) > 0 || q.childrenType != "" {
		ids, sel, err := s.projectsWithSelectedChildren(ctx, company, q.activeUsers, requested, allowPublic,
			q.childrenType, q.childrenTags, q.childrenTagsFilter, vis)
		if err != nil {
			return nil, err
		}
		if len(ids) == 0 {
			return map[string]any{"projects": []any{}}, nil
		}
		selected = sel
		data["id"] = toAny(ids)
	}

	removeSystemTags := false
	if q.searchHidden {
		if fields, ok := asStringList(data["only_fields"]); ok && !contains(fields, "system_tags") {
			data["only_fields"] = toAny(append(fields, "system_tags"))
			removeSystemTags = true
		}
	}
	ret := map[string]any{}
	projects, err := s.getManyWithJoin(ctx, manyOpts{
		company: company, params: data, allowPublic: allowPublic, ret: ret,
		extra: hiddenCond(q.searchHidden, requestedAny(requested)), hidden: vis.projectCond(),
	})
	if err != nil {
		return nil, err
	}
	out := map[string]any{"projects": emptyIfNil(projects)}
	maps.Copy(out, ret)
	if len(projects) == 0 {
		return jsonSafe(out), nil
	}
	if q.searchHidden {
		for _, p := range projects {
			tags, _ := asStringList(p["system_tags"])
			if removeSystemTags {
				delete(p, "system_tags")
			}
			if contains(tags, hiddenTag) {
				p["hidden"] = true
			}
		}
	}
	for _, p := range projects {
		conformOutputTags(req, p)
	}
	ids := uniqueStrings(idsOf(projects))

	filter, statsHidden := statsFilter(q.includeStatsFilter, q.childrenType, q.childrenTags, q.childrenTagsFilter, q.searchHidden)
	if q.checkOwnContents {
		contents, err := s.calcOwnContents(ctx, company, ids, filter, q.activeUsers, vis)
		if err != nil {
			return nil, err
		}
		for _, p := range projects {
			maps.Copy(p, contents[str(p, "id")])
		}
	}
	if q.includeStats {
		stats, children, err := s.projectStats(ctx, company, ids, q.statsWithChildren, statsHidden, filter, q.activeUsers, selected, vis)
		if err != nil {
			return nil, err
		}
		for _, p := range projects {
			p["stats"] = stats[str(p, "id")]
			p["sub_projects"] = children[str(p, "id")]
		}
	}
	return jsonSafe(out), nil
}

func requestedAny(ids []string) any {
	if len(ids) == 0 {
		return nil
	}
	return toAny(ids)
}
