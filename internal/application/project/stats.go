package project

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/project/domain"
)

const (
	pipelineTag         = "pipeline"
	reportsTag          = "reports"
	datasetTag          = "dataset"
	datasetsProjectName = ".datasets"
	pipelinesProject    = ".pipelines"
	archivedTag         = "archived"
	hiddenTag           = "hidden"
)

var taskStatuses = []string{
	"created", "queued", "in_progress", "stopped", "publishing", "published", "closed", "failed", "completed", "unknown",
}

// matchConditions ports ProjectBLL.get_match_conditions into a raw Mongo match document.
func matchConditions(company string, projectIDs []string, filter map[string]any, users []string, projectField string) (map[string]any, *apiError) {
	conds := map[string]any{
		"company":    map[string]any{"$in": []any{"", company}},
		projectField: map[string]any{"$in": toAny(projectIDs)},
	}
	if len(users) > 0 {
		conds["user"] = map[string]any{"$in": toAny(users)}
	}
	if len(filter) == 0 {
		return conds, nil
	}
	var orConds []any
	for _, field := range sortedKeys(filter) {
		ff := filter[field]
		var db map[string]map[string]any
		var order []string
		switch t := ff.(type) {
		case []any:
			if len(t) == 0 {
				return nil, nonEmptyErr(field)
			}
			for _, item := range t {
				if _, ok := item.(string); !ok {
					return nil, errValidation("Only string values are allowed in the list filter: " + field)
				}
			}
			b, err := parseBucket(field, t, true)
			if err != nil {
				return nil, err
			}
			acts := map[string]any{}
			for _, a := range b.order {
				acts[a] = uniq(b.actions[a])
			}
			db = map[string]map[string]any{b.globalOp: acts}
			order = []string{b.globalOp}
		case map[string]any:
			if len(t) == 0 {
				return nil, nonEmptyErr(field)
			}
			lf, err := parseListFilter(field, t)
			if err != nil {
				return nil, err
			}
			db, order = lf.db, lf.order
		default:
			return nil, nonEmptyErr(field)
		}
		for _, op := range order {
			fc := map[string]any{}
			for _, action := range sortedKeys(db[op]) {
				var value any = db[op][action]
				parts := strings.Split(action, "__")
				for i := len(parts) - 1; i >= 0; i-- {
					value = map[string]any{"$" + parts[i]: value}
				}
				for k, v := range value.(map[string]any) {
					fc[k] = v
				}
			}
			if op == opOr && len(fc) > 1 {
				var ors []any
				for _, mod := range sortedKeys(fc) {
					ors = append(ors, map[string]any{field: map[string]any{mod: fc[mod]}})
				}
				orConds = append(orConds, map[string]any{"$or": ors})
			} else {
				conds[field] = fc
			}
		}
	}
	if len(orConds) == 1 {
		for k, v := range orConds[0].(map[string]any) {
			conds[k] = v
		}
	} else if len(orConds) > 1 {
		conds["$and"] = orConds
	}
	return conds, nil
}

func nonEmptyErr(field string) *apiError {
	return errValidation("Non empty list or dictionary expected for the field: " + field)
}

func addStateToFilter(f map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range f {
		if k != "system_tags" {
			out[k] = v
		}
	}
	var tags []any
	items, _ := asAnySlice(f["system_tags"])
	for _, t := range items {
		if t != archivedTag && t != "-"+archivedTag {
			tags = append(tags, t)
		}
	}
	out["system_tags"] = append(tags, "-"+archivedTag)
	return out
}

type childrenInfo = map[string][]map[string]any

// projectChildren returns the children per project and the set of all child ids.
func (s *Service) projectChildren(ctx context.Context, ids []string, searchHidden bool, allowed []string) (map[string][]domain.Doc, []string, error) {
	children, err := s.subProjects(ctx, ids, searchHidden, allowed, "id", "name")
	if err != nil {
		return nil, nil, err
	}
	var all []string
	for _, docs := range children {
		all = append(all, idsOf(docs)...)
	}
	return children, uniqueStrings(all), nil
}

