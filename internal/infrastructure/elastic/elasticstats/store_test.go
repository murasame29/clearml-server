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

	"github.com/clearml/clearml-server/internal/application/platformapi/port"
	"github.com/clearml/clearml-server/internal/model/apierr"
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
	if !errors.As(err, &apiErr) || !strings.HasSuffix(apiErr.Msg, "workers [])") {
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
