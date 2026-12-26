package eventingest

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/clearml/clearml-server/internal/application/registry"
	"github.com/clearml/clearml-server/internal/model"
)

func call(t *testing.T, svc *Service, name string, version model.Version, req *model.Request) *model.Response {
	t.Helper()
	reg := registry.New()
	if err := RegisterService(reg, svc); err != nil {
		t.Fatalf("register: %v", err)
	}
	ep, ok := reg.Resolve(name, version)
	if !ok {
		t.Fatalf("endpoint %s not resolved for %s", name, version)
	}
	if req.Identity == nil {
		req.Identity = &model.Identity{UserID: "u1", CompanyID: "Acme"}
	}
	if req.Headers == nil {
		req.Headers = http.Header{}
	}
	return ep.Handler(context.Background(), req)
}

func latest() model.Version { return model.Version{Major: 2, Minor: 30} }

func TestRegisterWithNilClients(t *testing.T) {
	reg := registry.New()
	if err := RegisterService(reg, &Service{}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	for _, name := range []string{"events.add", "events.add_batch", "events.get_task_log", "events.download_task_log",
		"events.delete_for_task", "events.delete_for_model", "events.clear_task_log", "events.clear_scroll"} {
		if _, ok := reg.Resolve(name, latest()); !ok {
			t.Errorf("%s not registered", name)
		}
	}
	if _, ok := reg.Resolve("events.clear_scroll", model.Version{Major: 2, Minor: 17}); ok {
		t.Error("clear_scroll must require 2.18")
	}
	if _, ok := reg.Resolve("events.get_task_log", model.Version{Major: 1, Minor: 4}); !ok {
		t.Error("get_task_log must be available from 1.0 like the Python reference")
	}
	// Without repositories handlers fail at call time with an internal error.
	ep, _ := reg.Resolve("events.add", latest())
	resp := ep.Handler(context.Background(), &model.Request{Data: map[string]any{}, Headers: http.Header{}})
	if resp.Code != http.StatusInternalServerError {
		t.Errorf("code = %d, want 500", resp.Code)
	}
}

func TestAdd(t *testing.T) {
	svc, store, repo := newTestService()
	resp := call(t, svc, "events.add", latest(), &model.Request{
		Headers: http.Header{"X-Clearml-Worker": []string{"w1"}},
		Data: map[string]any{
			"type": "training stats scalar", "task": "t1", "iter": float64(5),
			"metric": "loss", "variant": "total", "value": 0.5, "timestamp": float64(1000),
		},
	})
	if resp.Code != 200 {
		t.Fatalf("resp = %+v", resp)
	}
	data := resp.Data.(map[string]any)
	if data["added"] != 1 || data["errors"] != 0 {
		t.Fatalf("data = %v", data)
	}
	if len(store.docs) != 1 {
		t.Fatalf("docs = %d", len(store.docs))
	}
	doc := store.docs[0]
	if doc.Index != "events-training_stats_scalar-acme" {
		t.Errorf("index = %s", doc.Index)
	}
	if doc.ID != eventID(map[string]any{"task": "t1", "iter": int64(5), "metric": "loss", "variant": "total"}) {
		t.Errorf("id = %s", doc.ID)
	}
	src := doc.Source
	if src["worker"] != "w1" || src["model_event"] != false {
		t.Errorf("source = %v", src)
	}
	if src["type"] != "training_stats_scalar" {
		t.Errorf("type = %v", src["type"])
	}
	if len(repo.stats) != 1 || repo.stats[0].IterMax == nil || *repo.stats[0].IterMax != 5 {
		t.Fatalf("stats = %+v", repo.stats)
	}
	last := repo.stats[0].LastScalarEvents[hashName("loss")][hashName("total")]
	if last["value"] != 0.5 || last["count"] != int64(1) || last["min_value"] != 0.5 {
		t.Errorf("last scalar = %v", last)
	}
}

func TestAddDefaultsAndLegacyFields(t *testing.T) {
	svc, store, _ := newTestService()
	resp := call(t, svc, "events.add", latest(), &model.Request{Data: map[string]any{
		"type": "log", "task": "t1", "ts": float64(77), "msg": "hello", "level": "info",
	}})
	if resp.Code != 200 {
		t.Fatalf("resp = %+v", resp)
	}
	src := store.docs[0].Source
	if _, ok := src["ts"]; ok || src["timestamp"] != float64(77) {
		t.Errorf("ts not converted: %v", src)
	}
	if src["worker"] != "<unknown>" || src["metric"] != "" || src["variant"] != "" {
		t.Errorf("defaults = %v", src)
	}
	if len(store.docs[0].ID) != 32 {
		t.Errorf("log id = %q", store.docs[0].ID)
	}
}

func TestAddErrors(t *testing.T) {
	tests := []struct {
		name  string
		event map[string]any
		want  string
	}{
		{"missing type", map[string]any{"task": "t1"}, "Event must have a 'type' field"},
		{"bad type", map[string]any{"task": "t1", "type": "nope"}, "Invalid event type nope"},
		{"missing task", map[string]any{"type": "log"}, "Event must have a 'task' field"},
		{"unknown task", map[string]any{"task": "zzz", "type": "log"}, "Invalid task id zzz"},
		{"published task", map[string]any{"task": "pub", "type": "log"}, "Invalid task id pub"},
		{"model log", map[string]any{"task": "m1", "type": "log", "model_event": true}, "Task log events are not supported for models"},
		{"model ready", map[string]any{"task": "m_ready", "type": "plot", "model_event": true}, "Invalid model id m_ready"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, store, _ := newTestService()
			resp := call(t, svc, "events.add", latest(), &model.Request{Data: tt.event})
			if resp.Code != 400 || resp.Subcode != 131 {
				t.Fatalf("code/subcode = %d/%d", resp.Code, resp.Subcode)
			}
			if got := resp.ErrorData[tt.want]; got != 1 {
				t.Errorf("error data = %v, want key %q", resp.ErrorData, tt.want)
			}
			if len(store.docs) != 0 {
				t.Error("no docs should be written")
			}
		})
	}
}

