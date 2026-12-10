package eventmetric

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/clearml/clearml-server/internal/application/registry"
	"github.com/clearml/clearml-server/internal/model"
)

// unavailableEntities stands for a repository whose database is not configured.
type unavailableEntities struct{}

func (unavailableEntities) Find(context.Context, string, []string, bool, []string) ([]Entity, error) {
	return nil, errors.New("mongo client is not configured")
}

func (unavailableEntities) XAxisLabels(context.Context, string, bool) (map[MetricKey]string, error) {
	return nil, errors.New("mongo client is not configured")
}

func (unavailableEntities) MetricUpdateTimes(context.Context, []string, EventType) (map[string]map[string]int64, error) {
	return nil, errors.New("mongo client is not configured")
}

func TestRegisterWithoutClients(t *testing.T) {
	reg := registry.New()
	if err := NewService(nil, unavailableEntities{}, nil, DefaultSettings(), nil).Register(reg); err != nil {
		t.Fatalf("register: %v", err)
	}
	names := map[string][]model.Version{}
	for _, ep := range reg.List() {
		if !ep.Authorize {
			t.Errorf("%s must require authorization", ep.Name)
		}
		names[ep.Name] = append(names[ep.Name], ep.MinVersion)
	}
	want := map[string]int{
		"events.get_vector_metrics_and_variants": 1, "events.get_scalar_metrics_and_variants": 1,
		"events.vector_metrics_iter_histogram": 1, "events.get_task_events": 1, "events.get_scalar_metric_data": 1,
		"events.get_task_latest_scalar_values": 1, "events.scalar_metrics_iter_histogram": 1,
		"events.multi_task_scalar_metrics_iter_histogram": 1, "events.get_task_single_value_metrics": 1,
		"events.get_multi_task_plots": 2, "events.get_task_plots": 2, "events.plots": 1, "events.debug_images": 3,
		"events.get_debug_image_sample": 1, "events.next_debug_image_sample": 1, "events.get_plot_sample": 1,
		"events.next_plot_sample": 1, "events.get_task_metrics": 1, "events.get_multi_task_metrics": 1,
		"events.scalar_metrics_iter_raw": 1,
	}
	for name, count := range want {
		if len(names[name]) != count {
			t.Errorf("%s registered %d times, want %d", name, len(names[name]), count)
		}
	}
	for _, excluded := range []string{"events.add", "events.add_batch", "events.get_task_log", "events.download_task_log",
		"events.delete_for_task", "events.delete_for_model", "events.clear_task_log", "events.clear_scroll"} {
		if _, ok := names[excluded]; ok {
			t.Errorf("%s belongs to another package", excluded)
		}
	}

	// A missing database must produce an API error at call time instead of a panic.
	ep, _ := reg.Resolve("events.get_scalar_metrics_and_variants", v(2, 20))
	resp := ep.Handler(t.Context(), &model.Request{Data: map[string]any{"task": "t1"}, Identity: &model.Identity{CompanyID: "c1"}})
	if resp.Code != http.StatusInternalServerError {
		t.Fatalf("code = %d, want 500", resp.Code)
	}
}

func TestEndpointVersionResolution(t *testing.T) {
	h := newHarness(t)
	tests := []struct {
		name    string
		version model.Version
		want    model.Version
	}{
		{"events.debug_images", v(1, 7), v(1, 0)},
		{"events.debug_images", v(1, 8), v(1, 8)},
		{"events.debug_images", v(2, 6), v(1, 8)},
		{"events.debug_images", v(2, 7), v(2, 7)},
		{"events.get_task_plots", v(1, 7), v(1, 0)},
		{"events.get_task_plots", v(2, 20), v(1, 8)},
		{"events.get_multi_task_plots", v(1, 7), v(1, 0)},
		{"events.get_multi_task_plots", v(1, 8), v(1, 8)},
	}
	for _, tc := range tests {
		ep, ok := h.registry.Resolve(tc.name, tc.version)
		if !ok || ep.MinVersion != tc.want {
			t.Errorf("%s@%s resolved to %v (ok=%v), want %s", tc.name, tc.version, ep.MinVersion, ok, tc.want)
		}
	}
	if _, ok := h.registry.Resolve("events.scalar_metrics_iter_raw", v(2, 15)); ok {
		t.Error("scalar_metrics_iter_raw must need 2.16")
	}
}

