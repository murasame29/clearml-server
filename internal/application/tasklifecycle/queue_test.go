package tasklifecycle

import (
	"testing"
	"time"
)

func TestEnqueue(t *testing.T) {
	t.Run("enqueue into queue by id", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusCreated, SystemTags: []string{"development", "x"}})
		body := okBody(t, e.call(t, "tasks.enqueue", map[string]any{"task": "t1", "queue": "q1"}))
		fields := fieldsOf(t, body)
		if body["queued"] != float64(1) || body["updated"] != float64(1) {
			t.Fatalf("body = %v", body)
		}
		if fields["status"] != StatusQueued || fields["enqueue_status"] != StatusCreated || fields["execution.queue"] != "q1" {
			t.Fatalf("fields = %v", fields)
		}
		if _, has := body["queue_watched"]; has {
			t.Fatal("queue_watched must be omitted unless requested")
		}
		stored := e.tasks.tasks["t1"]
		if stored.Status != StatusQueued || stored.Queue != "q1" || stored.EnqueueStatus != StatusCreated {
			t.Fatalf("stored = %+v", stored)
		}
		if len(stored.SystemTags) != 1 || stored.SystemTags[0] != "x" {
			t.Fatalf("development tag not removed: %v", stored.SystemTags)
		}
		if e.launches.seq["t1"] != 1 || e.launches.company["t1"] != "acme" {
			t.Fatalf("launch request = seq %d company %q", e.launches.seq["t1"], e.launches.company["t1"])
		}
		if !e.launches.queued("q1", "t1") {
			t.Fatal("task has no launch request")
		}
	})

	t.Run("unknown queue name is rejected, queues are not created on demand", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusCreated})
		wantError(t, e.call(t, "tasks.enqueue", map[string]any{"task": "t1", "queue_name": "brand-new"}), 400, 701)
		if got := e.tasks.tasks["t1"].Status; got != StatusCreated {
			t.Fatalf("status = %s", got)
		}
	})

	t.Run("existing queue name", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusCreated})
		okBody(t, e.call(t, "tasks.enqueue", map[string]any{"task": "t1", "queue_name": "other"}))
		if !e.launches.queued("q2", "t1") {
			t.Fatal("task not in q2")
		}
	})

	t.Run("queue and queue_name together", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusCreated})
		wantError(t, e.call(t, "tasks.enqueue", map[string]any{"task": "t1", "queue": "q1", "queue_name": "x"}), 400, 12)
	})

	t.Run("default queue", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusCreated})
		wantError(t, e.call(t, "tasks.enqueue", map[string]any{"task": "t1"}), 400, 707)
		e.queues.defaults = []Queue{{ID: "q1"}, {ID: "q2"}}
		wantError(t, e.call(t, "tasks.enqueue", map[string]any{"task": "t1"}), 400, 708)
		e.queues.defaults = []Queue{{ID: "q2"}}
		okBody(t, e.call(t, "tasks.enqueue", map[string]any{"task": "t1"}))
		if !e.launches.queued("q2", "t1") {
			t.Fatal("task not in default queue")
		}
	})

	t.Run("unknown queue reverts the status change", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusCreated})
		wantError(t, e.call(t, "tasks.enqueue", map[string]any{"task": "t1", "queue": "nope"}), 400, 701)
		if got := e.tasks.tasks["t1"].Status; got != StatusCreated {
			t.Fatalf("status = %s", got)
		}
	})

	t.Run("already queued in the target queue", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusQueued, Queue: "q1", EnqueueStatus: StatusStopped})
		e.launches.active["t1"], e.launches.queue["t1"] = true, "q1"
		wantError(t, e.call(t, "tasks.enqueue", map[string]any{"task": "t1", "queue": "q1"}), 400, 706)
		if got := e.tasks.tasks["t1"].Status; got != StatusQueued {
			t.Fatalf("status = %s", got)
		}
	})

	t.Run("requeue keeps the original enqueue status", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusQueued, Queue: "q1", EnqueueStatus: StatusStopped})
		e.launches.active["t1"], e.launches.queue["t1"], e.launches.seq["t1"] = true, "q1", 1
		body := okBody(t, e.call(t, "tasks.enqueue", map[string]any{"task": "t1", "queue": "q2"}))
		if fieldsOf(t, body)["enqueue_status"] != StatusStopped {
			t.Fatalf("fields = %v", body["fields"])
		}
		if e.launches.queued("q1", "t1") || !e.launches.queued("q2", "t1") || e.launches.seq["t1"] != 2 {
			t.Fatal("the request must move to q2 with a new sequence number")
		}
	})

	t.Run("invalid transition", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusCompleted})
		wantError(t, e.call(t, "tasks.enqueue", map[string]any{"task": "t1", "queue": "q1"}), 400, 110)
		okBody(t, e.call(t, "tasks.enqueue", map[string]any{"task": "t1", "queue": "q1", "force": true}))
	})

	t.Run("update_execution_queue false", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusCreated})
		wantError(t, e.call(t, "tasks.enqueue", map[string]any{"task": "t1", "queue": "q1", "update_execution_queue": false}), 400, 12)

		e = newEnv(t, &Task{ID: "t1", Status: StatusQueued, Queue: "q1", EnqueueStatus: StatusCreated})
		body := okBody(t, e.call(t, "tasks.enqueue", map[string]any{"task": "t1", "queue": "q2", "update_execution_queue": false}))
		if _, has := fieldsOf(t, body)["execution.queue"]; has {
			t.Fatal("execution.queue must not be returned")
		}
		if e.tasks.tasks["t1"].Queue != "q1" {
			t.Fatalf("execution queue changed to %s", e.tasks.tasks["t1"].Queue)
		}
	})

	t.Run("verify_watched_queue", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusCreated})
		body := okBody(t, e.call(t, "tasks.enqueue", map[string]any{"task": "t1", "queue": "q1", "verify_watched_queue": true}))
		if body["queue_watched"] != true {
			t.Fatalf("body = %v", body)
		}
		e = newEnv(t, &Task{ID: "t1", Status: StatusCreated, Queue: "q1"})
		wantError(t, e.call(t, "tasks.enqueue", map[string]any{"task": "t1", "queue": "q1", "verify_watched_queue": true, "update_execution_queue": false}), 400, 12)
	})

	t.Run("push failure reverts status", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusStopped})
		e.launches.err = errBoom
		resp := e.call(t, "tasks.enqueue", map[string]any{"task": "t1", "queue": "q1"})
		if resp.Code != 500 {
			t.Fatalf("code = %d", resp.Code)
		}
		if got := e.tasks.tasks["t1"].Status; got != StatusStopped {
			t.Fatalf("status = %s", got)
		}
	})
}

