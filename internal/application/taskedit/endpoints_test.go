package taskedit

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/clearml/clearml-server/internal/application/registry"
	"github.com/clearml/clearml-server/internal/model"
)

func TestRegisterEndpointsAndVersions(t *testing.T) {
	reg := registry.New()
	if err := RegisterService(reg, &Service{}); err != nil {
		t.Fatalf("register with nil clients: %v", err)
	}
	if got := len(reg.List()); got != 27 {
		t.Fatalf("registered endpoints = %d, want 27", got)
	}
	cases := []struct {
		name    string
		version model.Version
		found   bool
	}{
		{"tasks.create", model.Version{Major: 1}, true},
		{"tasks.make_public", model.Version{Major: 2, Minor: 8}, false},
		{"tasks.make_public", model.Version{Major: 2, Minor: 9}, true},
		{"tasks.add_or_update_artifacts", model.Version{Major: 2, Minor: 9}, false},
		{"tasks.add_or_update_artifacts", model.Version{Major: 2, Minor: 10}, true},
		{"tasks.add_or_update_model", model.Version{Major: 2, Minor: 12}, false},
		{"tasks.delete_models", model.Version{Major: 2, Minor: 13}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name+"@"+tc.version.String(), func(t *testing.T) {
			ep, ok := reg.Resolve(tc.name, tc.version)
			if ok != tc.found {
				t.Fatalf("found = %v, want %v", ok, tc.found)
			}
			if ok && !ep.Authorize {
				t.Fatal("endpoint must require authorization")
			}
		})
	}

	ep, _ := reg.Resolve("tasks.create", model.Version{Major: 2, Minor: 35})
	resp := ep.Handler(context.Background(), &model.Request{Identity: &model.Identity{CompanyID: "c"}, Data: map[string]any{}})
	if resp.Code != http.StatusInternalServerError {
		t.Fatalf("handler without storage returned %d", resp.Code)
	}
	resp = ep.Handler(context.Background(), &model.Request{})
	if resp.Code != http.StatusUnauthorized {
		t.Fatalf("handler without identity returned %d", resp.Code)
	}
}

func TestCreateStoresTaskWithDefaults(t *testing.T) {
	e := newEnv(t)
	e.projects.put(map[string]any{"_id": "p1", "company": testCompany, "name": "proj"})
	data := e.ok("tasks.create", `{"name":" my task ","type":"training","project":"p1","tags":["b","a"],
		"script":{"repository":" repo ","entry_point":"main.py"},
		"hyperparams":{"Args":{"lr.rate":{"section":"Args","name":"lr.rate","value":"1"}}},
		"execution":{"parameters":{"x":1}}}`)
	id := data["id"].(string)
	doc := e.tasks.get(id)
	assertEqual(t, "name", doc["name"], "my task")
	assertEqual(t, "status", doc["status"], "created")
	assertEqual(t, "tags", doc["tags"], "[a b]")
	assertEqual(t, "script.repository", dig(t, doc, "script.repository"), "repo")
	assertEqual(t, "script.binary", dig(t, doc, "script.binary"), "python")
	assertEqual(t, "escaped param key", dig(t, doc, "hyperparams.Args.lr%2Erate.name"), "lr.rate")
	assertEqual(t, "legacy param converted", dig(t, doc, "hyperparams.Args.x.type"), "legacy")
	assertEqual(t, "legacy param value", dig(t, doc, "hyperparams.Args.x.value"), "1")
	assertEqual(t, "legacy field removed", len(dig(t, doc, "execution.parameters").(map[string]any)), 0)
	assertEqual(t, "models", dig(t, doc, "models.input"), "[]")
	assertEqual(t, "cached tags", e.tags.updates, "[[p1]/true/false]")
	assertEqual(t, "project touched", e.projects.touched, "[p1]")
}

func TestCreateValidationErrors(t *testing.T) {
	e := newEnv(t)
	e.addTask("parent1", nil)
	cases := []struct {
		name          string
		body          string
		code, subcode int
	}{
		{"missing name", `{"type":"training"}`, 400, 12},
		{"invalid type", `{"name":"abc","type":"nope"}`, 400, 12},
		{"short name", `{"name":"ab","type":"training"}`, 400, 800},
		{"unknown parent", `{"name":"abc","type":"training","parent":"zzz"}`, 400, 16},
		{"unknown project", `{"name":"abc","type":"training","project":"zzz"}`, 400, 16},
		{"unknown input model", `{"name":"abc","type":"training","models":{"input":[{"name":"m","model":"nomodel"}]}}`, 400, 201},
		{"unknown embedded field", `{"name":"abc","type":"training","execution":{"bogus":1}}`, 400, 12},
		{"tag prefix", `{"name":"abc","type":"training","tags":["__$x"]}`, 400, 16},
		{"list type", `{"name":"abc","type":"training","tags":5}`, 400, 16},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e.fail("tasks.create", tc.body, tc.code, tc.subcode)
		})
	}
	if n := len(e.tasks.find(filterAll())); n != 1 {
		t.Fatalf("failed creates must not store tasks, have %d", n)
	}
	e.ok("tasks.create", `{"name":"abc","type":"training","parent":"parent1"}`)
}

