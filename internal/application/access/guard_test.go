package access

import (
	"context"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/model"
)

type levelPolicy struct {
	Disabled
	levels map[string]Level
}

func (levelPolicy) Enabled() bool { return true }
func (p levelPolicy) Level(_ context.Context, _ *model.Identity, project string) (Level, error) {
	if l, ok := p.levels[project]; ok {
		return l, nil
	}
	return Manage, nil
}

type mapResolver struct {
	projects map[string]string // "kind/id" -> project
	calls    int
}

func (r *mapResolver) ProjectName(_ context.Context, _, id string) (string, error) {
	return r.projects["name/"+id], nil
}

func (r *mapResolver) Projects(_ context.Context, _, kind string, ids []string) (map[string]string, error) {
	r.calls++
	out := map[string]string{}
	for _, id := range ids {
		if p, ok := r.projects[kind+"/"+id]; ok {
			out[id] = p
		}
	}
	return out, nil
}

type countReshaper struct{ companies []string }

func (c *countReshaper) Invalidate(company string) { c.companies = append(c.companies, company) }

func newGuard() (*Guard, *mapResolver, *countReshaper) {
	res := &mapResolver{projects: map[string]string{
		"task/t-none": "p-none", "task/t-view": "p-view", "task/t-edit": "p-edit", "task/t-free": "",
		"model/m-none": "p-none", "model/m-view": "p-view",
		"parent_name/secret/new": "p-view", "parent_name/free/new": "", "project_name/secret": "p-view",
		"parent_name/secret/renamed": "p-view", "name/p-sub": "secret/sub",
	}}
	re := &countReshaper{}
	g := &Guard{
		Policy:   levelPolicy{levels: map[string]Level{"p-none": None, "p-view": View, "p-edit": Edit}},
		Resolver: res, Reshaper: re, TTL: time.Minute,
	}
	return g, res, re
}

func userReq(data map[string]any) *model.Request {
	return &model.Request{Data: data, BatchedData: []map[string]any{data}, Identity: &model.Identity{UserID: "u", CompanyID: "c", Role: "user"}}
}

func enter(g *Guard, name string, data map[string]any) (*model.Response, *model.Request, func(*model.Response) *model.Response) {
	req := userReq(data)
	resp, fin := g.Enter(context.Background(), Annotate(model.Endpoint{Name: name}), req)
	return resp, req, fin
}

func TestGuardReadAndWriteVerdicts(t *testing.T) {
	g, _, _ := newGuard()
	cases := []struct {
		name string
		ep   string
		data map[string]any
		code int
		sub  int
	}{
		{"read none is not found", "tasks.get_by_id", map[string]any{"task": "t-none"}, 400, 101},
		{"read view passes", "tasks.get_by_id", map[string]any{"task": "t-view"}, 0, 0},
		{"write none is not found", "tasks.stop", map[string]any{"task": "t-none"}, 400, 101},
		{"write view is forbidden", "tasks.stop", map[string]any{"task": "t-view"}, 403, 21},
		{"write edit passes", "tasks.stop", map[string]any{"task": "t-edit"}, 0, 0},
		{"unknown task passes", "tasks.stop", map[string]any{"task": "t-missing"}, 0, 0},
		{"task without project passes", "tasks.stop", map[string]any{"task": "t-free"}, 0, 0},
		{"model read none", "models.get_by_id", map[string]any{"model": "m-none"}, 400, 201},
		{"project manage needs manage", "projects.delete", map[string]any{"project": "p-edit"}, 403, 21},
		{"project hidden", "projects.get_by_id", map[string]any{"project": "p-none"}, 400, 401},
		{"create in view project", "tasks.create", map[string]any{"project": "p-view"}, 403, 21},
		{"create in root passes", "tasks.create", map[string]any{"name": "x"}, 0, 0},
		{"event of a model", "events.get_task_log", map[string]any{"task": "m-none", "model_events": true}, 400, 201},
		{"event of a task", "events.get_task_log", map[string]any{"task": "t-view"}, 0, 0},
		{"nested path", "events.plots", map[string]any{"metrics": []any{map[string]any{"task": "t-none"}}}, 400, 101},
		{"create under a view project", "projects.create", map[string]any{"name": "secret/new"}, 403, 21},
		{"create under a free project", "projects.create", map[string]any{"name": "free/new"}, 0, 0},
		{"create at the root", "projects.create", map[string]any{"name": "top"}, 0, 0},
		{"move to a named view project", "tasks.move", map[string]any{"ids": []any{"t-edit"}, "project_name": "secret"}, 403, 21},
		{"rename keeps the parent", "projects.update", map[string]any{"project": "p-sub", "name": "secret/renamed"}, 0, 0},
		{"clone target project", "tasks.clone", map[string]any{"task": "t-view", "new_task_project": "p-view"}, 403, 21},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resp, _, _ := enter(g, c.ep, c.data)
			if c.code == 0 {
				if resp != nil {
					t.Fatalf("got %d/%d %s", resp.Code, resp.Subcode, resp.Message)
				}
				return
			}
			if resp == nil || resp.Code != c.code || resp.Subcode != c.sub {
				t.Fatalf("got %+v, want %d/%d", resp, c.code, c.sub)
			}
		})
	}
}

