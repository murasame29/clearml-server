package workers

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/platformapi/port"
	"github.com/clearml/clearml-server/internal/application/platformapi/settings"
	"github.com/clearml/clearml-server/internal/application/platformapi/testutil"
	"github.com/clearml/clearml-server/internal/model"
	"github.com/clearml/clearml-server/internal/model/apierr"
)

var fixedNow = time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)

type fakeStore struct {
	workers map[string]*port.Worker
	saved   int
	getErr  error
}

func newFakeStore() *fakeStore { return &fakeStore{workers: map[string]*port.Worker{}} }

func (f *fakeStore) Get(_ context.Context, key string) (*port.Worker, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	if w, ok := f.workers[key]; ok {
		copied := *w
		return &copied, nil
	}
	return nil, nil
}

func (f *fakeStore) Save(_ context.Context, w *port.Worker, _ string, stamp port.Stamp) error {
	now := port.NewTime(fixedNow)
	if stamp.Has(port.StampRegister) {
		w.RegisterTime = now
	}
	if stamp.Has(port.StampActivity) {
		w.LastActivityTime = now
	}
	if stamp.Has(port.StampReport) {
		w.LastReportTime = &now
	}
	copied := *w
	f.workers[w.Key] = &copied
	f.saved++
	return nil
}

func (f *fakeStore) Delete(_ context.Context, key string) (bool, error) {
	_, ok := f.workers[key]
	delete(f.workers, key)
	return ok, nil
}

