package serving

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/platformapi/port"
	"github.com/clearml/clearml-server/internal/application/platformapi/settings"
	"github.com/clearml/clearml-server/internal/application/platformapi/testutil"
	"github.com/clearml/clearml-server/internal/model"
)

var fixedNow = time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)

type fakeStore struct {
	entries map[string]*port.ServingContainer
	removed []string
	now     time.Time
}

func (f *fakeStore) Get(_ context.Context, key string) (*port.ServingContainer, error) {
	if e, ok := f.entries[key]; ok {
		copied := *e
		return &copied, nil
	}
	return nil, nil
}

func (f *fakeStore) Save(_ context.Context, e *port.ServingContainer, stamp port.Stamp) error {
	if stamp.Has(port.StampRegister) {
		e.RegisterTime = port.NewTime(f.now)
	}
	if stamp.Has(port.StampActivity) {
		e.LastActivityTime = port.NewTime(f.now)
	}
	copied := *e
	f.entries[e.Key] = &copied
	return nil
}

func (f *fakeStore) Delete(_ context.Context, key string) (bool, error) {
	_, ok := f.entries[key]
	delete(f.entries, key)
	return ok, nil
}

func (f *fakeStore) RemoveFromURL(_ context.Context, _ string, _ *string, key string) error {
	f.removed = append(f.removed, key)
	return nil
}

func (f *fakeStore) sorted() []*port.ServingContainer {
	var out []*port.ServingContainer
	for _, e := range f.entries {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ContainerID < out[j].ContainerID })
	return out
}

func (f *fakeStore) All(context.Context, string) ([]*port.ServingContainer, error) {
	return f.sorted(), nil
}

func (f *fakeStore) ForURL(_ context.Context, _ string, url *string) ([]*port.ServingContainer, error) {
	var out []*port.ServingContainer
	for _, e := range f.sorted() {
		if (url == nil && e.EndpointURL == nil) || (url != nil && e.EndpointURL != nil && *url == *e.EndpointURL) {
			out = append(out, e)
		}
	}
	return out, nil
}

type fakeStats struct {
	logged  []*port.ServingContainer
	logErr  error
	lastReq port.MetricsHistoryRequest
}

func (f *fakeStats) LogStats(_ context.Context, e *port.ServingContainer) error {
	f.logged = append(f.logged, e)
	return f.logErr
}

func (f *fakeStats) EndpointMetrics(_ context.Context, _ string, r port.MetricsHistoryRequest) (map[string]any, error) {
	f.lastReq = r
	return map[string]any{"computed_interval": r.Interval}, nil
}

type harness struct {
	svc   *Service
	store *fakeStore
	stats *fakeStats
	reg   model.Registry
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	store := &fakeStore{entries: map[string]*port.ServingContainer{}, now: fixedNow}
	stats := &fakeStats{}
	svc := &Service{Settings: settings.Defaults(settings.APIServer{}), Store: store, Stats: stats, Now: func() time.Time { return fixedNow }}
	return &harness{svc: svc, store: store, stats: stats, reg: testutil.NewRegistry(t, svc.Register)}
}

func (h *harness) call(t *testing.T, name string, data map[string]any) *model.Response {
	t.Helper()
	return testutil.Call(t, h.reg, name, testutil.Latest, &model.Request{
		Data: data, Headers: http.Header{"X-Forwarded-For": {"10.0.0.7"}},
	})
}

func assertCode(t *testing.T, resp *model.Response, code, subcode int) {
	t.Helper()
	if resp.Code != code || resp.Subcode != subcode {
		t.Fatalf("got (%d,%d) %q, want (%d,%d)", resp.Code, resp.Subcode, resp.Message, code, subcode)
	}
}

func container(id, url string) map[string]any {
	data := map[string]any{"container_id": id, "endpoint_name": "ep-" + id, "model_name": "model"}
	if url != "" {
		data["endpoint_url"] = url
	}
	return data
}