func TestAddLockedAllowed(t *testing.T) {
	svc, store, _ := newTestService()
	resp := call(t, svc, "events.add", latest(), &model.Request{Data: map[string]any{
		"task": "pub", "type": "log", "allow_locked": true,
	}})
	if resp.Code != 200 || len(store.docs) != 1 {
		t.Fatalf("resp = %+v docs=%d", resp, len(store.docs))
	}
	if _, ok := store.docs[0].Source["allow_locked"]; ok {
		t.Error("allow_locked must not be indexed")
	}
}

func TestAddBatchJSONLines(t *testing.T) {
	svc, store, repo := newTestService()
	body := `{"type":"training_stats_scalar","task":"t1","iter":1,"metric":"a","variant":"b","value":1}` + "\n\n" +
		`{"type":"log","task":"t1","msg":"x"}` + "\n" +
		`{"type":"plot","task":"m1","model":"m1","model_event":true,"iter":9223372036854775807,"metric":"p","plot_str":"{\"source\":\"s3://b/i.png\"}"}` + "\n" +
		`{"type":"log"}` + "\n"
	resp := call(t, svc, "events.add_batch", latest(), &model.Request{RawBody: []byte(body)})
	if resp.Code != 200 {
		t.Fatalf("resp = %+v", resp)
	}
	data := resp.Data.(map[string]any)
	if data["added"] != 3 || data["errors"] != 1 {
		t.Fatalf("data = %v", data)
	}
	info := data["errors_info"].(map[string]any)
	if info["Event must have a 'task' field"] != 1 {
		t.Errorf("errors_info = %v", info)
	}
	var plot IndexAction
	for _, d := range store.docs {
		if d.Source["type"] == "plot" {
			plot = d
		}
	}
	if plot.Source["plot_len"] != len(`{"source":"s3://b/i.png"}`) {
		t.Errorf("plot_len = %v", plot.Source["plot_len"])
	}
	if urls, _ := plot.Source["source_urls"].([]string); len(urls) != 1 || urls[0] != "s3://b/i.png" {
		t.Errorf("source_urls = %v", plot.Source["source_urls"])
	}
	if len(repo.stats) != 2 {
		t.Errorf("stats updates = %d, want task and model", len(repo.stats))
	}
}