func TestValidateDoesNotStoreAndIgnoresDeletedParent(t *testing.T) {
	e := newEnv(t)
	e.ok("tasks.validate", `{"name":"abc","type":"training","parent":"__DELETED__gone"}`)
	e.fail("tasks.validate", `{"name":"abc","type":"training","models":{"input":[{"name":"m","model":"x"}]}}`, 400, 201)
	if n := len(e.tasks.find(filterAll())); n != 0 {
		t.Fatalf("validate stored %d tasks", n)
	}
}

func TestUpdate(t *testing.T) {
	e := newEnv(t)
	e.addTask("t1", map[string]any{"project": "p1"})
	e.addTask("pub", map[string]any{"company": ""})
	e.projects.put(map[string]any{"_id": "p2", "company": testCompany})

	data := e.ok("tasks.update", `{"task":"t1","name":"renamed","tags":["z","y"],"comment":"hi","status":"stopped"}`)
	assertEqual(t, "updated", data["updated"], 1)
	fields := data["fields"].(map[string]any)
	assertEqual(t, "status is not user settable", fields["status"], "<nil>")
	assertEqual(t, "response tags sorted", fields["tags"], "[y z]")
	doc := e.tasks.get("t1")
	assertEqual(t, "name", doc["name"], "renamed")
	assertEqual(t, "status untouched", doc["status"], "created")
	assertEqual(t, "last_changed_by", doc["last_changed_by"], "user1")
	assertEqual(t, "cached tags", e.tags.updates, "[[p1]/true/false]")

	data = e.ok("tasks.update", `{"task":"t1","project":"p2"}`)
	assertEqual(t, "project moved", e.tasks.get("t1")["project"], "p2")
	assertEqual(t, "resets both projects", e.tags.resets, "[p1,p2]")
	_ = data

	assertEqual(t, "nothing to update", e.ok("tasks.update", `{"task":"t1"}`)["updated"], 0)
	e.ok("tasks.update", `{"task":"t1","output__error":"boom"}`)
	assertEqual(t, "output.error", dig(t, e.tasks.get("t1"), "output.error"), "boom")

	e.fail("tasks.update", `{"task":"pub","name":"x"}`, 403, 21)
	e.fail("tasks.update", `{"task":"missing","name":"x"}`, 400, 101)
	e.fail("tasks.update", `{"name":"x"}`, 400, 12)
	e.fail("tasks.update", `{"task":"t1","project":"nope"}`, 400, 16)
}

func TestUpdateBatch(t *testing.T) {
	e := newEnv(t)
	e.addTask("a1", map[string]any{"project": "p1"})
	e.addTask("a2", nil)
	e.projects.put(map[string]any{"_id": "p2", "company": testCompany})

	resp := e.call("tasks.update_batch", `{"task":"a1","name":"first","tags":["t"]}`)
	if resp.Code != 200 {
		t.Fatalf("code %d %s", resp.Code, resp.Message)
	}
	assertEqual(t, "updated", resp.Data.(map[string]any)["updated"], 1)
	assertEqual(t, "name", e.tasks.get("a1")["name"], "first")
	assertEqual(t, "reset tags", e.tags.resets, "[p1]")

	ep, _ := e.reg.Resolve("tasks.update_batch", model.Version{Major: 2, Minor: 35})
	req := &model.Request{
		Identity:         &model.Identity{CompanyID: testCompany, UserID: "user1"},
		RequestedVersion: model.Version{Major: 2, Minor: 35},
		BatchedData: []map[string]any{
			{"task": "a1", "output__error": "err1", "project": "p2"},
			{"task": "a2", "name": "second", "status": "stopped"},
		},
	}
	resp = ep.Handler(context.Background(), req)
	assertEqual(t, "batch updated", resp.Data.(map[string]any)["updated"], 2)
	assertEqual(t, "output.error", dig(t, e.tasks.get("a1"), "output.error"), "err1")
	assertEqual(t, "project", e.tasks.get("a1")["project"], "p2")
	assertEqual(t, "a2 status untouched", e.tasks.get("a2")["status"], "created")

	req.BatchedData = []map[string]any{{"task": "a1", "name": "x"}, {"task": "ghost", "name": "y"}}
	if resp = ep.Handler(context.Background(), req); resp.Code != 400 || resp.Subcode != 101 {
		t.Fatalf("missing task: %d/%d", resp.Code, resp.Subcode)
	}
	req.BatchedData = nil
	if resp = ep.Handler(context.Background(), req); resp.Code != 200 {
		t.Fatalf("no items: %d/%d", resp.Code, resp.Subcode)
	}
	if data, _ := resp.Data.(map[string]any); data["updated"] != 0 {
		t.Fatalf("no items data: %v", resp.Data)
	}
}

