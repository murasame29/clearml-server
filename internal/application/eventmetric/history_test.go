package eventmetric

import (
	"fmt"
	"strings"
	"testing"
)

const debugVariantsResponse = `{"aggregations":{"metrics":{"buckets":[{"key":"m","variants":{"buckets":[
	{"key":"v","last_iter":{"value":9},"urls":{"buckets":[{"key":"u","max_iter":{"value":3}}]}},
	{"key":"w","last_iter":{"value":8},"urls":{"buckets":[{"key":"u2","max_iter":{"value":5}}]}}]}}]}}}`

func debugSampleResponder(event func(body obj) string) func(string, obj, SearchOptions) (obj, error) {
	return func(_ string, body obj, _ SearchOptions) (obj, error) {
		switch {
		case hasKey(body, "aggs", "metrics_count"):
			return jsonObj(`{"aggregations":{"metrics_count":{"value":1}}}`), nil
		case hasKey(body, "aggs", "metrics", "aggs", "variants", "aggs", "last_iter"):
			return jsonObj(debugVariantsResponse), nil
		}
		src := event(body)
		if src == "" {
			return jsonObj(`{"hits":{"total":{"value":0},"hits":[]}}`), nil
		}
		return jsonObj(fmt.Sprintf(`{"hits":{"total":{"value":1},"hits":[{"_source":%s}]}}`, src)), nil
	}
}

func TestDebugImageSampleNavigation(t *testing.T) {
	h := newHarness(t)
	var next string
	h.store.respond = debugSampleResponder(func(obj) string { return next })

	next = `{"task":"t1","metric":"m","variant":"v","iter":9,"url":"u"}`
	out := h.ok(t, "events.get_debug_image_sample", v(2, 12), map[string]any{"task": "t1", "metric": "m", "variant": "v"})
	scrollID := out["scroll_id"].(string)
	if scrollID == "" || fmt.Sprint(out["min_iteration"]) != "3" || fmt.Sprint(out["max_iteration"]) != "9" {
		t.Fatalf("unexpected response %v", out)
	}
	jsonEqual(t, out["event"], next)
	body := h.store.lastSearch(t).Body
	jsonEqual(t, body["sort"], `[{"iter":"desc"},{"url":"desc"}]`)
	jsonEqual(t, nget(asSlice(nget(body, "query", "bool", "must"))[4], "range", "iter"), `{"gte":3}`)

	t.Run("next variant on the same iteration", func(t *testing.T) {
		next = `{"task":"t1","metric":"m","variant":"w","iter":9,"url":"u2"}`
		out := h.ok(t, "events.next_debug_image_sample", v(2, 12), map[string]any{"task": "t1", "scroll_id": scrollID, "navigate_earlier": false})
		if nget(out["event"], "variant") != "w" || fmt.Sprint(out["min_iteration"]) != "5" || fmt.Sprint(out["max_iteration"]) != "8" {
			t.Fatalf("unexpected response %v", out)
		}
		body := h.store.lastSearch(t).Body
		jsonEqual(t, body["sort"], `[{"metric":"asc"},{"variant":"asc"},{"url":"desc"}]`)
		jsonEqual(t, asSlice(nget(body, "query", "bool", "must"))[1], `{"term":{"iter":9}}`)
	})

	t.Run("previous variant", func(t *testing.T) {
		next = `{"task":"t1","metric":"m","variant":"v","iter":9,"url":"u"}`
		out := h.ok(t, "events.next_debug_image_sample", v(2, 12), map[string]any{"task": "t1", "scroll_id": scrollID})
		if nget(out["event"], "variant") != "v" {
			t.Fatalf("unexpected response %v", out)
		}
		jsonEqual(t, h.store.lastSearch(t).Body["sort"], `[{"metric":"desc"},{"variant":"desc"},{"url":"desc"}]`)
	})

	t.Run("falls back to another iteration", func(t *testing.T) {
		// The state points at variant v, nothing precedes it on iteration 9.
		next = `{"task":"t1","metric":"m","variant":"w","iter":8,"url":"u2"}`
		h.store.searches = nil
		out := h.ok(t, "events.next_debug_image_sample", v(2, 12), map[string]any{"task": "t1", "scroll_id": scrollID})
		if nget(out["event"], "iter") == nil || len(h.store.searches) != 1 {
			t.Fatalf("searches = %d, response %v", len(h.store.searches), out)
		}
		body := h.store.lastSearch(t).Body
		jsonEqual(t, body["sort"], `[{"iter":"desc"},{"metric":"desc"},{"variant":"desc"},{"url":"desc"}]`)
		must := asSlice(nget(body, "query", "bool", "must"))
		jsonEqual(t, must[2], `{"range":{"iter":{"lt":9}}}`)
	})

	t.Run("next iteration only", func(t *testing.T) {
		next = ""
		h.store.searches = nil
		out := h.ok(t, "events.next_debug_image_sample", v(2, 12), map[string]any{"task": "t1", "scroll_id": scrollID, "next_iteration": true, "navigate_earlier": false})
		if out["event"] != nil || out["scroll_id"] != scrollID {
			t.Fatalf("no event expected: %v", out)
		}
		must := asSlice(nget(h.store.lastSearch(t).Body, "query", "bool", "must"))
		// The previous subtest moved the state to iteration 8.
		jsonEqual(t, must[2], `{"range":{"iter":{"gt":8}}}`)
	})
}