func TestRegisterContainer(t *testing.T) {
	h := newHarness(t)
	data := container("c1", "http://a")
	data["input_size"] = 224
	data["reference"] = []any{map[string]any{"type": "task", "value": "t1"}}
	assertCode(t, h.call(t, "serving.register_container", data), 200, 0)
	entry := h.store.entries["serving_container_company-1_c1"]
	if entry == nil {
		t.Fatal("container not stored")
	}
	if entry.RegisterTimeout != 600 || entry.IP != "10.0.0.7" || string(*entry.InputSize) != "224" || len(entry.Reference) != 1 {
		t.Fatalf("unexpected entry %+v", entry)
	}
	if !entry.RegisterTime.Equal(fixedNow) || entry.Tags == nil {
		t.Fatalf("register time/tags: %v %v", entry.RegisterTime, entry.Tags)
	}

	tests := []struct {
		name string
		data map[string]any
	}{
		{"missing model name", map[string]any{"container_id": "c", "endpoint_name": "e"}},
		{"zero timeout", func() map[string]any { d := container("c", ""); d["timeout"] = 0; return d }()},
		{"bad reference type", func() map[string]any {
			d := container("c", "")
			d["reference"] = []any{map[string]any{"type": "bogus", "value": "v"}}
			return d
		}()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertCode(t, h.call(t, "serving.register_container", tt.data), 400, 12)
		})
	}
}

func TestUnregisterContainer(t *testing.T) {
	tests := []struct {
		name         string
		autoRegister bool
		existing     bool
		wantSub      int
		wantCode     int
	}{
		{"registered", false, true, 0, 200},
		{"unknown strict", false, false, 1051, 400},
		{"unknown lenient", true, false, 0, 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.svc.Settings.ServingAutoUnregister = tt.autoRegister
			if tt.existing {
				h.call(t, "serving.register_container", container("c1", "http://a"))
			}
			resp := h.call(t, "serving.unregister_container", map[string]any{"container_id": "c1"})
			assertCode(t, resp, tt.wantCode, tt.wantSub)
			if tt.existing && (len(h.store.entries) != 0 || len(h.store.removed) != 1) {
				t.Fatalf("entry not removed: %v %v", h.store.entries, h.store.removed)
			}
		})
	}
}

func TestContainerStatusReport(t *testing.T) {
	t.Run("auto registers and logs stats", func(t *testing.T) {
		h := newHarness(t)
		data := container("c1", "http://a")
		data["requests_num"], data["latency_ms"] = 10, 20
		assertCode(t, h.call(t, "serving.container_status_report", data), 200, 0)
		entry := h.store.entries["serving_container_company-1_c1"]
		if entry == nil || *entry.RequestsNum != 10 || entry.RegisterTimeout != 600 {
			t.Fatalf("unexpected entry %+v", entry)
		}
		if len(h.stats.logged) != 1 {
			t.Fatalf("stats logged %d times", len(h.stats.logged))
		}
	})
	t.Run("keeps original registration time", func(t *testing.T) {
		h := newHarness(t)
		h.call(t, "serving.register_container", func() map[string]any { d := container("c1", "http://a"); d["timeout"] = 30; return d }())
		h.store.now = fixedNow.Add(time.Minute)
		h.call(t, "serving.container_status_report", container("c1", "http://a"))
		entry := h.store.entries["serving_container_company-1_c1"]
		if entry.RegisterTimeout != 30 || !entry.RegisterTime.Equal(fixedNow) || !entry.LastActivityTime.Equal(fixedNow.Add(time.Minute)) {
			t.Fatalf("unexpected entry %+v", entry)
		}
	})
	t.Run("endpoint url is required", func(t *testing.T) {
		assertCode(t, newHarness(t).call(t, "serving.container_status_report", container("c1", "")), 400, 12)
	})
	t.Run("unknown container without auto register", func(t *testing.T) {
		h := newHarness(t)
		h.svc.Settings.ServingAutoRegister = false
		assertCode(t, h.call(t, "serving.container_status_report", container("c1", "http://a")), 400, 1051)
	})
	t.Run("stats failure is an error", func(t *testing.T) {
		h := newHarness(t)
		h.stats.logErr = errors.New("es down")
		assertCode(t, h.call(t, "serving.container_status_report", container("c1", "http://a")), 500, 0)
	})
}

func seed(t *testing.T, h *harness) {
	t.Helper()
	report := func(id, url string, uptime, requests, latency int, perMin float64) {
		data := container(id, url)
		data["uptime_sec"], data["requests_num"], data["latency_ms"], data["requests_min"] = uptime, requests, latency, perMin
		data["machine_stats"] = map[string]any{"cpu_usage": []any{1.0, 2.0}, "gpu_usage": []any{5.0}}
		assertCode(t, h.call(t, "serving.container_status_report", data), 200, 0)
	}
	report("c1", "http://a", 100, 10, 20, 1.234)
	h.store.now = fixedNow.Add(time.Minute)
	report("c2", "http://a", 300, 5, 31, 2.0)
	assertCode(t, h.call(t, "serving.register_container", container("c3", "")), 200, 0)
}