func (f *fakeStore) Keys(_ context.Context, filter port.WorkerFilter) ([]string, error) {
	var keys []string
	for key := range f.workers {
		if strings.HasPrefix(key, "worker_"+filter.CompanyID+"_") {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys, nil
}

func (f *fakeStore) GetMany(ctx context.Context, keys []string) ([]*port.Worker, error) {
	var out []*port.Worker
	for _, key := range keys {
		w, _ := f.Get(ctx, key)
		if w != nil {
			out = append(out, w)
		}
	}
	return out, nil
}

type fakeDir struct {
	users    map[string]string
	queues   map[string]port.QueueInfo
	tasks    map[string]port.TaskBrief
	touched  []string
	resource *port.WorkerResources
}

func (d *fakeDir) User(_ context.Context, _, id string) (*port.IDName, error) {
	if name, ok := d.users[id]; ok {
		return &port.IDName{ID: id, Name: name}, nil
	}
	return nil, nil
}

func (d *fakeDir) Company(_ context.Context, id string) (*port.IDName, error) {
	return &port.IDName{ID: id, Name: "Company"}, nil
}

func (d *fakeDir) ExistingQueueIDs(_ context.Context, _ string, ids []string) ([]string, error) {
	var out []string
	for _, id := range ids {
		if _, ok := d.queues[id]; ok {
			out = append(out, id)
		}
	}
	return out, nil
}

func (d *fakeDir) SetQueueResources(_ context.Context, _ string, _ []string, r port.WorkerResources) error {
	d.resource = &r
	return nil
}

func (d *fakeDir) TouchTask(_ context.Context, _, taskID, _, _ string) (*port.TaskBrief, error) {
	task, ok := d.tasks[taskID]
	if !ok {
		return nil, nil
	}
	d.touched = append(d.touched, taskID)
	return &task, nil
}

func (d *fakeDir) ProjectName(_ context.Context, id string) (*port.IDName, error) {
	return &port.IDName{ID: id, Name: "Project " + id}, nil
}

func (d *fakeDir) Queues(_ context.Context, ids []string) (map[string]port.QueueInfo, error) {
	out := map[string]port.QueueInfo{}
	for _, id := range ids {
		if q, ok := d.queues[id]; ok {
			out[id] = q
		}
	}
	return out, nil
}

func (d *fakeDir) Tasks(_ context.Context, ids []string) (map[string]port.TaskBrief, error) {
	out := map[string]port.TaskBrief{}
	for _, id := range ids {
		if task, ok := d.tasks[id]; ok {
			out[id] = task
		}
	}
	return out, nil
}

type fakeStats struct {
	mu         sync.Mutex
	logged     []port.MachineStats
	logErr     error
	keys       []port.MetricCategory
	keysErr    error
	items      map[string][]port.WorkerItemStats
	points     map[bool][]port.ActivityPoint
	lastReq    port.StatsRequest
	activityIv int
}

func (f *fakeStats) MetricKeys(context.Context, string, []string) ([]port.MetricCategory, error) {
	return f.keys, f.keysErr
}

func (f *fakeStats) ItemStats(_ context.Context, _ string, req port.StatsRequest, item port.StatItem) ([]port.WorkerItemStats, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastReq = req
	return f.items[item.Key+"/"+item.Aggregation], nil
}

func (f *fakeStats) ActivityReport(_ context.Context, _ string, _, _ float64, interval int, active bool) ([]port.ActivityPoint, error) {
	f.activityIv = interval
	return f.points[active], nil
}

func (f *fakeStats) LogStats(_ context.Context, _, _ string, _ int64, _ string, stats port.MachineStats) (int, error) {
	f.logged = append(f.logged, stats)
	return 1, f.logErr
}

func newService(t *testing.T) (*Service, *fakeStore, *fakeDir, *fakeStats, *registryHandle) {
	t.Helper()
	store := newFakeStore()
	dir := &fakeDir{
		users:  map[string]string{"user-1": "User One"},
		queues: map[string]port.QueueInfo{"q1": {ID: "q1", Name: "default", DisplayName: "Default", NumTasks: 2, NextTaskID: "t2"}, "q2": {ID: "q2", Name: "other"}},
		tasks: map[string]port.TaskBrief{
			"t1": {ID: "t1", Name: "train", Project: "p1", ActiveDuration: 12, LastIteration: 7},
			"t2": {ID: "t2", Name: "next"},
		},
	}
	stats := &fakeStats{}
	svc := &Service{Settings: settings.Defaults(settings.APIServer{}), Store: store, Dir: dir, Stats: stats, Now: func() time.Time { return fixedNow }}
	reg := &registryHandle{testutil.NewRegistry(t, svc.Register)}
	return svc, store, dir, stats, reg
}

type registryHandle struct{ model.Registry }

func (r *registryHandle) call(t *testing.T, name string, data map[string]any) *model.Response {
	t.Helper()
	return testutil.Call(t, r.Registry, name, testutil.Latest, &model.Request{Data: data})
}

func assertError(t *testing.T, resp *model.Response, code, subcode int) {
	t.Helper()
	if resp.Code != code || resp.Subcode != subcode {
		t.Fatalf("got (%d,%d) %q, want (%d,%d)", resp.Code, resp.Subcode, resp.Message, code, subcode)
	}
}

func TestRegistersEndpointVersions(t *testing.T) {
	_, _, _, _, reg := newService(t)
	tests := []struct {
		name    string
		version model.Version
		found   bool
	}{
		{"workers.get_count", model.Version{Major: 1}, true},
		{"workers.get_all", model.Version{Major: 2, Minor: 3}, false},
		{"workers.get_all", model.Version{Major: 2, Minor: 4}, true},
		{"workers.get_stats", model.Version{Major: 2, Minor: 4}, true},
		{"workers.register", model.Version{Major: 2, Minor: 3}, false},
	}
	for _, tt := range tests {
		if _, ok := reg.Resolve(tt.name, tt.version); ok != tt.found {
			t.Errorf("%s@%s found=%v, want %v", tt.name, tt.version, ok, tt.found)
		}
	}
}

func TestRegister(t *testing.T) {
	tests := []struct {
		name        string
		data        map[string]any
		wantCode    int
		wantSubcode int
	}{
		{"ok", map[string]any{"worker": "w1", "queues": []any{"q1"}, "tags": []any{"gpu"}, "resources": map[string]any{"cpu_usage": 3.5}}, 200, 0},
		{"missing worker", map[string]any{}, 400, 12},
		{"negative timeout", map[string]any{"worker": "w1", "timeout": -5}, 400, 1002},
		{"unknown queue", map[string]any{"worker": "w1", "queues": []any{"q1", "nope"}}, 400, 701},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, store, dir, _, reg := newService(t)
			resp := reg.call(t, "workers.register", tt.data)
			assertError(t, resp, tt.wantCode, tt.wantSubcode)
			if tt.wantCode != 200 {
				if len(store.workers) != 0 {
					t.Fatalf("worker saved despite error")
				}
				return
			}
			entry := store.workers["worker_company-1_user-1_w1"]
			if entry == nil || entry.RegisterTimeout != 600 || entry.User.Name != "User One" || entry.Tags[0] != "gpu" {
				t.Fatalf("unexpected stored entry %+v", entry)
			}
			if dir.resource == nil || *dir.resource.CPUUsage != 3.5 {
				t.Fatalf("queue resources were not updated: %+v", dir.resource)
			}
		})
	}
}