func TestEditMergesEmbeddedFields(t *testing.T) {
	e := newEnv(t)
	e.addTask("t1", map[string]any{
		"execution": map[string]any{"framework": "pytorch", "queue": "q1"},
		"output":    map[string]any{"destination": "s3://old", "error": "e"},
	})
	e.addTask("running", map[string]any{"status": "in_progress"})

	data := e.ok("tasks.edit", `{"task":"t1","execution":{"test_split":5},"output_dest":"s3://new","name":"edited"}`)
	assertEqual(t, "updated", data["updated"], 1)
	doc := e.tasks.get("t1")
	assertEqual(t, "framework kept", dig(t, doc, "execution.framework"), "pytorch")
	assertEqual(t, "test_split", dig(t, doc, "execution.test_split"), 5)
	assertEqual(t, "destination", dig(t, doc, "output.destination"), "s3://new")
	assertEqual(t, "error kept", dig(t, doc, "output.error"), "e")
	assertEqual(t, "last_update set for non user fields", doc["last_update"] != nil, true)

	e.fail("tasks.edit", `{"task":"running","name":"x"}`, 400, 110)
	e.ok("tasks.edit", `{"task":"running","name":"forced","force":true}`)
	assertEqual(t, "forced name", e.tasks.get("running")["name"], "forced")
	e.fail("tasks.edit", `{"task":"t1","execution":{"bogus":1}}`, 400, 12)
}

func TestSetRequirements(t *testing.T) {
	e := newEnv(t)
	e.addTask("t1", map[string]any{"script": map[string]any{"binary": "python"}})
	data := e.ok("tasks.set_requirements", `{"task":"t1","requirements":{"pip":["numpy"]}}`)
	assertEqual(t, "updated", data["updated"], 1)
	assertEqual(t, "fields", data["fields"].(map[string]any)["script.requirements"], "map[pip:[numpy]]")
	assertEqual(t, "stored", dig(t, e.tasks.get("t1"), "script.requirements.pip"), "[numpy]")
	e.fail("tasks.set_requirements", `{"task":"t1"}`, 400, 12)
}

