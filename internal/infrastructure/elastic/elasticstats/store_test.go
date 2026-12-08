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
	if _, err := store.search(context.Background(), "idx", map[string]any{}); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("error %v", err)
	}
	if _, err := New(nil, Options{}).search(context.Background(), "idx", map[string]any{}); err == nil {
		t.Fatal("expected an error without a client")
	}
}
