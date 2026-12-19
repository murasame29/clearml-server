package eventmetric

import (
	"fmt"
	"testing"
)

func TestScrollIDRoundTrip(t *testing.T) {
	token, err := encodeScrollID("key", obj{"total": 3, "from_key_value": "7"})
	if err != nil {
		t.Fatal(err)
	}
	payload, err := decodeScrollID("key", token)
	if err != nil || fmt.Sprint(payload["from_key_value"]) != "7" || fmt.Sprint(payload["total"]) != "3" {
		t.Fatalf("payload = %v, err = %v", payload, err)
	}
	tests := []struct {
		name  string
		key   string
		token string
	}{
		{"wrong key", "other", token},
		{"garbage", "key", "not-a-token"},
		{"tampered", "key", token[:len(token)-2] + "xx"},
		{"none algorithm", "key", "eyJhbGciOiJub25lIn0.e30."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := decodeScrollID(tc.key, tc.token); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestGetTaskEventsPaging(t *testing.T) {
	h := newHarness(t)
	h.store.counts["events-*-c1"] = 5
	h.store.respond = func(_ string, body obj, _ SearchOptions) (obj, error) {
		if nget(body, "size") == 10000 {
			// Leftover query for the last iteration value: a single hit means nothing was cut off.
			return jsonObj(`{"hits":{"total":{"value":1},"hits":[{"_id":"b","_source":{"iter":2}}]}}`), nil
		}
		return jsonObj(`{"hits":{"total":{"value":5},"hits":[
			{"_id":"a","_source":{"task":"t1","iter":1}},{"_id":"b","_source":{"task":"t1","iter":2}}]}}`), nil
	}
	out := h.ok(t, "events.get_task_events", v(2, 20), map[string]any{"task": "t1", "batch_size": 2})
	if fmt.Sprint(out["returned"]) != "2" || fmt.Sprint(out["total"]) != "5" {
		t.Fatalf("unexpected response %v", out)
	}
	first := h.store.searches[0]
	if hasKey(first.Body, "search_after") {
		t.Errorf("iteration 0 must not use search_after: %v", first.Body)
	}
	jsonEqual(t, first.Body["sort"], `{"iter":"asc"}`)
	if first.Index != "events-*-c1" {
		t.Errorf("index = %s", first.Index)
	}

	payload, err := decodeScrollID(h.svc.settings.ScrollIDKey, out["scroll_id"].(string))
	if err != nil || payload["from_key_value"] != "2" {
		t.Fatalf("scroll payload = %v (%v)", payload, err)
	}

	h.store.searches = nil
	out = h.ok(t, "events.get_task_events", v(2, 20), map[string]any{"task": "t1", "scroll_id": out["scroll_id"], "batch_size": 2})
	second := h.store.searches[0]
	jsonEqual(t, second.Body["search_after"], `[2]`)
	if fmt.Sprint(out["total"]) != "5" || len(h.store.counts) != 1 {
		t.Errorf("total must be taken from the scroll: %v", out["total"])
	}
}

func TestGetTaskEventsDescAndLeftovers(t *testing.T) {
	h := newHarness(t)
	h.store.respond = func(_ string, body obj, _ SearchOptions) (obj, error) {
		if nget(body, "size") == 10000 {
			return jsonObj(`{"hits":{"total":{"value":3},"hits":[
				{"_id":"b","_source":{"iter":5,"n":"b"}},{"_id":"c","_source":{"iter":5,"n":"c"}}]}}`), nil
		}
		return jsonObj(`{"hits":{"total":{"value":3},"hits":[
			{"_id":"a","_source":{"iter":6,"n":"a"}},{"_id":"b","_source":{"iter":5,"n":"b"}}]}}`), nil
	}
	out := h.ok(t, "events.get_task_events", v(2, 20), map[string]any{
		"task": "t1", "order": "desc", "count_total": false, "event_type": "training_stats_scalar",
		"metrics": []any{map[string]any{"metric": "m", "variants": []any{"v"}}},
	})
	jsonEqual(t, out["events"], `[{"iter":6,"n":"a"},{"iter":5,"n":"b"},{"iter":5,"n":"c"}]`)
	if out["total"] != nil {
		t.Errorf("total must be null when count_total is false: %v", out["total"])
	}
	first := h.store.searches[0]
	jsonEqual(t, first.Body["sort"], `{"iter":"desc"}`)
	if hasKey(first.Body, "search_after") {
		t.Errorf("first descending page must start from the latest event: %v", first.Body)
	}
	jsonEqual(t, nget(first.Body, "query", "bool", "must"),
		`[{"terms":{"task":["t1"]}},{"bool":{"should":[{"bool":{"must":[{"term":{"metric":"m"}},{"terms":{"variant":["v"]}}]}}]}}]`)
	leftover := h.store.searches[1]
	must := asSlice(nget(leftover.Body, "query", "bool", "must"))
	if nget(must[len(must)-1], "term", "iter") == nil {
		t.Errorf("leftover query must filter on the last iteration: %v", leftover.Body)
	}
}

func TestGetTaskEventsFinishedScroll(t *testing.T) {
	h := newHarness(t)
	token, err := encodeScrollID(h.svc.settings.ScrollIDKey, obj{"total": 9, "request": obj{"task": "t1"}})
	if err != nil {
		t.Fatal(err)
	}
	out := h.ok(t, "events.get_task_events", v(2, 20), map[string]any{"task": "t1", "scroll_id": token})
	jsonEqual(t, out, fmt.Sprintf(`{"returned":0,"total":9,"scroll_id":%q,"events":[]}`, token))
	if len(h.store.searches) != 0 {
		t.Error("a finished scroll must not query Elasticsearch")
	}
}

func TestScalarMetricsIterRaw(t *testing.T) {
	h := newHarness(t)
	h.store.counts["events-training_stats_scalar-c1"] = 4
	h.store.respond = func(_ string, body obj, _ SearchOptions) (obj, error) {
		if _, sorted := body["sort"]; !sorted {
			return jsonObj(`{"hits":{"total":{"value":1},"hits":[]}}`), nil
		}
		return jsonObj(`{"hits":{"total":{"value":4},"hits":[
			{"_id":"1","_source":{"variant":"a","iter":1,"value":0.5}},
			{"_id":"2","_source":{"variant":"b","iter":1,"value":1.5}},
			{"_id":"3","_source":{"variant":"a","iter":2,"value":0.25}}]}}`), nil
	}
	data := map[string]any{"task": "t1", "metric": map[string]any{"metric": "loss", "variants": []any{"a", "b"}}, "count_total": true}
	out := h.ok(t, "events.scalar_metrics_iter_raw", v(2, 16), data)
	jsonEqual(t, out["variants"], `{"a":{"y":[0.5,0.25],"iter":[1,2]},"b":{"y":[1.5],"iter":[1]}}`)
	if fmt.Sprint(out["returned"]) != "3" || fmt.Sprint(out["total"]) != "4" {
		t.Fatalf("unexpected response %v", out)
	}
	if got := nget(h.store.searches[0].Body, "size"); fmt.Sprint(got) != "10000" {
		t.Errorf("default batch size must be 10000, got %v", got)
	}

	// The scroll continues from the last returned iteration.
	h.store.searches = nil
	data["scroll_id"] = out["scroll_id"]
	data["key"] = "timestamp"
	h.ok(t, "events.scalar_metrics_iter_raw", v(2, 16), data)
	body := h.store.searches[0].Body
	jsonEqual(t, body["search_after"], `[2]`)
	jsonEqual(t, body["sort"], `{"timestamp":"asc"}`)
}

func TestScalarMetricsIterRawEmptyAndFinished(t *testing.T) {
	h := newHarness(t)
	h.store.respond = func(string, obj, SearchOptions) (obj, error) {
		return jsonObj(`{"hits":{"total":{"value":0},"hits":[]}}`), nil
	}
	data := map[string]any{"task": "t1", "metric": map[string]any{"metric": "loss"}}
	out := h.ok(t, "events.scalar_metrics_iter_raw", v(2, 16), data)
	jsonEqual(t, out["variants"], `{}`)
	if fmt.Sprint(out["returned"]) != "0" {
		t.Fatalf("returned = %v", out["returned"])
	}

	// A scroll created from an empty page is finished.
	data["scroll_id"] = out["scroll_id"]
	h.store.searches = nil
	out = h.ok(t, "events.scalar_metrics_iter_raw", v(2, 16), data)
	jsonEqual(t, out["variants"], `{}`)
	if len(h.store.searches) != 0 {
		t.Error("finished scroll must not query Elasticsearch")
	}
}

func TestScalarMetricsIterRawBatchLimit(t *testing.T) {
	h := newHarness(t)
	h.svc.settings.MaxRawScalarsSize = 20000
	calls := 0
	h.store.respond = func(_ string, body obj, _ SearchOptions) (obj, error) {
		if _, sorted := body["sort"]; !sorted {
			return jsonObj(`{"hits":{"total":{"value":1},"hits":[]}}`), nil
		}
		calls++
		return jsonObj(fmt.Sprintf(`{"hits":{"total":{"value":99},"hits":[{"_id":"%d","_source":{"variant":"a","iter":%d,"value":1}}]}}`, calls, calls)), nil
	}
	out := h.ok(t, "events.scalar_metrics_iter_raw", v(2, 16), map[string]any{
		"task": "t1", "metric": map[string]any{"metric": "loss"}, "batch_size": 50000,
	})
	if calls != 2 {
		t.Fatalf("batch must be capped at two pages of 10000, got %d pages", calls)
	}
	jsonEqual(t, out["variants"], `{"a":{"y":[1,1],"iter":[1,2]}}`)
}

func TestGetTaskEventsRejectsScrollForAnotherTask(t *testing.T) {
	h := newHarness(t)
	token, err := encodeScrollID(h.svc.settings.ScrollIDKey, obj{"from_key_value": "1", "request": obj{"task": "victim"}})
	if err != nil {
		t.Fatal(err)
	}
	resp := h.call(t, "events.get_task_events", v(2, 20), map[string]any{"task": "t1", "scroll_id": token})
	if resp.Code == 200 {
		t.Fatalf("status = %d, want an error", resp.Code)
	}
	if len(h.store.searches) != 0 {
		t.Error("forged scroll reached Elasticsearch")
	}
}
