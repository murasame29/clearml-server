package modelfamily

import (
	"context"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/clearml/clearml-server/internal/application/registry"
	"github.com/clearml/clearml-server/internal/model"
)

func TestRegisterWithoutDatabase(t *testing.T) {
	reg := registry.New()
	if err := RegisterService(reg, NewService(Stores{}, nil, Options{})); err != nil {
		t.Fatalf("register: %v", err)
	}
	want := []string{
		"models.add_or_update_metadata", "models.archive_many", "models.create", "models.delete", "models.delete_many",
		"models.delete_metadata", "models.edit", "models.get_all", "models.get_all_ex", "models.get_by_id",
		"models.get_by_id_ex", "models.get_by_task_id", "models.get_frameworks", "models.make_private",
		"models.make_public", "models.move", "models.publish_many", "models.set_ready", "models.unarchive_many",
		"models.update", "models.update_for_task", "models.update_tags",
	}
	var got []string
	for _, e := range reg.List() {
		got = append(got, e.Name)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("endpoints = %v, want %v", got, want)
	}
	if _, ok := reg.Resolve("models.make_public", model.Version{Major: 2, Minor: 8}); ok {
		t.Fatal("make_public must require API 2.9")
	}
	if _, ok := reg.Resolve("models.make_public", model.Version{Major: 2, Minor: 9}); !ok {
		t.Fatal("make_public must resolve at API 2.9")
	}
	if _, ok := reg.Resolve("models.delete_metadata", model.Version{Major: 2, Minor: 12}); ok {
		t.Fatal("delete_metadata must require API 2.13")
	}

	ep, _ := reg.Resolve("models.get_all", model.Version{Major: 2, Minor: 20})
	resp := ep.Handler(context.Background(), &model.Request{Identity: &model.Identity{CompanyID: "c1"}})
	if resp.Code != 500 || !strings.Contains(resp.Message, "database is not configured") {
		t.Fatalf("handler without db: %d %q", resp.Code, resp.Message)
	}
	resp = ep.Handler(context.Background(), &model.Request{})
	if resp.Code != 401 {
		t.Fatalf("handler without identity: %d", resp.Code)
	}
}

func TestGetByID(t *testing.T) {
	h := newHarness(t)
	h.addModel("m1", Doc{"tags": []any{"b", "a"}, "metadata": map[string]any{"k%2Ex": map[string]any{"key": "k.x"}}})

	out := h.ok("models.get_by_id", "2.20", map[string]any{"model": "m1", "name": "abc", "order_by": []any{"-name"}})
	got := out["model"].(Doc)
	if got["id"] != "m1" || !reflect.DeepEqual(got["tags"], []any{"a", "b"}) {
		t.Fatalf("model = %v", got)
	}
	if _, ok := got["metadata"].(map[string]any)["k.x"]; !ok {
		t.Fatalf("metadata keys not unescaped: %v", got["metadata"])
	}
	call := h.f.listCalls[0]
	if !call.AllowPublic || !call.FilterOnly || !reflect.DeepEqual(call.IDs, []string{"m1"}) || call.Join {
		t.Fatalf("list params = %+v", call)
	}

	resp := h.fail("models.get_by_id", "2.20", map[string]any{"model": "nope"}, 400, 201)
	if resp.Message != "invalid model id (no such public or company model): id=nope, company=c1" {
		t.Fatalf("message = %q", resp.Message)
	}
	h.fail("models.get_by_id", "2.20", map[string]any{}, 400, 12)

	old := h.ok("models.get_by_id", "2.16", map[string]any{"model": "m1"})["model"].(Doc)
	if md, ok := old["metadata"].([]any); !ok || len(md) != 0 {
		t.Fatalf("old clients get an empty metadata list, got %v", old["metadata"])
	}
}

func TestGetByTaskID(t *testing.T) {
	h := newHarness(t)
	h.addModel("m1", nil)
	h.addTask("t1", Doc{"models": map[string]any{"output": []any{
		map[string]any{"model": "m0"}, map[string]any{"model": "m1"}}}})
	h.addTask("t2", nil)

	out := h.ok("models.get_by_task_id", "2.13", map[string]any{"task": "t1"})
	if out["model"].(Doc)["id"] != "m1" || !h.f.listCalls[0].IncludeHidden {
		t.Fatalf("unexpected result %v / %+v", out, h.f.listCalls[0])
	}
	h.fail("models.get_by_task_id", "2.14", map[string]any{"task": "t1"}, 301, 1)
	h.fail("models.get_by_task_id", "2.13", map[string]any{"task": "missing"}, 400, 101)
	h.fail("models.get_by_task_id", "2.13", map[string]any{"task": "t2"}, 400, 122)
}

