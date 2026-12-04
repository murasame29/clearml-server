package elasticstats

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	elasticsearch "github.com/elastic/go-elasticsearch/v8"

	"github.com/clearml/clearml-server/internal/application/platformapi/apierr"
	"github.com/clearml/clearml-server/internal/application/platformapi/port"
)

var fixedNow = time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)

type recorded struct {
	Method string
	Path   string
	Query  string
	Body   string
}

type fakeES struct {
	mu        sync.Mutex
	requests  []recorded
	responses []string
}

func (f *fakeES) handler(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.requests = append(f.requests, recorded{r.Method, r.URL.Path, r.URL.RawQuery, string(body)})
	response := `{}`
	if len(f.responses) > 0 {
		response, f.responses = f.responses[0], f.responses[1:]
	}
	f.mu.Unlock()
	w.Header().Set("X-Elastic-Product", "Elasticsearch")
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(response))
}

func newStore(t *testing.T, responses ...string) (*Store, *fakeES) {
	t.Helper()
	fake := &fakeES{responses: responses}
	server := httptest.NewServer(http.HandlerFunc(fake.handler))
	t.Cleanup(server.Close)
	client, err := elasticsearch.NewClient(elasticsearch.Config{Addresses: []string{server.URL}})
	if err != nil {
		t.Fatal(err)
	}
	return New(client, Options{Now: func() time.Time { return fixedNow }}), fake
}

func (f *fakeES) body(t *testing.T, i int) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(f.requests[i].Body), &out); err != nil {
		t.Fatalf("request %d body %q: %v", i, f.requests[i].Body, err)
	}
	return out
}

