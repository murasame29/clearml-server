package tasklifecycle

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/registry"
	"github.com/clearml/clearml-server/internal/model"
)

var testNow = time.Date(2024, 5, 6, 7, 8, 9, 123000000, time.UTC)

type env struct {
	svc      *Service
	registry *registry.Registry
	tasks    *fakeTasks
	queues   *fakeQueues
	models   *fakeModels
	projects *fakeProjects
	events   *fakeEvents
	urls     *fakeURLs
	launches *fakeLaunches
}

func newEnv(t *testing.T, tasks ...*Task) *env {
	t.Helper()
	e := &env{
		tasks:    newFakeTasks(tasks...),
		queues:   newFakeQueues(&Queue{ID: "q1", Name: "default-q"}, &Queue{ID: "q2", Name: "other"}),
		models:   newFakeModels(),
		projects: &fakeProjects{projects: map[string]ProjectRef{"p1": {ID: "p1", Company: "acme"}, "pub": {ID: "pub"}}},
		events:   &fakeEvents{},
		urls:     &fakeURLs{},
		launches: newFakeLaunches(),
	}
	e.svc = NewService(Deps{
		Tasks: e.tasks, Queues: e.queues, Models: e.models, Projects: e.projects,
		Launches: e.launches, Events: e.events, URLs: e.urls,
		Config: DefaultConfig(), Clock: func() time.Time { return testNow },
	})
	e.registry = registry.New()
	if err := e.svc.register(e.registry); err != nil {
		t.Fatalf("register: %v", err)
	}
	return e
}

func (e *env) call(t *testing.T, name string, data map[string]any) *model.Response {
	t.Helper()
	ep, ok := e.registry.Resolve(name, model.Version{Major: 2, Minor: 35})
	if !ok {
		t.Fatalf("endpoint %s not registered", name)
	}
	req := &model.Request{
		EndpointName: name, Data: data,
		Identity: &model.Identity{UserID: "u1", CompanyID: "acme", UserName: "Jane"},
	}
	return ep.Handler(context.Background(), req)
}

func asMap(t *testing.T, v any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return out
}

func okBody(t *testing.T, resp *model.Response) map[string]any {
	t.Helper()
	if resp.Code != 200 {
		t.Fatalf("expected 200, got %d/%d: %s", resp.Code, resp.Subcode, resp.Message)
	}
	return asMap(t, resp.Data)
}

func wantError(t *testing.T, resp *model.Response, code, subcode int) {
	t.Helper()
	if resp.Code != code || resp.Subcode != subcode {
		t.Fatalf("expected error %d/%d, got %d/%d (%s)", code, subcode, resp.Code, resp.Subcode, resp.Message)
	}
}

func fieldsOf(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	f, ok := body["fields"].(map[string]any)
	if !ok {
		t.Fatalf("fields missing in %v", body)
	}
	return f
}

