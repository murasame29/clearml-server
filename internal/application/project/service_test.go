package project

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/project/domain"
	"github.com/clearml/clearml-server/internal/model"
)

func TestRegisterWithoutDatabases(t *testing.T) {
	reg := &captureRegistry{}
	if err := Register(reg, model.Dependencies{}); err != nil {
		t.Fatal(err)
	}
	if len(reg.byName) != 21 {
		t.Fatalf("registered %d endpoints", len(reg.byName))
	}
	resp := reg.byName["projects.get_all"].Handler(t.Context(), &model.Request{Identity: &model.Identity{CompanyID: "c1"}})
	if resp.Code != 500 {
		t.Fatalf("handler without repository returned %d", resp.Code)
	}
	if NewRegistration().Register == nil {
		t.Fatal("registration has no Register func")
	}
}

func TestCreateBuildsHierarchy(t *testing.T) {
	e := newEnv(t)
	id := e.create("a/b/c")
	c := e.project(id)
	if c["basename"] != "c" || c["name"] != "a/b/c" {
		t.Fatalf("unexpected project %v", c)
	}
	b, a := e.byName("a/b"), e.byName("a")
	if a == nil || b == nil {
		t.Fatal("parents were not created")
	}
	if !reflect.DeepEqual(strs(c, "path"), []string{str(a, "id"), str(b, "id")}) || c["parent"] != b["id"] {
		t.Fatalf("bad path %v parent %v", c["path"], c["parent"])
	}
	if len(strs(a, "path")) != 0 || a["parent"] != nil {
		t.Fatalf("top level project has a parent: %v", a)
	}
}

func TestCreateErrors(t *testing.T) {
	e := newEnv(t)
	e.fail("projects.create", map[string]any{}, 400, 11)
	e.fail("projects.create", map[string]any{"name": "///"}, 400, 407)
	e.fail("projects.create", map[string]any{"name": "x", "tags": []any{"__$not"}}, 400, 16)
	e.fail("projects.create", map[string]any{"name": "x", "tags": "a"}, 400, 16)
	e.create("dup")
	resp := e.fail("projects.create", map[string]any{"name": " dup "}, 400, 801)
	if resp.Message != "Project with the same name already exists: name=dup, company=c1" {
		t.Fatalf("message %q", resp.Message)
	}
	deep := "1/2/3/4/5/6/7/8/9/10/11"
	e.fail("projects.create", map[string]any{"name": deep}, 400, 409)
}

func TestCreateRefusesPublicNameClash(t *testing.T) {
	e := newEnv(t)
	e.addEntity(domain.KindProject, domain.Doc{"id": "pub", "company": "", "name": "shared"})
	e.fail("projects.create", map[string]any{"name": "shared"}, 400, 414)
}

func TestGetByID(t *testing.T) {
	e := newEnv(t)
	id := e.create("proj")
	got := e.ok("projects.get_by_id", map[string]any{"project": id})["project"].(domain.Doc)
	if got["id"] != id || got["featured"] != 9999 || got["created"] != "2024-01-02T03:04:05+00:00" {
		t.Fatalf("unexpected project %v", got)
	}
	e.fail("projects.get_by_id", map[string]any{"project": "nope"}, 400, 401)
	e.fail("projects.get_by_id", map[string]any{}, 400, 12)
}

func TestOldClientTagsAreMerged(t *testing.T) {
	e := newEnv(t)
	id := e.create("proj")
	e.project(id)["system_tags"] = []any{"archived"}
	e.project(id)["tags"] = []any{"z", "a"}
	resp := e.call("projects.get_by_id", model.Version{Major: 2, Minor: 1}, map[string]any{"project": id})
	got := resp.Data.(map[string]any)["project"].(domain.Doc)
	if !reflect.DeepEqual(got["tags"], []any{"a", "archived", "z"}) {
		t.Fatalf("tags %v", got["tags"])
	}
}