func TestMetricKeys(t *testing.T) {
	store, fake := newStore(t, `{"hits":{"total":{"value":2}},"aggregations":{"categories":{"buckets":[
		{"key":"cpu","metrics":{"buckets":[{"key":"cpu_usage"},{"key":"cpu_temperature"}]}},
		{"key":"memory","metrics":{"buckets":[{"key":"memory_used"}]}}]}}}`)
	got, err := store.Workers().MetricKeys(context.Background(), "Comp1", []string{"w1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Name != "cpu" || len(got[0].MetricKeys) != 2 || got[1].MetricKeys[0] != "memory_used" {
		t.Fatalf("categories %+v", got)
	}
	if fake.requests[0].Path != "/worker_stats_comp1_*/_search" {
		t.Fatalf("path %q", fake.requests[0].Path)
	}
	query := fake.body(t, 0)["query"].(map[string]any)["terms"].(map[string]any)["worker"].([]any)
	if len(query) != 1 || query[0] != "w1" {
		t.Fatalf("query %v", query)
	}
}

func TestMetricKeysNotFound(t *testing.T) {
	store, _ := newStore(t, `{"hits":{"total":{"value":0}}}`)
	_, err := store.Workers().MetricKeys(context.Background(), "c1", []string{"w1", "w2"})
	var apiErr *apierr.Error
	if !errors.As(err, &apiErr) || apiErr.Subcode != 1005 || !strings.Contains(apiErr.Msg, "company c1 and workers ['w1', 'w2']") {
		t.Fatalf("error %v", err)
	}
	store, _ = newStore(t, `{"hits":{"total":{"value":0}}}`)
	_, err = store.Workers().MetricKeys(context.Background(), "c1", nil)
	if !errors.As(err, &apiErr) || !strings.HasSuffix(apiErr.Msg, "workers None)") {
		t.Fatalf("error %v", err)
	}
}

func TestItemStatsDropsIncompleteIntervalAndSingleResource(t *testing.T) {
	store, fake := newStore(t, `{"aggregations":{"workers":{"buckets":[
		{"key":"w1","dates":{"buckets":[
			{"key":1000,"avg":{"value":1.5},"split":{"buckets":[{"key":"0","avg":{"value":1.0}},{"key":"1","avg":{"value":2.0}}]}},
			{"key":2000,"avg":{"value":null},"split":{"buckets":[{"key":"0","avg":{"value":3.0}}]}},
			{"key":9500,"avg":{"value":9.0}}]}},
		{"key":"w2","dates":{"buckets":[{"key":1000,"avg":{"value":4.0},"split":{"buckets":[{"key":"0","avg":{"value":4.0}}]}}]}}]}}}`)
	// The cutoff is (10 - 0.9) * 1000 = 9100 ms, so the bucket at 9500 is the incomplete interval.
	req := port.StatsRequest{FromDate: 0.5, ToDate: 10, Interval: 1, SplitByResource: true, WorkerIDs: []string{"w1"}}
	got, err := store.Workers().ItemStats(context.Background(), "c1", req, port.StatItem{Key: "gpu_usage", Aggregation: "avg"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("workers %+v", got)
	}
	w1 := got[0]
	if w1.Worker != "w1" || w1.Metric != "gpu_usage" || len(w1.Dates) != 2 || w1.Dates[1] != 2000 || w1.Values[0] != 1.5 || w1.Values[1] != 0 {
		t.Fatalf("w1 %+v", w1)
	}
	if len(w1.ResourceSeries) != 2 || w1.ResourceSeries[1].Name != "1" || w1.ResourceSeries[0].Values[1] != 3.0 || w1.ResourceSeries[1].Values[1] != 0 {
		t.Fatalf("resource series %+v", w1.ResourceSeries)
	}
	if len(got[1].ResourceSeries) != 0 {
		t.Fatalf("a single resource series must be dropped: %+v", got[1].ResourceSeries)
	}

	body := fake.body(t, 0)
	workers := body["aggs"].(map[string]any)["workers"].(map[string]any)["aggs"].(map[string]any)["dates"].(map[string]any)
	if _, ok := workers["aggs"].(map[string]any)["split"]; !ok {
		t.Fatalf("split aggregation missing: %v", workers)
	}
	histogram := workers["date_histogram"].(map[string]any)
	if histogram["fixed_interval"] != "1s" {
		t.Fatalf("histogram %v", histogram)
	}
	must := body["query"].(map[string]any)["bool"].(map[string]any)["must"].([]any)
	if len(must) != 3 {
		t.Fatalf("must %v", must)
	}
}

func TestItemStatsWithoutSplitIgnoresNonGPUMetrics(t *testing.T) {
	store, fake := newStore(t, `{}`)
	got, err := store.Workers().ItemStats(context.Background(), "c1", port.StatsRequest{FromDate: 1, ToDate: 100, Interval: 40, SplitByResource: true}, port.StatItem{Key: "cpu_usage", Aggregation: "max"})
	if err != nil || len(got) != 0 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if strings.Contains(fake.requests[0].Body, `"split"`) {
		t.Fatalf("split must only apply to gpu metrics: %s", fake.requests[0].Body)
	}
}

func TestActivityReportDropsLastPoint(t *testing.T) {
	store, _ := newStore(t, `{"aggregations":{"dates":{"buckets":[
		{"key":1000,"workers_count":{"value":2}},{"key":2000,"workers_count":{"value":3}}]}}}`)
	got, err := store.Workers().ActivityReport(context.Background(), "c1", 0.5, 100, 40, true)
	if err != nil {
		t.Fatal(err)
	}
	// The Python server compares the millisecond key with a seconds threshold, so the last point is dropped.
	if len(got) != 1 || got[0].Date != 1000 || got[0].Count != 2 {
		t.Fatalf("points %+v", got)
	}
	store, fake := newStore(t, `{}`)
	if got, err := store.Workers().ActivityReport(context.Background(), "c1", 1, 100, 40, true); err != nil || got != nil {
		t.Fatalf("got %v, %v", got, err)
	}
	must := fake.body(t, 0)["query"].(map[string]any)["bool"].(map[string]any)["must"].([]any)
	if len(must) != 2 {
		t.Fatalf("active filter missing: %v", must)
	}
}

func TestWorkerLogStatsBulkIndexesNonZeroValues(t *testing.T) {
	store, fake := newStore(t, `{"errors":false,"items":[]}`)
	one, zero := 1.5, 0.0
	added, err := store.Workers().LogStats(context.Background(), "Comp1", "w1", 1700000000, "", port.MachineStats{
		CPUUsage: []float64{10, 0}, MemoryUsed: &one, MemoryFree: &zero, GPUUsage: nil,
	})
	if err != nil || added != 3 {
		t.Fatalf("added=%d err=%v", added, err)
	}
	if fake.requests[0].Path != "/_bulk" {
		t.Fatalf("path %q", fake.requests[0].Path)
	}
	lines := strings.Split(strings.TrimSpace(fake.requests[0].Body), "\n")
	if len(lines) != 6 {
		t.Fatalf("bulk lines %v", lines)
	}
	var action map[string]map[string]string
	_ = json.Unmarshal([]byte(lines[0]), &action)
	if action["index"]["_index"] != "worker_stats_comp1_2024-05" {
		t.Fatalf("action %v", action)
	}
	var doc map[string]any
	_ = json.Unmarshal([]byte(lines[3]), &doc)
	if doc["variant"] != "1" || doc["metric"] != "cpu_usage" || doc["category"] != "cpu" || doc["value"] != float64(0) || doc["task"] != nil || doc["worker"] != "w1" {
		t.Fatalf("doc %v", doc)
	}
	_ = json.Unmarshal([]byte(lines[5]), &doc)
	if doc["variant"] != "total" || doc["metric"] != "memory_used" || doc["category"] != "memory" {
		t.Fatalf("doc %v", doc)
	}
}

func TestWorkerLogStatsEmptyAndFailures(t *testing.T) {
	store, fake := newStore(t)
	if added, err := store.Workers().LogStats(context.Background(), "c", "w", 1, "t", port.MachineStats{}); err != nil || added != 0 || len(fake.requests) != 0 {
		t.Fatalf("empty stats must not call elastic: %d %v %d", added, err, len(fake.requests))
	}
	store, _ = newStore(t, `{"errors":true,"items":[]}`)
	v := 1.0
	if _, err := store.Workers().LogStats(context.Background(), "c", "w", 1, "t", port.MachineStats{NetworkRX: &v}); err == nil {
		t.Fatal("item errors must fail the bulk call")
	}
}

func TestServingLogStats(t *testing.T) {
	store, fake := newStore(t, `{"result":"created"}`)
	url, up, req := "http://a", 5, 7
	free, used := 100.0, 300.0
	entry := &port.ServingContainer{
		ContainerID: "c1", CompanyID: "Comp1", EndpointURL: &url, UptimeSec: &up, RequestsNum: &req,
		MachineStats: &port.MachineStats{CPUUsage: []float64{10, 30}, MemoryFree: &free, MemoryUsed: &used, GPUMemoryUsed: []float64{4, 6}},
	}
	if err := store.Serving().LogStats(context.Background(), entry); err != nil {
		t.Fatal(err)
	}
	if fake.requests[0].Method != http.MethodPost || fake.requests[0].Path != "/serving_stats_comp1_2024-05/_doc" {
		t.Fatalf("request %+v", fake.requests[0])
	}
	doc := fake.body(t, 0)
	checks := map[string]any{
		"timestamp": float64(fixedNow.UnixMilli()), "container_id": "c1", "endpoint_url": "http://a", "requests_num": float64(7),
		"cpu_usage": 20.0, "cpu_num": float64(2), "memory_total": 400.0, "memory_free": 100.0,
		"gpu_memory_used": 5.0, "gpu_memory_total": 5.0, "gpu_usage": nil, "gpu_num": nil, "latency_ms": nil,
	}
	for key, want := range checks {
		if got, ok := doc[key]; !ok || got != want {
			t.Errorf("%s=%v (present=%v), want %v", key, got, ok, want)
		}
	}
}

func TestServingLogStatsErrors(t *testing.T) {
	var nilStore ServingStats
	nilStore.Store = &Store{}
	if err := nilStore.LogStats(context.Background(), &port.ServingContainer{CompanyID: "c"}); err == nil {
		t.Fatal("expected an error without a client")
	}
}

func TestEndpointMetrics(t *testing.T) {
	store, fake := newStore(t,
		`{"aggregations":{"instances":{"buckets":[{"key":"c2"},{"key":"c1"}]}}}`,
		`{"aggregations":{"dates":{"buckets":[
			{"key":1000,"total_instances":{"value":3},"instances":{"buckets":[{"key":"c1","sample":{"value":1.234}},{"key":"c2","sample":{"value":2.0}}]}},
			{"key":2000,"total_instances":{"value":1},"instances":{"buckets":[{"key":"c1","sample":{"value":1.0}}]}},
			{"key":99000,"total_instances":{"value":9},"instances":{"buckets":[]}}]}}}`)
	got, err := store.Serving().EndpointMetrics(context.Background(), "c1", port.MetricsHistoryRequest{
		FromDate: 1, ToDate: 100, Interval: 10, EndpointURL: "http://a", MetricType: "requests_min", InstanceCharts: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(got)
	var data map[string]any
	_ = json.Unmarshal(raw, &data)
	total := data["total"].(map[string]any)
	if data["computed_interval"] != float64(40) || total["title"] != "Requests per Minute" {
		t.Fatalf("data %v", data)
	}
	if dates := total["dates"].([]any); len(dates) != 2 || dates[1] != float64(2000) {
		t.Fatalf("dates %v (the incomplete last interval must be dropped)", dates)
	}
	if values := total["values"].([]any); values[0] != float64(3) || values[1] != float64(1) {
		t.Fatalf("values %v", values)
	}
	instances := data["instances"].(map[string]any)
	c1, c2 := instances["c1"].(map[string]any), instances["c2"].(map[string]any)
	if c1["values"].([]any)[0] != 1.23 || c2["values"].([]any)[1] != float64(0) || c2["title"] != "c2" {
		t.Fatalf("instances %v", instances)
	}

	second := fake.body(t, 1)
	dates := second["aggs"].(map[string]any)["dates"].(map[string]any)
	if _, ok := dates["date_histogram"].(map[string]any)["extended_bounds"]; !ok {
		t.Fatalf("non-request metrics must use extended bounds: %v", dates)
	}
	if _, ok := dates["aggs"].(map[string]any)["total_instances"].(map[string]any)["sum_bucket"]; !ok {
		t.Fatalf("requests_min must be summed: %v", dates)
	}
}

func TestEndpointMetricsValidationAndEmpty(t *testing.T) {
	store, _ := newStore(t, `{"aggregations":{"instances":{"buckets":[]}}}`)
	got, err := store.Serving().EndpointMetrics(context.Background(), "c1", port.MetricsHistoryRequest{FromDate: 1, ToDate: 100, Interval: 60, MetricType: "requests"})
	if err != nil || got["computed_interval"] != 60 || len(got["instances"].(map[string]any)) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
	var apiErr *apierr.Error
	_, err = store.Serving().EndpointMetrics(context.Background(), "c1", port.MetricsHistoryRequest{FromDate: 100, ToDate: 1, Interval: 60, MetricType: "requests"})
	if !errors.As(err, &apiErr) || apiErr.Subcode != 16 {
		t.Fatalf("error %v", err)
	}
	_, err = store.Serving().EndpointMetrics(context.Background(), "c1", port.MetricsHistoryRequest{FromDate: 1, ToDate: 100, Interval: 60, MetricType: "bogus"})
	if !errors.As(err, &apiErr) || apiErr.Code != 500 {
		t.Fatalf("error %v", err)
	}
}

func TestEndpointMetricsWithoutInstanceCharts(t *testing.T) {
	store, fake := newStore(t,
		`{"aggregations":{"instances":{"buckets":[{"key":"c1"}]}}}`,
		`{"aggregations":{"dates":{"buckets":[{"key":1000,"total_instances":{"value":2048}}]}}}`)
	got, err := store.Serving().EndpointMetrics(context.Background(), "c1", port.MetricsHistoryRequest{
		FromDate: 1, ToDate: 100, Interval: 10, EndpointURL: "u", MetricType: "ram_total", InstanceCharts: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	values := got["total"].(map[string]any)["values"].([]float64)
	if len(values) != 1 || values[0] != 2 {
		t.Fatalf("values %v (MB must convert to GB)", values)
	}
	if !strings.Contains(fake.requests[1].Query, "filter_path=aggregations.dates.buckets.total_instances") {
		t.Fatalf("query %q", fake.requests[1].Query)
	}
	if len(got["instances"].(map[string]any)) != 0 {
		t.Fatalf("instances %v", got["instances"])
	}
}

func TestAgentStats(t *testing.T) {
	store, fake := newStore(t, `{"aggregations":{"workers":{"buckets":[{"key":"w1",
		"categories":{"buckets":[{"key":"cpu","count":{"value":8}},{"key":"gpu","count":{"value":1}}]},
		"metrics":{"buckets":[
			{"key":"cpu_usage","min":{"value":1},"max":{"value":9},"avg":{"value":4.5}},
			{"key":"memory_used","min":{"value":2},"max":{"value":3},"avg":{"value":2.5}},
			{"key":"disk_read","min":{"value":0},"max":{"value":0},"avg":{"value":0}}]}}]}}}`)
	got, err := store.Agents().ResourceStats(context.Background(), "c1", 3600)
	if err != nil || len(got) != 1 {
		t.Fatalf("got %+v, %v", got, err)
	}
	data := got[0].Data
	cpu := data["cpu_usage"].(map[string]any)
	if got[0].ID != "w1" || data["num_cores"] != float64(8) || data["interval_sec"] != 3600.0 || cpu["avg"] != 4.5 || data["mem_used_gb"] == nil {
		t.Fatalf("agent %+v", got[0])
	}
	if _, ok := data["disk_read"]; ok {
		t.Fatal("unmapped metrics must be ignored")
	}
	if rng := fake.body(t, 0)["query"].(map[string]any)["range"].(map[string]any)["timestamp"].(map[string]any); rng["gte"] != float64(fixedNow.Unix()-3600) || rng["lte"] != float64(fixedNow.Unix()) {
		t.Fatalf("range %v", rng)
	}

	store, _ = newStore(t, `{"aggregations":{"workers":{"buckets":[{"key":"w1","last_activity_time":{"value":1700000000000}}]}}}`)
	active, err := store.Agents().ActiveWorkers(context.Background(), "c1", 1, 2)
	if err != nil || len(active) != 1 || active[0].Data["last_activity_time"] != 1.7e12 {
		t.Fatalf("active %+v, %v", active, err)
	}
}

func TestSearchReportsElasticErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"boom"}`))
	}))
	defer server.Close()
	client, err := elasticsearch.NewClient(elasticsearch.Config{Addresses: []string{server.URL}, MaxRetries: 1})
	if err != nil {
		t.Fatal(err)
	}
	store := New(client, Options{})
	if _, err := store.Agents().ActiveWorkers(context.Background(), "c1", 1, 2); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("error %v", err)
	}
	if _, err := New(nil, Options{}).Agents().ActiveWorkers(context.Background(), "c1", 1, 2); err == nil {
		t.Fatal("expected an error without a client")
	}
}
