package eventmetric

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const debugInitResponse = `{"aggregations":{"metrics":{"buckets":[{"key":"m","last_event_timestamp":{"value":100},
	"variants":{"buckets":[{"key":"v","urls":{"buckets":[{"key":"u","iters":{"hits":{"hits":[
		{"_source":{"iter":9}},{"_source":{"iter":4}}]}}}]}},
	{"key":"w","urls":{"buckets":[{"key":"u2","iters":{"hits":{"hits":[{"_source":{"iter":9}}]}}}]}}]}}]}}}`

func debugImagesResponder(initCalls *int) func(string, obj, SearchOptions) (obj, error) {
	return func(_ string, body obj, _ SearchOptions) (obj, error) {
		switch {
		case hasKey(body, "aggs", "metrics_count"):
			return jsonObj(`{"aggregations":{"metrics_count":{"value":1}}}`), nil
		case hasKey(body, "aggs", "metrics", "aggs", "variants", "aggs", "urls"):
			*initCalls++
			return jsonObj(debugInitResponse), nil
		}
		return jsonObj(`{"aggregations":{"iters":{"buckets":[
			{"key":9,"metrics":{"buckets":[{"key":"m","variants":{"buckets":[
				{"key":"v","events":{"hits":{"hits":[{"_source":{"metric":"m","variant":"v","iter":9,"url":"u"}}]}}},
				{"key":"x","events":{"hits":{"hits":[{"_source":{"metric":"m","variant":"x","iter":9,"url":"ux"}}]}}}]}}]}},
			{"key":3,"metrics":{"buckets":[{"key":"m","variants":{"buckets":[
				{"key":"v","events":{"hits":{"hits":[{"_source":{"metric":"m","variant":"v","iter":3,"url":"old"}}]}}}]}}]}}]}}}`), nil
	}
}

func TestDebugImagesIterator(t *testing.T) {
	h := newHarness(t)
	initCalls := 0
	h.store.respond = debugImagesResponder(&initCalls)

	data := map[string]any{"metrics": []any{map[string]any{"task": "t1"}}, "iters": 2}
	out := h.ok(t, "events.debug_images", v(2, 7), data)
	jsonEqual(t, out["metrics"], `[{"task":"t1","iterations":[{"iter":9,"events":[
		{"metric":"m","variant":"v","iter":9,"url":"u"},
		{"metric":"m","variant":"x","iter":9,"url":"ux"}]}]}]`)
	scrollID, _ := out["scroll_id"].(string)
	if scrollID == "" || initCalls != 1 {
		t.Fatalf("scroll id %q, init calls %d", scrollID, initCalls)
	}

	raw := h.states.data[metricEventsStateClass+"/"+scrollID]
	var state metricEventsState
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		t.Fatalf("saved state: %v (%s)", err, raw)
	}
	task := state.Tasks[0]
	if *task.LastMaxIter != 9 || *task.LastMinIter != 9 || task.Metrics[0].Timestamp != 100 {
		t.Fatalf("state = %+v", task)
	}
	if got := task.Metrics[0].Variants[0].LastInvalidIteration; got == nil || *got != 4 {
		t.Fatalf("recycled urls must set the last invalid iteration, got %v", got)
	}
	if task.Metrics[0].Variants[1].LastInvalidIteration != nil {
		t.Error("variant w has a single iteration and no invalid range")
	}

	// The next page continues from the stored iteration without re-initializing the states.
	h.store.searches = nil
	data["scroll_id"] = scrollID
	h.ok(t, "events.debug_images", v(2, 7), data)
	if initCalls != 1 {
		t.Errorf("state must be reused, init calls = %d", initCalls)
	}
	must := asSlice(nget(h.store.lastSearch(t).Body, "query", "bool", "must"))
	jsonEqual(t, must[len(must)-1], `{"range":{"iter":{"lt":9}}}`)

	// Navigating later from the first page asks for newer iterations in ascending order.
	h.store.searches = nil
	data["navigate_earlier"] = false
	out = h.ok(t, "events.debug_images", v(2, 7), data)
	body := h.store.lastSearch(t).Body
	must = asSlice(nget(body, "query", "bool", "must"))
	jsonEqual(t, must[len(must)-1], `{"range":{"iter":{"gt":9}}}`)
	jsonEqual(t, nget(body, "aggs", "iters", "terms", "order"), `{"_key":"asc"}`)
	if nget(asSlice(out["metrics"])[0], "task") != "t1" {
		t.Fatalf("unexpected response %v", out)
	}
}