func TestDebugImageSampleStateValidation(t *testing.T) {
	h := newHarness(t)
	h.store.respond = debugSampleResponder(func(obj) string {
		return `{"task":"t1","metric":"m","variant":"v","iter":9,"url":"u"}`
	})
	out := h.ok(t, "events.get_debug_image_sample", v(2, 12), map[string]any{"task": "t1", "metric": "m", "variant": "v"})
	scrollID := out["scroll_id"].(string)

	tests := []struct {
		name     string
		endpoint string
		data     map[string]any
	}{
		{"other metric", "events.get_debug_image_sample", map[string]any{"task": "t1", "metric": "other", "variant": "v", "scroll_id": scrollID}},
		{"other navigation mode", "events.get_debug_image_sample", map[string]any{"task": "t1", "metric": "m", "variant": "v", "scroll_id": scrollID, "navigate_current_metric": false}},
		{"other task", "events.next_debug_image_sample", map[string]any{"task": "t2", "scroll_id": scrollID}},
		{"unknown scroll", "events.next_debug_image_sample", map[string]any{"task": "t1", "scroll_id": "nope"}},
		{"missing scroll", "events.next_debug_image_sample", map[string]any{"task": "t1"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp := h.call(t, tc.endpoint, v(2, 12), tc.data)
			if resp.Code != 400 || resp.Subcode != 1104 {
				t.Fatalf("got %d/%d %s", resp.Code, resp.Subcode, resp.Message)
			}
		})
	}
	resp := h.call(t, "events.get_debug_image_sample", v(2, 12), tests[0].data)
	if !strings.Contains(resp.Message, "do not match") {
		t.Errorf("message = %q", resp.Message)
	}
}

func TestDebugImageSampleVariantOutOfRange(t *testing.T) {
	h := newHarness(t)
	h.store.respond = debugSampleResponder(func(obj) string { return "" })
	out := h.ok(t, "events.get_debug_image_sample", v(2, 12), map[string]any{"task": "t1", "metric": "m", "variant": "missing"})
	if out["event"] != nil || out["min_iteration"] != nil || out["scroll_id"] == nil {
		t.Fatalf("unexpected response %v", out)
	}

	// Iteration bound is passed to the query and sample refresh recomputes the ranges.
	out = h.ok(t, "events.get_debug_image_sample", v(2, 12), map[string]any{"task": "t1", "metric": "m", "variant": "v", "iteration": 6, "refresh": true, "scroll_id": out["scroll_id"]})
	must := asSlice(nget(h.store.lastSearch(t).Body, "query", "bool", "must"))
	jsonEqual(t, nget(must[4], "range", "iter"), `{"gte":3,"lte":6}`)
	if out["event"] != nil {
		t.Errorf("event = %v", out["event"])
	}

	h.store.missing["events-training_debug_image-c1"] = true
	out = h.ok(t, "events.get_debug_image_sample", v(2, 12), map[string]any{"task": "t1", "metric": "m", "variant": "v"})
	jsonEqual(t, out, `{"scroll_id":null,"event":null,"min_iteration":null,"max_iteration":null}`)
}

func plotSampleResponder(t *testing.T, events func(body obj) string) func(string, obj, SearchOptions) (obj, error) {
	return func(_ string, body obj, _ SearchOptions) (obj, error) {
		if hasKey(body, "aggs", "metrics", "aggs", "last_iter") {
			return jsonObj(`{"aggregations":{"metrics":{"buckets":[
				{"key":"roc","first_iter":{"value":1},"last_iter":{"value":9}},
				{"key":"pr","first_iter":{"value":2},"last_iter":{"value":7}}]}}}`), nil
		}
		src := events(body)
		if src == "" {
			return jsonObj(`{"aggregations":{"iters":{"buckets":[]}}}`), nil
		}
		return jsonObj(fmt.Sprintf(`{"aggregations":{"iters":{"buckets":[{"key":9,"metrics":{"buckets":[
			{"key":"roc","events":{"hits":{"hits":[%s]}}}]}}]}}}`, src)), nil
	}
}