func TestAddBatchEmpty(t *testing.T) {
	svc, _, _ := newTestService()
	resp := call(t, svc, "events.add_batch", latest(), &model.Request{})
	if resp.Code != 400 || resp.Subcode != 17 {
		t.Fatalf("resp = %+v", resp)
	}
}

func TestAddBatchInvalidLine(t *testing.T) {
	svc, _, _ := newTestService()
	resp := call(t, svc, "events.add_batch", latest(), &model.Request{RawBody: []byte("{bad json}\n")})
	if resp.Code != 400 || resp.Subcode != 12 {
		t.Fatalf("resp = %+v", resp)
	}
}

func TestAddInconsistentAllowLocked(t *testing.T) {
	svc, _, _ := newTestService()
	resp := call(t, svc, "events.add_batch", latest(), &model.Request{BatchedData: []map[string]any{
		{"type": "log", "task": "t1", "allow_locked": true},
		{"type": "log", "task": "t1"},
	}})
	if resp.Code != 400 || resp.Subcode != 12 || !strings.Contains(resp.Message, "Inconsistent allow_locked") {
		t.Fatalf("resp = %+v", resp)
	}
}

func TestAddInvalidIteration(t *testing.T) {
	svc, _, _ := newTestService()
	resp := call(t, svc, "events.add", latest(), &model.Request{Data: map[string]any{
		"type": "training_stats_scalar", "task": "t1", "iter": float64(1e30),
	}})
	if resp.Code != 500 || resp.Subcode != 100 {
		t.Fatalf("resp = %+v", resp)
	}
}

func TestPlotCompression(t *testing.T) {
	ev := map[string]any{"plot_str": strings.Repeat("a", plotCompressionThreshold)}
	preparePlot(ev)
	if _, ok := ev["plot_str"]; ok {
		t.Error("plot_str should be removed after compression")
	}
	data, _ := ev["plot_data"].(string)
	if data == "" || !strings.HasSuffix(data, "\n") {
		t.Errorf("plot_data = %q", data)
	}
	if ev["plot_len"] != plotCompressionThreshold {
		t.Errorf("plot_len = %v", ev["plot_len"])
	}
}

func logHits(timestamps ...int) []Hit {
	hits := make([]Hit, len(timestamps))
	for i, ts := range timestamps {
		hits[i] = Hit{ID: string(rune('a' + i)), Source: map[string]any{
			"type": "log", "task": "t1", "timestamp": json.Number(itoa(ts)), "level": "info", "worker": "w", "msg": "m" + itoa(ts),
		}}
	}
	return hits
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestGetTaskLogLegacy(t *testing.T) {
	tests := []struct {
		name      string
		version   model.Version
		data      map[string]any
		wantOrder string
		wantFirst string
	}{
		{"1.5 default desc", model.Version{Major: 1, Minor: 5}, map[string]any{"task": "t1"}, "desc", "m1"},
		{"1.7 head asc reversed to desc", model.Version{Major: 1, Minor: 7}, map[string]any{"task": "t1"}, "asc", "m3"},
		{"1.7 tail asc", model.Version{Major: 1, Minor: 7}, map[string]any{"task": "t1", "from": "tail", "order": "asc"}, "desc", "m3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, store, _ := newTestService()
			store.indices["events-log-acme"] = true
			store.searchFn = func(_ string, body map[string]any, scroll string) *SearchResult {
				if scroll != "1h" {
					t.Errorf("scroll = %q", scroll)
				}
				return &SearchResult{Total: 3, ScrollID: "sid", Hits: logHits(1, 2, 3)}
			}
			resp := call(t, svc, "events.get_task_log", tt.version, &model.Request{Data: tt.data})
			if resp.Code != 200 {
				t.Fatalf("resp = %+v", resp)
			}
			sort := store.searches[0]["sort"].(map[string]any)["timestamp"].(map[string]any)["order"]
			if sort != tt.wantOrder {
				t.Errorf("sort order = %v, want %s", sort, tt.wantOrder)
			}
			data := resp.Data.(map[string]any)
			events := data["events"].([]map[string]any)
			if events[0]["msg"] != tt.wantFirst {
				t.Errorf("first = %v, want %s", events[0]["msg"], tt.wantFirst)
			}
			if data["returned"] != 3 || data["total"] != int64(3) || data["scroll_id"] != "sid" {
				t.Errorf("data = %v", data)
			}
		})
	}
}