func TestDebugImagesSpecificVariantsDropUninitialized(t *testing.T) {
	h := newHarness(t)
	initCalls := 0
	h.store.respond = debugImagesResponder(&initCalls)
	out := h.ok(t, "events.debug_images", v(2, 7), map[string]any{
		"metrics": []any{map[string]any{"task": "t1", "metric": "m", "variants": []any{"v"}}},
	})
	events := asSlice(nget(asSlice(nget(asSlice(out["metrics"])[0], "iterations"))[0], "events"))
	if len(events) != 1 || nget(events[0], "variant") != "v" {
		t.Fatalf("variant x was not requested and must be dropped: %v", events)
	}
}

func TestDebugImagesRefreshReinitializesUpdatedMetrics(t *testing.T) {
	h := newHarness(t)
	initCalls := 0
	h.store.respond = debugImagesResponder(&initCalls)
	data := map[string]any{"metrics": []any{map[string]any{"task": "t1"}}}
	out := h.ok(t, "events.debug_images", v(2, 7), data)
	data["scroll_id"] = out["scroll_id"]

	data["refresh"] = true
	h.entities.updates = map[string]map[string]int64{"t1": {"m": 100}}
	h.ok(t, "events.debug_images", v(2, 7), data)
	if initCalls != 1 {
		t.Fatalf("unchanged metrics must not be re-initialized, init calls = %d", initCalls)
	}

	h.entities.updates = map[string]map[string]int64{"t1": {"m": 500}}
	h.ok(t, "events.debug_images", v(2, 7), data)
	if initCalls != 2 {
		t.Fatalf("updated metric must be re-initialized, init calls = %d", initCalls)
	}
	raw := h.states.data[metricEventsStateClass+"/"+out["scroll_id"].(string)]
	if !strings.Contains(raw, `"timestamp":100`) {
		t.Errorf("state not updated: %s", raw)
	}
}

func TestMetricEventsEmptyIndex(t *testing.T) {
	h := newHarness(t)
	h.store.missing["events-training_stats_scalar-c1"] = true
	h.store.missing["events-training_debug_image-c1"] = true
	out := h.ok(t, "events.debug_images", v(2, 7), map[string]any{"metrics": []any{map[string]any{"task": "t1"}}})
	jsonEqual(t, out, `{"metrics":[]}`)
}

func TestPlotsIteratorUncompresses(t *testing.T) {
	h := newHarness(t)
	h.store.respond = func(_ string, body obj, _ SearchOptions) (obj, error) {
		switch {
		case hasKey(body, "aggs", "metrics_count"):
			return jsonObj(`{"aggregations":{"metrics_count":{"value":1}}}`), nil
		case hasKey(body, "aggs", "metrics"):
			return jsonObj(`{"aggregations":{"metrics":{"buckets":[{"key":"roc","last_event_timestamp":{"value":7},
				"variants":{"buckets":[{"key":"v"}]}}]}}}`), nil
		}
		return jsonObj(fmt.Sprintf(`{"aggregations":{"iters":{"buckets":[{"key":2,"metrics":{"buckets":[
			{"key":"roc","variants":{"buckets":[{"key":"v","events":{"hits":{"hits":[
				{"_source":{"metric":"roc","variant":"v","iter":2,"plot_data":%q}}]}}}]}}]}}]}}}`, compressPlot(t, "PLOT"))), nil
	}
	out := h.ok(t, "events.plots", v(2, 20), map[string]any{"metrics": []any{map[string]any{"task": "t1"}}})
	jsonEqual(t, out["metrics"], `[{"task":"t1","iterations":[{"iter":2,"events":[
		{"metric":"roc","variant":"v","iter":2,"plot_str":"PLOT"}]}]}]`)
	var eventSearch obj
	for _, call := range h.store.searches {
		if hasKey(call.Body, "aggs", "iters") {
			eventSearch = call.Body
		}
	}
	jsonEqual(t, nget(eventSearch, "aggs", "iters", "aggs", "metrics", "aggs", "variants", "aggs", "events", "top_hits", "sort"),
		`{"timestamp":{"order":"desc"}}`)
	if h.store.searches[0].Index != "events-plot-c1" {
		t.Errorf("index = %s", h.store.searches[0].Index)
	}
}

func TestBuildTaskMetrics(t *testing.T) {
	m := func(s string) *string { return &s }
	got := buildTaskMetrics([]taskMetric{
		{Task: "a", Metric: m("x"), Variants: []string{"1"}},
		{Task: "b", Metric: m("y")},
		{Task: "a", Metric: m("x"), Variants: []string{"2"}},
		{Task: "a", Metric: m("z")},
		{Task: "b", Metric: nil},
		{Task: "b", Metric: m("q")},
	})
	if len(got) != 2 || got[0].Task != "a" || got[1].Task != "b" {
		t.Fatalf("got %+v", got)
	}
	jsonEqual(t, got[0].Metrics, `[{"Metric":"x","Variants":["2"]},{"Metric":"z","Variants":null}]`)
	if len(got[1].Metrics) != 0 {
		t.Errorf("a null metric must clear the task filter: %+v", got[1])
	}
}
