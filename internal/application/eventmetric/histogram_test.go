package eventmetric

import (
	"fmt"
	"strings"
	"testing"
)

func TestBuildMetricInterval(t *testing.T) {
	tests := []struct {
		name    string
		data    string
		samples int64
		want    metricInterval
	}{
		{"fewer events than samples", `{"count":{"value":10}}`, 2000, metricInterval{"m", "v", 1, 10}},
		{"exact range", `{"count":{"value":5000},"min_index":{"value":0},"max_index":{"value":4999}}`, 2000, metricInterval{"m", "v", 3, 1667}},
		{"sparse iterations", `{"count":{"value":100},"min_index":{"value":10},"max_index":{"value":1009}}`, 50, metricInterval{"m", "v", 20, 50}},
		{"missing max uses min", `{"count":{"value":3},"min_index":{"value":7}}`, 3, metricInterval{"m", "v", 1, 1}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := buildMetricInterval("m", "v", jsonObj(tc.data), tc.samples)
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestGroupMetricIntervals(t *testing.T) {
	mk := func(name string, interval, size int64) metricInterval {
		return metricInterval{Metric: name, Variant: "v", Interval: interval, Size: size}
	}
	t.Run("similar intervals share a group", func(t *testing.T) {
		groups := groupMetricIntervals([]metricInterval{mk("c", 100, 10), mk("a", 100, 10), mk("b", 109, 10), mk("d", 111, 10)})
		if len(groups) != 2 || len(groups[0].Metrics) != 3 || groups[0].Interval != 109 || groups[1].Interval != 111 {
			t.Fatalf("groups = %+v", groups)
		}
		if groups[0].Metrics[0].Metric != "c" {
			t.Errorf("sort must be stable: %+v", groups[0].Metrics)
		}
	})
	t.Run("sample budget splits groups", func(t *testing.T) {
		groups := groupMetricIntervals([]metricInterval{mk("a", 1, 4000), mk("b", 1, 2001)})
		if len(groups) != 2 {
			t.Fatalf("groups = %+v", groups)
		}
	})
	t.Run("element limit splits groups", func(t *testing.T) {
		var items []metricInterval
		for i := 0; i < maxAggsElementsCount+1; i++ {
			items = append(items, mk(fmt.Sprint("m", i), 1, 1))
		}
		groups := groupMetricIntervals(items)
		if len(groups) != 2 || len(groups[0].Metrics) != maxAggsElementsCount {
			t.Fatalf("group sizes = %d/%d", len(groups), len(groups[0].Metrics))
		}
	})
	t.Run("empty", func(t *testing.T) {
		if groups := groupMetricIntervals(nil); len(groups) != 0 {
			t.Fatalf("groups = %+v", groups)
		}
	})
}

func histogramResponder(t *testing.T, keyField string) func(string, obj, SearchOptions) (obj, error) {
	return func(_ string, body obj, _ SearchOptions) (obj, error) {
		switch {
		case hasKey(body, "aggs", "metrics_count"):
			return jsonObj(`{"aggregations":{"metrics_count":{"value":1}}}`), nil
		case hasKey(body, "aggs", "metrics", "aggs", "variants", "aggs", "count"):
			return jsonObj(`{"aggregations":{"metrics":{"buckets":[{"key":"loss","variants":{"buckets":[
				{"key":"train","count":{"value":10},"min_index":{"value":0},"max_index":{"value":9}},
				{"key":"val","count":{"value":5000},"min_index":{"value":0},"max_index":{"value":4999}}]}}]}}}`), nil
		}
		should := asSlice(nget(asSlice(nget(body, "query", "bool", "must"))[2], "bool", "should"))
		variant := nget(asSlice(nget(should[0], "bool", "must"))[1], "term", "variant")
		aggs := asMap(nget(body, "aggs", "metrics", "aggs", "variants", "aggs"))
		if len(aggs) != 1 {
			t.Errorf("exactly one key aggregation expected: %v", aggs)
		}
		for name, agg := range aggs {
			if nget(agg, "aggs", "avg_val", "avg", "field") != "value" {
				t.Errorf("%s: missing average aggregation", name)
			}
		}
		x := `{"key":1.0}`
		if keyField == "iso_time" {
			x = `{"key":1700000000000,"key_as_string":"2023-11-14T22:13:20.000Z"}`
		}
		bucketKey := "iters"
		switch keyField {
		case "iso_time":
			bucketKey = "iso_time"
		case "timestamp":
			bucketKey = "timestamp"
		}
		bucket := strings.TrimSuffix(x, "}") + `,"avg_val":{"value":0.5}}`
		return jsonObj(fmt.Sprintf(`{"aggregations":{"metrics":{"buckets":[{"key":"loss","variants":{"buckets":[
			{"key":%q,%q:{"buckets":[%s]}}]}}]}}}`, variant, bucketKey, bucket)), nil
	}
}

func TestScalarMetricsIterHistogram(t *testing.T) {
	tests := []struct {
		key  string
		want string
	}{
		{"iter", `{"x":[1],"y":[0.5]}`},
		{"timestamp", `{"x":[1],"y":[0.5]}`},
		{"iso_time", `{"x":["2023-11-14T22:13:20.000Z"],"y":[0.5]}`},
	}
	for _, tc := range tests {
		t.Run(tc.key, func(t *testing.T) {
			h := newHarness(t)
			h.entities.labels = map[MetricKey]string{{Metric: "loss", Variant: "val"}: "seconds"}
			h.store.respond = histogramResponder(t, tc.key)
			out := h.ok(t, "events.scalar_metrics_iter_histogram", v(2, 20), map[string]any{
				"task": "t1", "key": tc.key,
				"metrics": []any{map[string]any{"metric": "loss", "variants": []any{"train", "val"}}},
			})
			loss := asMap(out["loss"])
			if len(loss) != 2 {
				t.Fatalf("variants = %v", out)
			}
			train := asMap(loss["train"])
			jsonEqual(t, map[string]any{"x": train["x"], "y": train["y"]}, tc.want)
			if train["name"] != "train" || train["x_axis_label"] != nil {
				t.Errorf("train = %v", train)
			}
			if asMap(loss["val"])["x_axis_label"] != "seconds" {
				t.Errorf("x_axis_label must come from the last metrics: %v", loss["val"])
			}
			if tc.key == "iter" {
				for _, call := range h.store.searches {
					if hasKey(call.Body, "aggs", "metrics", "aggs", "variants", "aggs", "iters") {
						interval := nget(call.Body, "aggs", "metrics", "aggs", "variants", "aggs", "iters", "histogram", "interval")
						if fmt.Sprint(interval) != "1" && fmt.Sprint(interval) != "3" {
							t.Errorf("interval = %v", interval)
						}
					}
				}
			}
		})
	}
}

func TestScalarMetricsIterHistogramNoData(t *testing.T) {
	h := newHarness(t)
	h.store.missing["events-training_stats_scalar-c1"] = true
	out := h.ok(t, "events.scalar_metrics_iter_histogram", v(2, 20), map[string]any{"task": "t1"})
	jsonEqual(t, out, `{}`)

	delete(h.store.missing, "events-training_stats_scalar-c1")
	h.store.respond = func(_ string, body obj, _ SearchOptions) (obj, error) {
		if hasKey(body, "aggs", "metrics_count") {
			return jsonObj(`{"aggregations":{"metrics_count":{"value":0}}}`), nil
		}
		return jsonObj(`{"aggregations":{"metrics":{"buckets":[]}}}`), nil
	}
	out = h.ok(t, "events.scalar_metrics_iter_histogram", v(2, 20), map[string]any{"task": "t1"})
	jsonEqual(t, out, `{}`)
}

func TestMultiTaskScalarHistogram(t *testing.T) {
	h := newHarness(t)
	h.store.respond = histogramResponder(t, "iter")
	out := h.ok(t, "events.multi_task_scalar_metrics_iter_histogram", v(2, 20), map[string]any{"tasks": []any{"t1", "t2"}})
	variants := asMap(asMap(asMap(out["metrics"])["loss"])["train"])
	if len(variants) != 2 {
		t.Fatalf("expected one entry per task: %v", out)
	}
	if asMap(variants["t1"])["name"] != "task one" || asMap(variants["t2"])["name"] != "task two" {
		t.Errorf("task names must replace variant names: %v", variants)
	}

	t.Run("comma separated tasks", func(t *testing.T) {
		out := h.ok(t, "events.multi_task_scalar_metrics_iter_histogram", v(2, 20), map[string]any{"tasks": "t1, t2"})
		if len(asMap(asMap(asMap(asMap(out["metrics"])["loss"])["val"]))) != 2 {
			t.Fatalf("unexpected response %v", out)
		}
	})
	t.Run("no scalar index", func(t *testing.T) {
		h := newHarness(t)
		h.store.missing["events-training_stats_scalar-c1"] = true
		out := h.ok(t, "events.multi_task_scalar_metrics_iter_histogram", v(2, 20), map[string]any{"tasks": []any{"t1"}})
		jsonEqual(t, out, `{"metrics":{}}`)
	})
}