func TestScrollExhaustedClearsScroll(t *testing.T) {
	svc, store, _ := newTestService()
	store.scrollFn = func(string) *SearchResult { return &SearchResult{Total: 3, ScrollID: "sid2"} }
	resp := call(t, svc, "events.get_task_log", model.Version{Major: 1, Minor: 5},
		&model.Request{Data: map[string]any{"task": "t1", "scroll_id": "sid1"}})
	data := resp.Data.(map[string]any)
	if data["scroll_id"] != "FFFF" || len(store.cleared) != 1 || store.cleared[0] != "sid2" {
		t.Fatalf("data=%v cleared=%v", data, store.cleared)
	}
	resp = call(t, svc, "events.get_task_log", model.Version{Major: 1, Minor: 5},
		&model.Request{Data: map[string]any{"task": "t1", "scroll_id": "FFFF"}})
	data = resp.Data.(map[string]any)
	if data["returned"] != 0 || data["total"] != int64(0) || data["scroll_id"] != "FFFF" {
		t.Errorf("data = %v", data)
	}
}

func TestGetTaskLogNoIndex(t *testing.T) {
	svc, _, _ := newTestService()
	resp := call(t, svc, "events.get_task_log", model.Version{Major: 1, Minor: 5}, &model.Request{Data: map[string]any{"task": "t1"}})
	data := resp.Data.(map[string]any)
	if data["returned"] != 0 || data["scroll_id"] != nil {
		t.Errorf("data = %v", data)
	}
}

func TestGetTaskLogUnknownTaskAndValidation(t *testing.T) {
	svc, _, _ := newTestService()
	resp := call(t, svc, "events.get_task_log", latest(), &model.Request{Data: map[string]any{"task": "zzz"}})
	if resp.Code != 400 || resp.Subcode != 101 || resp.Message != "invalid task id: ids=zzz" {
		t.Errorf("resp = %+v", resp)
	}
	resp = call(t, svc, "events.get_task_log", latest(), &model.Request{Data: map[string]any{}})
	if resp.Code != 400 || resp.Subcode != 12 {
		t.Errorf("missing task: %+v", resp)
	}
	resp = call(t, svc, "events.get_task_log", latest(), &model.Request{Data: map[string]any{"task": "t1", "order": "sideways"}})
	if resp.Code != 400 || resp.Subcode != 12 {
		t.Errorf("bad order: %+v", resp)
	}
}

func TestGetTaskLogV29(t *testing.T) {
	tests := []struct {
		name      string
		data      map[string]any
		wantDir   string
		wantFirst string
	}{
		{"default earlier", map[string]any{"task": "t1"}, "desc", "m3"},
		{"earlier asc reversed", map[string]any{"task": "t1", "order": "asc"}, "desc", "m1"},
		{"later desc reversed", map[string]any{"task": "t1", "navigate_earlier": false, "order": "desc"}, "asc", "m3"},
		{"later no order", map[string]any{"task": "t1", "navigate_earlier": false}, "asc", "m1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, store, _ := newTestService()
			store.indices["events-log-acme"] = true
			store.searchFn = func(_ string, body map[string]any, _ string) *SearchResult {
				hits := logHits(1, 2, 3)
				if tt.wantDir == "desc" {
					hits = logHits(3, 2, 1)
				}
				return &SearchResult{Total: 3, Hits: hits}
			}
			resp := call(t, svc, "events.get_task_log", latest(), &model.Request{Data: tt.data})
			if resp.Code != 200 {
				t.Fatalf("resp = %+v", resp)
			}
			if got := store.searches[0]["sort"].(map[string]any)["timestamp"]; got != tt.wantDir {
				t.Errorf("sort = %v, want %s", got, tt.wantDir)
			}
			if got := store.searches[0]["size"]; got != 5000 {
				t.Errorf("size = %v", got)
			}
			events := resp.Data.(map[string]any)["events"].([]map[string]any)
			if events[0]["msg"] != tt.wantFirst {
				t.Errorf("first = %v, want %s", events[0]["msg"], tt.wantFirst)
			}
		})
	}
}