func TestRegisterUnknownUser(t *testing.T) {
	_, _, dir, _, reg := newService(t)
	dir.users = map[string]string{}
	resp := reg.call(t, "workers.register", map[string]any{"worker": "w1"})
	assertError(t, resp, 400, 301)
	if resp.ErrorData["id"] != "user-1" {
		t.Fatalf("error data %v", resp.ErrorData)
	}
}

func TestUnregister(t *testing.T) {
	tests := []struct {
		name           string
		autoUnregister bool
		registered     bool
		wantCode       int
		wantSubcode    int
	}{
		{"registered", false, true, 200, 0},
		{"unknown strict", false, false, 400, 1004},
		{"unknown auto unregister", true, false, 200, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, store, _, _, reg := newService(t)
			svc.Settings.WorkersAutoUnregister = tt.autoUnregister
			if tt.registered {
				store.workers["worker_company-1_user-1_w1"] = &port.Worker{Key: "worker_company-1_user-1_w1", ID: "w1"}
			}
			resp := reg.call(t, "workers.unregister", map[string]any{"worker": "w1"})
			assertError(t, resp, tt.wantCode, tt.wantSubcode)
			if len(store.workers) != 0 {
				t.Fatalf("worker not removed")
			}
		})
	}
}

func TestStatusReport(t *testing.T) {
	t.Run("updates task project and queues", func(t *testing.T) {
		_, store, dir, stats, reg := newService(t)
		reg.call(t, "workers.register", map[string]any{"worker": "w1"})
		resp := reg.call(t, "workers.status_report", map[string]any{
			"worker": "w1", "task": "t1", "queue": "q1", "queues": []any{"q1", "q2"}, "timestamp": 1700000000,
			"machine_stats": map[string]any{"cpu_usage": []any{10.0}},
		})
		assertError(t, resp, 200, 0)
		entry := store.workers["worker_company-1_user-1_w1"]
		if entry.Task.ID != "t1" || entry.Project.Name != "Project p1" || entry.Queue != "q1" || len(entry.Queues) != 2 {
			t.Fatalf("unexpected entry %+v", entry)
		}
		if entry.LastReportTime == nil || !entry.LastReportTime.Equal(fixedNow) {
			t.Fatalf("last report time %v", entry.LastReportTime)
		}
		if len(dir.touched) != 1 || len(stats.logged) != 1 {
			t.Fatalf("touched=%v logged=%d", dir.touched, len(stats.logged))
		}
	})
	t.Run("clears task when none reported", func(t *testing.T) {
		_, store, _, _, reg := newService(t)
		reg.call(t, "workers.register", map[string]any{"worker": "w1"})
		reg.call(t, "workers.status_report", map[string]any{"worker": "w1", "task": "t1", "timestamp": 1})
		reg.call(t, "workers.status_report", map[string]any{"worker": "w1", "timestamp": 2})
		if entry := store.workers["worker_company-1_user-1_w1"]; entry.Task != nil || entry.Project != nil {
			t.Fatalf("task not cleared: %+v", entry)
		}
	})
	t.Run("auto registers unknown worker", func(t *testing.T) {
		_, store, _, _, reg := newService(t)
		assertError(t, reg.call(t, "workers.status_report", map[string]any{"worker": "w9", "timestamp": 1}), 200, 0)
		if store.workers["worker_company-1_user-1_w9"] == nil {
			t.Fatal("worker was not registered")
		}
	})
	t.Run("unknown worker without auto register", func(t *testing.T) {
		svc, _, _, _, reg := newService(t)
		svc.Settings.WorkersAutoRegister = false
		assertError(t, reg.call(t, "workers.status_report", map[string]any{"worker": "w9", "timestamp": 1}), 400, 1001)
	})
	t.Run("invalid task still saves the worker", func(t *testing.T) {
		_, store, _, _, reg := newService(t)
		reg.call(t, "workers.register", map[string]any{"worker": "w1"})
		before := store.saved
		assertError(t, reg.call(t, "workers.status_report", map[string]any{"worker": "w1", "task": "missing", "timestamp": 1}), 400, 101)
		if store.saved != before+1 {
			t.Fatalf("worker was not saved after the failed report")
		}
	})
	t.Run("stats failure maps to data error", func(t *testing.T) {
		_, _, _, stats, reg := newService(t)
		stats.logErr = errors.New("es down")
		reg.call(t, "workers.register", map[string]any{"worker": "w1"})
		resp := reg.call(t, "workers.status_report", map[string]any{"worker": "w1", "timestamp": 1, "machine_stats": map[string]any{"memory_used": 1.0}})
		assertError(t, resp, 500, 100)
	})
	t.Run("timestamp is required", func(t *testing.T) {
		_, _, _, _, reg := newService(t)
		assertError(t, reg.call(t, "workers.status_report", map[string]any{"worker": "w1"}), 400, 12)
	})
}

