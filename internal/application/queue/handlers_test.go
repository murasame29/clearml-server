package queue

import (
	"context"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/queue/domain"
	"github.com/clearml/clearml-server/internal/application/registry"
	"github.com/clearml/clearml-server/internal/model"
)

const company = "comp"

var fixedNow = time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)

type env struct {
	svc     *Service
	queues  *fakeQueues
	tasks   *fakeTasks
	metrics *fakeMetrics
	scroll  *fakeScroll
}

func newEnv(qs []domain.Queue, ts ...domain.TaskRef) *env {
	e := &env{
		queues:  newFakeQueues(qs...),
		tasks:   newFakeTasks(ts...),
		metrics: &fakeMetrics{},
		scroll:  &fakeScroll{positions: map[string]int{}},
	}
	ids := 0
	e.svc = &Service{
		Queues: e.queues, Tasks: e.tasks, Metrics: e.metrics, Scroll: e.scroll,
		Now:   func() time.Time { return fixedNow },
		NewID: func() string { ids++; return "gen" + string(rune('0'+ids)) },
	}
	return e
}

func entries(tasks ...string) []domain.Entry {
	out := make([]domain.Entry, len(tasks))
	for i, t := range tasks {
		out[i] = domain.Entry{Task: t, Added: fixedNow.Add(-time.Duration(10*(i+1)) * time.Second)}
	}
	return out
}

func baseQueue(id string, tasks ...string) domain.Queue {
	return domain.Queue{ID: id, Name: "queue-" + id, Company: company, Created: fixedNow, Entries: entries(tasks...)}
}

func (e *env) call(t *testing.T, name string, version model.Version, data map[string]any) *model.Response {
	t.Helper()
	for _, ep := range e.svc.Endpoints() {
		if ep.Name == name {
			req := &model.Request{
				EndpointName: name, Data: data, RequestedVersion: version,
				Identity: &model.Identity{UserID: "user1", CompanyID: company},
			}
			return ep.Handler(context.Background(), req)
		}
	}
	t.Fatalf("endpoint %s not registered", name)
	return nil
}

var v235 = model.Version{Major: 2, Minor: 35}

func (e *env) ok(t *testing.T, name string, data map[string]any) map[string]any {
	t.Helper()
	resp := e.call(t, name, v235, data)
	if resp.Code != http.StatusOK {
		t.Fatalf("%s: unexpected error %d/%d %s", name, resp.Code, resp.Subcode, resp.Message)
	}
	out, _ := resp.Data.(map[string]any)
	return out
}

func (e *env) fail(t *testing.T, name string, data map[string]any, subcode int) *model.Response {
	t.Helper()
	resp := e.call(t, name, v235, data)
	if resp.Code != http.StatusBadRequest || resp.Subcode != subcode {
		t.Fatalf("%s: want 400/%d, got %d/%d %s", name, subcode, resp.Code, resp.Subcode, resp.Message)
	}
	return resp
}