func TestGetTaskLogV29SameTimestampLeftovers(t *testing.T) {
	svc, store, _ := newTestService()
	store.indices["events-log-acme"] = true
	calls := 0
	store.searchFn = func(_ string, body map[string]any, _ string) *SearchResult {
		calls++
		if calls == 1 {
			return &SearchResult{Total: 5, Hits: []Hit{{ID: "a", Source: map[string]any{"timestamp": json.Number("9"), "msg": "first"}}}}
		}
		return &SearchResult{Total: 2, Hits: []Hit{
			{ID: "a", Source: map[string]any{"timestamp": json.Number("9"), "msg": "first"}},
			{ID: "b", Source: map[string]any{"timestamp": json.Number("9"), "msg": "second"}},
		}}
	}
	resp := call(t, svc, "events.get_task_log", latest(), &model.Request{Data: map[string]any{
		"task": "t1", "from_timestamp": float64(10),
		"metrics": []any{map[string]any{"metric": "m", "variants": []any{"v"}}},
	}})
	events := resp.Data.(map[string]any)["events"].([]map[string]any)
	if len(events) != 2 || events[1]["msg"] != "second" {
		t.Fatalf("events = %v", events)
	}
	if after := store.searches[0]["search_after"].([]any); after[0] != int64(10) {
		t.Errorf("search_after = %v", after)
	}
	if _, ok := store.searches[0]["query"].(map[string]any)["bool"]; !ok {
		t.Errorf("metric filter missing: %v", store.searches[0]["query"])
	}
}

func TestGetTaskLogCompactPage(t *testing.T) {
	svc, store, _ := newTestService()
	store.indices["events-log-acme"] = true
	store.searchFn = func(string, map[string]any, string) *SearchResult {
		return &SearchResult{Hits: logHits(1, 2)}
	}
	resp := call(t, svc, "events.get_task_log", latest(), &model.Request{Data: map[string]any{
		"task": "t1", "only_fields": []any{"msg"}, "include_total": false,
	}})
	if resp.Code != 200 || len(store.searches) != 2 {
		t.Fatalf("response = %+v, searches = %v", resp, store.searches)
	}
	for _, search := range store.searches {
		fields, ok := search["_source"].([]string)
		if !ok || !slices.Equal(fields, []string{"msg", "timestamp"}) || search["track_total_hits"] != false {
			t.Errorf("unexpected Elasticsearch projection or hit settings: %v", search)
		}
	}
	data := resp.Data.(map[string]any)
	if _, hasTotal := data["total"]; hasTotal || data["returned"] != 2 {
		t.Fatalf("unexpected log response: %v", data)
	}
}