func TestEnqueueMany(t *testing.T) {
	e := newEnv(t,
		&Task{ID: "a", Status: StatusCreated},
		&Task{ID: "b", Status: StatusCompleted},
		&Task{ID: "c", Status: StatusCreated, Project: "nope"},
	)
	body := okBody(t, e.call(t, "tasks.enqueue_many", map[string]any{
		"ids": []any{"a", "b", "c"}, "queue": "q1", "validate_tasks": true, "verify_watched_queue": true,
	}))
	succeeded := body["succeeded"].([]any)
	if len(succeeded) != 1 {
		t.Fatalf("succeeded = %v", succeeded)
	}
	item := succeeded[0].(map[string]any)
	if item["id"] != "a" || item["queued"] != true || item["updated"] != float64(1) {
		t.Fatalf("item = %v", item)
	}
	if body["queue_watched"] != true {
		t.Fatalf("queue_watched = %v", body["queue_watched"])
	}
	failed := body["failed"].([]any)
	if len(failed) != 2 {
		t.Fatalf("failed = %v", failed)
	}
	codes := failed[1].(map[string]any)["error"].(map[string]any)["codes"].([]any)
	if codes[1] != float64(401) {
		t.Fatalf("expected invalid project id, got %v", codes)
	}
	if got := e.tasks.tasks["c"].Status; got != StatusCreated {
		t.Fatalf("validation must precede the status change, got %s", got)
	}
}

func TestValidateTask(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	cases := []struct {
		name    string
		task    Task
		subcode int
	}{
		{name: "valid", task: Task{Company: "acme", Project: "p1", Parent: "__DELETED__x"}},
		{name: "missing parent", task: Task{Company: "acme", Parent: "ghost"}, subcode: 101},
		{name: "missing project", task: Task{Company: "acme", Project: "ghost"}, subcode: 401},
		{name: "public project", task: Task{Company: "acme", Project: "pub"}, subcode: 21},
		{name: "missing input model", task: Task{Company: "acme", InputModels: []string{"nm"}}, subcode: 201},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := e.svc.validateTask(ctx, &tc.task)
			if tc.subcode == 0 {
				if err != nil {
					t.Fatalf("unexpected error %v", err)
				}
				return
			}
			var apiErr *APIError
			if !asAPIError(err, &apiErr) || apiErr.Subcode != tc.subcode {
				t.Fatalf("expected subcode %d, got %v", tc.subcode, err)
			}
		})
	}
}