func TestGetAllProjectsQueuesAndTask(t *testing.T) {
	_, store, _, _, reg := newService(t)
	reg.call(t, "workers.register", map[string]any{"worker": "w1", "queues": []any{"q1", "q2"}})
	reg.call(t, "workers.status_report", map[string]any{"worker": "w1", "task": "t1", "queue": "q1", "timestamp": 1})
	old := *store.workers["worker_company-1_user-1_w1"]
	old.Key, old.ID = "worker_company-1_user-1_old", "old"
	old.LastActivityTime = port.NewTime(fixedNow.Add(-2 * time.Hour))
	store.workers[old.Key] = &old

	data := testutil.Data(t, reg.call(t, "workers.get_all", map[string]any{"last_seen": 3600}))
	workers := data["workers"].([]any)
	if len(workers) != 1 {
		t.Fatalf("got %d workers, want 1 (old worker filtered)", len(workers))
	}
	worker := workers[0].(map[string]any)
	task := worker["task"].(map[string]any)
	if task["running_time"] != float64(12000) || task["last_iteration"] != float64(7) {
		t.Fatalf("task %v", task)
	}
	queue := worker["queue"].(map[string]any)
	next := queue["next_task"].(map[string]any)
	if queue["name"] != "default" || queue["num_tasks"] != float64(2) || next["id"] != "t2" || next["name"] != "next" {
		t.Fatalf("queue %v", queue)
	}
	if len(worker["queues"].([]any)) != 2 {
		t.Fatalf("queues %v", worker["queues"])
	}

	all := testutil.Data(t, reg.call(t, "workers.get_all", map[string]any{"last_seen": 0}))
	if len(all["workers"].([]any)) != 2 {
		t.Fatalf("last_seen=0 should disable the filter")
	}
}

func TestGetCount(t *testing.T) {
	_, store, _, _, reg := newService(t)
	reg.call(t, "workers.register", map[string]any{"worker": "w1"})
	old := *store.workers["worker_company-1_user-1_w1"]
	old.Key = "worker_company-1_user-1_old"
	old.LastActivityTime = port.NewTime(fixedNow.Add(-2 * time.Hour))
	store.workers[old.Key] = &old

	tests := []struct {
		name string
		data map[string]any
		want float64
	}{
		{"default counts all", map[string]any{}, 2},
		{"last_seen filters", map[string]any{"last_seen": 60}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := testutil.Data(t, reg.call(t, "workers.get_count", tt.data))
			if data["count"] != tt.want {
				t.Fatalf("count=%v, want %v", data["count"], tt.want)
			}
		})
	}
}

func TestGetMetricKeys(t *testing.T) {
	_, _, _, stats, reg := newService(t)
	stats.keys = []port.MetricCategory{{Name: "cpu", MetricKeys: []string{"cpu_usage"}}}
	data := testutil.Data(t, reg.call(t, "workers.get_metric_keys", map[string]any{"worker_ids": []any{"w1"}}))
	cat := data["categories"].([]any)[0].(map[string]any)
	if cat["name"] != "cpu" || cat["metric_keys"].([]any)[0] != "cpu_usage" {
		t.Fatalf("categories %v", data)
	}
	stats.keysErr = apierr.WorkerStatsNotFound.New("none")
	assertError(t, reg.call(t, "workers.get_metric_keys", nil), 400, 1005)
}

