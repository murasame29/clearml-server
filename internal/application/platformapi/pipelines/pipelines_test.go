package pipelines

import (
	"context"
	"errors"
	"testing"

	"github.com/clearml/clearml-server/internal/application/platformapi/apierr"
	"github.com/clearml/clearml-server/internal/application/platformapi/port"
	"github.com/clearml/clearml-server/internal/application/platformapi/testutil"
	"github.com/clearml/clearml-server/internal/model"
)

type fakeRepo struct {
	runs    []string
	renamed []string
}

func (f *fakeRepo) ControllerRunIDs(context.Context, string) ([]string, error) { return f.runs, nil }

func (f *fakeRepo) RenamePipelineTask(_ context.Context, taskID, projectID string) error {
	f.renamed = append(f.renamed, taskID+"@"+projectID)
	return nil
}

type fakeTasks struct {
	deleted    []string
	failures   map[string]error
	notDeleted map[string]bool
	opts       port.DeleteTaskOptions
	cleanups   map[string]port.CleanupResult
	eventsUser string

	hyperparams map[string]any
	enqueueArgs []string
	enqueued    bool
	fields      map[string]any
}

func (f *fakeTasks) CloneTask(_ context.Context, _, _, taskID string, h map[string]any) (port.ClonedTask, error) {
	f.hyperparams = h
	return port.ClonedTask{ID: "clone-of-" + taskID, Project: "proj"}, nil
}

func (f *fakeTasks) EnqueueTask(_ context.Context, _ string, _ *model.Identity, taskID, queueID, message, reason string) (bool, map[string]any, error) {
	f.enqueueArgs = []string{taskID, queueID, message, reason}
	return f.enqueued, map[string]any{"fields": f.fields}, nil
}

func (f *fakeTasks) DeleteTask(_ context.Context, _ string, _ *model.Identity, id string, opts port.DeleteTaskOptions) (port.DeleteOutcome, error) {
	f.opts = opts
	if err := f.failures[id]; err != nil {
		return port.DeleteOutcome{}, err
	}
	f.deleted = append(f.deleted, id)
	return port.DeleteOutcome{Deleted: !f.notDeleted[id], Cleanup: port.CleanupResult{UpdatedChildren: 1, DeletedModels: 2}}, nil
}

func (f *fakeTasks) DeleteTaskEvents(_ context.Context, _, user string, cleanups map[string]port.CleanupResult, _, _ bool) error {
	f.cleanups, f.eventsUser = cleanups, user
	return nil
}

type fakeWorkers struct{ watched map[string]bool }

func (f fakeWorkers) QueueHasWorkers(_ context.Context, _, queue string) (bool, error) {
	return f.watched[queue], nil
}

func newHarness(t *testing.T, repo *fakeRepo, tasks *fakeTasks) model.Registry {
	t.Helper()
	svc := &Service{Repo: repo, Tasks: tasks, Workers: fakeWorkers{watched: map[string]bool{"q-watched": true}}}
	return testutil.NewRegistry(t, svc.Register)
}

func call(t *testing.T, reg model.Registry, name string, data map[string]any) *model.Response {
	t.Helper()
	return testutil.Call(t, reg, name, testutil.Latest, &model.Request{Data: data})
}

func TestDeleteRuns(t *testing.T) {
	repo := &fakeRepo{runs: []string{"r1", "r2", "r3", "r4"}}
	tasks := &fakeTasks{
		failures:   map[string]error{"r2": apierr.InvalidTaskID("id", "r2")},
		notDeleted: map[string]bool{"r3": true},
	}
	reg := newHarness(t, repo, tasks)
	resp := call(t, reg, "pipelines.delete_runs", map[string]any{"project": "p", "ids": []any{"r1", "r2", "r3", "not-a-run"}})
	if resp.Code != 200 {
		t.Fatalf("code=%d msg=%q", resp.Code, resp.Message)
	}
	// r1 and r3 are deleted; a non-controller id is ignored; the failure for r2 is reported per item.
	data := testutil.Data(t, resp)
	succeeded, failed := data["succeeded"].([]any), data["failed"].([]any)
	if len(succeeded) != 2 || len(failed) != 1 {
		t.Fatalf("data %v", data)
	}
	first := succeeded[0].(map[string]any)
	if first["id"] != "r1" || first["deleted"] != true || first["updated_children"] != float64(1) || first["deleted_models"] != float64(2) {
		t.Fatalf("first %v", first)
	}
	if _, ok := first["urls"]; !ok || first["urls"] != nil {
		t.Fatalf("urls must be present and null: %v", first)
	}
	if succeeded[1].(map[string]any)["deleted"] != false {
		t.Fatalf("second %v", succeeded[1])
	}
	failure := failed[0].(map[string]any)
	errInfo := failure["error"].(map[string]any)
	if failure["id"] != "r2" || errInfo["codes"].([]any)[0] != float64(400) || errInfo["codes"].([]any)[1] != float64(101) {
		t.Fatalf("failure %v", failure)
	}
	if !tasks.opts.Force || !tasks.opts.DeleteOutputModels || !tasks.opts.IncludePipelineSteps || tasks.opts.MoveToTrash || tasks.opts.StatusReason != "Pipeline run deleted" {
		t.Fatalf("delete options %+v", tasks.opts)
	}
	if len(tasks.cleanups) != 1 || tasks.cleanups["r1"].DeletedModels != 2 || tasks.eventsUser != "user-1" {
		t.Fatalf("events cleanups %+v user=%q", tasks.cleanups, tasks.eventsUser)
	}
}