func TestGetAllExIncludeStatsAndSubprojects(t *testing.T) {
	h := newHarness(t)
	h.f.listResult = ListResult{Docs: []Doc{{"id": "m1", "tags": []any{"z", "a"}}, {"id": "m2"}}, ScrollID: "sc1"}
	h.f.stats = map[string]Doc{"m1": {"labels_count": int64(3)}}

	out := h.ok("models.get_all_ex", "2.30", map[string]any{
		"include_stats": true, "allow_public": false, "project": []any{"p1"}, "include_subprojects": true,
		"metadata.my%2Ekey.value": []any{"x"}, "order_by": []any{"-metadata.a.value"},
	})
	models := out["models"].([]map[string]any)
	if models[0]["stats"].(Doc)["labels_count"] != int64(3) || models[1]["stats"] != nil {
		t.Fatalf("stats = %v", models)
	}
	if out["scroll_id"] != "sc1" {
		t.Fatalf("scroll_id missing: %v", out)
	}
	if !reflect.DeepEqual(models[0]["tags"], []any{"a", "z"}) {
		t.Fatalf("tags = %v", models[0]["tags"])
	}
	call := h.f.listCalls[0]
	if call.AllowPublic || !call.Join {
		t.Fatalf("list params = %+v", call)
	}
	if !reflect.DeepEqual(call.Params["project"], []any{"p1", "p1-child"}) {
		t.Fatalf("project = %v", call.Params["project"])
	}
	if _, ok := call.Params["include_subprojects"]; ok {
		t.Fatal("include_subprojects must be removed from the query")
	}
	if _, ok := call.Params["metadata.my%2Ekey.value"]; !ok {
		t.Fatalf("metadata path key lost: %v", call.Params)
	}
	if !reflect.DeepEqual(call.Params["order_by"], []any{"-metadata.a.value"}) {
		t.Fatalf("order_by = %v", call.Params["order_by"])
	}
}

func TestGetAllEscapesMetadataProjection(t *testing.T) {
	h := newHarness(t)
	h.f.listResult = ListResult{Docs: []Doc{}}
	h.ok("models.get_all", "2.30", map[string]any{"only_fields": []any{"id", "metadata.a%2Eb.value"}})
	params := h.f.listCalls[0].Params
	if _, ok := params["only_fields"]; ok {
		t.Fatal("only_fields should be moved to projection")
	}
	if !reflect.DeepEqual(params["projection"], []any{"id", "metadata.a%2Eb.value"}) {
		t.Fatalf("projection = %v", params["projection"])
	}
	h.fail("models.get_all", "2.30", map[string]any{"only_fields": []any{"metadata.too.many.parts"}}, 400, 12)
}

func TestGetAllOldClientTagsAreUpgraded(t *testing.T) {
	h := newHarness(t)
	h.f.listResult = ListResult{Docs: []Doc{{"id": "m1", "tags": []any{"x"}, "system_tags": []any{"archived"}}}}
	out := h.ok("models.get_all", "2.2", map[string]any{"tags": []any{"active", "mine"}})
	call := h.f.listCalls[0]
	if !reflect.DeepEqual(call.Params["tags"], []any{"mine"}) || !reflect.DeepEqual(call.Params["system_tags"], []any{"active"}) {
		t.Fatalf("tags not partitioned: %v", call.Params)
	}
	if got := out["models"].([]map[string]any)[0]["tags"]; !reflect.DeepEqual(got, []any{"archived", "x"}) {
		t.Fatalf("old clients get merged tags, got %v", got)
	}
}

func TestGetByIDEx(t *testing.T) {
	h := newHarness(t)
	h.fail("models.get_by_id_ex", "2.20", map[string]any{}, 400, 11)
	h.f.listResult = ListResult{Docs: []Doc{{"id": "m1"}}}
	out := h.ok("models.get_by_id_ex", "2.20", map[string]any{"id": []any{"m1"}})
	if len(out["models"].([]map[string]any)) != 1 || !h.f.listCalls[0].Join || !h.f.listCalls[0].AllowPublic {
		t.Fatalf("unexpected: %v %+v", out, h.f.listCalls[0])
	}
}