func metricsAggResponder(metrics string) func(string, obj, SearchOptions) (obj, error) {
	return func(_ string, body obj, _ SearchOptions) (obj, error) {
		if hasKey(body, "aggs", "metrics_count") {
			return map[string]any{"aggregations": map[string]any{"metrics_count": map[string]any{"value": 1}}}, nil
		}
		return jsonObj(metrics), nil
	}
}

func jsonObj(text string) obj {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var out obj
	if err := dec.Decode(&out); err != nil {
		panic(err)
	}
	return out
}

func TestMetricsAndVariants(t *testing.T) {
	response := `{"aggregations":{"metrics":{"buckets":[
		{"key":"loss","variants":{"buckets":[{"key":"train"},{"key":"val"}]}},
		{"key":"acc","variants":{"buckets":[{"key":"val"}]}}]}}}`
	tests := []struct {
		endpoint  string
		indexType string
	}{
		{"events.get_scalar_metrics_and_variants", "training_stats_scalar"},
		{"events.get_vector_metrics_and_variants", "training_stats_vector"},
	}
	for _, tc := range tests {
		t.Run(tc.endpoint, func(t *testing.T) {
			h := newHarness(t)
			h.store.respond = metricsAggResponder(response)
			out := h.ok(t, tc.endpoint, v(2, 20), map[string]any{"task": "t1"})
			jsonEqual(t, out, `{"metrics":{"loss":["train","val"],"acc":["val"]}}`)
			call := h.store.lastSearch(t)
			if call.Index != "events-"+tc.indexType+"-c1" {
				t.Errorf("index = %s", call.Index)
			}
			must := asSlice(nget(call.Body, "query", "bool", "must"))
			if len(must) != 1 || nget(must[0], "term", "task") != "t1" {
				t.Errorf("unexpected query %v", call.Body["query"])
			}
		})
	}

	t.Run("missing index returns empty metrics", func(t *testing.T) {
		h := newHarness(t)
		h.store.missing["events-training_stats_scalar-c1"] = true
		out := h.ok(t, "events.get_scalar_metrics_and_variants", v(2, 20), map[string]any{"task": "t1"})
		jsonEqual(t, out, `{"metrics":{}}`)
	})

	t.Run("model events use the model collection", func(t *testing.T) {
		h := newHarness(t)
		h.store.respond = metricsAggResponder(response)
		h.ok(t, "events.get_scalar_metrics_and_variants", v(2, 20), map[string]any{"task": "m1", "model_events": true})
		resp := h.call(t, "events.get_scalar_metrics_and_variants", v(2, 20), map[string]any{"task": "m1"})
		if resp.Code != 400 || resp.Subcode != 101 {
			t.Fatalf("task lookup of a model id: %d/%d", resp.Code, resp.Subcode)
		}
	})
}