func TestUpdateRenamesChildren(t *testing.T) {
	e := newEnv(t)
	e.create("a/b/c")
	a := str(e.byName("a"), "id")
	out := e.ok("projects.update", map[string]any{"project": a, "name": "x", "description": "d", "tags": []any{"t2", "t1"}})
	if out["updated"] != int64(1) {
		t.Fatalf("updated %v", out["updated"])
	}
	if e.byName("x") == nil || e.byName("x/b") == nil || e.byName("x/b/c") == nil || e.byName("a/b") != nil {
		t.Fatal("rename did not propagate")
	}
	if got := e.byName("x"); got["basename"] != "x" || got["description"] != "d" ||
		!reflect.DeepEqual(got["tags"], []any{"t1", "t2"}) {
		t.Fatalf("bad project %v", got)
	}
	e.fail("projects.update", map[string]any{"project": a, "name": "p/x"}, 400, 408)
	e.fail("projects.update", map[string]any{"project": "nope", "name": "q"}, 400, 401)
}

func TestUpdateNullUnsetsField(t *testing.T) {
	e := newEnv(t)
	id := e.create("proj")
	e.ok("projects.update", map[string]any{"project": id, "description": "x"})
	e.ok("projects.update", map[string]any{"project": id, "description": nil})
	if _, ok := e.project(id)["description"]; ok {
		t.Fatal("description was not unset")
	}
}

func TestUpdatePublicProjectForbidden(t *testing.T) {
	e := newEnv(t)
	e.addEntity(domain.KindProject, domain.Doc{"id": "pub", "company": "", "name": "shared"})
	e.fail("projects.update", map[string]any{"project": "pub", "description": "x"}, 403, 21)
}

func TestMove(t *testing.T) {
	e := newEnv(t)
	e.create("a/b")
	target := e.create("t")
	b := str(e.byName("a/b"), "id")
	out := e.ok("projects.move", map[string]any{"project": b, "new_location": "t"})
	if out["moved"] != int64(1) {
		t.Fatalf("moved %v", out["moved"])
	}
	moved := e.project(b)
	if moved["name"] != "t/b" || moved["parent"] != target {
		t.Fatalf("bad move %v", moved)
	}
	e.fail("projects.move", map[string]any{"project": b, "new_location": "t"}, 400, 410)
	e.fail("projects.move", map[string]any{"project": target, "new_location": "t/b"}, 400, 411)
}

func TestMoveToTopLevelAndCreatesLocation(t *testing.T) {
	e := newEnv(t)
	e.create("a/b/c")
	b := str(e.byName("a/b"), "id")
	e.ok("projects.move", map[string]any{"project": b, "new_location": ""})
	if e.byName("b/c") == nil || e.byName("b") == nil {
		t.Fatal("subtree was not moved to the top level")
	}
	e.ok("projects.move", map[string]any{"project": b, "new_location": "new/place"})
	if e.byName("new/place/b/c") == nil || e.byName("new/place") == nil {
		t.Fatal("target location was not created")
	}
}

func TestMergeMovesEntitiesAndChildren(t *testing.T) {
	e := newEnv(t)
	src := e.create("src")
	e.create("src/child")
	dst := e.create("dst")
	e.addEntity(domain.KindTask, domain.Doc{"id": "t1", "company": "c1", "project": src})
	e.addEntity(domain.KindTask, domain.Doc{"id": "t2", "company": "c1", "project": src, "system_tags": []any{"archived"}})
	e.addEntity(domain.KindModel, domain.Doc{"id": "m1", "company": "c1", "project": src})

	out := e.ok("projects.merge", map[string]any{"project": src, "destination_project": dst})
	if out["moved_entities"] != int64(2) || out["moved_projects"] != int64(1) {
		t.Fatalf("unexpected result %v", out)
	}
	if e.project(src) != nil || e.byName("dst/child") == nil {
		t.Fatal("merge did not remove the source or move its child")
	}
	if e.repo.docs[domain.KindTask][0]["project"] != dst || e.repo.docs[domain.KindTask][1]["project"] != src {
		t.Fatal("only non-archived tasks must move")
	}
	e.fail("projects.merge", map[string]any{"project": dst, "destination_project": dst}, 400, 410)
}