func TestGetFrameworks(t *testing.T) {
	h := newHarness(t)
	h.f.frameworks = []string{"PyTorch", "", "Keras"}
	out := h.ok("models.get_frameworks", "2.20", map[string]any{"projects": []any{"p1"}})
	if !reflect.DeepEqual(out["frameworks"], []string{"Keras", "PyTorch"}) {
		t.Fatalf("frameworks = %v", out["frameworks"])
	}
	h.fail("models.get_frameworks", "2.20", map[string]any{"projects": "p1"}, 400, 12)
}

func TestCreate(t *testing.T) {
	h := newHarness(t)
	h.f.projects["p1"] = "c1"
	h.f.tasks["t1"] = Doc{"id": "t1", "company": "c1"}

	out := h.ok("models.create", "2.20", map[string]any{
		"name": "  my model ", "uri": "s3://b/m", "project": "p1", "task": "t1", "framework": "PyTorch",
		"labels": map[string]any{"cat": float64(1)}, "tags": []any{"a"},
		"metadata": map[string]any{"a.b": map[string]any{"key": "a.b", "type": "int", "value": "1"}},
	})
	if out["id"] != "new1" || out["created"] != true {
		t.Fatalf("out = %v", out)
	}
	m := h.f.models["new1"]
	if m["name"] != "my model" || m["company"] != "c1" || m["user"] != "u1" || m["ready"] != true || m["project"] != "p1" {
		t.Fatalf("model = %v", m)
	}
	if m["created"] != fixedNow || m["last_changed_by"] != "u1" {
		t.Fatalf("timestamps = %v", m)
	}
	if _, ok := m["metadata"].(map[string]any)["a%2Eb"]; !ok {
		t.Fatalf("metadata key not escaped: %v", m["metadata"])
	}
	if !reflect.DeepEqual(m["system_tags"], []any{}) || !reflect.DeepEqual(m["design"], map[string]any{}) {
		t.Fatalf("defaults missing: %v", m)
	}
	if len(h.f.tagCalls) != 1 || !reflect.DeepEqual(h.f.tagCalls[0].projects, []string{"p1"}) ||
		!reflect.DeepEqual(h.f.tagCalls[0].fields, []string{"tags", "system_tags"}) {
		t.Fatalf("tag cache calls = %+v", h.f.tagCalls)
	}
}

func TestCreateErrors(t *testing.T) {
	h := newHarness(t)
	h.f.projects["other"] = "c2"
	h.f.tasks["pub"] = Doc{"id": "pub", "company": ""}
	base := func(extra map[string]any) map[string]any {
		m := map[string]any{"name": "valid", "uri": "s3://x"}
		maps.Copy(m, extra)
		return m
	}
	h.fail("models.create", "2.20", map[string]any{"uri": "s3://x"}, 400, 12)
	h.fail("models.create", "2.20", map[string]any{"name": "valid"}, 400, 12)
	resp := h.fail("models.create", "2.20", base(map[string]any{"name": " ab "}), 400, 800)
	if resp.Message != "data validation error: name=String value is too short" {
		t.Fatalf("message = %q", resp.Message)
	}
	h.fail("models.create", "2.20", base(map[string]any{"project": "other"}), 400, 12)
	h.fail("models.create", "2.20", base(map[string]any{"task": "nope"}), 400, 101)
	h.fail("models.create", "2.20", base(map[string]any{"task": "pub"}), 403, 21)
	h.fail("models.create", "2.20", base(map[string]any{"tags": []any{"__$all"}}), 400, 16)
	h.fail("models.create", "2.20", base(map[string]any{"labels": map[string]any{"a": float64(1), "b": float64(1)}}), 400, 800)
	h.fail("models.create", "2.20", base(map[string]any{"metadata": map[string]any{"k": map[string]any{"key": "k"}}}), 400, 12)
	if len(h.f.models) != 0 {
		t.Fatalf("no model must be stored, got %v", h.f.models)
	}
}

func TestCreatePublicUsesEmptyCompany(t *testing.T) {
	h := newHarness(t)
	h.ok("models.create", "2.20", map[string]any{"name": "public one", "uri": "s3://x", "public": true})
	if h.f.models["new1"]["company"] != "" {
		t.Fatalf("company = %v", h.f.models["new1"]["company"])
	}
}