func TestHyperParams(t *testing.T) {
	e := newEnv(t)
	e.addTask("t1", nil)
	e.addTask("done", map[string]any{"status": "completed"})
	item := func(section, name, value string) string {
		return `{"section":"` + section + `","name":"` + name + `","value":"` + value + `"}`
	}

	e.ok("tasks.edit_hyper_params", `{"task":"t1","hyperparams":[`+item("Args", "a.b", "1")+`,`+item("Args", "c", "2")+`]}`)
	doc := e.tasks.get("t1")
	assertEqual(t, "escaped name", dig(t, doc, "hyperparams.Args.a%2Eb.value"), "1")
	assertEqual(t, "merge keeps", dig(t, doc, "hyperparams.Args.c.value"), "2")

	e.ok("tasks.edit_hyper_params", `{"task":"t1","hyperparams":[`+item("Args", "d", "3")+`]}`)
	assertEqual(t, "mode none merges", dig(t, e.tasks.get("t1"), "hyperparams.Args.c.value"), "2")
	e.ok("tasks.edit_hyper_params", `{"task":"t1","replace_hyperparams":"section","hyperparams":[`+item("Args", "e", "4")+`]}`)
	args := dig(t, e.tasks.get("t1"), "hyperparams.Args").(map[string]any)
	assertEqual(t, "section replaced", len(args), 1)
	e.ok("tasks.edit_hyper_params", `{"task":"t1","replace_hyperparams":"all","hyperparams":[`+item("Other", "f", "5")+`]}`)
	assertEqual(t, "all replaced", len(e.tasks.get("t1")["hyperparams"].(map[string]any)), 1)

	e.fail("tasks.edit_hyper_params", `{"task":"done","hyperparams":[`+item("Args", "a", "1")+`]}`, 400, 110)
	before := e.tasks.get("done")["last_update"]
	e.ok("tasks.edit_hyper_params", `{"task":"done","hyperparams":[`+item("PROPERTIES", "a", "1")+`]}`)
	assertEqual(t, "properties section normalized", dig(t, e.tasks.get("done"), "hyperparams.properties.a.section"), "properties")
	assertEqual(t, "properties edit keeps last_update", e.tasks.get("done")["last_update"], before)
	e.fail("tasks.edit_hyper_params", `{"task":"t1","hyperparams":[{"section":"","name":"a","value":"1"}]}`, 400, 12)
	e.fail("tasks.edit_hyper_params", `{"task":"t1","replace_hyperparams":"bogus","hyperparams":[`+item("A", "a", "1")+`]}`, 400, 12)

	data := e.ok("tasks.delete_hyper_params", `{"task":"t1","hyperparams":[{"section":"Other","name":"f"}]}`)
	assertEqual(t, "deleted", data["deleted"], 1)
	if _, ok := nestedGet(e.tasks.get("t1"), "hyperparams", "Other", "f"); ok {
		t.Fatal("param was not deleted")
	}
	e.fail("tasks.delete_hyper_params", `{"task":"t1","hyperparams":[{"section":"Other"},{"section":"Other","name":"f"}]}`, 400, 15)
	e.ok("tasks.delete_hyper_params", `{"task":"t1","hyperparams":[{"section":"Other"}]}`)
	if _, ok := e.tasks.get("t1")["hyperparams"].(map[string]any)["Other"]; ok {
		t.Fatal("section was not deleted")
	}
}

func TestConfiguration(t *testing.T) {
	e := newEnv(t)
	e.addTask("t1", map[string]any{"configuration": map[string]any{"old": map[string]any{"name": "old", "value": "v"}}})
	e.ok("tasks.edit_configuration", `{"task":"t1","configuration":[{"name":"my.cfg","value":"x","type":"json"}]}`)
	doc := e.tasks.get("t1")
	assertEqual(t, "new item", dig(t, doc, "configuration.my%2Ecfg.type"), "json")
	assertEqual(t, "old kept", dig(t, doc, "configuration.old.value"), "v")
	e.ok("tasks.edit_configuration", `{"task":"t1","replace_configuration":true,"configuration":[{"name":"only","value":"1"}]}`)
	assertEqual(t, "replaced", len(e.tasks.get("t1")["configuration"].(map[string]any)), 1)
	data := e.ok("tasks.delete_configuration", `{"task":"t1","configuration":["only","only"]}`)
	assertEqual(t, "deleted", data["deleted"], 1)
	assertEqual(t, "empty", len(e.tasks.get("t1")["configuration"].(map[string]any)), 0)
	e.fail("tasks.edit_configuration", `{"task":"t1","configuration":[]}`, 400, 12)
	e.addTask("done", map[string]any{"status": "completed"})
	e.fail("tasks.edit_configuration", `{"task":"done","configuration":[{"name":"a","value":"1"}]}`, 400, 110)
}