func childrenOutput(ids []string, children map[string][]domain.Doc) map[string]any {
	out := map[string]any{}
	for _, id := range ids {
		list := []map[string]any{}
		for _, c := range children[id] {
			list = append(list, map[string]any{"id": str(c, "id"), "name": str(c, "name")})
		}
		sort.SliceStable(list, func(i, j int) bool { return list[i]["name"].(string) < list[j]["name"].(string) })
		out[id] = list
	}
	return out
}

func relevant(pid string, children map[string][]domain.Doc) map[string]bool {
	set := map[string]bool{pid: true}
	for _, c := range children[pid] {
		set[str(c, "id")] = true
	}
	return set
}

// projectStats ports ProjectBLL.get_project_stats.
func (s *Service) projectStats(ctx context.Context, company string, ids []string, withChildren, searchHidden bool,
	filter map[string]any, users, selected []string) (map[string]any, map[string]any, error) {
	if len(ids) == 0 {
		return map[string]any{}, map[string]any{}, nil
	}
	children := map[string][]domain.Doc{}
	all := append([]string(nil), ids...)
	if withChildren {
		var childIDs []string
		var err error
		if children, childIDs, err = s.projectChildren(ctx, ids, searchHidden, selected); err != nil {
			return nil, nil, err
		}
		all = uniqueStrings(append(all, childIDs...))
	}
	match, aerr := matchConditions(company, all, addStateToFilter(filter), users, "project")
	if aerr != nil {
		return nil, nil, aerr
	}
	runtime, err := s.repo.TaskStatsByProject(ctx, match, s.now().Add(-24*time.Hour))
	if err != nil {
		return nil, nil, err
	}
	stats := map[string]any{}
	for _, pid := range ids {
		agg := domain.StatusStats{StatusCount: map[string]int64{}}
		rel := relevant(pid, children)
		for id, r := range runtime {
			if !rel[id] {
				continue
			}
			for k, v := range r.StatusCount {
				agg.StatusCount[k] += v
			}
			agg.TotalRuntime += r.TotalRuntime
			agg.RecentlyDone += r.RecentlyDone
			if r.HasMaxTaskStarted && (!agg.HasMaxTaskStarted || r.MaxTaskStarted.After(agg.MaxTaskStarted)) {
				agg.MaxTaskStarted, agg.HasMaxTaskStarted = r.MaxTaskStarted, true
			}
		}
		counts := map[string]any{}
		var total int64
		for _, st := range taskStatuses {
			counts[st] = agg.StatusCount[st]
			total += agg.StatusCount[st]
		}
		var last any
		if agg.HasMaxTaskStarted {
			last = agg.MaxTaskStarted
		}
		stats[pid] = map[string]any{"active": map[string]any{
			"status_count": counts, "total_tasks": total, "total_runtime": agg.TotalRuntime,
			"completed_tasks_24h": agg.RecentlyDone, "last_task_run": last,
		}}
	}
	return stats, childrenOutput(ids, children), nil
}

func withDatasetTag(filter map[string]any) map[string]any {
	out := copyMap(filter)
	tags, _ := asAnySlice(out["system_tags"])
	for _, t := range tags {
		if t == datasetTag {
			return out
		}
	}
	out["system_tags"] = append(append([]any(nil), tags...), datasetTag)
	return out
}