func TestGuardBatchOfEvents(t *testing.T) {
	g, _, _ := newGuard()
	req := userReq(nil)
	req.BatchedData = []map[string]any{{"task": "t-edit"}, {"task": "m-view", "model_event": true}}
	if resp, _ := g.Enter(context.Background(), Annotate(model.Endpoint{Name: "events.add_batch"}), req); resp == nil || resp.Subcode != 21 {
		t.Fatalf("model view event must be forbidden, got %+v", resp)
	}
	req.BatchedData = []map[string]any{{"task": "t-edit"}}
	if resp, _ := g.Enter(context.Background(), Annotate(model.Endpoint{Name: "events.add_batch"}), req); resp != nil {
		t.Fatalf("edit events must pass, got %+v", resp)
	}
}

func TestGuardManyReportsFailures(t *testing.T) {
	g, _, _ := newGuard()
	resp, req, fin := enter(g, "tasks.delete_many", map[string]any{"ids": []any{"t-edit", "t-view", "t-none"}})
	if resp != nil || fin == nil {
		t.Fatalf("partial failure must reach the handler: %+v", resp)
	}
	if ids := req.Data["ids"].([]any); len(ids) != 1 || ids[0] != "t-edit" {
		t.Fatalf("handler ids = %v", ids)
	}
	out := fin(model.OK(map[string]any{"succeeded": []any{map[string]any{"id": "t-edit"}}, "failed": []map[string]any{}}))
	failed := out.Data.(map[string]any)["failed"].([]any)
	if len(failed) != 2 {
		t.Fatalf("failed = %v", failed)
	}
	first := failed[0].(map[string]any)
	if first["id"] != "t-view" || first["error"].(map[string]any)["codes"].([]int)[0] != 403 {
		t.Fatalf("first failure = %v", first)
	}
	second := failed[1].(map[string]any)["error"].(map[string]any)["codes"].([]int)
	if second[0] != 400 || second[1] != 101 {
		t.Fatalf("second failure codes = %v", second)
	}
}

func TestGuardManyAllDeniedSkipsTheHandler(t *testing.T) {
	g, _, _ := newGuard()
	resp, _, _ := enter(g, "tasks.stop_many", map[string]any{"ids": []any{"t-view"}})
	if resp == nil || resp.Code != 200 {
		t.Fatalf("resp = %+v", resp)
	}
	body := resp.Data.(map[string]any)
	if len(body["failed"].([]any)) != 1 || len(body["succeeded"].([]any)) != 0 {
		t.Fatalf("body = %v", body)
	}
}