func TestArtifactsRuntimeAndModels(t *testing.T) {
	e := newEnv(t)
	e.addTask("t1", map[string]any{"status": "in_progress"})
	e.addTask("done", map[string]any{"status": "completed"})

	e.ok("tasks.add_or_update_artifacts", `{"task":"t1","artifacts":[{"key":"k1","type":"data","uri":"s3://a"},{"key":"k2","type":"data","mode":"input"}]}`)
	arts := dig(t, e.tasks.get("t1"), "execution.artifacts").(map[string]any)
	assertEqual(t, "artifact count", len(arts), 2)
	id := hashFieldName("k1") + "_output"
	assertEqual(t, "artifact id", arts[id].(map[string]any)["uri"], "s3://a")
	assertEqual(t, "default mode", arts[id].(map[string]any)["mode"], "output")
	e.fail("tasks.add_or_update_artifacts", `{"task":"done","artifacts":[{"key":"k","type":"t"}]}`, 400, 110)
	e.fail("tasks.add_or_update_artifacts", `{"task":"t1","artifacts":[{"key":"k","type":"t","mode":"bad"}]}`, 400, 12)
	e.fail("tasks.add_or_update_artifacts", `{"task":"t1","artifacts":[]}`, 400, 12)

	data := e.ok("tasks.delete_artifacts", `{"task":"t1","artifacts":[{"key":"k1"}]}`)
	assertEqual(t, "deleted", data["deleted"], 1)
	assertEqual(t, "remaining", len(dig(t, e.tasks.get("t1"), "execution.artifacts").(map[string]any)), 1)

	e.ok("tasks.edit_runtime", `{"task":"t1","add_or_update":{"a":1,"b":{"c":2}},"remove":["z"]}`)
	assertEqual(t, "runtime", dig(t, e.tasks.get("t1"), "runtime.b.c"), 2)
	assertEqual(t, "no change", e.ok("tasks.edit_runtime", `{"task":"t1"}`)["updated"], 0)

	for _, id := range []string{"m1", "m2", "m3"} {
		e.models.put(map[string]any{"_id": id, "company": testCompany})
	}
	e.models.put(map[string]any{"_id": "foreign", "company": "other"})
	e.models.put(map[string]any{"_id": "pub", "company": ""})
	e.fail("tasks.add_or_update_model", `{"task":"t1","name":"x","model":"foreign","type":"input"}`, 400, 201)
	e.fail("tasks.add_or_update_model", `{"task":"t1","name":"x","model":"pub","type":"output"}`, 400, 201)
	e.ok("tasks.add_or_update_model", `{"task":"t1","name":"out","model":"m1","type":"output","iteration":7}`)
	doc := e.tasks.get("t1")
	assertEqual(t, "pushed", len(dig(t, doc, "models.output").([]any)), 1)
	assertEqual(t, "iteration", doc["last_iteration"], 7)
	e.ok("tasks.add_or_update_model", `{"task":"t1","name":"out","model":"m2","type":"output","iteration":3}`)
	doc = e.tasks.get("t1")
	items := dig(t, doc, "models.output").([]any)
	assertEqual(t, "replaced not duplicated", len(items), 1)
	assertEqual(t, "replaced model", items[0].(map[string]any)["model"], "m2")
	assertEqual(t, "max iteration", doc["last_iteration"], 7)
	e.fail("tasks.add_or_update_model", `{"task":"t1","name":"x","model":"m","type":"bad"}`, 400, 12)

	e.ok("tasks.add_or_update_model", `{"task":"t1","name":"in","model":"m3","type":"input"}`)
	data = e.ok("tasks.delete_models", `{"task":"t1","models":[{"name":"out","type":"output"},{"name":"in","type":"input"}]}`)
	assertEqual(t, "updated", data["updated"], 1)
	doc = e.tasks.get("t1")
	assertEqual(t, "output models", len(dig(t, doc, "models.output").([]any)), 0)
	assertEqual(t, "input models", len(dig(t, doc, "models.input").([]any)), 0)
}

func TestArchiveAndUnarchive(t *testing.T) {
	e := newEnv(t)
	e.addTask("q1", map[string]any{"status": "queued", "enqueue_status": "created", "execution": map[string]any{"queue": "queue1"}})
	e.addTask("c1", map[string]any{"type": "controller"})
	e.addTask("step1", map[string]any{"parent": "c1", "status": "in_progress"})
	e.addTask("pub", map[string]any{"company": ""})

	data := e.ok("tasks.archive", `{"tasks":["q1","c1"],"include_pipeline_steps":true,"status_reason":"r"}`)
	assertEqual(t, "archived counts the listed tasks only", data["archived"], 2)
	doc := e.tasks.get("q1")
	assertEqual(t, "legacy queued status", doc["status"], "created")
	assertEqual(t, "launch request cancelled", e.launches.cancelled, []string{"step1", "q1"})
	assertEqual(t, "archived tag", doc["system_tags"], "[archived]")
	assertEqual(t, "reason", doc["status_reason"], "r")
	step := e.tasks.get("step1")
	assertEqual(t, "step stopped", step["status"], "stopped")
	assertEqual(t, "step archived", step["system_tags"], "[archived]")

	e.fail("tasks.archive", `{"tasks":["q1","ghost"]}`, 400, 101)
	e.fail("tasks.archive", `{"tasks":["pub"]}`, 403, 21)

	data = e.ok("tasks.unarchive_many", `{"ids":["q1","ghost"],"include_pipeline_steps":true}`)
	succeeded := data["succeeded"].([]any)
	failed := data["failed"].([]any)
	assertEqual(t, "succeeded", succeeded[0], "map[id:q1 unarchived:true]")
	assertEqual(t, "failed id", failed[0].(map[string]any)["id"], "ghost")
	assertEqual(t, "failed codes", failed[0].(map[string]any)["error"].(map[string]any)["codes"], "[400 101]")
	assertEqual(t, "tag removed", e.tasks.get("q1")["system_tags"], "[]")

	data = e.ok("tasks.archive_many", `{"ids":["step1","pub"]}`)
	assertEqual(t, "archive many", data["succeeded"].([]any)[0], "map[archived:true id:step1]")
	assertEqual(t, "archive many failure", len(data["failed"].([]any)), 1)
}