func TestValidationAndLookupErrors(t *testing.T) {
	h := newHarness(t)
	tests := []struct {
		name     string
		endpoint string
		data     map[string]any
		code     int
		subcode  int
		contains string
	}{
		{"missing task", "events.get_scalar_metrics_and_variants", map[string]any{}, 400, 12, "task"},
		{"unknown task", "events.get_scalar_metrics_and_variants", map[string]any{"task": "nope"}, 400, 101, "ids=(nope)"},
		{"unknown model", "events.vector_metrics_iter_histogram", map[string]any{"task": "nope", "metric": "m", "variant": "v", "model_events": true}, 400, 201, "invalid model id"},
		{"bad samples", "events.scalar_metrics_iter_histogram", map[string]any{"task": "t1", "samples": 7000}, 400, 12, "samples"},
		{"bad key", "events.scalar_metrics_iter_histogram", map[string]any{"task": "t1", "key": "bogus"}, 400, 12, "key"},
		{"empty tasks", "events.get_task_single_value_metrics", map[string]any{"tasks": []any{}}, 400, 12, "tasks"},
		{"too many tasks", "events.multi_task_scalar_metrics_iter_histogram", map[string]any{"tasks": manyTasks(101)}, 400, 12, "tasks"},
		{"bad event type", "events.get_task_metrics", map[string]any{"tasks": []any{"t1"}, "event_type": "bogus"}, 400, 12, "event_type"},
		{"missing event type", "events.get_task_metrics", map[string]any{"tasks": []any{"t1"}}, 400, 12, "event_type"},
		{"empty metrics", "events.plots", map[string]any{"metrics": []any{}}, 400, 12, "metrics"},
		{"bad iters", "events.debug_images", map[string]any{"metrics": []any{map[string]any{"task": "t1"}}, "iters": 0}, 400, 12, "iters"},
		{"next sample bad scroll", "events.next_plot_sample", map[string]any{"task": "t1", "scroll_id": "zzz"}, 400, 1104, "scroll_id=zzz"},
		{"raw negative batch", "events.scalar_metrics_iter_raw", map[string]any{"task": "t1", "metric": map[string]any{"metric": "m"}, "batch_size": -1}, 400, 12, "non negative"},
		{"raw missing metric", "events.scalar_metrics_iter_raw", map[string]any{"task": "t1"}, 400, 12, "metric"},
		{"get_task_events bad scroll", "events.get_task_events", map[string]any{"task": "t1", "scroll_id": "bad"}, 400, 1104, "scroll_id=bad"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp := h.call(t, tc.endpoint, v(2, 20), tc.data)
			if resp.Code != tc.code || resp.Subcode != tc.subcode || !strings.Contains(resp.Message, tc.contains) {
				t.Fatalf("got %d/%d %q, want %d/%d containing %q", resp.Code, resp.Subcode, resp.Message, tc.code, tc.subcode, tc.contains)
			}
		})
	}
}

func TestVectorMetricsIterHistogram(t *testing.T) {
	h := newHarness(t)
	h.store.respond = func(_ string, _ obj, _ SearchOptions) (obj, error) {
		return jsonObj(`{"hits":{"total":{"value":2},"hits":[
			{"_source":{"iter":1,"value":[1.5,2.5]}},{"_source":{"iter":2,"value":[3,4]}}]}}`), nil
	}
	out := h.ok(t, "events.vector_metrics_iter_histogram", v(2, 20), map[string]any{"task": "t1", "metric": "hist", "variant": "w"})
	jsonEqual(t, out, `{"metric":"hist","variant":"w","iterations":[1,2],"vectors":[[1.5,2.5],[3,4]]}`)
	call := h.store.lastSearch(t)
	if call.Index != "events-training_stats_vector-c1" || nget(call.Body, "size") != 10000 {
		t.Errorf("unexpected search %v", call)
	}
}