func TestMergeIntoChildAndToNothing(t *testing.T) {
	e := newEnv(t)
	p := e.create("p")
	child := e.create("p/c")
	e.fail("projects.merge", map[string]any{"project": p, "destination_project": child}, 400, 412)
	e.addEntity(domain.KindTask, domain.Doc{"id": "t1", "company": "c1", "project": p})
	out := e.ok("projects.merge", map[string]any{"project": p})
	if out["moved_entities"] != int64(1) || out["moved_projects"] != int64(1) {
		t.Fatalf("unexpected result %v", out)
	}
	if _, ok := e.repo.docs[domain.KindTask][0]["project"]; ok {
		t.Fatal("project must be unset when no destination is given")
	}
	if e.byName("c") == nil {
		t.Fatal("child must become top level")
	}
}

func TestMakePublicAndPrivate(t *testing.T) {
	e := newEnv(t)
	id := e.create("p")
	if out := e.ok("projects.make_public", map[string]any{"ids": []any{id}}); out["updated"] != int64(1) {
		t.Fatalf("updated %v", out)
	}
	if p := e.project(id); p["company"] != "" || p["company_origin"] != "c1" {
		t.Fatalf("bad public project %v", p)
	}
	e.ok("projects.make_private", map[string]any{"ids": []any{id}})
	if p := e.project(id); p["company"] != "c1" || p["company_origin"] != nil {
		t.Fatalf("bad private project %v", p)
	}
	resp := e.fail("projects.make_public", map[string]any{"ids": []any{id, "x"}}, 400, 401)
	if resp.Message != "invalid project id: ids=(x)" {
		t.Fatalf("message %q", resp.Message)
	}
	e.fail("projects.make_public", map[string]any{"ids": []any{}}, 400, 12)
}

func TestValidateDeleteAndDelete(t *testing.T) {
	e := newEnv(t)
	p := e.create("p")
	e.create("p/c")
	c := str(e.byName("p/c"), "id")
	e.addEntity(domain.KindTask, domain.Doc{"id": "t1", "company": "c1", "project": c})
	e.addEntity(domain.KindTask, domain.Doc{"id": "t2", "company": "c1", "project": p, "system_tags": []any{"archived"}})
	e.addEntity(domain.KindTask, domain.Doc{"id": "r1", "company": "c1", "project": p, "system_tags": []any{"reports"}})
	e.addEntity(domain.KindModel, domain.Doc{"id": "m1", "company": "c1", "project": p})

	v := e.ok("projects.validate_delete", map[string]any{"project": p})
	want := map[string]any{"tasks": int64(2), "non_archived_tasks": int64(1), "models": int64(1), "non_archived_models": int64(1),
		"reports": int64(1), "non_archived_reports": int64(1), "pipelines": 0, "datasets": 0}
	if !reflect.DeepEqual(v, want) {
		t.Fatalf("validate_delete %v", v)
	}

	e.fail("projects.delete", map[string]any{"project": p}, 400, 402)
	out := e.ok("projects.delete", map[string]any{"project": p, "force": true})
	if out["deleted"] != int64(2) || out["disassociated_tasks"] != int64(3) || out["urls"] != nil {
		t.Fatalf("delete result %v", out)
	}
	if _, ok := e.repo.docs[domain.KindTask][0]["project"]; ok {
		t.Fatal("task was not disassociated")
	}
	if len(e.repo.docs[domain.KindProject]) != 0 {
		t.Fatal("projects were not deleted")
	}
}