func TestEdit(t *testing.T) {
	h := newHarness(t)
	h.addModel("m1", Doc{"project": "p1", "task": "t1"})
	h.f.projects["p2"] = "c1"
	h.f.tasks["t1"] = Doc{"id": "t1", "company": "c1"}

	out := h.ok("models.edit", "2.20", map[string]any{
		"model": "m1", "uri": "s3://new", "project": "p2", "iteration": float64(7), "labels": map[string]any{"a": float64(1)},
	})
	if out["updated"] != int64(1) {
		t.Fatalf("out = %v", out)
	}
	fields := out["fields"].(map[string]any)
	for _, k := range []string{"uri", "project", "labels", "ui_cache", "last_change", "last_changed_by", "last_update"} {
		if _, ok := fields[k]; !ok {
			t.Fatalf("field %s missing in %v", k, fields)
		}
	}
	if fields["last_change"] != "2024-05-06T07:08:09+00:00" {
		t.Fatalf("last_change = %v", fields["last_change"])
	}
	m := h.f.models["m1"]
	if m["uri"] != "s3://new" || m["project"] != "p2" {
		t.Fatalf("stored = %v", m)
	}
	if len(h.f.taskStats) != 1 || *h.f.taskStats[0].LastIterationMax != 7 || h.f.taskStats[0].TaskID != "t1" {
		t.Fatalf("task stats = %+v", h.f.taskStats)
	}
	if len(h.f.tagCalls) != 1 || !reflect.DeepEqual(h.f.tagCalls[0].projects, []string{"p2", "p1"}) {
		t.Fatalf("project move must reset both projects: %+v", h.f.tagCalls)
	}

	empty := h.ok("models.edit", "2.20", map[string]any{"model": "m1"})
	if !reflect.DeepEqual(empty, map[string]any{"updated": 0}) {
		t.Fatalf("empty edit = %v", empty)
	}
	h.fail("models.edit", "2.20", map[string]any{"model": "zzz"}, 400, 201)
	h.fail("models.edit", "2.20", map[string]any{"model": "m1", "parent": "zzz"}, 400, 16)
	h.fail("models.edit", "2.20", map[string]any{"model": "m1", "labels": map[string]any{"a": "x"}}, 400, 12)
	h.fail("models.edit", "2.20", map[string]any{"model": "m1", "design": "text"}, 400, 16)
}

func TestUpdateOnlyAllowedFields(t *testing.T) {
	h := newHarness(t)
	h.addModel("m1", Doc{"project": "p1"})
	out := h.ok("models.update", "2.20", map[string]any{
		"model": "m1", "name": "renamed", "framework": "ignored", "tags": []any{"t"}, "uri": "s3://u",
	})
	fields := out["fields"].(map[string]any)
	if _, ok := fields["framework"]; ok {
		t.Fatalf("framework is not user settable: %v", fields)
	}
	for _, k := range []string{"name", "tags", "uri", "ui_cache", "last_change", "last_changed_by"} {
		if _, ok := fields[k]; !ok {
			t.Fatalf("%s missing in %v", k, fields)
		}
	}
	m := h.f.models["m1"]
	if m["name"] != "renamed" || m["last_update"] != fixedNow {
		t.Fatalf("stored = %v", m)
	}
	if _, ok := m["framework"]; ok {
		t.Fatalf("framework must not be stored")
	}

	none := h.ok("models.update", "2.20", map[string]any{"model": "m1", "framework": "x"})
	if none["updated"] != int64(0) || len(none["fields"].(map[string]any)) != 0 {
		t.Fatalf("none = %v", none)
	}
	h.fail("models.update", "2.20", map[string]any{"model": "zzz", "name": "abc"}, 400, 201)
}