// projectDatasetStats ports ProjectBLL.get_project_dataset_stats.
func (s *Service) projectDatasetStats(ctx context.Context, company string, ids []string, withChildren bool,
	filter map[string]any, users, selected []string) (map[string]any, map[string]any, error) {
	if len(ids) == 0 {
		return map[string]any{}, map[string]any{}, nil
	}
	children := map[string][]domain.Doc{}
	all := append([]string(nil), ids...)
	if withChildren {
		var childIDs []string
		var err error
		if children, childIDs, err = s.projectChildren(ctx, ids, true, selected); err != nil {
			return nil, nil, err
		}
		all = uniqueStrings(append(all, childIDs...))
	}
	match, aerr := matchConditions(company, all, withDatasetTag(filter), users, "parent")
	if aerr != nil {
		return nil, nil, aerr
	}
	perProject, err := s.repo.ChildProjectStats(ctx, match, "parent")
	if err != nil {
		return nil, nil, err
	}
	stats := map[string]any{}
	for _, pid := range ids {
		rel := relevant(pid, children)
		var count int64
		var tags []string
		for id, cs := range perProject {
			if rel[id] {
				count += cs.Count
				tags = append(tags, cs.Tags...)
			}
		}
		stats[pid] = map[string]any{"datasets": map[string]any{"count": count, "tags": toAny(sortedUnique(tags))}}
	}
	return stats, childrenOutput(ids, children), nil
}

func (s *Service) datasetRuntimeStats(ctx context.Context, company string, ids, users []string) (map[string]any, error) {
	if len(ids) == 0 {
		return map[string]any{}, nil
	}
	filter := map[string]any{"system_tags": []any{"-" + archivedTag}}
	match, aerr := matchConditions(company, ids, filter, users, "project")
	if aerr != nil {
		return nil, aerr
	}
	res, err := s.repo.DatasetRuntimeByProject(ctx, match)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for id, r := range res {
		out[id] = map[string]any{"file_count": r.FileCount, "total_size": r.TotalSize}
	}
	return out, nil
}

func (s *Service) calcOwnDatasets(ctx context.Context, company string, ids []string, filter map[string]any, users []string) (map[string]map[string]any, error) {
	out := map[string]map[string]any{}
	if len(ids) == 0 {
		return out, nil
	}
	match, aerr := matchConditions(company, ids, withDatasetTag(filter), users, "parent")
	if aerr != nil {
		return nil, aerr
	}
	counts, err := s.repo.CountByField(ctx, domain.KindProject, match, "parent")
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		out[id] = map[string]any{"own_datasets": counts[id]}
	}
	return out, nil
}

func (s *Service) calcOwnContents(ctx context.Context, company string, ids []string, filter map[string]any, users []string) (map[string]map[string]any, error) {
	out := map[string]map[string]any{}
	if len(ids) == 0 {
		return out, nil
	}
	tags, _ := asAnySlice(filter["system_tags"])
	has := false
	for _, t := range tags {
		if t == archivedTag || t == "-"+archivedTag {
			has = true
		}
	}
	f := copyMap(filter)
	if !has {
		f["system_tags"] = append([]any{"-" + archivedTag}, tags...)
	}
	match, aerr := matchConditions(company, ids, f, users, "project")
	if aerr != nil {
		return nil, aerr
	}
	tasks, err := s.repo.CountByField(ctx, domain.KindTask, match, "project")
	if err != nil {
		return nil, err
	}
	models, err := s.repo.CountByField(ctx, domain.KindModel, match, "project")
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		out[id] = map[string]any{"own_tasks": tasks[id], "own_models": models[id]}
	}
	return out, nil
}

// childrenCond builds the tags condition used to select child entities.
func childrenTagsCond(filter map[string]any, tags []string) (domain.Cond, *apiError) {
	if len(filter) > 0 {
		return listFilterCond("tags", filter)
	}
	if len(tags) > 0 {
		return listFieldCond("tags", toAny(tags))
	}
	return nil, nil
}