func TestGetTaskLatestScalarValues(t *testing.T) {
	h := newHarness(t)
	h.store.respond = func(_ string, body obj, _ SearchOptions) (obj, error) {
		switch {
		case hasKey(body, "aggs", "metrics_count"):
			return jsonObj(`{"aggregations":{"metrics_count":{"value":1}}}`), nil
		case hasKey(body, "aggs", "metrics"):
			return jsonObj(`{"aggregations":{"metrics":{"buckets":[{"key":"loss","variants":{"buckets":[
				{"key":"train","last_timestamp":{"value":1700000000500},
				 "last_value":{"hits":{"hits":[{"fields":{"value":[0.25]}}]}},
				 "last_10_value":{"hits":{"hits":[{"fields":{"value":[0.75]}}]}}},
				{"key":"val","last_timestamp":{"value":1700000000100},
				 "last_value":{"hits":{"hits":[{"fields":{"value":[0.5]}}]}},
				 "last_10_value":{"hits":{"hits":[{"fields":{"value":[0.6]}}]}}}]}}]}}}`), nil
		}
		return jsonObj(`{"aggregations":{"tasks":{"buckets":[{"key":"t1","iters":{"buckets":[{"key":42}]}}]}}}`), nil
	}
	out := h.ok(t, "events.get_task_latest_scalar_values", v(2, 20), map[string]any{"task": "t1"})
	jsonEqual(t, out, `{"metrics":[{"name":"loss","variants":[
		{"name":"train","last_value":0.25,"last_10_value":0.75},
		{"name":"val","last_value":0.5,"last_10_value":0.6}]}],
		"last_iter":42,"name":"task one","status":"created","last_timestamp":1700000000500}`)
}

func TestGetTaskMetrics(t *testing.T) {
	h := newHarness(t)
	h.store.respond = func(_ string, body obj, _ SearchOptions) (obj, error) {
		task := nget(asSlice(nget(body, "query", "bool", "must"))[0], "term", "task")
		if task == "t1" {
			return jsonObj(`{"aggregations":{"metrics":{"buckets":[{"key":"a"},{"key":"b"}]}}}`), nil
		}
		return jsonObj(`{"aggregations":{"metrics":{"buckets":[]}}}`), nil
	}
	out := h.ok(t, "events.get_task_metrics", v(2, 20), map[string]any{"tasks": []any{"t1", "t2"}, "event_type": "training_stats_scalar"})
	jsonEqual(t, out, `{"metrics":[{"task":"t1","metrics":["a","b"]},{"task":"t2","metrics":[]}]}`)

	h.store.missing["events-plot-c1"] = true
	out = h.ok(t, "events.get_task_metrics", v(2, 20), map[string]any{"tasks": []any{"t1"}, "event_type": "plot"})
	jsonEqual(t, out, `{"metrics":[]}`)
}

func TestGetMultiTaskMetrics(t *testing.T) {
	h := newHarness(t)
	h.store.respond = func(index string, body obj, _ SearchOptions) (obj, error) {
		if hasKey(body, "aggs", "metrics_count") {
			return jsonObj(`{"aggregations":{"metrics_count":{"value":2}}}`), nil
		}
		if strings.HasSuffix(index, "-c1") {
			return jsonObj(`{"aggregations":{"metrics":{"buckets":[
				{"key":"loss","variants":{"buckets":[{"key":"val"},{"key":"train"}]}}]}}}`), nil
		}
		return jsonObj(`{"aggregations":{"metrics":{"buckets":[
			{"key":"loss","variants":{"buckets":[{"key":"test"}]}},{"key":"acc","variants":{"buckets":[{"key":"val"}]}}]}}}`), nil
	}
	out := h.ok(t, "events.get_multi_task_metrics", v(2, 20), map[string]any{"tasks": []any{"t1", "t3"}, "event_type": "training_stats_scalar"})
	jsonEqual(t, out, `{"metrics":[
		{"metric":"acc","variants":["val"]},
		{"metric":"loss","variants":["test","train","val"]}]}`)
	indexes := map[string]bool{}
	for _, call := range h.store.searches {
		indexes[call.Index] = true
	}
	if !indexes["events-training_stats_scalar-c1"] || !indexes["events-training_stats_scalar-c2"] {
		t.Errorf("tasks must be queried in their index companies: %v", indexes)
	}
}