func TestUpdateForTask(t *testing.T) {
	h := newHarness(t)
	h.addTask("t1", Doc{"project": "p1", "models": map[string]any{"input": []any{map[string]any{"model": "parent1"}}},
		"execution": map[string]any{"framework": "Keras", "model_desc": map[string]any{"a": "b"}}})

	h.fail("models.update_for_task", "2.14", map[string]any{"task": "t1", "uri": "s3://x"}, 301, 1)
	h.fail("models.update_for_task", "2.13", map[string]any{"task": "t1"}, 400, 11)
	h.fail("models.update_for_task", "2.13", map[string]any{"task": "t1", "uri": "s3://x", "override_model_id": "m"}, 400, 11)
	h.fail("models.update_for_task", "2.13", map[string]any{"task": "nope", "uri": "s3://x"}, 400, 101)

	out := h.ok("models.update_for_task", "2.13", map[string]any{"task": "t1", "uri": "s3://x", "iteration": float64(3)})
	if out["created"] != true || out["id"] != "new1" {
		t.Fatalf("out = %v", out)
	}
	m := h.f.models["new1"]
	if m["name"] != "task t1" || m["comment"] != "Created by task `task t1` (t1)" || m["framework"] != "Keras" ||
		m["parent"] != "parent1" || m["project"] != "p1" || m["ready"] != false {
		t.Fatalf("model = %v", m)
	}
	st := h.f.taskStats[0]
	if st.OutputModel["model"] != "new1" || st.OutputModel["name"] != "Output Model" || *st.LastIterationMax != 3 {
		t.Fatalf("stats = %+v", st)
	}

	h.addTask("t2", Doc{"status": "published"})
	resp := h.fail("models.update_for_task", "2.13", map[string]any{"task": "t2", "uri": "s3://x"}, 400, 110)
	if !strings.Contains(resp.Message, "['created', 'in_progress']") {
		t.Fatalf("message = %q", resp.Message)
	}
}

func TestUpdateForTaskExistingAndOverride(t *testing.T) {
	h := newHarness(t)
	h.addModel("m1", Doc{"project": "p1"})
	h.addModel("m2", nil)
	h.addTask("t1", Doc{"models": map[string]any{"output": []any{map[string]any{"model": "m1"}}}})

	out := h.ok("models.update_for_task", "2.13", map[string]any{"task": "t1", "uri": "s3://changed"})
	if out["created"] != false || out["id"] != "m1" || out["updated"] != int64(1) {
		t.Fatalf("out = %v", out)
	}
	if h.f.models["m1"]["uri"] != "s3://changed" || h.f.models["m1"]["name"] != "task t1" {
		t.Fatalf("m1 = %v", h.f.models["m1"])
	}

	h.addTask("t3", nil)
	out = h.ok("models.update_for_task", "2.13", map[string]any{"task": "t3", "override_model_id": "m2"})
	if out["id"] != "m2" || out["created"] != true {
		t.Fatalf("out = %v", out)
	}
	h.fail("models.update_for_task", "2.13", map[string]any{"task": "t3", "override_model_id": "zz"}, 400, 201)
}

func TestSetReadyAndPublishMany(t *testing.T) {
	h := newHarness(t)
	h.addModel("m1", Doc{"task": "t1"})
	h.addModel("m2", Doc{"ready": true})
	h.addModel("m3", nil)
	h.addTask("t1", nil)

	out := h.ok("models.set_ready", "2.20", map[string]any{"model": "m1", "force_publish_task": true})
	if out["updated"] != int64(1) || h.f.models["m1"]["ready"] != true {
		t.Fatalf("out = %v / %v", out, h.f.models["m1"])
	}
	pt := out["published_task"].(map[string]any)
	if pt["id"] != "t1" || !reflect.DeepEqual(h.f.published, []string{"t1:true"}) {
		t.Fatalf("published = %v / %v", pt, h.f.published)
	}
	h.fail("models.set_ready", "2.20", map[string]any{"model": "m2"}, 400, 203)

	h.addModel("m4", Doc{"task": "t1"})
	out = h.ok("models.set_ready", "2.20", map[string]any{"model": "m4", "publish_task": false})
	if _, ok := out["published_task"]; ok || len(h.f.published) != 1 {
		t.Fatalf("task must not be published: %v", out)
	}
	if f, ok := out["fields"].(map[string]any); !ok || len(f) != 0 {
		t.Fatalf("Python always returns an empty fields object, got %v", out["fields"])
	}

	many := h.ok("models.publish_many", "2.20", map[string]any{"ids": []any{"m3", "m2", "none"}})
	succeeded := many["succeeded"].([]any)
	if len(succeeded) != 1 || succeeded[0].(map[string]any)["id"] != "m3" || succeeded[0].(map[string]any)["published_task"] != nil {
		t.Fatalf("succeeded = %v", succeeded)
	}
	failed := many["failed"].([]any)
	if len(failed) != 2 {
		t.Fatalf("failed = %v", failed)
	}
	codes := failed[0].(map[string]any)["error"].(map[string]any)["codes"].([]int)
	if failed[0].(map[string]any)["id"] != "m2" || !reflect.DeepEqual(codes, []int{400, 203}) {
		t.Fatalf("failed[0] = %v", failed[0])
	}
	h.fail("models.publish_many", "2.20", map[string]any{"ids": []any{}}, 400, 12)
}