// projectsWithSelectedChildren ports ProjectBLL.get_projects_with_selected_children.
func (s *Service) projectsWithSelectedChildren(ctx context.Context, company string, users, projectIDs []string, allowPublic bool,
	childrenType string, tags []string, tagsFilter map[string]any) ([]string, []string, error) {
	if len(users) == 0 && childrenType == "" {
		return nil, nil, errValidation("Either active users or children_condition should be specified")
	}
	query := companyCond(company, allowPublic)
	if len(users) > 0 {
		query = domain.AndOf(query, inCond("user", users))
	}
	tagCond, aerr := childrenTagsCond(tagsFilter, tags)
	if aerr != nil {
		return nil, nil, aerr
	}
	childQuery := domain.AndOf(query, tagCond)

	var projectQuery domain.Cond
	type target struct {
		kind  domain.Kind
		cond  domain.Cond
		field string
	}
	var targets []target
	switch childrenType {
	case "dataset":
		targets = []target{{domain.KindProject, domain.AndOf(childQuery, inCond("system_tags", []string{datasetTag}),
			domain.Field{Name: "basename", Op: domain.OpNe, Value: datasetsProjectName}), "id"}}
	case "pipeline":
		targets = []target{{domain.KindProject, domain.AndOf(childQuery, inCond("system_tags", []string{pipelineTag}),
			domain.Field{Name: "basename", Op: domain.OpNe, Value: pipelinesProject}), "id"}}
	case "report":
		targets = []target{{domain.KindTask, domain.AndOf(childQuery, inCond("system_tags", []string{reportsTag})), "project"}}
	default:
		projectQuery = query
		targets = []target{{domain.KindTask, query, "project"}, {domain.KindModel, query, "project"}}
	}
	if len(projectIDs) > 0 {
		withChildren, err := s.idsWithChildren(ctx, projectIDs)
		if err != nil {
			return nil, nil, err
		}
		if projectQuery != nil {
			projectQuery = domain.AndOf(projectQuery, inCond("id", withChildren))
		}
		for i := range targets {
			if targets[i].kind == domain.KindProject {
				targets[i].cond = domain.AndOf(targets[i].cond, inCond("parent", withChildren))
			} else {
				targets[i].cond = domain.AndOf(targets[i].cond, inCond("project", withChildren))
			}
		}
	}
	var found []string
	if projectQuery != nil {
		vals, err := s.repo.Distinct(ctx, domain.KindProject, projectQuery, "id")
		if err != nil {
			return nil, nil, err
		}
		found = append(found, anyStrings(vals)...)
	}
	for _, t := range targets {
		vals, err := s.repo.Distinct(ctx, t.kind, t.cond, t.field)
		if err != nil {
			return nil, nil, err
		}
		found = append(found, anyStrings(vals)...)
	}
	found = uniqueStrings(found)
	if len(found) == 0 {
		return []string{}, []string{}, nil
	}
	selected, err := s.idsWithParents(ctx, found)
	if err != nil {
		return nil, nil, err
	}
	if len(projectIDs) == 0 {
		return selected, selected, nil
	}
	var filtered []string
	for _, id := range selected {
		if contains(projectIDs, id) {
			filtered = append(filtered, id)
		}
	}
	return filtered, selected, nil
}

func anyStrings(vals []any) []string {
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		if s, ok := v.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

// statsFilter ports _get_project_stats_filter.
func statsFilter(includeFilter map[string]any, childrenType string, childrenTags []string, childrenTagsFilter map[string]any, searchHidden bool) (map[string]any, bool) {
	if len(includeFilter) > 0 || childrenType == "" {
		return includeFilter, searchHidden
	}
	filter := map[string]any{}
	if len(childrenTagsFilter) > 0 {
		filter["tags"] = childrenTagsFilter
	} else if len(childrenTags) > 0 {
		filter["tags"] = toAny(childrenTags)
	}
	switch childrenType {
	case "pipeline":
		filter["system_tags"] = []any{pipelineTag}
		filter["type"] = []any{"controller"}
		return filter, true
	case "report":
		filter["system_tags"] = []any{reportsTag}
		filter["type"] = []any{"report"}
		return filter, true
	}
	return filter, searchHidden
}

var _ = fmt.Sprint