func TestDeleteBlockedByModelsAndPipelines(t *testing.T) {
	e := newEnv(t)
	p := e.create("p")
	e.addEntity(domain.KindModel, domain.Doc{"id": "m1", "company": "c1", "project": p})
	e.fail("projects.delete", map[string]any{"project": p}, 400, 405)

	pipe := e.create("pipes")
	e.project(pipe)["system_tags"] = []any{"pipeline"}
	e.addEntity(domain.KindTask, domain.Doc{"id": "c1", "company": "c1", "project": pipe, "type": "controller"})
	e.fail("projects.delete", map[string]any{"project": pipe}, 400, 413)

	ds := e.create("ds")
	e.project(ds)["system_tags"] = []any{"dataset"}
	e.addEntity(domain.KindTask, domain.Doc{"id": "d1", "company": "c1", "project": ds})
	e.fail("projects.delete", map[string]any{"project": ds}, 400, 406)
	e.fail("projects.delete", map[string]any{"project": "nope"}, 400, 401)
}

func TestDeleteContents(t *testing.T) {
	e := newEnv(t)
	cleaner := &fakeCleaner{}
	e.svc.cleaner = cleaner
	p := e.create("p")
	other := e.create("other")
	e.addEntity(domain.KindTask, domain.Doc{"id": "t1", "company": "c1", "project": p, "execution": map[string]any{
		"artifacts": map[string]any{"a": map[string]any{"mode": "output", "uri": "s3://x/a"}, "b": map[string]any{"mode": "input", "uri": "s3://x/b"}}}})
	e.addEntity(domain.KindTask, domain.Doc{"id": "t2", "company": "c1", "project": other, "parent": "t1"})
	e.addEntity(domain.KindModel, domain.Doc{"id": "m1", "company": "c1", "project": p, "uri": "s3://x/m", "task": "t9"})
	out := e.ok("projects.delete", map[string]any{"project": p, "force": true, "delete_contents": true})
	if out["deleted_tasks"] != int64(1) || out["deleted_models"] != int64(1) {
		t.Fatalf("delete result %v", out)
	}
	urls := out["urls"].(map[string]any)
	if !reflect.DeepEqual(urls["artifact_urls"], []string{"s3://x/a"}) || !reflect.DeepEqual(urls["model_urls"], []string{"s3://x/m"}) {
		t.Fatalf("urls %v", urls)
	}
	if _, ok := e.repo.docs[domain.KindTask][0]["parent"]; ok {
		t.Fatal("parent of the task from another project must be unset")
	}
	if len(e.repo.detached) != 1 || e.repo.detached[0].ModelIDs[0] != "m1" || len(cleaner.deleted) != 2 {
		t.Fatalf("detached %v events %v", e.repo.detached, cleaner.deleted)
	}
}