func TestDelete(t *testing.T) {
	e := newEnv(t)
	e.addTask("t1", map[string]any{
		"project": "p1",
		"execution": map[string]any{"artifacts": map[string]any{
			"a": map[string]any{"key": "a", "mode": "output", "uri": "s3://bucket/art"},
			"b": map[string]any{"key": "b", "mode": "input", "uri": "s3://bucket/in"},
		}},
		"models": map[string]any{"output": []any{map[string]any{"name": "o", "model": "draft1"}}},
	})
	e.addTask("child", map[string]any{"parent": "t1"})
	e.addTask("running", map[string]any{"status": "in_progress"})
	e.models.put(map[string]any{"_id": "draft1", "company": testCompany, "task": "t1", "ready": false, "uri": "s3://bucket/model"})
	e.models.put(map[string]any{"_id": "ready1", "company": testCompany, "task": "t1", "ready": true})

	e.fail("tasks.delete", `{"task":"running"}`, 400, 123)
	e.fail("tasks.delete", `{"task":"t1"}`, 400, 123)

	data := e.ok("tasks.delete", `{"task":"t1","force":true,"return_file_urls":true}`)
	assertEqual(t, "deleted", data["deleted"], true)
	assertEqual(t, "updated children", data["updated_children"], 1)
	assertEqual(t, "updated models", data["updated_models"], 1)
	assertEqual(t, "deleted models", data["deleted_models"], 1)
	urls := data["urls"].(map[string]any)
	assertEqual(t, "artifact urls", urls["artifact_urls"], "[s3://bucket/art]")
	assertEqual(t, "model urls", urls["model_urls"], "[s3://bucket/model]")
	if e.tasks.get("t1") != nil {
		t.Fatal("task not deleted")
	}
	assertEqual(t, "child reparented", e.tasks.get("child")["parent"], "__DELETED__t1")
	assertEqual(t, "ready model orphaned", e.models.get("ready1")["task"], "__DELETED__t1")
	if e.models.get("draft1") != nil {
		t.Fatal("draft model not deleted")
	}
	assertEqual(t, "events deleted", e.events.deleted[0], "[t1]")
	assertEqual(t, "model events deleted", e.events.deleted[len(e.events.deleted)-1], "[draft1]")
	assertEqual(t, "scheduled urls", e.events.scheduled["t1"], "[s3://bucket/event.png]")
	assertEqual(t, "tags reset", e.tags.resets, "[p1]")

	data = e.ok("tasks.delete", `{"task":"running","force":true}`)
	assertEqual(t, "urls hidden", data["urls"], "<nil>")
}

func TestDeleteManyMoveToTrashAndKeepModelInUse(t *testing.T) {
	e := newEnv(t)
	e.addTask("a", nil)
	e.addTask("b", map[string]any{"status": "in_progress"})
	e.addTask("user", map[string]any{"models": map[string]any{"input": []any{map[string]any{"name": "i", "model": "shared"}}}})
	e.addTask("owner", map[string]any{"models": map[string]any{"output": []any{map[string]any{"name": "o", "model": "shared"}}}})
	e.models.put(map[string]any{"_id": "shared", "company": testCompany, "ready": false})

	data := e.ok("tasks.delete_many", `{"ids":["a","b","ghost"],"move_to_trash":true}`)
	assertEqual(t, "succeeded", len(data["succeeded"].([]any)), 1)
	failed := data["failed"].([]any)
	assertEqual(t, "failed", len(failed), 2)
	assertEqual(t, "first failure", failed[0].(map[string]any)["error"].(map[string]any)["codes"], "[400 123]")
	assertEqual(t, "trash", e.tasks.trash, "[a]")
	assertEqual(t, "a removed", e.tasks.get("a") == nil, true)

	data = e.ok("tasks.delete_many", `{"ids":["owner"],"force":true}`)
	assertEqual(t, "owner deleted", data["succeeded"].([]any)[0].(map[string]any)["deleted_models"], 0)
	if e.models.get("shared") == nil {
		t.Fatal("model used by another task must not be deleted")
	}
}