func TestRegisterWithoutClients(t *testing.T) {
	reg := registry.New()
	if err := NewRegistration().Register(reg, model.Dependencies{}); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := Register(registry.New(), model.Dependencies{}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	wantMin := map[string]model.Version{
		"queues.get_by_id": {Major: 2, Minor: 4}, "queues.get_next_task": {Major: 1},
		"queues.clear_queue": {Major: 1}, "queues.move_task_to_queue": {Major: 1},
		"queues.add_or_update_metadata": {Major: 2, Minor: 13}, "queues.peek_task": {Major: 2, Minor: 15},
		"queues.get_num_entries": {Major: 2, Minor: 15}, "queues.get_queue_metrics": {Major: 2, Minor: 4},
	}
	got := map[string]model.Version{}
	for _, ep := range reg.List() {
		got[ep.Name] = ep.MinVersion
	}
	if len(got) != 21 {
		t.Fatalf("want 21 endpoints, got %d", len(got))
	}
	for name, v := range wantMin {
		if got[name] != v {
			t.Errorf("%s min version = %v, want %v", name, got[name], v)
		}
	}
	// handlers fail at call time without repositories
	ep, _ := reg.Resolve("queues.get_by_id", v235)
	resp := ep.Handler(context.Background(), &model.Request{Data: map[string]any{"queue": "q"}, Identity: &model.Identity{CompanyID: company}})
	if resp.Code != http.StatusInternalServerError {
		t.Errorf("want 500 without repositories, got %d", resp.Code)
	}
}

func TestGetByIDAndErrors(t *testing.T) {
	q := baseQueue("q1", "t1", "t2")
	q.Tags, q.SystemTags = []string{"b", "a"}, []string{"default"}
	q.Metadata = map[string]domain.MetadataItem{"a%2Eb": {Key: "a.b", Type: "str", Value: "v"}}
	e := newEnv([]domain.Queue{q})

	out := e.ok(t, "queues.get_by_id", map[string]any{"queue": "q1"})
	doc := out["queue"].(map[string]any)
	if doc["id"] != "q1" || doc["name"] != "queue-q1" || doc["company"] != company {
		t.Errorf("unexpected doc: %v", doc)
	}
	if !reflect.DeepEqual(doc["tags"], []string{"a", "b"}) {
		t.Errorf("tags not sorted: %v", doc["tags"])
	}
	if got := len(doc["entries"].([]any)); got != 2 {
		t.Errorf("entries = %d", got)
	}
	if _, ok := doc["metadata"].(map[string]any)["a.b"]; !ok {
		t.Errorf("metadata key not unescaped: %v", doc["metadata"])
	}

	limited := e.ok(t, "queues.get_by_id", map[string]any{"queue": "q1", "max_task_entries": float64(1)})
	if got := len(limited["queue"].(map[string]any)["entries"].([]any)); got != 1 {
		t.Errorf("max_task_entries ignored: %d", got)
	}

	old := e.call(t, "queues.get_by_id", model.Version{Major: 2, Minor: 4}, map[string]any{"queue": "q1"})
	if md := old.Data.(map[string]any)["queue"].(map[string]any)["metadata"]; !reflect.DeepEqual(md, []any{}) {
		t.Errorf("old clients expect empty metadata list, got %v", md)
	}

	resp := e.fail(t, "queues.get_by_id", map[string]any{"queue": "nope"}, 701)
	if resp.Message != "invalid queue id: id=nope, company=comp" {
		t.Errorf("message = %q", resp.Message)
	}
	missing := e.fail(t, "queues.get_by_id", map[string]any{}, 12)
	if missing.Message != "validation error (data must contain ['queue'] properties)" {
		t.Errorf("message = %q", missing.Message)
	}
	e.fail(t, "queues.get_by_id", map[string]any{"queue": 5}, 12)
}

func TestGetDefault(t *testing.T) {
	def := baseQueue("d1")
	def.SystemTags = []string{"default"}
	e := newEnv([]domain.Queue{def, baseQueue("q2")})
	out := e.ok(t, "queues.get_default", nil)
	if out["id"] != "d1" || out["name"] != "queue-d1" {
		t.Errorf("unexpected default: %v", out)
	}

	none := newEnv([]domain.Queue{baseQueue("q2")})
	none.fail(t, "queues.get_default", nil, 707)

	second := baseQueue("d2")
	second.SystemTags = []string{"default"}
	multi := newEnv([]domain.Queue{def, second})
	resp := multi.fail(t, "queues.get_default", nil, 708)
	if resp.Message != "more than one queue is tagged as the default queue for this company: queues=(d1, d2)" {
		t.Errorf("message = %q", resp.Message)
	}
}

func TestCreateUpdateDelete(t *testing.T) {
	e := newEnv(nil)
	out := e.ok(t, "queues.create", map[string]any{
		"name": " my-queue ", "tags": []any{"x"},
		"metadata": map[string]any{"k.1": map[string]any{"key": "k.1", "type": "str", "value": "v"}},
	})
	id := out["id"].(string)
	q := e.queues.queues[id]
	if q == nil || q.Name != "my-queue" || q.Company != company || !q.Created.Equal(fixedNow) {
		t.Fatalf("queue not stored correctly: %+v", q)
	}
	if _, ok := q.Metadata["k%2E1"]; !ok {
		t.Errorf("metadata key not escaped: %v", q.Metadata)
	}
	e.fail(t, "queues.create", map[string]any{"name": "my-queue"}, 801)
	e.fail(t, "queues.create", map[string]any{"name": "ab"}, 800)
	e.fail(t, "queues.create", map[string]any{"name": "valid", "tags": []any{"__$not"}}, 16)

	up := e.ok(t, "queues.update", map[string]any{"queue": id, "name": "renamed", "tags": []any{"z"}, "ignored": 1})
	if up["updated"] != 1 {
		t.Errorf("updated = %v", up["updated"])
	}
	fields := up["fields"].(map[string]any)
	if fields["name"] != "renamed" || !reflect.DeepEqual(fields["tags"], []string{"z"}) {
		t.Errorf("fields = %v", fields)
	}
	e.fail(t, "queues.update", map[string]any{"queue": "missing", "name": "abc"}, 701)

	e.ok(t, "queues.delete", map[string]any{"queue": id})
	if e.queues.queues[id] != nil {
		t.Error("queue not deleted")
	}
}

func TestDeleteNonEmptyQueue(t *testing.T) {
	e := newEnv([]domain.Queue{baseQueue("q1", "t1", "t2")},
		domain.TaskRef{ID: "t1", Company: company, Status: "queued", EnqueueStatus: "created"},
		domain.TaskRef{ID: "t2", Company: company, Status: "queued"})
	e.tasks.execQueue["t1"] = "q1"
	resp := e.fail(t, "queues.delete", map[string]any{"queue": "q1"}, 702)
	if resp.Message != "queue is not empty (use force=true to delete): id=q1" {
		t.Errorf("message = %q", resp.Message)
	}
	e.ok(t, "queues.delete", map[string]any{"queue": "q1", "force": true})
	if e.queues.queues["q1"] != nil {
		t.Error("queue not deleted")
	}
	if !reflect.DeepEqual(e.tasks.resets, []string{"t1"}) {
		t.Errorf("only tasks bound to the queue are reset: %v", e.tasks.resets)
	}
}

func TestAddTask(t *testing.T) {
	e := newEnv([]domain.Queue{baseQueue("q1")}, domain.TaskRef{ID: "t1", Company: company, Status: "created"})
	if out := e.ok(t, "queues.add_task", map[string]any{"queue": "q1", "task": "t1"}); out["added"] != 1 {
		t.Errorf("added = %v", out["added"])
	}
	if e.tasks.execQueue["t1"] != "q1" {
		t.Error("execution queue not updated")
	}
	if len(e.metrics.recorded) != 1 || len(e.metrics.recorded[0][0].Entries) != 1 {
		t.Errorf("metrics not recorded after add: %v", e.metrics.recorded)
	}
	resp := e.fail(t, "queues.add_task", map[string]any{"queue": "q1", "task": "t1"}, 706)
	if resp.Message != "failed adding task to queue since task is already queued: task=t1" {
		t.Errorf("message = %q", resp.Message)
	}
	e.fail(t, "queues.add_task", map[string]any{"queue": "none", "task": "t2"}, 701)

	e.ok(t, "queues.add_task", map[string]any{"queue": "q1", "task": "t2", "update_execution_queue": false})
	if _, set := e.tasks.execQueue["t2"]; set {
		t.Error("execution queue must not change when update_execution_queue=false")
	}
}

func TestRemoveTask(t *testing.T) {
	e := newEnv([]domain.Queue{baseQueue("q1", "t1", "t2")},
		domain.TaskRef{ID: "t1", Company: company, Status: "queued", EnqueueStatus: "created"})
	e.tasks.execQueue["t1"] = "q1"
	out := e.ok(t, "queues.remove_task", map[string]any{"queue": "q1", "task": "t1", "update_task_status": true})
	if out["removed"] != 1 {
		t.Errorf("removed = %v", out["removed"])
	}
	if e.tasks.tasks["t1"].Status != "created" {
		t.Errorf("task status = %s", e.tasks.tasks["t1"].Status)
	}
	e.fail(t, "queues.remove_task", map[string]any{"queue": "q1", "task": "t1"}, 703)
}

func TestClearQueue(t *testing.T) {
	e := newEnv([]domain.Queue{baseQueue("q1", "t1", "t2"), baseQueue("empty")},
		domain.TaskRef{ID: "t1", Company: company, Status: "queued"})
	e.tasks.execQueue["t1"] = "q1"
	out := e.ok(t, "queues.clear_queue", map[string]any{"queue": "q1"})
	if !reflect.DeepEqual(out["removed_tasks"], []string{"t1"}) {
		t.Errorf("removed_tasks = %v", out["removed_tasks"])
	}
	if len(e.queues.queues["q1"].Entries) != 0 {
		t.Error("entries not cleared")
	}
	out = e.ok(t, "queues.clear_queue", map[string]any{"queue": "empty"})
	if !reflect.DeepEqual(out["removed_tasks"], []string{}) {
		t.Errorf("removed_tasks = %#v", out["removed_tasks"])
	}
	e.fail(t, "queues.clear_queue", map[string]any{"queue": "none"}, 701)
}

func TestGetNextTask(t *testing.T) {
	e := newEnv([]domain.Queue{baseQueue("q1", "t1", "t2"), baseQueue("empty")},
		domain.TaskRef{ID: "t1", Company: "owner", User: "u9", Status: "stopped"})
	out := e.ok(t, "queues.get_next_task", map[string]any{"queue": "q1", "get_task_info": true})
	entry := out["entry"].(map[string]any)
	if entry["task"] != "t1" || entry["added"] == nil {
		t.Errorf("entry = %v", entry)
	}
	if !reflect.DeepEqual(out["task_info"], map[string]any{"company": "owner", "user": "u9"}) {
		t.Errorf("task_info = %v", out["task_info"])
	}
	if e.tasks.tasks["t1"].Status != "queued" {
		t.Error("stopped task must be restored to queued")
	}
	if len(e.queues.queues["q1"].Entries) != 1 {
		t.Error("entry not popped")
	}
	if len(e.metrics.recorded) != 1 {
		t.Error("metrics not recorded")
	}

	if out := e.ok(t, "queues.get_next_task", map[string]any{"queue": "empty"}); len(out) != 0 {
		t.Errorf("empty queue must return no data, got %v", out)
	}
	// requested task is not at the head
	if out := e.ok(t, "queues.get_next_task", map[string]any{"queue": "q1", "task": "other"}); len(out) != 0 {
		t.Errorf("mismatching task must return no data, got %v", out)
	}
	if len(e.queues.queues["q1"].Entries) != 1 {
		t.Error("queue must stay untouched on task mismatch")
	}
	e.fail(t, "queues.get_next_task", map[string]any{"queue": "none"}, 701)
	e.fail(t, "queues.get_next_task", map[string]any{"queue": "none", "task": "t"}, 701)
}

func positions(q *domain.Queue) []string { return entryTasks(q.Entries) }

func TestMoveTaskInQueue(t *testing.T) {
	tests := []struct {
		name, endpoint string
		data           map[string]any
		task           string
		wantPos        int
		wantOrder      []string
	}{
		{"forward", "queues.move_task_forward", map[string]any{"count": float64(1)}, "c", 1, []string{"a", "c", "b", "d"}},
		{"forward by two", "queues.move_task_forward", map[string]any{"count": float64(2)}, "c", 0, []string{"c", "a", "b", "d"}},
		{"forward default count", "queues.move_task_forward", nil, "c", 1, []string{"a", "c", "b", "d"}},
		{"forward clamps", "queues.move_task_forward", map[string]any{"count": float64(10)}, "c", 0, []string{"c", "a", "b", "d"}},
		{"backward", "queues.move_task_backward", map[string]any{"count": float64(1)}, "b", 2, []string{"a", "c", "b", "d"}},
		{"front", "queues.move_task_to_front", nil, "d", 0, []string{"d", "a", "b", "c"}},
		{"back", "queues.move_task_to_back", nil, "a", 3, []string{"b", "c", "d", "a"}},
		{"already last", "queues.move_task_to_back", nil, "d", 3, []string{"a", "b", "c", "d"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv([]domain.Queue{baseQueue("q1", "a", "b", "c", "d")})
			data := map[string]any{"queue": "q1", "task": tt.task}
			for k, v := range tt.data {
				data[k] = v
			}
			out := e.ok(t, tt.endpoint, data)
			if out["position"] != tt.wantPos {
				t.Errorf("position = %v, want %d", out["position"], tt.wantPos)
			}
			if got := positions(e.queues.queues["q1"]); !reflect.DeepEqual(got, tt.wantOrder) {
				t.Errorf("order = %v, want %v", got, tt.wantOrder)
			}
		})
	}
	e := newEnv([]domain.Queue{baseQueue("q1", "a")})
	e.fail(t, "queues.move_task_to_front", map[string]any{"queue": "q1", "task": "zzz"}, 703)
}

func TestMoveTaskToQueue(t *testing.T) {
	e := newEnv([]domain.Queue{baseQueue("src", "t1"), baseQueue("dst")})
	out := e.ok(t, "queues.move_task_to_queue", map[string]any{"queue": "src", "task": "t1", "target_queue": "dst"})
	if out["moved"] != 1 {
		t.Errorf("moved = %v", out["moved"])
	}
	if len(e.queues.queues["src"].Entries) != 0 || len(e.queues.queues["dst"].Entries) != 1 {
		t.Error("task not moved")
	}
	if e.tasks.execQueue["t1"] != "dst" {
		t.Error("execution queue not updated")
	}

	// failing target puts the task back
	back := newEnv([]domain.Queue{baseQueue("src", "t1")})
	back.fail(t, "queues.move_task_to_queue", map[string]any{"queue": "src", "task": "t1", "target_queue": "missing"}, 701)
	if len(back.queues.queues["src"].Entries) != 1 {
		t.Error("task must return to the source queue")
	}
	back.fail(t, "queues.move_task_to_queue", map[string]any{"queue": "src", "task": "zz", "target_queue": "x"}, 703)
}

func TestPeekAndCount(t *testing.T) {
	e := newEnv([]domain.Queue{baseQueue("q1", "t1", "t2"), baseQueue("empty")})
	if out := e.ok(t, "queues.peek_task", map[string]any{"queue": "q1"}); out["task"] != "t1" {
		t.Errorf("peek = %v", out)
	}
	if out := e.ok(t, "queues.peek_task", map[string]any{"queue": "empty"}); out["task"] != nil {
		t.Errorf("peek empty = %v", out)
	}
	if out := e.ok(t, "queues.get_num_entries", map[string]any{"queue": "q1"}); out["num"] != 2 {
		t.Errorf("num = %v", out)
	}
	resp := e.fail(t, "queues.get_num_entries", map[string]any{"queue": "x"}, 701)
	if resp.Message != "invalid queue id: queue_id=x" {
		t.Errorf("message = %q", resp.Message)
	}
}

func TestMetadataEndpoints(t *testing.T) {
	e := newEnv([]domain.Queue{baseQueue("q1")})
	item := map[string]any{"key": "my.key", "type": "int", "value": "1"}
	out := e.ok(t, "queues.add_or_update_metadata", map[string]any{"queue": "q1", "metadata": []any{item}})
	if out["updated"] != 1 {
		t.Errorf("updated = %v", out)
	}
	if _, ok := e.queues.queues["q1"].Metadata["my%2Ekey"]; !ok {
		t.Errorf("metadata = %v", e.queues.queues["q1"].Metadata)
	}
	e.ok(t, "queues.delete_metadata", map[string]any{"queue": "q1", "keys": []any{"my.key", "my.key"}})
	if len(e.queues.queues["q1"].Metadata) != 0 {
		t.Error("metadata not deleted")
	}
	e.fail(t, "queues.add_or_update_metadata", map[string]any{"queue": "q1", "metadata": []any{}}, 12)
	e.fail(t, "queues.delete_metadata", map[string]any{"queue": "q1", "keys": []any{}}, 12)
	e.fail(t, "queues.add_or_update_metadata", map[string]any{"queue": "none", "metadata": []any{item}}, 701)
}

func TestQueueMetrics(t *testing.T) {
	hidden := baseQueue("h")
	hidden.SystemTags = []string{"k8s-glue"}
	e := newEnv([]domain.Queue{baseQueue("q1", "t"), baseQueue("q2"), hidden})
	e.metrics.buckets = []domain.DateBucket{
		{Timestamp: 100000, Queues: []domain.QueueMetric{{Queue: "q1", QueueLength: 2, AvgWaitingTime: 10}}},
		{Timestamp: 200000, Queues: []domain.QueueMetric{{Queue: "q2", QueueLength: 2, AvgWaitingTime: 30}}},
	}
	req := map[string]any{"from_date": float64(100), "to_date": float64(200), "interval": float64(10)}

	total := e.ok(t, "queues.get_queue_metrics", req)
	series := total["queues"].([]any)[0].(map[string]any)
	if series["queue"] != "total" {
		t.Fatalf("series = %v", series)
	}
	if !reflect.DeepEqual(series["queue_lengths"], []any{2, 4}) {
		t.Errorf("lengths = %v", series["queue_lengths"])
	}
	if !reflect.DeepEqual(series["avg_waiting_times"], []any{10.0, 20.0}) {
		t.Errorf("avg = %v", series["avg_waiting_times"])
	}
	if !reflect.DeepEqual(e.metrics.query.QueueIDs, []string{"q1", "q2"}) {
		t.Errorf("hidden queue must be excluded: %v", e.metrics.query.QueueIDs)
	}
	if e.metrics.query.From != 100-3600 {
		t.Errorf("from must be extended: %v", e.metrics.query.From)
	}

	per := e.ok(t, "queues.get_queue_metrics", map[string]any{
		"from_date": float64(100), "to_date": float64(200), "interval": float64(10), "queue_ids": []any{"q1", "q2"},
	})
	list := per["queues"].([]any)
	if len(list) != 2 || list[0].(map[string]any)["queue"] != "q1" || list[1].(map[string]any)["queue"] != "q2" {
		t.Errorf("per queue = %v", list)
	}
	if !reflect.DeepEqual(list[0].(map[string]any)["dates"], []any{int64(100000)}) {
		t.Errorf("dates = %v", list[0])
	}

	e.fail(t, "queues.get_queue_metrics", map[string]any{"from_date": float64(5), "to_date": float64(5), "interval": float64(1)}, 16)
	e.fail(t, "queues.get_queue_metrics", map[string]any{"from_date": float64(1), "to_date": float64(5), "interval": float64(0)}, 12)
	e.fail(t, "queues.get_queue_metrics", map[string]any{"from_date": float64(-1), "to_date": float64(5), "interval": float64(1)}, 12)

	e.ok(t, "queues.get_queue_metrics", map[string]any{"from_date": float64(1), "to_date": float64(5), "interval": float64(1), "refresh": true})
	if len(e.metrics.recorded) != 1 || len(e.metrics.recorded[0]) != 2 {
		t.Errorf("refresh must record current metrics of visible queues: %v", e.metrics.recorded)
	}

	empty := newEnv(nil)
	out := empty.ok(t, "queues.get_queue_metrics", req)
	if len(out["queues"].([]any)) != 0 {
		t.Errorf("no queues expected: %v", out)
	}
	e.metrics.buckets = nil
	if out := e.ok(t, "queues.get_queue_metrics", req); len(out["queues"].([]any)) != 0 {
		t.Errorf("no aggregations means no series: %v", out)
	}
}

func TestListQueues(t *testing.T) {
	e := newEnv(nil)
	e.queues.listDocs = []map[string]any{
		{"id": "q1", "tags": []string{"b", "a"}, "created": fixedNow, "metadata": map[string]any{"k%2E1": map[string]any{"key": "k.1"}}},
		{"id": "q2"},
	}
	e.queues.counts = map[string]int{"q1": 3}
	e.svc.Workers = fakeWorkers{workers: []domain.Worker{
		{ID: "w1", IP: "1.1.1.1", Key: "k1", Queues: []string{"q1"}, Task: &domain.IDName{ID: "t", Name: "n"}},
		{ID: "w2", Queues: []string{"q1", "q2"}},
	}}

	out := e.ok(t, "queues.get_all_ex", map[string]any{"count_task_entries": true, "tags": []any{"a"}})
	queues := out["queues"].([]any)
	first := queues[0].(map[string]any)
	if first["created"] != "2024-01-02T03:04:05+00:00" {
		t.Errorf("created = %v", first["created"])
	}
	if !reflect.DeepEqual(first["tags"], []string{"a", "b"}) {
		t.Errorf("tags = %v", first["tags"])
	}
	if _, ok := first["metadata"].(map[string]any)["k.1"]; !ok {
		t.Errorf("metadata not unescaped: %v", first["metadata"])
	}
	if len(first["workers"].([]any)) != 2 || len(queues[1].(map[string]any)["workers"].([]any)) != 1 {
		t.Errorf("workers = %v / %v", first["workers"], queues[1])
	}
	w := first["workers"].([]any)[0].(map[string]any)
	if w["name"] != "w1" || w["task"].(map[string]any)["name"] != "n" {
		t.Errorf("worker = %v", w)
	}
	if first["entries_count"] != 3 || queues[1].(map[string]any)["entries_count"] != nil {
		t.Errorf("entries_count = %v / %v", first["entries_count"], queues[1])
	}
	q := e.queues.lastList
	if !q.Join || !reflect.DeepEqual(q.HiddenTags, []string{"k8s-glue"}) {
		t.Errorf("list query = %+v", q)
	}
	if !containsString(q.Projection, "entries.task.name") || !containsString(q.Projection, "name") {
		t.Errorf("default projection = %v", q.Projection)
	}

	e.ok(t, "queues.get_all_ex", map[string]any{"search_hidden": true})
	if e.queues.lastList.HiddenTags != nil {
		t.Error("search_hidden must show hidden queues")
	}
	e.ok(t, "queues.get_all_ex", map[string]any{"name": "abc"})
	if e.queues.lastList.HiddenTags != nil {
		t.Error("explicit name must show hidden queues")
	}

	e.ok(t, "queues.get_all_ex", map[string]any{"only_fields": []any{"name", "entries", "workers.name"}})
	q = e.queues.lastList
	if !reflect.DeepEqual(q.Projection, []string{"name", "entries", "entries.task.name"}) {
		t.Errorf("projection = %v", q.Projection)
	}

	e.ok(t, "queues.get_all", map[string]any{"max_task_entries": float64(2)})
	q = e.queues.lastList
	if q.Join || q.MaxTaskEntries != 2 {
		t.Errorf("get_all query = %+v", q)
	}
	e.fail(t, "queues.get_all", map[string]any{"metadata.a.b.c": "y"}, 12)
	e.ok(t, "queues.get_all", map[string]any{"metadata.my%2Ekey.value": "y", "order_by": []any{"-metadata.my%2Ekey.value"}})
	if _, ok := e.queues.lastList.Params["metadata.my%2Ekey.value"]; ok {
		return
	}
	t.Errorf("metadata query path not escaped: %v", e.queues.lastList.Params)
}

func TestListScroll(t *testing.T) {
	e := newEnv(nil)
	e.queues.listDocs = []map[string]any{{"id": "a"}, {"id": "b"}}
	e.svc.Workers = fakeWorkers{}
	e.scroll.positions["s1"] = 4

	out := e.ok(t, "queues.get_all_ex", map[string]any{"scroll_id": "s1", "size": float64(2)})
	if out["scroll_id"] != "s1" || e.scroll.positions["s1"] != 6 {
		t.Errorf("scroll state = %v / %v", out["scroll_id"], e.scroll.positions)
	}
	if e.queues.lastList.Params["start"] != 4 {
		t.Errorf("start = %v", e.queues.lastList.Params["start"])
	}

	e.ok(t, "queues.get_all_ex", map[string]any{"scroll_id": "s1", "size": float64(2), "refresh_scroll": true})
	if e.queues.lastList.Params["size"] != 6 || e.queues.lastList.Params["start"] != 0 || e.scroll.positions["s1"] != 2 {
		t.Errorf("refresh: %v / %v", e.queues.lastList.Params, e.scroll.positions)
	}

	fresh := e.ok(t, "queues.get_all_ex", map[string]any{"scroll_id": "unknown", "size": float64(2)})
	if id, _ := fresh["scroll_id"].(string); id == "" || id == "unknown" {
		t.Errorf("unknown scroll must get a new id, got %v", fresh["scroll_id"])
	}
	e.fail(t, "queues.get_all_ex", map[string]any{"scroll_id": "s1"}, 12)
}

func TestEscapeKey(t *testing.T) {
	tests := []struct{ in, want string }{
		{"plain", "plain"}, {"a.b", "a%2Eb"}, {"$x", "%24x"}, {"a__b", "a%_%_b"},
		{"_lead", "%_lead"}, {"50%", "50%%"}, {" pad ", "pad"},
	}
	for _, tt := range tests {
		got, err := escapeKey(tt.in)
		if err != nil || got != tt.want {
			t.Errorf("escapeKey(%q) = %q, %v; want %q", tt.in, got, err, tt.want)
		}
		if tt.in == " pad " {
			continue
		}
		if back := unescapeKey(got); back != tt.in {
			t.Errorf("unescapeKey(%q) = %q, want %q", got, back, tt.in)
		}
	}
	if _, err := escapeKey("  "); err == nil {
		t.Error("empty key must be rejected")
	}
}

func TestLegacyTags(t *testing.T) {
	req := &model.Request{RequestedVersion: model.Version{Major: 2, Minor: 2}}
	tags, system := conformTags(req, []string{"default", "mine"}, nil)
	if !reflect.DeepEqual(tags, []string{"mine"}) || !reflect.DeepEqual(system, []string{"default"}) {
		t.Errorf("tags=%v system=%v", tags, system)
	}
	doc := map[string]any{"tags": []string{"b"}, "system_tags": []string{"a"}}
	conformOutputTags(req, doc)
	if !reflect.DeepEqual(doc["tags"], []string{"a", "b"}) {
		t.Errorf("legacy clients get merged tags: %v", doc["tags"])
	}
	modern := &model.Request{RequestedVersion: v235}
	tags, system = conformTags(modern, []string{"default"}, nil)
	if !reflect.DeepEqual(tags, []string{"default"}) || system != nil {
		t.Errorf("modern clients keep tags: %v %v", tags, system)
	}
}

func TestUnauthorizedWithoutIdentity(t *testing.T) {
	e := newEnv(nil)
	for _, ep := range e.svc.Endpoints() {
		if resp := ep.Handler(context.Background(), &model.Request{Data: map[string]any{}}); resp.Code != http.StatusUnauthorized {
			t.Fatalf("%s: want 401, got %d", ep.Name, resp.Code)
		}
	}
}

func TestFormatTime(t *testing.T) {
	if got := formatTime(time.Date(2020, 1, 2, 3, 4, 5, 123000000, time.UTC)); got != "2020-01-02T03:04:05.123000+00:00" {
		t.Errorf("got %s", got)
	}
	if got := formatTime(time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)); got != "2020-01-02T03:04:05+00:00" {
		t.Errorf("got %s", got)
	}
}