func TestDequeue(t *testing.T) {
	t.Run("queued task goes back to its enqueue status", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusQueued, Queue: "q1", EnqueueStatus: StatusStopped})
		e.launches.active["t1"], e.launches.queue["t1"] = true, "q1"
		body := okBody(t, e.call(t, "tasks.dequeue", map[string]any{"task": "t1", "status_reason": "r"}))
		fields := fieldsOf(t, body)
		if body["dequeued"] != float64(1) || body["updated"] != float64(1) || fields["status"] != StatusStopped {
			t.Fatalf("body = %v", body)
		}
		if v, has := fields["enqueue_status"]; !has || v != nil {
			t.Fatalf("enqueue_status = %v (present %v)", v, has)
		}
		if e.launches.queued("q1", "t1") {
			t.Fatal("task still queued")
		}
	})

	t.Run("defaults to created", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusQueued, Queue: "q1"})
		e.launches.active["t1"], e.launches.queue["t1"] = true, "q1"
		body := okBody(t, e.call(t, "tasks.dequeue", map[string]any{"task": "t1"}))
		if fieldsOf(t, body)["status"] != StatusCreated {
			t.Fatalf("body = %v", body)
		}
	})

	t.Run("explicit new status", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusQueued, Queue: "q1"})
		e.launches.active["t1"], e.launches.queue["t1"] = true, "q1"
		body := okBody(t, e.call(t, "tasks.dequeue", map[string]any{"task": "t1", "new_status": "stopped"}))
		if fieldsOf(t, body)["status"] != StatusStopped {
			t.Fatalf("body = %v", body)
		}
		wantError(t, e.call(t, "tasks.dequeue", map[string]any{"task": "t1", "new_status": "bogus"}), 400, 12)
	})

	t.Run("task not queued is a no-op", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusCreated})
		body := okBody(t, e.call(t, "tasks.dequeue", map[string]any{"task": "t1"}))
		if body["updated"] != float64(0) || body["dequeued"] != float64(1) || len(fieldsOf(t, body)) != 0 {
			t.Fatalf("body = %v", body)
		}
		if e.tasks.tasks["t1"].Status != StatusCreated {
			t.Fatal("status changed")
		}
	})

	t.Run("remove from all queues", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusQueued, Queue: "q1"})
		e.launches.active["t1"], e.launches.queue["t1"] = true, "q1"
		e.launches.active["t1"], e.launches.queue["t1"] = true, "q2"
		okBody(t, e.call(t, "tasks.dequeue", map[string]any{"task": "t1", "remove_from_all_queues": true}))
		if e.launches.queued("q1", "t1") || e.launches.queued("q2", "t1") {
			t.Fatal("task still queued")
		}
	})

	t.Run("queue lost the task", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusQueued, Queue: "q1"})
		body := okBody(t, e.call(t, "tasks.dequeue", map[string]any{"task": "t1"}))
		if fieldsOf(t, body)["status"] != StatusCreated {
			t.Fatalf("body = %v", body)
		}
	})

	t.Run("unknown task is rejected and leaves foreign launches alone", func(t *testing.T) {
		e := newEnv(t)
		e.launches.active["ghost"], e.launches.queue["ghost"] = true, "q1"
		if resp := e.call(t, "tasks.dequeue", map[string]any{"task": "ghost"}); resp.Code == 200 {
			t.Fatalf("status = %d, want an error", resp.Code)
		}
		if !e.launches.queued("q1", "ghost") {
			t.Fatal("foreign launch was cancelled")
		}
	})

	t.Run("in_progress task returns to created", func(t *testing.T) {
		e := newEnv(t, &Task{ID: "t1", Status: StatusInProgress})
		body := okBody(t, e.call(t, "tasks.dequeue", map[string]any{"task": "t1"}))
		if fieldsOf(t, body)["status"] != StatusCreated {
			t.Fatalf("body = %v", body)
		}
	})
}

func TestDequeueMany(t *testing.T) {
	e := newEnv(t,
		&Task{ID: "a", Status: StatusQueued, Queue: "q1"},
		&Task{ID: "b", Status: StatusCreated},
		&Task{ID: "pub", Status: StatusCreated, Company: "public"},
	)
	e.launches.active["a"], e.launches.queue["a"] = true, "q1"
	body := okBody(t, e.call(t, "tasks.dequeue_many", map[string]any{"ids": []any{"a", "b", "pub"}}))
	succeeded := body["succeeded"].([]any)
	if len(succeeded) != 2 {
		t.Fatalf("succeeded = %v", succeeded)
	}
	for _, item := range succeeded {
		if item.(map[string]any)["dequeued"] != true {
			t.Fatalf("item = %v", item)
		}
	}
	failed := body["failed"].([]any)
	if len(failed) != 1 || failed[0].(map[string]any)["error"].(map[string]any)["codes"].([]any)[1] != float64(21) {
		t.Fatalf("failed = %v", failed)
	}
}