func TestGetAllFiltersAndPaging(t *testing.T) {
	e := newEnv(t)
	for _, n := range []string{"alpha", "beta", "gamma", "top/sub"} {
		e.create(n)
	}
	e.byName("alpha")["tags"] = []any{"x"}
	e.byName("beta")["tags"] = []any{"x", "y"}

	names := func(m map[string]any) []string {
		var out []string
		for _, p := range projectsOf(m) {
			out = append(out, str(p, "name"))
		}
		return out
	}
	got := names(e.ok("projects.get_all", map[string]any{"order_by": []any{"name"}, "shallow_search": true}))
	if !reflect.DeepEqual(got, []string{"alpha", "beta", "gamma", "top"}) {
		t.Fatalf("shallow %v", got)
	}
	got = names(e.ok("projects.get_all", map[string]any{"order_by": []any{"name"}}))
	if len(got) != 5 {
		t.Fatalf("deep %v", got)
	}
	got = names(e.ok("projects.get_all", map[string]any{"order_by": []any{"name"}, "tags": []any{"x", "y"}}))
	if !reflect.DeepEqual(got, []string{"alpha", "beta"}) {
		t.Fatalf("tags %v", got)
	}
	got = names(e.ok("projects.get_all", map[string]any{"tags": []any{"__$all", "x", "y"}}))
	if !reflect.DeepEqual(got, []string{"beta"}) {
		t.Fatalf("all tags %v", got)
	}
	got = names(e.ok("projects.get_all", map[string]any{"tags": []any{"-x"}, "shallow_search": true, "order_by": []any{"name"}}))
	if !reflect.DeepEqual(got, []string{"gamma", "top"}) {
		t.Fatalf("exclude %v", got)
	}
	got = names(e.ok("projects.get_all", map[string]any{"name": "^b", "shallow_search": true}))
	if !reflect.DeepEqual(got, []string{"beta"}) {
		t.Fatalf("name %v", got)
	}
	got = names(e.ok("projects.get_all", map[string]any{"order_by": []any{"-name"}, "shallow_search": true, "page": 1, "page_size": 2}))
	if !reflect.DeepEqual(got, []string{"beta", "alpha"}) {
		t.Fatalf("page %v", got)
	}
	got = names(e.ok("projects.get_all", map[string]any{"parent": []any{str(e.byName("top"), "id")}, "shallow_search": true}))
	if !reflect.DeepEqual(got, []string{"top/sub"}) {
		t.Fatalf("parent %v", got)
	}
	e.fail("projects.get_all", map[string]any{"page": -1}, 400, 12)
	e.fail("projects.get_all", map[string]any{"order_by": []any{"@text_score"}}, 400, 16)
}

func TestGetAllHidesHiddenProjectsAndProjection(t *testing.T) {
	e := newEnv(t)
	e.create("visible")
	hid := e.create("secret")
	e.project(hid)["system_tags"] = []any{"hidden"}

	m := e.ok("projects.get_all_ex", map[string]any{"only_fields": []any{"name"}})
	projects := projectsOf(m)
	if len(projects) != 1 || !reflect.DeepEqual(projects[0], domain.Doc{"id": projects[0]["id"], "name": "visible"}) {
		t.Fatalf("projects %v", projects)
	}
	m = e.ok("projects.get_all_ex", map[string]any{"search_hidden": true, "only_fields": []any{"name"}, "order_by": []any{"name"}})
	projects = projectsOf(m)
	if len(projects) != 2 || projects[0]["hidden"] != true || projects[0]["system_tags"] != nil {
		t.Fatalf("projects %v", projects)
	}
	m = e.ok("projects.get_all_ex", map[string]any{"id": []any{hid}})
	if len(projectsOf(m)) != 1 {
		t.Fatal("explicit ids must include hidden projects")
	}
	e.fail("projects.get_all_ex", map[string]any{"only_fields": []any{"bogus"}}, 400, 14)
}

func TestGetAllExJoinsReferences(t *testing.T) {
	e := newEnv(t)
	child := e.create("p/c")
	e.addEntity(domain.KindUser, domain.Doc{"id": "u1", "company": "c1", "name": "Ann", "avatar": "x"})
	m := e.ok("projects.get_all_ex", map[string]any{
		"id": []any{child}, "only_fields": []any{"name", "user.name", "parent.name"},
	})
	p := projectsOf(m)[0]
	if !reflect.DeepEqual(p["user"], map[string]any{"id": "u1", "name": "Ann"}) ||
		!reflect.DeepEqual(p["parent"], map[string]any{"id": str(e.byName("p"), "id"), "name": "p"}) {
		t.Fatalf("join result %v", p)
	}
	m = e.ok("projects.get_all_ex", map[string]any{"id": []any{child}})
	p = projectsOf(m)[0]
	if !reflect.DeepEqual(p["company"], map[string]any{"id": "c1"}) || p["path"] != nil {
		t.Fatalf("expanded references %v", p)
	}
}