func TestDownloadTaskLog(t *testing.T) {
	setup := func() (*Service, *fakeStore) {
		svc, store, _ := newTestService()
		store.indices["events-log-acme"] = true
		store.searchFn = func(string, map[string]any, string) *SearchResult {
			return &SearchResult{Total: 2, ScrollID: "s", Hits: logHits(1, 2)}
		}
		return svc, store
	}

	t.Run("json", func(t *testing.T) {
		svc, store := setup()
		resp := call(t, svc, "events.download_task_log", latest(), &model.Request{Data: map[string]any{"task": "t1"}})
		if resp.Code != 200 || resp.ContentType != "text/plain" {
			t.Fatalf("resp = %+v", resp)
		}
		if cd := resp.Headers.Get("Content-Disposition"); cd != `attachment; filename="task_t1.log"` {
			t.Errorf("content-disposition = %q", cd)
		}
		lines := strings.Split(strings.TrimSpace(string(resp.RawData)), "\n")
		if len(lines) != 2 {
			t.Fatalf("lines = %q", lines)
		}
		var ev map[string]any
		if err := json.Unmarshal([]byte(lines[0]), &ev); err != nil {
			t.Fatal(err)
		}
		if _, ok := ev["type"]; ok || ev["asctime"] != float64(1) || ev["msg"] != "m1" {
			t.Errorf("event = %v", ev)
		}
		if len(store.cleared) != 1 {
			t.Errorf("scroll not cleared: %v", store.cleared)
		}
	})

	t.Run("text default format", func(t *testing.T) {
		svc, _ := setup()
		resp := call(t, svc, "events.download_task_log", latest(), &model.Request{Data: map[string]any{"task": "t1", "line_type": "TEXT"}})
		if want := "1 w info m1\n2 w info m2\n"; string(resp.RawData) != want {
			t.Errorf("body = %q, want %q", resp.RawData, want)
		}
	})

	t.Run("text custom with escapes", func(t *testing.T) {
		svc, _ := setup()
		resp := call(t, svc, "events.download_task_log", latest(), &model.Request{Data: map[string]any{
			"task": "t1", "line_type": "text", "line_format": "{{{level!r}}} {msg}\n\n",
		}})
		if want := "{'info'} m1\n{'info'} m2\n"; string(resp.RawData) != want {
			t.Errorf("body = %q, want %q", resp.RawData, want)
		}
	})

	errCases := []struct {
		name    string
		format  any
		subcode int
		contain string
	}{
		{"empty format", "", 11, "line_format is required"},
		{"undefined placeholder", "{foo} {bar}", 16, "(undefined placeholders in line format): placeholders=(bar, foo)"},
		{"format spec", "{msg:>5}", 16, "invalid line format"},
		{"single brace", "oops }", 16, "invalid line format"},
		{"positional", "{}", 16, "invalid line format"},
	}
	for _, tt := range errCases {
		t.Run(tt.name, func(t *testing.T) {
			svc, _ := setup()
			resp := call(t, svc, "events.download_task_log", latest(), &model.Request{Data: map[string]any{
				"task": "t1", "line_type": "text", "line_format": tt.format,
			}})
			if resp.Code != 400 || resp.Subcode != tt.subcode || !strings.Contains(resp.Message, tt.contain) {
				t.Errorf("resp = %+v", resp)
			}
		})
	}

	t.Run("event missing field", func(t *testing.T) {
		svc, store := setup()
		store.searchFn = func(string, map[string]any, string) *SearchResult {
			return &SearchResult{Hits: []Hit{{ID: "a", Source: map[string]any{"timestamp": json.Number("1"), "msg": "x"}}}}
		}
		resp := call(t, svc, "events.download_task_log", latest(), &model.Request{Data: map[string]any{
			"task": "t1", "line_type": "text", "line_format": "{worker}",
		}})
		if resp.Code != 400 || resp.Subcode != 16 || !strings.Contains(resp.Message, "undefined placeholders") {
			t.Errorf("resp = %+v", resp)
		}
	})
}

func TestDownloadTaskLogPaginates(t *testing.T) {
	svc, store, _ := newTestService()
	store.indices["events-log-acme"] = true
	store.searchFn = func(string, map[string]any, string) *SearchResult {
		ts := make([]int, 1000)
		return &SearchResult{ScrollID: "s1", Hits: logHits(ts...)}
	}
	store.scrollFn = func(id string) *SearchResult {
		if id != "s1" {
			t.Errorf("scroll id = %s", id)
		}
		return &SearchResult{ScrollID: "s1", Hits: logHits(7)}
	}
	resp := call(t, svc, "events.download_task_log", latest(), &model.Request{Data: map[string]any{"task": "t1"}})
	if n := strings.Count(string(resp.RawData), "\n"); n != 1001 {
		t.Errorf("lines = %d, want 1001", n)
	}
}

func TestDeleteForTask(t *testing.T) {
	tests := []struct {
		name    string
		task    string
		allow   any
		code    int
		subcode int
	}{
		{"ok", "t1", nil, 200, 0},
		{"unknown", "zzz", nil, 400, 101},
		{"published", "pub", nil, 400, 101},
		{"published allowed", "pub", true, 200, 0},
		{"public", "shared", nil, 403, 21},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, store, _ := newTestService()
			store.deleted = 12
			data := map[string]any{"task": tt.task}
			if tt.allow != nil {
				data["allow_locked"] = tt.allow
			}
			resp := call(t, svc, "events.delete_for_task", latest(), &model.Request{Data: data})
			if resp.Code != tt.code || resp.Subcode != tt.subcode {
				t.Fatalf("resp = %+v", resp)
			}
			if tt.code == 200 {
				if resp.Data.(map[string]any)["deleted"] != int64(12) {
					t.Errorf("data = %v", resp.Data)
				}
				if store.deleteIdx[0] != "events-*-acme" {
					t.Errorf("index = %s", store.deleteIdx[0])
				}
			} else if len(store.deletes) != 0 {
				t.Error("nothing should be deleted")
			}
		})
	}
}