func TestSimpleStatusEndpoints(t *testing.T) {
	cases := []struct {
		name       string
		endpoint   string
		from       string
		to         string
		completed  bool
		wantErr    bool
		force      bool
		wantStatus string
	}{
		{name: "stopped from in_progress", endpoint: "tasks.stopped", from: StatusInProgress, to: StatusStopped, completed: true},
		{name: "stopped from created is invalid", endpoint: "tasks.stopped", from: StatusCreated, wantErr: true},
		{name: "stopped from created forced", endpoint: "tasks.stopped", from: StatusCreated, to: StatusStopped, completed: true, force: true},
		{name: "failed from in_progress", endpoint: "tasks.failed", from: StatusInProgress, to: StatusFailed, completed: true},
		{name: "failed from completed is invalid", endpoint: "tasks.failed", from: StatusCompleted, wantErr: true},
		{name: "close from stopped", endpoint: "tasks.close", from: StatusStopped, to: StatusClosed},
		{name: "close from published is invalid", endpoint: "tasks.close", from: StatusPublished, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, &Task{ID: "t1", Status: tc.from, Project: "p1"})
			resp := e.call(t, tc.endpoint, map[string]any{"task": "t1", "force": tc.force, "status_reason": "why", "status_message": "msg"})
			if tc.wantErr {
				wantError(t, resp, 400, 110)
				if got := e.tasks.tasks["t1"].Status; got != tc.from {
					t.Fatalf("status changed to %s", got)
				}
				return
			}
			body := okBody(t, resp)
			if body["updated"] != float64(1) {
				t.Fatalf("updated = %v", body["updated"])
			}
			fields := fieldsOf(t, body)
			if fields["status"] != tc.to || fields["status_reason"] != "why" || fields["status_message"] != "msg" || fields["last_changed_by"] != "u1" {
				t.Fatalf("unexpected fields %v", fields)
			}
			if fields["status_changed"] != "2024-05-06T07:08:09.123000+00:00" {
				t.Fatalf("status_changed = %v", fields["status_changed"])
			}
			if _, has := fields["completed"]; has != tc.completed {
				t.Fatalf("completed presence = %v, want %v", has, tc.completed)
			}
			if e.tasks.tasks["t1"].Status != tc.to {
				t.Fatalf("stored status = %s", e.tasks.tasks["t1"].Status)
			}
			if len(e.projects.touched) != 1 || e.projects.touched[0] != "p1" {
				t.Fatalf("project not touched: %v", e.projects.touched)
			}
		})
	}
}

func TestStatusEndpointErrors(t *testing.T) {
	e := newEnv(t, &Task{ID: "t1", Status: StatusCreated}, &Task{ID: "pub", Status: StatusCreated, Company: "public"})

	wantError(t, e.call(t, "tasks.close", map[string]any{}), 400, 12)
	wantError(t, e.call(t, "tasks.close", map[string]any{"task": 5}), 400, 12)
	wantError(t, e.call(t, "tasks.close", map[string]any{"task": "missing"}), 400, 101)
	wantError(t, e.call(t, "tasks.close", map[string]any{"task": "pub"}), 403, 21)

	e.tasks.changeErr = nil
	e.tasks.tasks["t1"].Status = StatusStopped
	// A concurrent change makes the conditional update match nothing.
	task, _ := e.tasks.GetByID(context.Background(), "t1")
	_, err := e.svc.changeStatus(context.Background(), statusChange{task: task, currentOverride: StatusCreated, newStatus: StatusQueued, force: true}, extras{})
	var apiErr *APIError
	if !asAPIError(err, &apiErr) || apiErr.Subcode != 121 {
		t.Fatalf("expected failed_changing_task_status, got %v", err)
	}

	resp := e.svc.handler(e.svc.simpleHandler(e.svc.Close))(context.Background(), &model.Request{Data: map[string]any{"task": "t1"}})
	wantError(t, resp, 401, 1)
}

func TestStarted(t *testing.T) {
	earlier := testNow.Add(-time.Hour)
	cases := []struct {
		name        string
		task        Task
		wantStarted bool
		wantMin     bool
		wantErr     int
	}{
		{name: "fresh start sets started and unsets completed", task: Task{ID: "t1", Status: StatusCreated}, wantStarted: true},
		{name: "restart of running task keeps min started", task: Task{ID: "t1", Status: StatusInProgress, Started: &earlier}, wantMin: true},
		{name: "in_progress without started sets started", task: Task{ID: "t1", Status: StatusInProgress}, wantStarted: true},
		{name: "invalid transition", task: Task{ID: "t1", Status: StatusPublished}, wantErr: 110},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			task := tc.task
			e := newEnv(t, &task)
			resp := e.call(t, "tasks.started", map[string]any{"task": "t1"})
			if tc.wantErr != 0 {
				wantError(t, resp, 400, tc.wantErr)
				return
			}
			body := okBody(t, resp)
			if body["started"] != float64(1) || body["updated"] != float64(1) {
				t.Fatalf("unexpected body %v", body)
			}
			fields := fieldsOf(t, body)
			if _, has := fields["started"]; has != tc.wantStarted {
				t.Fatalf("started in fields = %v", has)
			}
			upd := e.tasks.updates[0]
			if _, has := upd.Min["started"]; has != tc.wantMin {
				t.Fatalf("min started = %v", has)
			}
			if tc.wantStarted && (len(upd.Unset) != 2 || upd.Unset[0] != "completed" || upd.Unset[1] != "active_duration") {
				t.Fatalf("unset = %v", upd.Unset)
			}
		})
	}

	e := newEnv(t)
	resp := e.call(t, "tasks.started", map[string]any{"task": "nope"})
	wantError(t, resp, 400, 10)
	if resp.Message != "invalid object id: task=None" {
		t.Fatalf("message = %q", resp.Message)
	}
}