func TestGetTaskSingleValueMetrics(t *testing.T) {
	h := newHarness(t)
	h.store.respond = func(index string, body obj, _ SearchOptions) (obj, error) {
		if strings.HasSuffix(index, "-c2") {
			return jsonObj(`{"hits":{"total":{"value":0},"hits":[]}}`), nil
		}
		return jsonObj(`{"hits":{"total":{"value":2},"hits":[
			{"_source":{"task":"t1","metric":"m","variant":"v","value":3.5,"timestamp":10,"iter":-2147483648}},
			{"_source":{"task":"t1","metric":"m2","variant":"v","value":1,"timestamp":11,"iter":-2147483648}}]}}`), nil
	}
	out := h.ok(t, "events.get_task_single_value_metrics", v(2, 20), map[string]any{
		"tasks":   []any{"t1", "t3"},
		"metrics": []any{map[string]any{"metric": "m", "variants": []any{"v"}}},
	})
	jsonEqual(t, out, `{"tasks":[{"task":"t1","task_name":"task one","values":[
		{"metric":"m","variant":"v","value":3.5,"timestamp":10},
		{"metric":"m2","variant":"v","value":1,"timestamp":11}]}]}`)
	var c1 searchCall
	for _, call := range h.store.searches {
		if strings.HasSuffix(call.Index, "-c1") {
			c1 = call
		}
	}
	must := asSlice(nget(c1.Body, "query", "bool", "must"))
	if len(must) != 3 || nget(must[1], "term", "iter") != SingleScalarIteration {
		t.Errorf("single value query must filter on the single iteration: %v", c1.Body)
	}
}

func TestGetScalarMetricDataScroll(t *testing.T) {
	h := newHarness(t)
	h.store.respond = func(_ string, _ obj, opts SearchOptions) (obj, error) {
		res := jsonObj(`{"_scroll_id":"sc1","hits":{"total":{"value":2},"hits":[
			{"_source":{"iter":2,"value":1}},{"_source":{"iter":1,"value":2}}]}}`)
		if opts.Scroll == "" {
			delete(res, "_scroll_id")
		}
		return res, nil
	}
	h.store.scrolls["sc1"] = jsonObj(`{"_scroll_id":"sc1","hits":{"total":{"value":2},"hits":[]}}`)

	out := h.ok(t, "events.get_scalar_metric_data", v(2, 20), map[string]any{"task": "t1", "metric": "loss"})
	if out["scroll_id"] != "sc1" || fmt.Sprint(out["returned"]) != "2" {
		t.Fatalf("unexpected response %v", out)
	}
	call := h.store.lastSearch(t)
	if call.Opts.Scroll != "1h" || !call.Opts.IgnoreMissing {
		t.Errorf("search options = %+v", call.Opts)
	}
	jsonEqual(t, call.Body["sort"], `[{"iter":{"order":"desc"}}]`)
	jsonEqual(t, nget(call.Body, "query", "bool", "must"), `[{"bool":{"should":[{"term":{"metric":"loss"}}]}},{"terms":{"task":["t1"]}}]`)

	// An exhausted scroll is cleared and replaced by the empty marker.
	out = h.ok(t, "events.get_scalar_metric_data", v(2, 20), map[string]any{"task": "t1", "metric": "loss", "scroll_id": "sc1"})
	if out["scroll_id"] != emptyScroll || len(h.store.cleared) != 1 || h.store.cleared[0] != "sc1" {
		t.Fatalf("scroll not released: %v cleared=%v", out["scroll_id"], h.store.cleared)
	}
	out = h.ok(t, "events.get_scalar_metric_data", v(2, 20), map[string]any{"task": "t1", "metric": "loss", "scroll_id": emptyScroll})
	jsonEqual(t, out["events"], `[]`)

	out = h.ok(t, "events.get_scalar_metric_data", v(2, 20), map[string]any{"task": "t1", "metric": "loss", "no_scroll": true})
	if out["scroll_id"] != nil {
		t.Fatalf("no_scroll must not return scroll id: %v", out["scroll_id"])
	}
	if h.store.lastSearch(t).Opts.Scroll != "" {
		t.Error("no_scroll must not request a scroll")
	}
}

func manyTasks(n int) []any {
	out := make([]any, n)
	for i := range out {
		out[i] = "t1"
	}
	return out
}