func TestGuardFilterDropsDeniedIDs(t *testing.T) {
	g, _, _ := newGuard()
	resp, req, _ := enter(g, "tasks.get_configurations", map[string]any{"tasks": []any{"t-none", "t-view"}})
	if resp != nil {
		t.Fatalf("resp = %+v", resp)
	}
	if ids := req.Data["tasks"].([]any); len(ids) != 1 || ids[0] != "t-view" {
		t.Fatalf("ids = %v", ids)
	}
	resp, _, _ = enter(g, "tasks.get_configurations", map[string]any{"tasks": []any{"t-none"}})
	if resp == nil || resp.Subcode != 101 {
		t.Fatalf("all hidden must be not found, got %+v", resp)
	}
}

func TestGuardLetsAgentsReportAsUsers(t *testing.T) {
	g, _, _ := newGuard()
	for _, name := range []string{"workers.register", "workers.unregister", "workers.status_report"} {
		if resp, _, _ := enter(g, name, map[string]any{"worker": "w1"}); resp != nil {
			t.Fatalf("%s must pass for a user, got %+v", name, resp)
		}
	}
}

func TestGuardAdminOnlyScope(t *testing.T) {
	g, _, _ := newGuard()
	if resp, _, _ := enter(g, "queues.create", map[string]any{"name": "q"}); resp == nil || resp.Code != 403 || resp.Subcode != 20 {
		t.Fatalf("user must be refused, got %+v", resp)
	}
	req := userReq(map[string]any{"name": "q"})
	req.Identity.Role = "admin"
	if resp, _ := g.Enter(context.Background(), Annotate(model.Endpoint{Name: "queues.create"}), req); resp != nil {
		t.Fatalf("admin must pass, got %+v", resp)
	}
}

func TestGuardAdminBypassesGrants(t *testing.T) {
	g, res, _ := newGuard()
	req := userReq(map[string]any{"task": "t-none"})
	req.Identity.Role = "admin"
	if resp, _ := g.Enter(context.Background(), Annotate(model.Endpoint{Name: "tasks.stop"}), req); resp != nil || res.calls != 0 {
		t.Fatalf("admin was checked: %+v calls=%d", resp, res.calls)
	}
}

func TestGuardReshapingInvalidatesTheCompany(t *testing.T) {
	g, _, re := newGuard()
	_, _, fin := enter(g, "projects.create", map[string]any{"name": "n"})
	if fin == nil {
		t.Fatal("missing finish hook")
	}
	fin(model.Error(400, 1, "x", nil))
	if len(re.companies) != 0 {
		t.Fatal("a failed call must not invalidate")
	}
	fin(model.OK(map[string]any{}))
	if len(re.companies) != 1 || re.companies[0] != "c" {
		t.Fatalf("invalidated %v", re.companies)
	}
}

func TestGuardCachesAndForgetsProjects(t *testing.T) {
	g, res, _ := newGuard()
	enter(g, "tasks.get_by_id", map[string]any{"task": "t-view"})
	enter(g, "tasks.get_by_id", map[string]any{"task": "t-view"})
	if res.calls != 1 {
		t.Fatalf("resolver calls = %d, want 1", res.calls)
	}
	// A write that succeeds drops the entry because the task may have moved.
	_, _, fin := enter(g, "tasks.edit", map[string]any{"task": "t-edit"})
	fin(model.OK(map[string]any{}))
	enter(g, "tasks.get_by_id", map[string]any{"task": "t-edit"})
	if res.calls != 3 {
		t.Fatalf("resolver calls = %d, want 3", res.calls)
	}
}

func TestGuardCacheExpires(t *testing.T) {
	g, res, _ := newGuard()
	now := time.Unix(1000, 0)
	g.Now = func() time.Time { return now }
	enter(g, "tasks.get_by_id", map[string]any{"task": "t-view"})
	now = now.Add(2 * time.Minute)
	enter(g, "tasks.get_by_id", map[string]any{"task": "t-view"})
	if res.calls != 2 {
		t.Fatalf("resolver calls = %d, want 2", res.calls)
	}
}