func TestCompleted(t *testing.T) {
	t.Run("without publish", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusInProgress})
		body := okBody(t, e.call(t, "tasks.completed", map[string]any{"task": "t1"}))
		if body["published"] != float64(0) || fieldsOf(t, body)["status"] != StatusCompleted {
			t.Fatalf("unexpected body %v", body)
		}
	})
	t.Run("publish publishes output model", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusInProgress, OutputModels: []string{"m1"}})
		e.models.add("t1", ModelRef{ID: "m1"})
		body := okBody(t, e.call(t, "tasks.completed", map[string]any{"task": "t1", "publish": true}))
		if body["published"] != float64(1) {
			t.Fatalf("published = %v", body["published"])
		}
		if fieldsOf(t, body)["status"] != StatusPublished {
			t.Fatalf("status = %v", fieldsOf(t, body)["status"])
		}
		if len(e.models.ready) != 1 || e.models.ready[0] != "m1" {
			t.Fatalf("model not published: %v", e.models.ready)
		}
		if e.tasks.tasks["t1"].Status != StatusPublished {
			t.Fatalf("stored status = %s", e.tasks.tasks["t1"].Status)
		}
	})
	t.Run("invalid transition", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusCreated})
		wantError(t, e.call(t, "tasks.completed", map[string]any{"task": "t1", "publish": true}), 400, 110)
	})
}

func TestPublishRestoresStatusOnFailure(t *testing.T) {
	e := newEnv(t, &Task{ID: "t1", Status: StatusStopped, OutputModels: []string{"m1"}})
	// Model not found by publishModel after listing: simulate by making the model ready between calls.
	e.models.byID["m1"] = ModelRef{ID: "m1"}
	e.tasks.changeErr = errBoom
	_, err := e.svc.publishTask(context.Background(), Actor{Company: "acme", UserID: "u1"}, "t1", false, "", "")
	if err == nil {
		t.Fatal("expected error")
	}
	if got := e.tasks.statusCalls; len(got) != 2 || got[0] != StatusPublishing || got[1] != StatusStopped {
		t.Fatalf("status calls = %v", got)
	}
	if e.tasks.tasks["t1"].Status != StatusStopped {
		t.Fatalf("status = %s", e.tasks.tasks["t1"].Status)
	}
}

func TestPing(t *testing.T) {
	e := newEnv(t, &Task{ID: "t1", Status: StatusInProgress})
	body := okBody(t, e.call(t, "tasks.ping", map[string]any{"task": "t1"}))
	if len(body) != 0 {
		t.Fatalf("body = %v", body)
	}
	if len(e.tasks.touched) != 1 || e.tasks.touched[0] != "t1" {
		t.Fatalf("touched = %v", e.tasks.touched)
	}
	wantError(t, e.call(t, "tasks.ping", map[string]any{}), 400, 12)
}