func TestDeleteForTaskPublishedMessage(t *testing.T) {
	svc, _, _ := newTestService()
	resp := call(t, svc, "events.delete_for_task", latest(), &model.Request{Data: map[string]any{"task": "pub"}})
	want := "Cannot update events for a published task: company=Acme, id=pub"
	if resp.Message != want {
		t.Errorf("message = %q, want %q", resp.Message, want)
	}
}

func TestDeleteForModel(t *testing.T) {
	tests := []struct {
		name    string
		model   string
		allow   bool
		code    int
		subcode int
	}{
		{"ok", "m1", false, 200, 0},
		{"unknown", "nope", false, 400, 201},
		{"ready", "m_ready", false, 400, 201},
		{"ready allowed", "m_ready", true, 200, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, store, _ := newTestService()
			store.deleted = 4
			resp := call(t, svc, "events.delete_for_model", latest(), &model.Request{Data: map[string]any{"model": tt.model, "allow_locked": tt.allow}})
			if resp.Code != tt.code || resp.Subcode != tt.subcode {
				t.Fatalf("resp = %+v", resp)
			}
			if tt.code == 200 && resp.Data.(map[string]any)["deleted"] != int64(4) {
				t.Errorf("data = %v", resp.Data)
			}
		})
	}
}

func TestClearTaskLog(t *testing.T) {
	svc, store, _ := newTestService()
	store.indices["events-log-acme"] = true
	store.deleted = 3
	resp := call(t, svc, "events.clear_task_log", latest(), &model.Request{Data: map[string]any{
		"task": "t1", "threshold_sec": float64(60),
		"include_metrics": []any{"a"}, "exclude_metrics": []any{"b"},
	}})
	if resp.Code != 200 || resp.Data.(map[string]any)["deleted"] != int64(3) {
		t.Fatalf("resp = %+v", resp)
	}
	q := store.deletes[0]["query"].(map[string]any)["bool"].(map[string]any)
	must := q["must"].([]any)
	if len(must) != 3 {
		t.Fatalf("must = %v", must)
	}
	cutoff := must[1].(map[string]any)["range"].(map[string]any)["timestamp"].(map[string]any)["lt"].(int64)
	if want := svc.now().UnixMilli() - 60_000; cutoff != want {
		t.Errorf("cutoff = %d, want %d", cutoff, want)
	}
	if _, ok := q["must_not"]; !ok {
		t.Error("must_not missing")
	}
}

func TestClearTaskLogEdgeCases(t *testing.T) {
	svc, store, _ := newTestService()
	resp := call(t, svc, "events.clear_task_log", latest(), &model.Request{Data: map[string]any{"task": "t1"}})
	if resp.Code != 200 || resp.Data.(map[string]any)["deleted"] != int64(0) || len(store.deletes) != 0 {
		t.Errorf("no index: %+v", resp)
	}
	resp = call(t, svc, "events.clear_task_log", latest(), &model.Request{Data: map[string]any{"task": "pub"}})
	if resp.Code != 400 || resp.Subcode != 101 {
		t.Errorf("published: %+v", resp)
	}
	resp = call(t, svc, "events.clear_task_log", latest(), &model.Request{Data: map[string]any{"task": "pub", "allow_locked": true}})
	if resp.Code != 200 {
		t.Errorf("allow_locked: %+v", resp)
	}
}

func TestClearScroll(t *testing.T) {
	svc, store, _ := newTestService()
	for _, id := range []string{"abc", "FFFF", ""} {
		resp := call(t, svc, "events.clear_scroll", latest(), &model.Request{Data: map[string]any{"scroll_id": id}})
		if resp.Code != 200 {
			t.Fatalf("resp = %+v", resp)
		}
	}
	if len(store.cleared) != 1 || store.cleared[0] != "abc" {
		t.Errorf("cleared = %v", store.cleared)
	}
}

func TestPreparePlotDropsClientPlotData(t *testing.T) {
	ev := map[string]any{"plot_data": "eJwDAAAAAAE=", "plot_str": "x"}
	preparePlot(ev)
	if _, ok := ev["plot_data"]; ok {
		t.Error("client plot_data was kept")
	}
}