func TestPublish(t *testing.T) {
	e := newEnv(t)
	e.addTask("t1", map[string]any{
		"status": "stopped", "project": "p1",
		"models": map[string]any{"output": []any{map[string]any{"name": "o", "model": "m1"}}},
	})
	e.addTask("created", nil)
	e.models.put(map[string]any{"_id": "m1", "company": testCompany, "ready": false})

	data := e.ok("tasks.publish", `{"task":"t1","status_message":"msg"}`)
	assertEqual(t, "updated", data["updated"], 1)
	doc := e.tasks.get("t1")
	assertEqual(t, "status", doc["status"], "published")
	assertEqual(t, "message", doc["status_message"], "msg")
	assertEqual(t, "published set", doc["published"] != nil, true)
	assertEqual(t, "model published", e.models.get("m1")["ready"], true)
	fields := data["fields"].(map[string]any)
	assertEqual(t, "response status", fields["status"], "published")

	e.fail("tasks.publish", `{"task":"created"}`, 400, 110)
	assertEqual(t, "status restored", e.tasks.get("created")["status"], "created")
	e.ok("tasks.publish", `{"task":"created","force":true,"publish_model":false}`)
	assertEqual(t, "forced", e.tasks.get("created")["status"], "published")

	e.addTask("t2", map[string]any{
		"status": "stopped",
		"models": map[string]any{"output": []any{map[string]any{"name": "o", "model": "m2"}}},
	})
	e.models.put(map[string]any{"_id": "m2", "company": testCompany, "ready": false})
	e.ok("tasks.publish", `{"task":"t2","publish_model":false}`)
	assertEqual(t, "model untouched", e.models.get("m2")["ready"], false)
}

func TestPublishManyAndRollback(t *testing.T) {
	e := newEnv(t)
	e.addTask("ok1", map[string]any{"status": "stopped"})
	e.addTask("bad", map[string]any{"status": "stopped", "models": map[string]any{"output": []any{map[string]any{"name": "o", "model": "ready1"}}}})
	e.models.put(map[string]any{"_id": "ready1", "company": testCompany, "ready": false})
	e.addTask("created", nil)

	data := e.ok("tasks.publish_many", `{"ids":["ok1","created","ghost"]}`)
	succeeded := data["succeeded"].([]any)
	assertEqual(t, "succeeded", len(succeeded), 1)
	assertEqual(t, "id", succeeded[0].(map[string]any)["id"], "ok1")
	assertEqual(t, "failed", len(data["failed"].([]any)), 2)
	assertEqual(t, "created untouched", e.tasks.get("created")["status"], "created")

	// a failing model publish restores the previous task status
	e.models.updateErr = errors.New("db down")
	e.fail("tasks.publish", `{"task":"bad"}`, 500, 1)
	assertEqual(t, "status restored", e.tasks.get("bad")["status"], "stopped")
	e.models.updateErr = nil
	e.ok("tasks.publish", `{"task":"bad"}`)
	assertEqual(t, "bad published", e.tasks.get("bad")["status"], "published")
}

func TestPublicPrivateMoveAndTags(t *testing.T) {
	e := newEnv(t)
	e.addTask("t1", map[string]any{"project": "p1", "tags": []any{"old"}})
	e.addTask("t2", map[string]any{"project": "p1"})
	e.addTask("pub", map[string]any{"company": ""})

	data := e.ok("tasks.make_public", `{"ids":["t1","t2"]}`)
	assertEqual(t, "updated", data["updated"], 2)
	assertEqual(t, "company", e.tasks.get("t1")["company"], "")
	assertEqual(t, "origin", e.tasks.get("t1")["company_origin"], testCompany)
	e.fail("tasks.make_public", `{"ids":["t1"]}`, 400, 101)
	e.ok("tasks.make_private", `{"ids":["t1","t2"]}`)
	assertEqual(t, "restored", e.tasks.get("t1")["company"], testCompany)
	if _, ok := e.tasks.get("t1")["company_origin"]; ok {
		t.Fatal("company_origin must be removed")
	}

	e.fail("tasks.move", `{"ids":["t1"]}`, 400, 11)
	e.fail("tasks.move", `{"ids":["pub"],"project":"p2"}`, 403, 21)
	data = e.ok("tasks.move", `{"ids":["t1","t2"],"project_name":"new/proj"}`)
	assertEqual(t, "project id", data["project_id"], "proj-new/proj")
	assertEqual(t, "moved", e.tasks.get("t2")["project"], "proj-new/proj")
	assertEqual(t, "tags reset", e.tags.resets[len(e.tags.resets)-1], "p1,proj-new/proj")

	data = e.ok("tasks.update_tags", `{"ids":["t1","t2"],"add_tags":["x","y"],"remove_tags":["old"]}`)
	assertEqual(t, "tags updated", data["updated"], 4)
	assertEqual(t, "t1 tags", e.tasks.get("t1")["tags"], "[x y]")
	e.fail("tasks.update_tags", `{"ids":["t1"]}`, 400, 12)
	e.fail("tasks.update_tags", `{"ids":["ghost"],"add_tags":["a"]}`, 400, 101)
}