func TestDeleteRunsErrors(t *testing.T) {
	tests := []struct {
		name string
		runs []string
		data map[string]any
		code int
		sub  int
	}{
		{"cannot remove all runs", []string{"r1", "r2"}, map[string]any{"project": "p", "ids": []any{"r1", "r2"}}, 400, 160},
		{"no runs at all", nil, map[string]any{"project": "p", "ids": []any{"r1"}}, 400, 160},
		{"empty ids", []string{"r1"}, map[string]any{"project": "p", "ids": []any{}}, 400, 12},
		{"missing project", []string{"r1"}, map[string]any{"ids": []any{"r1"}}, 400, 12},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tasks := &fakeTasks{}
			resp := call(t, newHarness(t, &fakeRepo{runs: tt.runs}, tasks), "pipelines.delete_runs", tt.data)
			if resp.Code != tt.code || resp.Subcode != tt.sub || len(tasks.deleted) != 0 {
				t.Fatalf("got (%d,%d) deleted=%v", resp.Code, resp.Subcode, tasks.deleted)
			}
		})
	}
}

func TestDeleteRunsWithNoMatchingRunsReturnsEmptyResult(t *testing.T) {
	tasks := &fakeTasks{}
	reg := newHarness(t, &fakeRepo{runs: []string{"r1", "r2"}}, tasks)
	data := testutil.Data(t, call(t, reg, "pipelines.delete_runs", map[string]any{"project": "p", "ids": []any{"unknown"}}))
	if len(data["succeeded"].([]any)) != 0 || len(data["failed"].([]any)) != 0 || len(tasks.deleted) != 0 {
		t.Fatalf("data %v", data)
	}
}

func TestDeleteRunsPropagatesNonAPIErrors(t *testing.T) {
	tasks := &fakeTasks{failures: map[string]error{"r1": errors.New("mongo down")}}
	reg := newHarness(t, &fakeRepo{runs: []string{"r1", "r2"}}, tasks)
	resp := call(t, reg, "pipelines.delete_runs", map[string]any{"project": "p", "ids": []any{"r1"}})
	if resp.Code != 500 {
		t.Fatalf("code=%d", resp.Code)
	}
}

func TestStartPipeline(t *testing.T) {
	tests := []struct {
		name      string
		data      map[string]any
		enqueued  bool
		fields    map[string]any
		wantWatch any
		args      bool
	}{
		{"enqueued", map[string]any{"task": "t1", "queue": "q"}, true, nil, nil, false},
		{"args are sent as hyperparams", map[string]any{"task": "t1", "queue": "q", "args": []any{map[string]any{"name": "x", "value": "1"}}}, true, nil, nil, true},
		{"verified watched queue", map[string]any{"task": "t1", "queue": "q", "verify_watched_queue": true}, true, map[string]any{"execution.queue": "q-watched"}, true, false},
		{"verified unwatched queue", map[string]any{"task": "t1", "queue": "q", "verify_watched_queue": true}, true, map[string]any{"execution.queue": "q-other"}, false, false},
		{"not queued skips verification", map[string]any{"task": "t1", "queue": "q", "verify_watched_queue": true}, false, nil, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, tasks := &fakeRepo{}, &fakeTasks{enqueued: tt.enqueued, fields: tt.fields}
			resp := call(t, newHarness(t, repo, tasks), "pipelines.start_pipeline", tt.data)
			if resp.Code != 200 {
				t.Fatalf("code=%d msg=%q", resp.Code, resp.Message)
			}
			data := testutil.Data(t, resp)
			if data["pipeline"] != "clone-of-t1" || data["enqueued"] != tt.enqueued {
				t.Fatalf("data %v", data)
			}
			if got, ok := data["queue_watched"]; (tt.wantWatch == nil) == ok || (ok && got != tt.wantWatch) {
				t.Fatalf("queue_watched=%v present=%v, want %v", got, ok, tt.wantWatch)
			}
			if len(repo.renamed) != 1 || repo.renamed[0] != "clone-of-t1@proj" {
				t.Fatalf("renamed %v", repo.renamed)
			}
			if got := tasks.enqueueArgs; got[0] != "clone-of-t1" || got[1] != "q" || got[2] != "Starting pipeline" || got[3] != "" {
				t.Fatalf("enqueue args %v", got)
			}
			if tt.args {
				arg := tasks.hyperparams["Args"].(map[string]any)["x"].(map[string]any)
				if arg["section"] != "Args" || arg["name"] != "x" || arg["value"] != "1" {
					t.Fatalf("hyperparams %v", tasks.hyperparams)
				}
			} else if tasks.hyperparams != nil {
				t.Fatalf("unexpected hyperparams %v", tasks.hyperparams)
			}
		})
	}
}

func TestStartPipelineValidation(t *testing.T) {
	reg := newHarness(t, &fakeRepo{}, &fakeTasks{})
	for _, data := range []map[string]any{{"queue": "q"}, {"task": "t"}, {"task": "t", "queue": "q", "args": []any{map[string]any{"name": "x"}}}} {
		if resp := call(t, reg, "pipelines.start_pipeline", data); resp.Code != 400 || resp.Subcode != 12 {
			t.Fatalf("%v: got (%d,%d)", data, resp.Code, resp.Subcode)
		}
	}
}

func TestWithoutTaskOperationsReportsNotImplemented(t *testing.T) {
	reg := testutil.NewRegistry(t, func(r model.Registry) error { return Register(r, model.Dependencies{}) })
	if len(reg.List()) != 2 {
		t.Fatalf("registered %d endpoints", len(reg.List()))
	}
	resp := testutil.Call(t, reg, "pipelines.start_pipeline", testutil.Latest, &model.Request{Data: map[string]any{"task": "t", "queue": "q"}})
	if resp.Code != 500 {
		t.Fatalf("code=%d", resp.Code)
	}
}