func TestSetReadyPropagatesTaskPublishError(t *testing.T) {
	h := newHarness(t)
	h.addModel("m1", Doc{"task": "t1"})
	h.addTask("t1", nil)
	h.f.publishErr = InvalidTaskStatus("Invalid status change")
	h.fail("models.set_ready", "2.20", map[string]any{"model": "m1"}, 400, 110)
	if h.f.models["m1"]["ready"] != false {
		t.Fatal("model must stay unpublished when the task publish fails")
	}
}

func TestDelete(t *testing.T) {
	h := newHarness(t)
	h.addModel("m1", Doc{"project": "p1", "task": "t1"})
	h.addTask("t1", Doc{"status": "created"})
	h.f.eventURLs = []string{"s3://events/1"}

	out := h.ok("models.delete", "2.20", map[string]any{"model": "m1"})
	if out["deleted"] != true || out["url"] != "s3://bucket/m1" {
		t.Fatalf("out = %v", out)
	}
	if _, ok := h.f.models["m1"]; ok {
		t.Fatal("model not deleted")
	}
	if !reflect.DeepEqual(h.f.pulled, []string{"t1:m1"}) {
		t.Fatalf("pulled = %v", h.f.pulled)
	}
	if !reflect.DeepEqual(h.f.scheduled, [][]string{{"s3://bucket/m1"}, {"s3://events/1"}}) {
		t.Fatalf("scheduled = %v", h.f.scheduled)
	}
	if !reflect.DeepEqual(h.f.eventsDel, [][]string{{"m1"}}) {
		t.Fatalf("events = %v", h.f.eventsDel)
	}
	if last := h.f.tagCalls[len(h.f.tagCalls)-1]; !reflect.DeepEqual(last.projects, []string{"p1"}) {
		t.Fatalf("tags = %+v", h.f.tagCalls)
	}

	h.addModel("m2", Doc{"uri": "s3://keep"})
	h.ok("models.delete", "2.20", map[string]any{"model": "m2", "delete_external_artifacts": false})
	if len(h.f.scheduled) != 2 {
		t.Fatalf("external artifacts must be kept: %v", h.f.scheduled)
	}
}

func TestDeleteConstraints(t *testing.T) {
	h := newHarness(t)
	h.addModel("m1", Doc{"task": "t1"})
	h.addTask("t1", Doc{"status": "published", "models": map[string]any{"input": []any{map[string]any{"model": "m1"}}}})

	resp := h.fail("models.delete", "2.20", map[string]any{"model": "m1"}, 400, 205)
	if !strings.Contains(resp.Message, "num_tasks=1") {
		t.Fatalf("message = %q", resp.Message)
	}
	h.addTask("t2", nil)
	delete(h.f.tasks, "t1")
	h.addModel("m5", Doc{"task": "t9"})
	h.addTask("t9", Doc{"status": "published"})
	h.fail("models.delete", "2.20", map[string]any{"model": "m5"}, 400, 206)
	if _, ok := h.f.models["m5"]; !ok {
		t.Fatal("model must not be deleted")
	}

	out := h.ok("models.delete", "2.20", map[string]any{"model": "m5", "force": true})
	if out["deleted"] != true || !reflect.DeepEqual(h.f.marked, []string{"t9:m5->__DELETED__m5"}) {
		t.Fatalf("out=%v marked=%v", out, h.f.marked)
	}

	h.addModel("m6", nil)
	h.addTask("t6", Doc{"models": map[string]any{"input": []any{map[string]any{"model": "m6"}}}})
	h.ok("models.delete", "2.20", map[string]any{"model": "m6", "force": true})
	if !reflect.DeepEqual(h.f.replaceCall, []string{"t6:m6->__DELETED__m6"}) {
		t.Fatalf("replace = %v", h.f.replaceCall)
	}
	h.fail("models.delete", "2.20", map[string]any{"model": "gone"}, 400, 201)
}

func TestDeleteMany(t *testing.T) {
	h := newHarness(t)
	h.addModel("a", Doc{"project": "p1"})
	h.addModel("b", Doc{"project": "p2", "uri": ""})
	out := h.ok("models.delete_many", "2.20", map[string]any{"ids": []any{"a", "b", "c"}})
	succeeded := out["succeeded"].([]any)
	if len(succeeded) != 2 || succeeded[0].(map[string]any)["deleted"] != true {
		t.Fatalf("succeeded = %v", succeeded)
	}
	failed := out["failed"].([]any)
	if len(failed) != 1 || failed[0].(map[string]any)["id"] != "c" {
		t.Fatalf("failed = %v", failed)
	}
	if last := h.f.tagCalls[len(h.f.tagCalls)-1]; !reflect.DeepEqual(last.projects, []string{"p1", "p2"}) {
		t.Fatalf("tags = %+v", h.f.tagCalls)
	}
	if len(h.f.eventsDel) != 1 || !reflect.DeepEqual(h.f.eventsDel[0], []string{"a", "b"}) {
		t.Fatalf("events = %v", h.f.eventsDel)
	}
}

