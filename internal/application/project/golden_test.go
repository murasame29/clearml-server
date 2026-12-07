package project

import (
	"context"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/project/domain"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// recRepo records every query the service sends to the repository.
type recRepo struct {
	*fakeRepo
	calls []map[string]any
}

func condJSON(c domain.Cond) any {
	switch t := c.(type) {
	case nil:
		return nil
	case domain.And:
		items := make([]any, len(t))
		for i, child := range t {
			items[i] = condJSON(child)
		}
		return map[string]any{"and": items}
	case domain.Or:
		items := make([]any, len(t))
		for i, child := range t {
			items[i] = condJSON(child)
		}
		return map[string]any{"or": items}
	case domain.Field:
		return map[string]any{"field": t.Name, "op": string(t.Op), "value": t.Value}
	}
	return "?"
}

func (r *recRepo) rec(call string, args map[string]any) {
	args["call"] = call
	r.calls = append(r.calls, args)
}

func (r *recRepo) Find(ctx context.Context, kind domain.Kind, q domain.FindQuery) ([]domain.Doc, error) {
	r.rec("Find", map[string]any{"kind": kind, "cond": condJSON(q.Cond), "sort": q.Sort, "skip": q.Skip, "limit": q.Limit,
		"include": q.Include, "exclude": q.Exclude, "search": q.SearchText})
	return r.fakeRepo.Find(ctx, kind, q)
}

func (r *recRepo) Count(ctx context.Context, kind domain.Kind, cond domain.Cond) (int64, error) {
	r.rec("Count", map[string]any{"kind": kind, "cond": condJSON(cond)})
	return r.fakeRepo.Count(ctx, kind, cond)
}

func (r *recRepo) Distinct(ctx context.Context, kind domain.Kind, cond domain.Cond, field string) ([]any, error) {
	r.rec("Distinct", map[string]any{"kind": kind, "cond": condJSON(cond), "field": field})
	return r.fakeRepo.Distinct(ctx, kind, cond, field)
}

func (r *recRepo) TaskStatsByProject(ctx context.Context, match map[string]any, since time.Time) (map[string]domain.StatusStats, error) {
	r.rec("TaskStatsByProject", map[string]any{"match": match})
	return r.fakeRepo.TaskStatsByProject(ctx, match, since)
}

func (r *recRepo) DatasetRuntimeByProject(ctx context.Context, match map[string]any) (map[string]domain.DatasetRuntime, error) {
	r.rec("DatasetRuntimeByProject", map[string]any{"match": match})
	return r.fakeRepo.DatasetRuntimeByProject(ctx, match)
}

func (r *recRepo) CountByField(ctx context.Context, kind domain.Kind, match map[string]any, field string) (map[string]int64, error) {
	r.rec("CountByField", map[string]any{"kind": kind, "match": match, "field": field})
	return r.fakeRepo.CountByField(ctx, kind, match, field)
}

func (r *recRepo) ChildProjectStats(ctx context.Context, match map[string]any, field string) (map[string]domain.ChildStats, error) {
	r.rec("ChildProjectStats", map[string]any{"match": match, "field": field})
	return r.fakeRepo.ChildProjectStats(ctx, match, field)
}

func (r *recRepo) HyperparamKeys(ctx context.Context, scope domain.Scope, skip, limit int64) (int64, []domain.KeyPair, error) {
	r.rec("HyperparamKeys", map[string]any{"scope": scope, "skip": skip, "limit": limit})
	return r.fakeRepo.HyperparamKeys(ctx, scope, skip, limit)
}

func (r *recRepo) ModelMetadataKeys(ctx context.Context, scope domain.Scope, skip, limit int64) (int64, []string, error) {
	r.rec("ModelMetadataKeys", map[string]any{"scope": scope, "skip": skip, "limit": limit})
	return r.fakeRepo.ModelMetadataKeys(ctx, scope, skip, limit)
}

func (r *recRepo) MetricVariants(ctx context.Context, kind domain.Kind, scope domain.Scope, ids []string) ([]map[string]any, error) {
	r.rec("MetricVariants", map[string]any{"kind": kind, "scope": scope, "ids": ids})
	return r.fakeRepo.MetricVariants(ctx, kind, scope, ids)
}

func (r *recRepo) LastUpdate(ctx context.Context, kind domain.Kind, scope domain.Scope, keyPath string) (time.Time, bool, error) {
	r.rec("LastUpdate", map[string]any{"kind": kind, "scope": scope, "key": keyPath})
	return r.fakeRepo.LastUpdate(ctx, kind, scope, keyPath)
}

func (r *recRepo) DistinctValues(ctx context.Context, kind domain.Kind, scope domain.Scope, keyPath, pattern string, skip, limit int64) (int64, []any, error) {
	r.rec("DistinctValues", map[string]any{"kind": kind, "scope": scope, "key": keyPath, "pattern": pattern, "skip": skip, "limit": limit})
	return r.fakeRepo.DistinctValues(ctx, kind, scope, keyPath, pattern, skip, limit)
}

type goldenCall struct {
	name string
	data map[string]any
}

func goldenCalls() []goldenCall {
	list := func(v ...any) []any { return v }
	return []goldenCall{
		{"projects.get_all", map[string]any{}},
		{"projects.get_all", map[string]any{"name": "a", "page": 0, "page_size": 2, "order_by": []any{"name"}}},
		{"projects.get_all", map[string]any{"id": list("p1"), "search_hidden": true}},
		{"projects.get_all_ex", map[string]any{}},
		{"projects.get_all_ex", map[string]any{"include_stats": true}},
		{"projects.get_all_ex", map[string]any{"include_stats": true, "stats_with_children": false, "include_stats_filter": map[string]any{"tags": list("x")}}},
		{"projects.get_all_ex", map[string]any{"include_stats": true, "include_dataset_stats": true, "check_own_contents": true}},
		{"projects.get_all_ex", map[string]any{"include_stats": true, "active_users": list("u1")}},
		{"projects.get_all_ex", map[string]any{"include_stats": true, "children_type": "dataset", "check_own_contents": true}},
		{"projects.get_all_ex", map[string]any{"include_stats": true, "children_type": "pipeline", "children_tags": list("t")}},
		{"projects.get_all_ex", map[string]any{"children_type": "report", "id": list("p1")}},
		{"projects.get_all_ex", map[string]any{"shallow_search": true, "order_by": []any{"-last_update"}, "search_text": "abc"}},
		{"projects.get_unique_metric_variants", map[string]any{}},
		{"projects.get_unique_metric_variants", map[string]any{"project": "p1", "ids": list("t1")}},
		{"projects.get_unique_metric_variants", map[string]any{"project": "p1", "include_subprojects": false, "model_metrics": true}},
		{"projects.get_hyper_parameters", map[string]any{"project": "p1", "page": 1, "page_size": 10}},
		{"projects.get_model_metadata_keys", map[string]any{}},
		{"projects.get_hyperparam_values", map[string]any{"section": "Args", "name": "lr", "projects": list("p1", nil), "pattern": "1"}},
		{"projects.get_model_metadata_values", map[string]any{"key": "k", "projects": list("p1")}},
		{"projects.get_project_tags", map[string]any{"include_system": true, "projects": list("p1"), "filter": map[string]any{"tags": list("a")}}},
		{"projects.get_task_tags", map[string]any{"include_system": true, "projects": list("p1")}},
		{"projects.get_model_tags", map[string]any{"filter": map[string]any{"tags": list("a")}}},
		{"projects.get_task_parents", map[string]any{"tasks_state": "active", "task_name": "t", "projects": list("p1")}},
		{"projects.get_user_names", map[string]any{"entity": "model", "projects": list("p1")}},
		{"projects.get_user_names", map[string]any{}},
	}
}

func seedGolden(e *env) {
	proj := func(id, name string, path []any, parent any) domain.Doc {
		d := domain.Doc{"id": id, "company": "c1", "name": name, "basename": name, "path": path, "tags": []any{"x"},
			"system_tags": []any{"dataset"}, "user": "u1", "created": repoNow, "last_update": repoNow}
		if parent != nil {
			d["parent"] = parent
		}
		return d
	}
	e.addEntity(domain.KindProject, proj("p1", "a", []any{}, nil))
	e.addEntity(domain.KindProject, proj("p2", "a/b", []any{"p1"}, "p1"))
	e.addEntity(domain.KindTask, domain.Doc{"id": "t1", "company": "c1", "project": "p1", "name": "t", "user": "u1",
		"tags": []any{"a"}, "system_tags": []any{"reports"}, "parent": "t0"})
	e.addEntity(domain.KindTask, domain.Doc{"id": "t0", "company": "c1", "project": "p2", "name": "t", "user": "u1"})
	e.addEntity(domain.KindModel, domain.Doc{"id": "m1", "company": "c1", "project": "p1", "user": "u1", "tags": []any{"a"}})
	e.repo.taskStats = map[string]domain.StatusStats{"p1": {StatusCount: map[string]int64{"created": 1}}}
	e.repo.childStats = map[string]domain.ChildStats{"p1": {Count: 1}}
	e.repo.ownCounts = map[string]int64{"p1": 1}
}

func recordGolden(t *testing.T, configure func(*env)) []map[string]any {
	t.Helper()
	e := newEnv(t)
	rec := &recRepo{fakeRepo: e.repo}
	e.svc.repo = rec
	seedGolden(e)
	if configure != nil {
		configure(e)
	}
	var out []map[string]any
	for _, c := range goldenCalls() {
		rec.calls = nil
		resp := e.call(c.name, latest, c.data)
		if resp.Code != 200 {
			t.Fatalf("%s %v: %d %s", c.name, c.data, resp.Code, resp.Message)
		}
		out = append(out, map[string]any{"endpoint": c.name, "request": c.data, "repository": rec.calls})
	}
	return out
}

func TestGoldenRepositoryCalls(t *testing.T) {
	got, err := json.MarshalIndent(recordGolden(t, nil), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	path := filepath.Join("testdata", "repository_calls.golden.json")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != string(got) {
		t.Fatalf("repository calls differ from %s; run with -update only before changing behavior\n%s", path, got)
	}
}