func TestPlotSampleNavigation(t *testing.T) {
	h := newHarness(t)
	next := fmt.Sprintf(`{"_source":{"metric":"roc","variant":"a","iter":9,"plot_data":%q}},{"_source":{"metric":"roc","variant":"b","iter":9,"plot_str":"{}"}}`, compressPlot(t, "PLOT"))
	h.store.respond = plotSampleResponder(t, func(obj) string { return next })

	out := h.ok(t, "events.get_plot_sample", v(2, 20), map[string]any{"task": "t1", "metric": "roc", "iteration": 12})
	scrollID := out["scroll_id"].(string)
	jsonEqual(t, out["events"], `[{"metric":"roc","variant":"a","iter":9,"plot_str":"PLOT"},{"metric":"roc","variant":"b","iter":9,"plot_str":"{}"}]`)
	if fmt.Sprint(out["min_iteration"]) != "1" || fmt.Sprint(out["max_iteration"]) != "9" {
		t.Fatalf("unexpected response %v", out)
	}
	for _, call := range h.store.searches {
		if hasKey(call.Body, "aggs", "iters") {
			jsonEqual(t, nget(call.Body, "query", "bool", "must"), `[{"term":{"task":"t1"}},{"term":{"metric":"roc"}},{"range":{"iter":{"lte":12}}}]`)
		}
	}

	t.Run("previous iteration of the current metric", func(t *testing.T) {
		out := h.ok(t, "events.next_plot_sample", v(2, 20), map[string]any{"task": "t1", "scroll_id": scrollID})
		if len(asSlice(out["events"])) != 2 {
			t.Fatalf("unexpected response %v", out)
		}
		body := h.store.lastSearch(t).Body
		jsonEqual(t, nget(body, "query", "bool", "must"), `[{"term":{"task":"t1"}},{"term":{"metric":"roc"}},{"range":{"iter":{"lt":9}}}]`)
		jsonEqual(t, nget(body, "aggs", "iters", "terms", "order"), `{"_key":"desc"}`)
	})

	t.Run("no more events keeps the scroll", func(t *testing.T) {
		next = ""
		out := h.ok(t, "events.next_plot_sample", v(2, 20), map[string]any{"task": "t1", "scroll_id": scrollID, "navigate_earlier": false})
		jsonEqual(t, out["events"], `[]`)
		if out["scroll_id"] != scrollID {
			t.Errorf("scroll_id = %v", out["scroll_id"])
		}
		jsonEqual(t, nget(h.store.lastSearch(t).Body, "aggs", "iters", "terms", "order"), `{"_key":"asc"}`)
	})
}

func TestPlotSampleAllMetrics(t *testing.T) {
	h := newHarness(t)
	next := `{"_source":{"metric":"roc","variant":"a","iter":9,"plot_str":"{}"}}`
	h.store.respond = plotSampleResponder(t, func(obj) string { return next })
	out := h.ok(t, "events.get_plot_sample", v(2, 20), map[string]any{"task": "t1", "metric": "roc", "navigate_current_metric": false})
	scrollID := out["scroll_id"].(string)
	h.ok(t, "events.next_plot_sample", v(2, 20), map[string]any{"task": "t1", "scroll_id": scrollID, "navigate_earlier": false})
	must := asSlice(nget(h.store.lastSearch(t).Body, "query", "bool", "must"))
	if len(must) != 2 {
		t.Fatalf("metric filter must be absent: %v", must)
	}
	jsonEqual(t, must[1], `{"bool":{"should":[
		{"bool":{"must":[{"term":{"iter":9}},{"range":{"metric":{"gt":"roc"}}}]}},
		{"range":{"iter":{"gt":9}}}]}}`)

	// With next_iteration only the iteration range is used.
	h.ok(t, "events.next_plot_sample", v(2, 20), map[string]any{"task": "t1", "scroll_id": scrollID, "next_iteration": true})
	must = asSlice(nget(h.store.lastSearch(t).Body, "query", "bool", "must"))
	jsonEqual(t, must[1], `{"range":{"iter":{"lt":9}}}`)

	resp := h.call(t, "events.get_plot_sample", v(2, 20), map[string]any{"task": "t1", "metric": "roc", "scroll_id": scrollID})
	if resp.Code != 400 || resp.Subcode != 1104 {
		t.Fatalf("navigation mode mismatch must fail: %d/%d", resp.Code, resp.Subcode)
	}
}
