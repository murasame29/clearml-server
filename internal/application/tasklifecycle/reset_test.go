package tasklifecycle

import (
	"testing"

	"github.com/clearml/clearml-server/internal/application/registry"
	"github.com/clearml/clearml-server/internal/model"
)

func TestReset(t *testing.T) {
	t.Run("published task needs force", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusPublished})
		wantError(t, e.call(t, "tasks.reset", map[string]any{"task": "t1"}), 400, 110)
		okBody(t, e.call(t, "tasks.reset", map[string]any{"task": "t1", "force": true}))
	})

	t.Run("queued task is dequeued and reset", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusQueued, Queue: "q1"})
		e.queues.queues["q1"].Entries = []QueueEntry{{Task: "t1"}}
		body := okBody(t, e.call(t, "tasks.reset", map[string]any{"task": "t1"}))
		fields := fieldsOf(t, body)
		if fields["status"] != StatusCreated || fields["status_reason"] != "reset" || fields["status_message"] != "reset" {
			t.Fatalf("fields = %v", fields)
		}
		if body["dequeued"].(map[string]any)["removed"] != float64(1) {
			t.Fatalf("dequeued = %v", body["dequeued"])
		}
		// Python returns an empty urls object unless return_file_urls is set.
		if urls, ok := body["urls"].(map[string]any); !ok || len(urls) != 0 {
			t.Fatalf("urls = %#v, want empty object", body["urls"])
		}
		if e.queues.has("q1", "t1") {
			t.Fatal("task still queued")
		}
		upd := e.tasks.updates[len(e.tasks.updates)-1]
		for _, f := range []string{"started", "completed", "published", "enqueue_status", "execution.queue", "output.result"} {
			if !contains(upd.Unset, f) {
				t.Fatalf("%s not unset: %v", f, upd.Unset)
			}
		}
		if upd.Set["last_iteration"] != 0 {
			t.Fatalf("set = %v", upd.Set)
		}
		if len(e.events.deleted) != 1 || e.events.deleted[0][0] != "t1" {
			t.Fatalf("events deleted = %v", e.events.deleted)
		}
	})

	t.Run("clear_all resets execution and script", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusStopped})
		okBody(t, e.call(t, "tasks.reset", map[string]any{"task": "t1", "clear_all": true}))
		upd := e.tasks.updates[0]
		if _, has := upd.Set["execution"]; !has || !contains(upd.Unset, "script") || contains(upd.Unset, "execution.queue") {
			t.Fatalf("update = %+v", upd)
		}
	})

	t.Run("only input artifacts are kept", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusStopped, Artifacts: map[string]Artifact{
			"in":  {Mode: "input", Raw: "in-doc"},
			"out": {Mode: "output", URI: "s3://b/o"},
		}})
		okBody(t, e.call(t, "tasks.reset", map[string]any{"task": "t1"}))
		kept := e.tasks.updates[0].Set["execution.artifacts"].(map[string]any)
		if len(kept) != 1 || kept["in"] != "in-doc" {
			t.Fatalf("kept = %v", kept)
		}
	})

	t.Run("models are deleted and urls returned and scheduled", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusStopped, OutputModels: []string{"m1"}, Artifacts: map[string]Artifact{
			"out": {Mode: "output", URI: "s3://b/art"},
		}})
		e.models.add("t1", ModelRef{ID: "m1", URI: "s3://b/m1"})
		e.models.add("t1", ModelRef{ID: "m2", URI: "s3://b/m2"})
		e.tasks.inputUsers = []string{"m2"}
		e.events.urls = []string{"s3://b/img"}
		body := okBody(t, e.call(t, "tasks.reset", map[string]any{"task": "t1", "return_file_urls": true}))
		if body["deleted_models"] != float64(1) {
			t.Fatalf("deleted_models = %v", body["deleted_models"])
		}
		if len(e.models.deleted) != 1 || e.models.deleted[0] != "m1" {
			t.Fatalf("deleted = %v", e.models.deleted)
		}
		if len(e.models.unset) != 1 || e.models.unset[0] != "m2" {
			t.Fatalf("unset = %v", e.models.unset)
		}
		urls := body["urls"].(map[string]any)
		if len(urls["model_urls"].([]any)) != 1 || urls["model_urls"].([]any)[0] != "s3://b/m1" ||
			urls["artifact_urls"].([]any)[0] != "s3://b/art" {
			t.Fatalf("urls = %v", urls)
		}
		if len(e.urls.calls) != 2 || e.urls.calls[1].urls[0] != "s3://b/img" {
			t.Fatalf("scheduled = %v", e.urls.calls)
		}
		if len(e.events.models) != 1 || e.events.models[0][0] != "m1" {
			t.Fatalf("model events = %v", e.events.models)
		}
	})

	t.Run("delete_output_models false only detaches", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusStopped})
		e.models.add("t1", ModelRef{ID: "m1"})
		body := okBody(t, e.call(t, "tasks.reset", map[string]any{"task": "t1", "delete_output_models": false, "delete_external_artifacts": false}))
		if body["deleted_models"] != float64(0) || len(e.models.deleted) != 0 || len(e.models.unset) != 1 {
			t.Fatalf("body = %v unset = %v", body, e.models.unset)
		}
		if len(e.urls.calls) != 0 {
			t.Fatal("urls must not be scheduled")
		}
	})

	t.Run("force guards published outputs and children", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusStopped})
		e.models.add("t1", ModelRef{ID: "m1", Ready: true})
		wantError(t, e.call(t, "tasks.reset", map[string]any{"task": "t1"}), 400, 123)
		okBody(t, e.call(t, "tasks.reset", map[string]any{"task": "t1", "force": true}))

		e = newEnv(t, &Task{ID: "t1", Status: StatusStopped})
		e.tasks.published = map[string]int64{"t1": 2}
		resp := e.call(t, "tasks.reset", map[string]any{"task": "t1"})
		wantError(t, resp, 400, 123)
		if resp.Message != "task cannot be deleted (has children, use force=True): task=t1, children=2" {
			t.Fatalf("message = %q", resp.Message)
		}
	})

	t.Run("events service is required", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusStopped})
		e.svc.events = nil
		wantError(t, e.call(t, "tasks.reset", map[string]any{"task": "t1"}), 500, 2)
	})
}