func TestArchiveUnarchive(t *testing.T) {
	h := newHarness(t)
	h.addModel("a", Doc{"system_tags": []any{}})
	out := h.ok("models.archive_many", "2.20", map[string]any{"ids": []any{"a", "x"}})
	if got := out["succeeded"].([]any)[0].(map[string]any); got["archived"] != true {
		t.Fatalf("succeeded = %v", out["succeeded"])
	}
	if len(out["failed"].([]any)) != 1 {
		t.Fatalf("failed = %v", out["failed"])
	}
	if !reflect.DeepEqual(h.f.models["a"]["system_tags"], []any{"archived"}) {
		t.Fatalf("system_tags = %v", h.f.models["a"]["system_tags"])
	}
	out = h.ok("models.unarchive_many", "2.20", map[string]any{"ids": []any{"a"}})
	if got := out["succeeded"].([]any)[0].(map[string]any); got["unarchived"] != true {
		t.Fatalf("succeeded = %v", out["succeeded"])
	}
	if len(asStrings(h.f.models["a"]["system_tags"])) != 0 {
		t.Fatalf("system_tags = %v", h.f.models["a"]["system_tags"])
	}
}

func TestMakePublicPrivate(t *testing.T) {
	h := newHarness(t)
	h.addModel("a", nil)
	h.addModel("b", nil)
	h.fail("models.make_public", "2.9", map[string]any{"ids": []any{"a", "zzz"}}, 400, 201)

	out := h.ok("models.make_public", "2.9", map[string]any{"ids": []any{"a", "b"}})
	if out["updated"] != int64(2) || h.f.models["a"]["company"] != "" || h.f.models["a"]["company_origin"] != "c1" {
		t.Fatalf("out = %v model = %v", out, h.f.models["a"])
	}
	h.fail("models.make_private", "2.9", map[string]any{"ids": []any{"a", "missing"}}, 400, 201)
	out = h.ok("models.make_private", "2.9", map[string]any{"ids": []any{"a"}})
	if out["updated"] != int64(1) || h.f.models["a"]["company"] != "c1" {
		t.Fatalf("out = %v model = %v", out, h.f.models["a"])
	}
	if _, ok := h.f.models["a"]["company_origin"]; ok {
		t.Fatal("company_origin must be unset")
	}
	h.fail("models.make_public", "2.9", map[string]any{"ids": []any{}}, 400, 12)
}

func TestMove(t *testing.T) {
	h := newHarness(t)
	h.addModel("a", Doc{"project": "old"})
	h.f.projects["p1"] = "c1"
	h.fail("models.move", "2.20", map[string]any{"ids": []any{"a"}}, 400, 11)

	out := h.ok("models.move", "2.20", map[string]any{"ids": []any{"a"}, "project": "p1"})
	if out["project_id"] != "p1" || h.f.models["a"]["project"] != "p1" {
		t.Fatalf("out = %v model = %v", out, h.f.models["a"])
	}
	out = h.ok("models.move", "2.20", map[string]any{"ids": []any{"a"}, "project_name": "fresh"})
	if out["project_id"] != "new-fresh" || h.f.models["a"]["project"] != "new-fresh" {
		t.Fatalf("out = %v model = %v", out, h.f.models["a"])
	}
	h.ok("models.move", "2.20", map[string]any{"ids": []any{"a"}, "project": ""})
	if h.f.models["a"]["project"] != "" {
		t.Fatalf("project = %v", h.f.models["a"]["project"])
	}
	h.fail("models.move", "2.20", map[string]any{"ids": []any{"a"}, "project": "nope"}, 400, 401)
}