func TestGetEndpointsSummarisesByURL(t *testing.T) {
	h := newHarness(t)
	seed(t, h)
	data := testutil.Data(t, h.call(t, "serving.get_endpoints", nil))
	endpoints := data["endpoints"].([]any)
	if len(endpoints) != 1 {
		t.Fatalf("endpoints %v (loading containers must be excluded)", endpoints)
	}
	ep := endpoints[0].(map[string]any)
	want := map[string]any{
		"url": "http://a", "instances": float64(2), "uptime_sec": float64(300), "requests": float64(15),
		"requests_min": 1.62, "latency_ms": float64(26), "endpoint": "ep-c1", "model": "model",
	}
	for key, value := range want {
		if ep[key] != value {
			t.Errorf("%s=%v, want %v", key, ep[key], value)
		}
	}
	if ep["last_update"] != "2024-05-06T07:09:09+00:00" {
		t.Errorf("last_update=%v", ep["last_update"])
	}
}

func TestGetEndpointsEmptyIsList(t *testing.T) {
	data := testutil.Data(t, newHarness(t).call(t, "serving.get_endpoints", nil))
	if list, ok := data["endpoints"].([]any); !ok || len(list) != 0 {
		t.Fatalf("endpoints must be an empty list, got %v", data["endpoints"])
	}
}

func TestGetLoadingInstances(t *testing.T) {
	h := newHarness(t)
	seed(t, h)
	h.svc.Now = func() time.Time { return fixedNow.Add(90 * time.Second) }
	data := testutil.Data(t, h.call(t, "serving.get_loading_instances", nil))
	instances := data["instances"].([]any)
	if len(instances) != 1 {
		t.Fatalf("instances %v", instances)
	}
	instance := instances[0].(map[string]any)
	if instance["id"] != "c3" || instance["age_sec"] != float64(30) || instance["url"] != nil || instance["uptime_sec"] != nil {
		t.Fatalf("instance %v", instance)
	}
}

func TestGetEndpointDetails(t *testing.T) {
	h := newHarness(t)
	seed(t, h)
	data := testutil.Data(t, h.call(t, "serving.get_endpoint_details", map[string]any{"endpoint_url": "http://a"}))
	instances := data["instances"].([]any)
	first := instances[0].(map[string]any)
	if data["url"] != "http://a" || data["uptime_sec"] != float64(300) || len(instances) != 2 {
		t.Fatalf("details %v", data)
	}
	if first["cpu_count"] != float64(2) || first["gpu_count"] != float64(1) || first["id"] != "c1" || first["requests"] != float64(10) {
		t.Fatalf("instance %v", first)
	}
	if refs, ok := first["reference"].([]any); !ok || len(refs) != 0 {
		t.Fatalf("reference must be an empty list: %v", first["reference"])
	}

	resp := h.call(t, "serving.get_endpoint_details", map[string]any{"endpoint_url": "http://missing"})
	assertCode(t, resp, 400, 1052)
	if resp.ErrorData["url"] != "http://missing" {
		t.Fatalf("error data %v", resp.ErrorData)
	}
	assertCode(t, h.call(t, "serving.get_endpoint_details", nil), 400, 12)
}

func TestGetEndpointMetricsHistory(t *testing.T) {
	h := newHarness(t)
	resp := h.call(t, "serving.get_endpoint_metrics_history", map[string]any{
		"from_date": 1, "to_date": 100, "interval": 60, "endpoint_url": "http://a", "instance_charts": false,
	})
	assertCode(t, resp, 200, 0)
	if h.stats.lastReq.MetricType != "requests" || h.stats.lastReq.InstanceCharts || h.stats.lastReq.Interval != 60 {
		t.Fatalf("request %+v", h.stats.lastReq)
	}
	tests := []struct {
		name string
		data map[string]any
	}{
		{"missing fields", map[string]any{"endpoint_url": "u"}},
		{"bad metric", map[string]any{"from_date": 1, "to_date": 2, "interval": 1, "endpoint_url": "u", "metric_type": "nope"}},
		{"bad interval", map[string]any{"from_date": 1, "to_date": 2, "interval": 0, "endpoint_url": "u"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertCode(t, h.call(t, "serving.get_endpoint_metrics_history", tt.data), 400, 12)
		})
	}
}

func TestRegisterWithoutDependencies(t *testing.T) {
	reg := testutil.NewRegistry(t, func(r model.Registry) error {
		return (&Service{Settings: settings.Defaults(settings.APIServer{})}).Register(r)
	})
	if len(reg.List()) != 7 {
		t.Fatalf("registered %d endpoints, want 7", len(reg.List()))
	}
	resp := testutil.Call(t, reg, "serving.get_endpoints", testutil.Latest, nil)
	assertCode(t, resp, 500, 1)
}