func TestResetMany(t *testing.T) {
	e := newEnv(t,
		&Task{ID: "a", Status: StatusQueued, Queue: "q1"},
		&Task{ID: "b", Status: StatusPublished},
		&Task{ID: "c", Status: StatusStopped},
	)
	e.queues.queues["q1"].Entries = []QueueEntry{{Task: "a"}}
	body := okBody(t, e.call(t, "tasks.reset_many", map[string]any{"ids": []any{"a", "b", "c"}, "return_file_urls": true}))
	succeeded := body["succeeded"].([]any)
	if len(succeeded) != 2 {
		t.Fatalf("succeeded = %v", succeeded)
	}
	first := succeeded[0].(map[string]any)
	if first["id"] != "a" || first["dequeued"] != true || first["urls"] == nil || first["deleted_models"] != float64(0) {
		t.Fatalf("first = %v", first)
	}
	if succeeded[1].(map[string]any)["dequeued"] != false {
		t.Fatalf("second = %v", succeeded[1])
	}
	failed := body["failed"].([]any)
	if len(failed) != 1 || failed[0].(map[string]any)["id"] != "b" {
		t.Fatalf("failed = %v", failed)
	}
	if len(e.events.deleted) != 1 || len(e.events.deleted[0]) != 2 {
		t.Fatalf("events deleted = %v", e.events.deleted)
	}

	plain := okBody(t, e.call(t, "tasks.reset_many", map[string]any{"ids": []any{"c"}, "force": true}))
	item := plain["succeeded"].([]any)[0].(map[string]any)
	if urls, ok := item["urls"].(map[string]any); !ok || len(urls) != 0 {
		t.Fatalf("urls without return_file_urls = %#v, want empty object", item["urls"])
	}
}

func TestRegister(t *testing.T) {
	reg := registry.New()
	if err := Register(reg, model.Dependencies{}); err != nil {
		t.Fatalf("register with nil clients: %v", err)
	}
	if NewRegistration().Register == nil {
		t.Fatal("registration has no register func")
	}

	count := map[string]int{}
	for _, ep := range reg.List() {
		count[ep.Name]++
		if !ep.Authorize {
			t.Fatalf("%s must be authorized", ep.Name)
		}
	}
	want := map[string]int{
		"tasks.stop": 2, "tasks.stop_many": 2, "tasks.stopped": 1, "tasks.started": 1, "tasks.failed": 1,
		"tasks.close": 1, "tasks.enqueue": 4, "tasks.enqueue_many": 3, "tasks.dequeue": 3,
		"tasks.dequeue_many": 3, "tasks.reset": 3, "tasks.reset_many": 2, "tasks.completed": 2, "tasks.ping": 1,
	}
	if len(count) != len(want) {
		t.Fatalf("registered %v", count)
	}
	for name, n := range want {
		if count[name] != n {
			t.Fatalf("%s registered %d times, want %d", name, count[name], n)
		}
	}
	if _, ok := reg.Resolve("tasks.completed", model.Version{Major: 2, Minor: 1}); ok {
		t.Fatal("tasks.completed must require 2.2")
	}
	if ep, ok := reg.Resolve("tasks.enqueue", model.Version{Major: 2, Minor: 20}); !ok || ep.MinVersion != (model.Version{Major: 2, Minor: 19}) {
		t.Fatalf("resolved %+v", ep)
	}

	handler, _ := reg.Resolve("tasks.stop", model.Version{Major: 2, Minor: 35})
	resp := handler.Handler(t.Context(), &model.Request{Identity: &model.Identity{CompanyID: "c"}, Data: map[string]any{"task": "x"}})
	if resp.Code != 500 {
		t.Fatalf("missing repositories must fail at call time, got %d", resp.Code)
	}
}