func TestUpdateTags(t *testing.T) {
	h := newHarness(t)
	h.addModel("a", Doc{"tags": []any{"x", "y"}, "project": "p1"})
	h.fail("models.update_tags", "2.27", map[string]any{"ids": []any{"a"}}, 400, 12)

	out := h.ok("models.update_tags", "2.27", map[string]any{"ids": []any{"a"}, "add_tags": []any{"n"}, "remove_tags": []any{"x"}})
	if out["updated"] != int64(2) {
		t.Fatalf("out = %v", out)
	}
	if !reflect.DeepEqual(h.f.models["a"]["tags"], []any{"y", "n"}) {
		t.Fatalf("tags = %v", h.f.models["a"]["tags"])
	}
	if !reflect.DeepEqual(h.f.touched, []string{"p1"}) || !reflect.DeepEqual(h.f.tagCalls[0].fields, []string{"tags"}) {
		t.Fatalf("touched=%v tagCalls=%+v", h.f.touched, h.f.tagCalls)
	}
	out = h.ok("models.update_tags", "2.27", map[string]any{"ids": []any{"nothing"}, "add_tags": []any{"n"}})
	if out["updated"] != 0 {
		t.Fatalf("out = %v", out)
	}
}

func TestMetadata(t *testing.T) {
	h := newHarness(t)
	h.addModel("a", Doc{"metadata": map[string]any{"old": map[string]any{"key": "old"}}})

	h.ok("models.add_or_update_metadata", "2.13", map[string]any{"model": "a", "metadata": []any{
		map[string]any{"key": "new.k", "type": "str", "value": "v"}}})
	md := h.f.models["a"]["metadata"].(map[string]any)
	if _, ok := md["old"]; !ok {
		t.Fatalf("existing metadata must stay: %v", md)
	}
	if got := h.f.models["a"]["metadata.new%2Ek"]; !reflect.DeepEqual(got, map[string]any{"key": "new.k", "type": "str", "value": "v"}) {
		t.Fatalf("stored = %v", h.f.models["a"])
	}

	h.ok("models.add_or_update_metadata", "2.13", map[string]any{"model": "a", "replace_metadata": true, "metadata": []any{
		map[string]any{"key": "only", "type": "str", "value": "1"}}})
	if got := h.f.models["a"]["metadata"].(map[string]any); len(got) != 1 || got["only"] == nil {
		t.Fatalf("replace failed: %v", got)
	}

	out := h.ok("models.delete_metadata", "2.13", map[string]any{"model": "a", "keys": []any{"only"}})
	if out["updated"] != int64(1) {
		t.Fatalf("out = %v", out)
	}
	h.fail("models.add_or_update_metadata", "2.13", map[string]any{"model": "a", "metadata": []any{}}, 400, 12)
	h.fail("models.add_or_update_metadata", "2.13", map[string]any{"model": "a", "metadata": []any{
		map[string]any{"key": "  ", "type": "str", "value": "v"}}}, 400, 12)
	h.fail("models.add_or_update_metadata", "2.13", map[string]any{"model": "zz", "metadata": []any{
		map[string]any{"key": "k", "type": "str", "value": "v"}}}, 400, 201)
	h.fail("models.delete_metadata", "2.13", map[string]any{"model": "a", "keys": []any{}}, 400, 12)
	h.fail("models.delete_metadata", "2.13", map[string]any{"model": "zz", "keys": []any{"k"}}, 400, 201)
}

func TestKeyEscaping(t *testing.T) {
	for _, tc := range []struct{ raw, escaped string }{
		{"plain", "plain"}, {"a.b", "a%2Eb"}, {"$x", "%24x"}, {"a__b", "a%_%_b"}, {"_lead", "%_lead"}, {"50%", "50%%"},
	} {
		got, err := escapeKey(tc.raw)
		if err != nil || got != tc.escaped {
			t.Fatalf("escape(%q) = %q, %v; want %q", tc.raw, got, err, tc.escaped)
		}
		if back := unescapeKey(got); back != tc.raw {
			t.Fatalf("unescape(%q) = %q, want %q", got, back, tc.raw)
		}
	}
	if _, err := escapeKey("  "); err == nil {
		t.Fatal("empty key must be rejected")
	}
}

func TestListErrorsAreReturnedAsAPIErrors(t *testing.T) {
	h := newHarness(t)
	h.f.listErr = FieldsValueError("bad", "field", "x")
	resp := h.fail("models.get_all", "2.20", map[string]any{}, 400, 16)
	if resp.ErrorData["field"] != "x" {
		t.Fatalf("error data = %v", resp.ErrorData)
	}
	h.f.listErr = context.DeadlineExceeded
	h.fail("models.get_all", "2.20", map[string]any{}, 500, 0)
}