func TestClone(t *testing.T) {
	e := newEnv(t)
	e.projects.put(map[string]any{"_id": "p1", "company": testCompany, "name": "proj"})
	e.addTask("src", map[string]any{
		"project": "p1", "comment": "c", "tags": []any{"keep"}, "system_tags": []any{"development", "archived", "x"},
		"script":      map[string]any{"repository": "repo", "entry_point": "a.py"},
		"hyperparams": map[string]any{"Args": map[string]any{"a": map[string]any{"section": "Args", "name": "a", "value": "1"}}},
		"execution": map[string]any{"queue": "q", "artifacts": map[string]any{
			"i": map[string]any{"key": "i", "type": "t", "mode": "input"},
			"o": map[string]any{"key": "o", "type": "t", "mode": "output"},
		}},
		"output": map[string]any{"destination": "s3://dest", "error": "e"},
		"parent": "__DELETED__old",
	})
	e.models.put(map[string]any{"_id": "mm", "company": testCompany})

	data := e.ok("tasks.clone", `{"task":"src","new_task_name":"copy","new_project_name":"fresh",
		"script_overrides":{"branch":" dev "},"new_task_hyperparams":{"Args":{"b":{"section":"Args","name":"b","value":"2"}}},
		"execution_overrides":{"framework":"tf","model":"mm"}}`)
	doc := e.tasks.get(data["id"].(string))
	assertEqual(t, "name", doc["name"], "copy")
	assertEqual(t, "comment", doc["comment"], "c")
	assertEqual(t, "parent is source", doc["parent"], "src")
	assertEqual(t, "project", doc["project"], "proj-fresh")
	assertEqual(t, "new_project", data["new_project"], "map[id:proj-fresh name:fresh]")
	assertEqual(t, "system tags cleaned", doc["system_tags"], "[x]")
	assertEqual(t, "branch stripped", dig(t, doc, "script.branch"), "dev")
	assertEqual(t, "script kept", dig(t, doc, "script.repository"), "repo")
	assertEqual(t, "hyperparams overridden", len(doc["hyperparams"].(map[string]any)["Args"].(map[string]any)), 1)
	assertEqual(t, "framework", dig(t, doc, "execution.framework"), "tf")
	if _, ok := nestedGet(doc, "execution", "queue"); ok {
		t.Fatal("execution.queue must not be cloned")
	}
	assertEqual(t, "input model", dig(t, doc, "models.input"), "[map[model:mm name:Input Model updated:2024-05-01 12:00:00 +0000 UTC]]")
	assertEqual(t, "destination", dig(t, doc, "output.destination"), "s3://dest")
	if _, ok := nestedGet(doc, "output", "error"); ok {
		t.Fatal("output error must not be cloned")
	}
	arts := dig(t, doc, "execution.artifacts").(map[string]any)
	assertEqual(t, "only input artifacts", len(arts), 1)
	assertEqual(t, "status", doc["status"], "created")

	e.fail("tasks.clone", `{"task":"ghost"}`, 400, 101)
	e.fail("tasks.clone", `{"task":"src","new_task_tags":["__$x"]}`, 400, 16)
	e.fail("tasks.clone", `{"task":"src","new_task_parent":"ghost"}`, 400, 101)
	e.fail("tasks.clone", `{"task":"src","new_task_input_models":[{"name":"n","model":"ghost"}]}`, 400, 201)
	e.fail("tasks.clone", `{"task":"src","new_task_project":"ghost","validate_references":true}`, 400, 401)
}

func TestDeleteLeavesForeignCompanyModelsAlone(t *testing.T) {
	e := newEnv(t)
	e.addTask("t1", map[string]any{
		"models": map[string]any{"output": []any{map[string]any{"name": "o", "model": "foreign"}}},
	})
	e.models.put(map[string]any{"_id": "foreign", "company": "other", "task": "t1", "ready": false})

	e.ok("tasks.delete", `{"task":"t1","force":true}`)

	if e.models.get("foreign") == nil {
		t.Fatal("model of another company was deleted")
	}
	assertEqual(t, "foreign task ref kept", e.models.get("foreign")["task"], "t1")
}