func TestGetAllExStats(t *testing.T) {
	e := newEnv(t)
	p := e.create("p")
	c := e.create("p/c")
	started := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	e.repo.taskStats = map[string]domain.StatusStats{
		p: {StatusCount: map[string]int64{"created": 1}, TotalRuntime: 5},
		c: {StatusCount: map[string]int64{"completed": 2}, TotalRuntime: 7, RecentlyDone: 1, MaxTaskStarted: started, HasMaxTaskStarted: true},
	}
	e.repo.ownCounts = map[string]int64{p: 4}
	m := e.ok("projects.get_all_ex", map[string]any{
		"id": []any{p}, "include_stats": true, "check_own_contents": true, "include_dataset_stats": true,
	})
	proj := projectsOf(m)[0]
	active := proj["stats"].(map[string]any)["active"].(map[string]any)
	if active["total_tasks"] != int64(3) || active["total_runtime"] != int64(12) || active["completed_tasks_24h"] != int64(1) ||
		active["last_task_run"] != "2024-01-01T00:00:00+00:00" {
		t.Fatalf("active stats %v", active)
	}
	if !reflect.DeepEqual(proj["sub_projects"], []any{map[string]any{"id": c, "name": "p/c"}}) {
		t.Fatalf("sub projects %v", proj["sub_projects"])
	}
	if proj["own_tasks"] != int64(4) || proj["own_models"] != int64(4) {
		t.Fatalf("own contents %v", proj)
	}
	if proj["dataset_stats"] != nil {
		t.Fatalf("dataset stats for unknown project must be null: %v", proj["dataset_stats"])
	}
	m = e.ok("projects.get_all_ex", map[string]any{"id": []any{p}, "include_stats": true, "stats_with_children": false})
	active = projectsOf(m)[0]["stats"].(map[string]any)["active"].(map[string]any)
	if active["total_tasks"] != int64(1) {
		t.Fatalf("stats without children %v", active)
	}
}

func TestGetAllExActiveUsersAndChildrenType(t *testing.T) {
	e := newEnv(t)
	p := e.create("p")
	e.create("other")
	e.addEntity(domain.KindTask, domain.Doc{"id": "t1", "company": "c1", "project": p, "user": "u9"})
	m := e.ok("projects.get_all_ex", map[string]any{"active_users": []any{"u9"}})
	if got := projectsOf(m); len(got) != 1 || got[0]["id"] != p {
		t.Fatalf("active users %v", got)
	}
	m = e.ok("projects.get_all_ex", map[string]any{"active_users": []any{"nobody"}})
	if got := m["projects"].([]any); len(got) != 0 {
		t.Fatalf("expected no projects %v", got)
	}
	e.addEntity(domain.KindTask, domain.Doc{"id": "rep", "company": "c1", "project": p, "system_tags": []any{"reports"}})
	m = e.ok("projects.get_all_ex", map[string]any{"children_type": "report"})
	if got := projectsOf(m); len(got) != 1 {
		t.Fatalf("children type %v", got)
	}
	e.fail("projects.get_all_ex", map[string]any{"children_type": "bogus"}, 400, 12)
}

func TestScrollContinuesFromSavedPosition(t *testing.T) {
	e := newEnv(t)
	for _, n := range []string{"a", "b", "c"} {
		e.create(n)
	}
	first := e.ok("projects.get_all_ex", map[string]any{"scroll_id": "s1", "size": 2, "order_by": []any{"name"}, "shallow_search": true})
	id := first["scroll_id"].(string)
	if len(projectsOf(first)) != 2 {
		t.Fatalf("first page %v", first["projects"])
	}
	second := e.ok("projects.get_all_ex", map[string]any{"scroll_id": id, "size": 2, "order_by": []any{"name"}, "shallow_search": true})
	got := projectsOf(second)
	if len(got) != 1 || got[0]["name"] != "c" {
		t.Fatalf("second page %v", got)
	}
	e.fail("projects.get_all_ex", map[string]any{"scroll_id": id}, 400, 12)
}

