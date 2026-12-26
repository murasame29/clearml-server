package eventmetric

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"fmt"
	"testing"
)

func compressPlot(t testing.TB, text string) string {
	t.Helper()
	var buf bytes.Buffer
	w := zlib.NewWriter(&buf)
	if _, err := w.Write([]byte(text)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestUncompressPlot(t *testing.T) {
	tests := []struct {
		name  string
		event obj
		want  obj
	}{
		{"compressed", obj{"plot_data": compressPlot(t, `{"a":1}`)}, obj{"plot_str": `{"a":1}`}},
		{"plot_str wins", obj{"plot_data": compressPlot(t, "x"), "plot_str": "keep"}, obj{"plot_str": "keep"}},
		{"nothing to do", obj{"plot_str": "s"}, obj{"plot_str": "s"}},
		{"corrupt data is dropped", obj{"plot_data": "!!!"}, obj{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			uncompressPlot(tc.event)
			jsonEqual(t, tc.event, mustMarshal(t, tc.want))
		})
	}
}

func TestGetTaskPlots(t *testing.T) {
	h := newHarness(t)
	h.store.respond = func(_ string, body obj, opts SearchOptions) (obj, error) {
		if hasKey(body, "aggs", "metrics_count") {
			return jsonObj(`{"aggregations":{"metrics_count":{"value":4}}}`), nil
		}
		if !opts.IgnoreMissing {
			t.Error("plots search must ignore missing indices")
		}
		return jsonObj(fmt.Sprintf(`{"aggregations":{"metrics":{"buckets":[{"key":"m","variants":{"buckets":[
			{"key":"v","events":{"hits":{"hits":[
				{"_source":{"metric":"m","variant":"v","iter":3,"plot_data":%q}},
				{"_source":{"metric":"m","variant":"v","iter":2,"plot_str":"{}"}}]}}}]}}]}}}`,
			compressPlot(t, "PLOT"))), nil
	}
	out := h.ok(t, "events.get_task_plots", v(2, 20), map[string]any{
		"task": "t1", "iters": 2,
		"metrics": []any{map[string]any{"metric": "m"}},
	})
	jsonEqual(t, out, `{"plots":[
		{"metric":"m","variant":"v","iter":3,"plot_str":"PLOT"},
		{"metric":"m","variant":"v","iter":2,"plot_str":"{}"}],
		"returned":2,"total":2,"scroll_id":null}`)

	var aggBody obj
	for _, call := range h.store.searches {
		if hasKey(call.Body, "aggs", "metrics", "aggs", "variants") {
			aggBody = call.Body
		}
	}
	size := nget(aggBody, "aggs", "metrics", "aggs", "variants", "aggs", "events", "top_hits", "size")
	if fmt.Sprint(size) != "2" {
		t.Errorf("top_hits size = %v", size)
	}
	if fmt.Sprint(nget(aggBody, "aggs", "metrics", "aggs", "variants", "terms", "size")) != "1000" {
		t.Errorf("variants size must be max variants divided by iterations: %v", aggBody)
	}
	must := asSlice(nget(aggBody, "query", "bool", "must"))
	if len(must) != 3 || nget(must[0], "bool", "should") == nil {
		t.Errorf("must = %v", must)
	}

	h.store.missing["events-plot-c1"] = true
	out = h.ok(t, "events.get_task_plots", v(2, 20), map[string]any{"task": "t1"})
	jsonEqual(t, out, `{"plots":[],"returned":0,"total":0,"scroll_id":null}`)
}

func TestGetTaskPlotsLegacy(t *testing.T) {
	h := newHarness(t)
	h.store.respond = func(_ string, _ obj, _ SearchOptions) (obj, error) {
		return jsonObj(`{"_scroll_id":"sc","hits":{"total":{"value":5},"hits":[
			{"_source":{"metric":"a","variant":"x","iter":9}},
			{"_source":{"metric":"a","variant":"x","iter":8}},
			{"_source":{"metric":"b","variant":"x","iter":10}},
			{"_source":{"metric":"a","variant":"y","iter":7}}]}}`), nil
	}
	out := h.ok(t, "events.get_task_plots", v(1, 7), map[string]any{"task": "t1", "iters": 1})
	jsonEqual(t, out["plots"], `[
		{"metric":"b","variant":"x","iter":10},
		{"metric":"a","variant":"x","iter":9},
		{"metric":"a","variant":"y","iter":7}]`)
	if out["scroll_id"] != "sc" || fmt.Sprint(out["total"]) != "5" {
		t.Errorf("unexpected response %v", out)
	}
	call := h.store.lastSearch(t)
	if call.Opts.Scroll != "1h" || fmt.Sprint(call.Body["size"]) != "10000" {
		t.Errorf("legacy plots must scroll over 10000 events: %+v", call)
	}
}

func TestMultiTaskPlots(t *testing.T) {
	events := `[{"task":"t1","metric":"m","variant":"v","iter":5},
		{"task":"t1","metric":"m","variant":"v","iter":4},
		{"task":"t3","metric":"m","variant":"v","iter":5}]`
	h := newHarness(t)
	h.store.respond = func(index string, body obj, opts SearchOptions) (obj, error) {
		if hasKey(body, "aggs", "tasks") {
			if hasKey(body, "aggs", "tasks", "aggs", "metrics") {
				return jsonObj(`{"aggregations":{"tasks":{"buckets":[
					{"key":"t1","metrics":{"buckets":[{"key":"m","iters":{"buckets":[{"key":5},{"key":4}]}}]}},
					{"key":"t3","metrics":{"buckets":[{"key":"m","iters":{"buckets":[{"key":5}]}}]}}]}}}`), nil
			}
			return jsonObj(`{"aggregations":{"tasks":{"buckets":[
				{"key":"t1","iters":{"buckets":[{"key":5},{"key":4}]}},{"key":"t3","iters":{"buckets":[{"key":5}]}}]}}}`), nil
		}
		return jsonObj(fmt.Sprintf(`{"hits":{"total":{"value":3},"hits":[%s]}}`, wrapHits(events))), nil
	}

	t.Run("last iterations per task metric", func(t *testing.T) {
		out := h.ok(t, "events.get_multi_task_plots", v(2, 20), map[string]any{"tasks": []any{"t1", "t3"}, "iters": 1, "no_scroll": true})
		plots := asMap(asMap(asMap(out["plots"])["m"])["v"])
		if len(plots) != 2 {
			t.Fatalf("plots = %v", out)
		}
		t1 := asMap(asMap(plots["t1"])["5"])
		if t1["name"] != "task one" || len(asSlice(t1["plots"])) != 1 {
			t.Errorf("t1 = %v", t1)
		}
		if asMap(asMap(plots["t3"])["5"])["name"] != "public task" {
			t.Errorf("t3 = %v", plots["t3"])
		}
		if _, hasIter4 := asMap(plots["t1"])["4"]; hasIter4 {
			t.Error("iters=1 must keep only the last iteration")
		}
		call := h.store.lastSearch(t)
		should := asSlice(nget(asSlice(nget(call.Body, "query", "bool", "must"))[0], "bool", "should"))
		if len(should) != 2 || hasKey(call.Body, "scroll") || call.Opts.Scroll != "" {
			t.Errorf("unexpected final search %+v", call)
		}
		if call.Index != "events-plot-c1,events-plot-c2" {
			t.Errorf("index = %s", call.Index)
		}
	})

	t.Run("last iterations per task only", func(t *testing.T) {
		h.store.searches = nil
		h.ok(t, "events.get_multi_task_plots", v(2, 20), map[string]any{
			"tasks": []any{"t1", "t3"}, "iters": 2, "last_iters_per_task_metric": false,
		})
		call := h.store.lastSearch(t)
		first := asMap(asSlice(nget(asSlice(nget(call.Body, "query", "bool", "must"))[0], "bool", "should"))[0])
		if len(asSlice(nget(first, "bool", "must"))) != 2 {
			t.Errorf("task level condition expected: %v", first)
		}
		if call.Opts.Scroll != "1h" {
			t.Errorf("scroll expected: %+v", call.Opts)
		}
	})

	t.Run("legacy returns top events per task", func(t *testing.T) {
		out := h.ok(t, "events.get_multi_task_plots", v(1, 7), map[string]any{"tasks": []any{"t1", "t3"}, "iters": 1})
		plots := asMap(asMap(asMap(out["plots"])["m"])["v"])
		if len(plots) != 2 || fmt.Sprint(out["total"]) != "3" {
			t.Fatalf("unexpected response %v", out)
		}
		if _, hasIter4 := asMap(plots["t1"])["4"]; hasIter4 {
			t.Error("legacy plots must be limited to iters")
		}
	})
}

func wrapHits(eventsJSON string) string {
	var out []byte
	items := asSlice(jsonObj(`{"e":` + eventsJSON + `}`)["e"])
	for i, item := range items {
		if i > 0 {
			out = append(out, ',')
		}
		out = append(out, []byte(fmt.Sprintf(`{"_source":%s}`, mustMarshalAny(item)))...)
	}
	return string(out)
}

func TestTopIterUniqueEvents(t *testing.T) {
	events := []obj{
		{"metric": "a", "variant": "x", "iter": 3},
		{"metric": "a", "variant": "x", "iter": 2},
		{"metric": "a", "variant": "x", "iter": 1},
		{"metric": "b", "variant": "y", "iter": 5},
	}
	got := topIterUniqueEvents(events, 2)
	jsonEqual(t, got, `[{"metric":"b","variant":"y","iter":5},{"metric":"a","variant":"x","iter":3},{"metric":"a","variant":"x","iter":2}]`)
}

func TestTopIterUniqueEventsPerTask(t *testing.T) {
	events := []obj{
		{"task": "t1", "metric": "m", "variant": "v", "iter": 1, "n": 1},
		{"task": "t1", "metric": "m", "variant": "v", "iter": 3, "n": 2},
		{"task": "t1", "metric": "m", "variant": "v", "iter": 3, "n": 3},
		{"task": "t2", "metric": "m", "variant": "v", "iter": 2, "n": 4},
	}
	got := topIterUniqueEventsPerTask(events, 2, map[string]string{"t1": "one"})
	jsonEqual(t, got, `{"m":{"v":{
		"t1":{"3":{"name":"one","plots":[{"task":"t1","metric":"m","variant":"v","iter":3,"n":2},{"task":"t1","metric":"m","variant":"v","iter":3,"n":3}]}},
		"t2":{"2":{"name":null,"plots":[{"task":"t2","metric":"m","variant":"v","iter":2,"n":4}]}}}}}`)
}

func TestUncompressPlotDropsOversizedBomb(t *testing.T) {
	var buf bytes.Buffer
	w := zlib.NewWriter(&buf)
	_, _ = w.Write(make([]byte, maxPlotBytes+1))
	_ = w.Close()
	event := obj{"plot_data": base64.StdEncoding.EncodeToString(buf.Bytes())}
	uncompressPlot(event)
	if _, ok := event["plot_str"]; ok {
		t.Error("oversized plot was inflated")
	}
}