func TestDequeueFromQueueNonSilent(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	var apiErr *APIError
	_, err := e.svc.dequeueFromQueue(ctx, Actor{Company: "c"}, &Task{ID: "t", Status: StatusCreated}, false)
	if !asAPIError(err, &apiErr) || apiErr.Subcode != 101 {
		t.Fatalf("expected invalid task id, got %v", err)
	}
	_, err = e.svc.dequeueFromQueue(ctx, Actor{Company: "c"}, &Task{ID: "t", Status: StatusQueued}, false)
	if !asAPIError(err, &apiErr) || apiErr.Subcode != 11 {
		t.Fatalf("expected missing required fields, got %v", err)
	}
}

func TestIsRunByWorker(t *testing.T) {
	e := newEnv(t)
	recent := testNow.Add(-599 * time.Second)
	old := testNow.Add(-600 * time.Second)
	cases := []struct {
		name string
		task Task
		want bool
	}{
		{"no worker", Task{LastUpdate: &recent}, false},
		{"no update", Task{LastWorker: "w"}, false},
		{"within timeout", Task{LastWorker: "w", LastUpdate: &recent}, true},
		{"at timeout", Task{LastWorker: "w", LastUpdate: &old}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := e.svc.isRunByWorker(&tc.task); got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

func TestFailActive(t *testing.T) {
	actor := Actor{Company: "acme", UserID: "__launcher__"}
	for _, status := range []string{StatusQueued, StatusInProgress} {
		e := newEnv(t, &Task{ID: "t1", Company: "acme", Status: status})
		changed, err := e.svc.FailActive(t.Context(), actor, "t1", "job failed", "boom")
		if err != nil || !changed {
			t.Fatalf("%s: changed=%v err=%v", status, changed, err)
		}
		if got := e.tasks.tasks["t1"]; got.Status != StatusFailed {
			t.Fatalf("%s: status = %s", status, got.Status)
		}
	}
	for _, status := range []string{StatusCompleted, StatusStopped, StatusFailed} {
		e := newEnv(t, &Task{ID: "t1", Company: "acme", Status: status})
		changed, err := e.svc.FailActive(t.Context(), actor, "t1", "job ended", "x")
		if err != nil || changed || e.tasks.tasks["t1"].Status != status {
			t.Fatalf("%s must be left alone: changed=%v err=%v status=%s", status, changed, err, e.tasks.tasks["t1"].Status)
		}
	}
	e := newEnv(t)
	if changed, err := e.svc.FailActive(t.Context(), actor, "ghost", "r", "m"); err != nil || changed {
		t.Fatalf("unknown task: changed=%v err=%v", changed, err)
	}
}

func TestDequeueCancelsTheLaunchRequest(t *testing.T) {
	e := newEnv(t, &Task{ID: "t1", Status: StatusQueued, Queue: "q1"})
	e.launches.active["t1"], e.launches.queue["t1"] = true, "q1"
	body := okBody(t, e.call(t, "tasks.dequeue", map[string]any{"task": "t1"}))
	if body["dequeued"] != float64(1) || e.launches.queued("q1", "t1") {
		t.Fatalf("body = %v active = %v", body, e.launches.active)
	}
}

func TestAgentStartDequeueKeepsTheJob(t *testing.T) {
	e := newEnv(t, &Task{ID: "t1", Status: StatusQueued, Queue: "q1", EnqueueStatus: StatusCreated})
	e.launches.active["t1"], e.launches.queue["t1"] = true, "q1"
	body := okBody(t, e.call(t, "tasks.dequeue", map[string]any{"task": "t1", "new_status": "in_progress"}))
	if fieldsOf(t, body)["status"] != StatusInProgress || body["updated"] != float64(1) {
		t.Fatalf("body = %v", body)
	}
	if !e.launches.queued("q1", "t1") {
		t.Fatal("the agent's own dequeue removed the Job it runs in")
	}
}

func TestCancelIgnoresRequestsOfOtherCompanies(t *testing.T) {
	e := newEnv(t)
	if err := e.launches.Request(t.Context(), "owner", "t1", "q1"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := e.launches.Cancel(t.Context(), "intruder", "t1"); ok || !e.launches.active["t1"] {
		t.Fatal("a company cancelled the request of another company")
	}
	if ok, _ := e.launches.Cancel(t.Context(), "owner", "t1"); !ok {
		t.Fatal("the owner must cancel its request")
	}
}