func TestStop(t *testing.T) {
	recent := testNow.Add(-time.Minute)
	stale := testNow.Add(-time.Hour)
	cases := []struct {
		name       string
		task       Task
		wantStatus string
		wantMsg    string
		launched   bool
	}{
		{name: "running with worker is only asked to stop", task: Task{ID: "t1", Status: StatusInProgress, LastWorker: "w", LastUpdate: &recent}, wantStatus: StatusInProgress, wantMsg: "stopping"},
		{name: "development task stops immediately", task: Task{ID: "t1", Status: StatusInProgress, LastWorker: "w", LastUpdate: &recent, SystemTags: []string{"development"}}, wantStatus: StatusStopped, wantMsg: "Stopped by Jane"},
		{name: "stale worker stops immediately", task: Task{ID: "t1", Status: StatusInProgress, LastWorker: "w", LastUpdate: &stale}, wantStatus: StatusStopped, wantMsg: "Stopped by Jane"},
		{name: "no worker stops immediately", task: Task{ID: "t1", Status: StatusInProgress}, wantStatus: StatusStopped, wantMsg: "Stopped by Jane"},
		{name: "queued task is dequeued and stopped", task: Task{ID: "t1", Status: StatusQueued, Queue: "q1"}, wantStatus: StatusStopped, wantMsg: "Stopped by Jane", launched: true},
		{name: "running Kueue task is stopped and its Job cancelled", task: Task{ID: "t1", Status: StatusInProgress, LastWorker: "w", LastUpdate: &recent}, wantStatus: StatusStopped, wantMsg: "Stopped by Jane", launched: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			task := tc.task
			e := newEnv(t, &task)
			if tc.launched {
				e.launches.active["t1"], e.launches.queue["t1"] = true, "q1"
			}
			body := okBody(t, e.call(t, "tasks.stop", map[string]any{"task": "t1", "status_reason": "r"}))
			fields := fieldsOf(t, body)
			if fields["status"] != tc.wantStatus || fields["status_message"] != tc.wantMsg || fields["status_reason"] != "r" {
				t.Fatalf("unexpected fields %v", fields)
			}
			if tc.launched && e.launches.queued("q1", "t1") {
				t.Fatal("launch request still active")
			}
		})
	}

	t.Run("invalid transition without force", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusCreated})
		wantError(t, e.call(t, "tasks.stop", map[string]any{"task": "t1"}), 400, 110)
		okBody(t, e.call(t, "tasks.stop", map[string]any{"task": "t1", "force": true}))
	})

	t.Run("pipeline steps are stopped with force", func(t *testing.T) {
		e := newEnv(t,
			&Task{ID: "c", Status: StatusInProgress, Type: "controller"},
			&Task{ID: "s1", Status: StatusCreated, Parent: "c"},
			&Task{ID: "s2", Status: StatusInProgress, Parent: "c"},
		)
		okBody(t, e.call(t, "tasks.stop", map[string]any{"task": "c", "include_pipeline_steps": true}))
		for _, id := range []string{"c", "s1", "s2"} {
			if got := e.tasks.tasks[id].Status; got != StatusStopped {
				t.Fatalf("%s status = %s", id, got)
			}
		}
	})
}

func TestStopMany(t *testing.T) {
	e := newEnv(t, &Task{ID: "a", Status: StatusInProgress}, &Task{ID: "b", Status: StatusCreated})
	body := okBody(t, e.call(t, "tasks.stop_many", map[string]any{"ids": []any{"a", "b", "zzz"}}))
	succeeded := body["succeeded"].([]any)
	failed := body["failed"].([]any)
	if len(succeeded) != 1 || succeeded[0].(map[string]any)["id"] != "a" || succeeded[0].(map[string]any)["updated"] != float64(1) {
		t.Fatalf("succeeded = %v", succeeded)
	}
	if len(failed) != 2 {
		t.Fatalf("failed = %v", failed)
	}
	first := failed[0].(map[string]any)
	errInfo := first["error"].(map[string]any)
	codes := errInfo["codes"].([]any)
	if first["id"] != "b" || codes[0] != float64(400) || codes[1] != float64(110) {
		t.Fatalf("first failure = %v", first)
	}
	if errInfo["data"].(map[string]any)["current_status"] != StatusCreated {
		t.Fatalf("failure data = %v", errInfo["data"])
	}
	if failed[1].(map[string]any)["error"].(map[string]any)["codes"].([]any)[1] != float64(101) {
		t.Fatalf("second failure = %v", failed[1])
	}

	wantError(t, e.call(t, "tasks.stop_many", map[string]any{"ids": []any{}}), 400, 12)
	wantError(t, e.call(t, "tasks.stop_many", map[string]any{}), 400, 12)
}