func TestTagEndpoints(t *testing.T) {
	e := newEnv(t)
	p := e.create("p")
	e.byName("p")["tags"] = []any{"b", "a"}
	e.byName("p")["system_tags"] = []any{"s"}
	e.addEntity(domain.KindTask, domain.Doc{"id": "t1", "company": "c1", "project": p, "tags": []any{"tt", "t0"}, "system_tags": []any{"ts"}})
	e.addEntity(domain.KindModel, domain.Doc{"id": "m1", "company": "c1", "project": p, "tags": []any{"mm"}})

	out := e.ok("projects.get_project_tags", map[string]any{"include_system": true})
	if !reflect.DeepEqual(out["tags"], []string{"a", "b"}) || !reflect.DeepEqual(out["system_tags"], []string{"s"}) {
		t.Fatalf("project tags %v", out)
	}
	out = e.ok("projects.get_task_tags", map[string]any{"include_system": true, "projects": []any{p}})
	if !reflect.DeepEqual(out["tags"], []string{"t0", "tt"}) || !reflect.DeepEqual(out["system_tags"], []string{"ts"}) {
		t.Fatalf("task tags %v", out)
	}
	e.ok("projects.get_task_tags", map[string]any{})
	out = e.ok("projects.get_model_tags", map[string]any{})
	if !reflect.DeepEqual(out, map[string]any{"tags": []string{"mm"}}) {
		t.Fatalf("model tags %v", out)
	}
	e.addEntity(domain.KindTask, domain.Doc{"id": "t2", "company": "c1", "project": p, "tags": []any{"fresh"}})
	out = e.ok("projects.get_task_tags", map[string]any{})
	if !reflect.DeepEqual(out["tags"], []string{"t0", "tt"}) {
		t.Fatalf("cached tags expected, got %v", out)
	}
	e.ok("projects.move", map[string]any{"project": p, "new_location": "x"})
	out = e.ok("projects.get_task_tags", map[string]any{})
	if !reflect.DeepEqual(out["tags"], []string{"fresh", "t0", "tt"}) {
		t.Fatalf("cache must be reset after move, got %v", out)
	}
}

func TestTaskParentsAndUserNames(t *testing.T) {
	e := newEnv(t)
	p := e.create("p")
	e.addEntity(domain.KindTask, domain.Doc{"id": "par2", "company": "c1", "name": "zeta", "project": p})
	e.addEntity(domain.KindTask, domain.Doc{"id": "par1", "company": "c1", "name": "alpha", "project": p})
	e.addEntity(domain.KindTask, domain.Doc{"id": "k1", "company": "c1", "project": p, "parent": "par2", "user": "u1"})
	e.addEntity(domain.KindTask, domain.Doc{"id": "k2", "company": "c1", "project": p, "parent": "par1", "user": "u2"})
	e.addEntity(domain.KindUser, domain.Doc{"id": "u1", "company": "c1", "name": "Ann"})
	e.addEntity(domain.KindUser, domain.Doc{"id": "u2", "company": "c1", "name": "Bob"})

	out := e.ok("projects.get_task_parents", map[string]any{"projects": []any{p}})
	parents := out["parents"].([]map[string]any)
	if len(parents) != 2 || parents[0]["name"] != "alpha" || !reflect.DeepEqual(parents[0]["project"], map[string]any{"id": p, "name": "p"}) {
		t.Fatalf("parents %v", parents)
	}
	out = e.ok("projects.get_task_parents", map[string]any{"task_name": "^z"})
	if len(out["parents"].([]map[string]any)) != 1 {
		t.Fatalf("name filter %v", out)
	}
	users := e.ok("projects.get_user_names", map[string]any{"projects": []any{p}, "entity": "task"})["users"].([]map[string]any)
	if len(users) != 2 {
		t.Fatalf("users %v", users)
	}
	e.fail("projects.get_user_names", map[string]any{"entity": "bogus"}, 400, 12)
}