func TestGetActivityReport(t *testing.T) {
	_, _, _, stats, reg := newService(t)
	stats.points = map[bool][]port.ActivityPoint{false: {{Date: 1000, Count: 3}, {Date: 2000, Count: 4}}, true: nil}
	data := testutil.Data(t, reg.call(t, "workers.get_activity_report", map[string]any{"from_date": 10, "to_date": 100, "interval": 5}))
	total, active := data["total"].(map[string]any), data["active"].(map[string]any)
	if len(total["dates"].([]any)) != 2 || total["counts"].([]any)[1] != float64(4) || len(active["dates"].([]any)) != 0 {
		t.Fatalf("unexpected report %v", data)
	}
	if stats.activityIv != 40 {
		t.Fatalf("interval=%d, want the 40s minimum", stats.activityIv)
	}
	tests := []struct {
		name string
		data map[string]any
		code int
		sub  int
	}{
		{"from after to", map[string]any{"from_date": 100, "to_date": 10, "interval": 5}, 400, 16},
		{"missing interval", map[string]any{"from_date": 1, "to_date": 10}, 400, 12},
		{"interval too small", map[string]any{"from_date": 1, "to_date": 10, "interval": 0}, 400, 12},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertError(t, reg.call(t, "workers.get_activity_report", tt.data), tt.code, tt.sub)
		})
	}
}

func TestGetStatsMergesItems(t *testing.T) {
	_, _, _, stats, reg := newService(t)
	stats.items = map[string][]port.WorkerItemStats{
		"cpu_usage/avg": {{Worker: "w1", Metric: "cpu_usage", Aggregation: "avg", Dates: []int64{1, 2}, Values: []float64{1, 2}}},
		"cpu_usage/max": {{Worker: "w1", Metric: "cpu_usage", Aggregation: "max", Dates: []int64{1, 2}, Values: []float64{5, 6}}},
		"gpu_usage/avg": {{Worker: "w2", Metric: "gpu_usage", Aggregation: "avg", Dates: []int64{1}, Values: []float64{9},
			ResourceSeries: []port.ResourceSeries{{Name: "0", Values: []float64{9}}, {Name: "1", Values: []float64{8}}}}},
	}
	data := testutil.Data(t, reg.call(t, "workers.get_stats", map[string]any{
		"from_date": 10, "to_date": 1000, "interval": 5, "split_by_resource": true,
		"items": []any{map[string]any{"key": "cpu_usage"}, map[string]any{"key": "cpu_usage", "aggregation": "max"}, map[string]any{"key": "gpu_usage"}},
	}))
	workers := data["workers"].([]any)
	if len(workers) != 2 {
		t.Fatalf("workers %v", workers)
	}
	w1 := workers[0].(map[string]any)
	metric := w1["metrics"].([]any)[0].(map[string]any)
	aggs := metric["stats"].([]any)
	if w1["worker"] != "w1" || metric["metric"] != "cpu_usage" || len(aggs) != 2 || aggs[1].(map[string]any)["aggregation"] != "max" {
		t.Fatalf("worker 1 %v", w1)
	}
	if rs, ok := aggs[0].(map[string]any)["resource_series"].([]any); !ok || len(rs) != 0 {
		t.Fatalf("resource_series must be an empty list: %v", aggs[0])
	}
	w2 := workers[1].(map[string]any)["metrics"].([]any)[0].(map[string]any)["stats"].([]any)[0].(map[string]any)
	if len(w2["resource_series"].([]any)) != 2 {
		t.Fatalf("worker 2 %v", w2)
	}
	if stats.lastReq.Interval != 40 || !stats.lastReq.SplitByResource {
		t.Fatalf("request %+v", stats.lastReq)
	}

	tests := []struct {
		name string
		data map[string]any
		sub  int
	}{
		{"no items", map[string]any{"from_date": 1, "to_date": 10, "interval": 5}, 12},
		{"bad aggregation", map[string]any{"from_date": 1, "to_date": 10, "interval": 5, "items": []any{map[string]any{"key": "k", "aggregation": "sum"}}}, 12},
		{"from after to", map[string]any{"from_date": 10, "to_date": 1, "interval": 5, "items": []any{map[string]any{"key": "k"}}}, 16},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertError(t, reg.call(t, "workers.get_stats", tt.data), 400, tt.sub)
		})
	}
}

func TestMissingStorageReturnsInternalError(t *testing.T) {
	svc := &Service{Settings: settings.Defaults(settings.APIServer{})}
	reg := &registryHandle{testutil.NewRegistry(t, svc.Register)}
	assertError(t, reg.call(t, "workers.get_count", nil), 500, 1)
	assertError(t, reg.call(t, "workers.get_metric_keys", nil), 500, 1)
}

func TestRegisterWithoutDependencies(t *testing.T) {
	reg := testutil.NewRegistry(t, func(r model.Registry) error {
		return (&Service{Settings: settings.Defaults(settings.APIServer{})}).Register(r)
	})
	if len(reg.List()) != 8 {
		t.Fatalf("registered %d endpoints, want 8", len(reg.List()))
	}
}