func TestHyperparamAndMetadataEndpoints(t *testing.T) {
	e := newEnv(t)
	out := e.ok("projects.get_hyper_parameters", map[string]any{"page_size": 10})
	params := out["parameters"].([]map[string]any)
	if out["total"] != int64(2) || out["remaining"] != int64(0) || params[0]["name"] != "lr.x" {
		t.Fatalf("hyper parameters %v", out)
	}
	out = e.ok("projects.get_model_metadata_keys", map[string]any{})
	if !reflect.DeepEqual(out["keys"], []string{"_k"}) {
		t.Fatalf("keys %v", out)
	}
	out = e.ok("projects.get_unique_metric_variants", map[string]any{})
	if len(out["metrics"].([]map[string]any)) != 1 {
		t.Fatalf("metrics %v", out)
	}
}

func TestDistinctValuesAreCached(t *testing.T) {
	e := newEnv(t)
	e.repo.hasLast = true
	e.repo.lastUpdate = time.Now()
	e.repo.values, e.repo.valuesTotal = []any{"1", "2"}, 2
	req := map[string]any{"section": "Args", "name": "lr"}
	for range 2 {
		out := e.ok("projects.get_hyperparam_values", req)
		if out["total"] != int64(2) || len(out["values"].([]any)) != 2 {
			t.Fatalf("values %v", out)
		}
	}
	if e.repo.distinctRuns != 1 {
		t.Fatalf("second call must hit the cache, runs=%d", e.repo.distinctRuns)
	}
	e.repo.hasLast = false
	out := e.ok("projects.get_model_metadata_values", map[string]any{"key": "k"})
	if out["total"] != int64(0) {
		t.Fatalf("no entities must give no values: %v", out)
	}
	e.fail("projects.get_hyperparam_values", map[string]any{"name": "x"}, 400, 12)
	e.fail("projects.get_hyperparam_values", map[string]any{"section": " ", "name": "x"}, 400, 12)
}

func TestEscapeKeyRoundTrip(t *testing.T) {
	for _, k := range []string{"a.b", "$x", "__y", "_z", "50%", "a__b.c"} {
		esc, err := escapeKey(k)
		if err != nil {
			t.Fatal(err)
		}
		if unescapeKey(esc) != k {
			t.Errorf("%q -> %q -> %q", k, esc, unescapeKey(esc))
		}
	}
	if _, err := escapeKey("  "); err == nil {
		t.Fatal("empty key must be rejected")
	}
}

type fakeScheduler struct{ taken func(string) bool }

func (f fakeScheduler) Schedule(_ context.Context, _, _, _ string, urls []string, _ bool) ([]string, error) {
	var out []string
	for _, u := range urls {
		if f.taken(u) {
			out = append(out, u)
		}
	}
	return out, nil
}

func TestDeleteContentsReturnsOnlyUnscheduledURLs(t *testing.T) {
	e := newEnv(t)
	e.svc.scheduler = fakeScheduler{taken: func(u string) bool { return strings.HasPrefix(u, "s3://") }}
	p := e.create("p")
	e.addEntity(domain.KindTask, domain.Doc{"id": "t1", "company": "c1", "project": p, "execution": map[string]any{
		"artifacts": map[string]any{"a": map[string]any{"mode": "output", "uri": "s3://x/a"}, "b": map[string]any{"mode": "output", "uri": "ftp://x/b"}}}})
	e.addEntity(domain.KindModel, domain.Doc{"id": "m1", "company": "c1", "project": p, "uri": "s3://x/m"})
	out := e.ok("projects.delete", map[string]any{"project": p, "force": true, "delete_contents": true})
	urls := out["urls"].(map[string]any)
	if !reflect.DeepEqual(urls["artifact_urls"], []string{"ftp://x/b"}) || !reflect.DeepEqual(urls["model_urls"], []string{}) {
		t.Fatalf("urls %v", urls)
	}
}
