package eventingest

import (
	"context"
	eventapp "github.com/clearml/clearml-server/internal/application/eventingest"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	elasticsearch "github.com/elastic/go-elasticsearch/v8"
)

type recorded struct {
	method, path, query, body string
}

func newTestStore(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) (*Store, *[]recorded) {
	t.Helper()
	var calls []recorded
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		calls = append(calls, recorded{r.Method, r.URL.Path, r.URL.RawQuery, string(b)})
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		w.Header().Set("Content-Type", "application/json")
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	client, err := elasticsearch.NewClient(elasticsearch.Config{Addresses: []string{srv.URL}, DisableRetry: true})
	if err != nil {
		t.Fatal(err)
	}
	return NewStore(client, func() time.Time { return time.Date(2024, 5, 6, 7, 8, 9, 123_000_000, time.UTC) }), &calls
}

func TestIndexExists(t *testing.T) {
	tests := []struct {
		status int
		want   bool
		err    bool
	}{{200, true, false}, {404, false, false}, {500, false, true}}
	for _, tt := range tests {
		store, calls := newTestStore(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(tt.status) })
		got, err := store.IndexExists(context.Background(), "events-log-a")
		if got != tt.want || (err != nil) != tt.err {
			t.Errorf("status %d: got %v err %v", tt.status, got, err)
		}
		if (*calls)[0].method != http.MethodHead || (*calls)[0].path != "/events-log-a" {
			t.Errorf("call = %+v", (*calls)[0])
		}
	}
}

func TestBulkIndex(t *testing.T) {
	store, calls := newTestStore(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"errors":true,"items":[{"index":{"status":201}},{"index":{"status":400,"error":{"reason":"bad"}}}]}`)
	})
	added, failed, err := store.BulkIndex(context.Background(), []eventapp.IndexAction{
		{Index: "events-log-a", ID: "1", Source: map[string]any{"msg": "x"}},
		{Index: "events-log-a", ID: "2", Source: map[string]any{"msg": "y"}},
	})
	if err != nil || added != 1 || failed != 1 {
		t.Fatalf("added=%d failed=%d err=%v", added, failed, err)
	}
	c := (*calls)[0]
	if c.path != "/_bulk" || !strings.Contains(c.query, "refresh=true") {
		t.Errorf("call = %+v", c)
	}
	lines := strings.Split(strings.TrimSpace(c.body), "\n")
	if len(lines) != 4 || lines[0] != `{"index":{"_id":"1","_index":"events-log-a"}}` || lines[1] != `{"@timestamp":"2024-05-06T07:08:09.123Z","msg":"x"}` {
		t.Errorf("body = %q", c.body)
	}
}

func TestSearchAndScroll(t *testing.T) {
	store, calls := newTestStore(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"_scroll_id":"sid","hits":{"total":{"value":2},"hits":[{"_id":"a","_source":{"timestamp":1700000000123,"msg":"m"}}]}}`)
	})
	res, err := store.Search(context.Background(), "events-log-a,events-log-b", map[string]any{"size": 1}, "1h")
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 2 || res.ScrollID != "sid" || len(res.Hits) != 1 || res.Hits[0].ID != "a" {
		t.Fatalf("res = %+v", res)
	}
	if ts := res.Hits[0].Source["timestamp"].(interface{ String() string }).String(); ts != "1700000000123" {
		t.Errorf("timestamp = %s", ts)
	}
	c := (*calls)[0]
	if c.path != "/events-log-a,events-log-b/_search" || !strings.Contains(c.query, "scroll=3600000ms") {
		t.Errorf("search call = %+v", c)
	}

	if _, err := store.Scroll(context.Background(), "sid", "1h"); err != nil {
		t.Fatal(err)
	}
	c = (*calls)[1]
	if c.path != "/_search/scroll" || !strings.Contains(c.query, "scroll_id=sid") {
		t.Errorf("scroll call = %+v", c)
	}
}

func TestSearchError(t *testing.T) {
	store, _ := newTestStore(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":"boom"}`)
	})
	if _, err := store.Search(context.Background(), "i", map[string]any{}, ""); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("err = %v", err)
	}
}

func TestClearScroll(t *testing.T) {
	tests := []struct {
		status  int
		wantErr bool
	}{{200, false}, {404, false}, {400, false}, {500, true}}
	for _, tt := range tests {
		store, calls := newTestStore(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tt.status)
			_, _ = io.WriteString(w, `{}`)
		})
		err := store.ClearScroll(context.Background(), "sid")
		if (err != nil) != tt.wantErr {
			t.Errorf("status %d: err = %v", tt.status, err)
		}
		c := (*calls)[0]
		if c.method != http.MethodDelete || c.path != "/_search/scroll/sid" {
			t.Errorf("call = %+v", c)
		}
	}
}

func TestDeleteByQuery(t *testing.T) {
	store, calls := newTestStore(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"deleted":7}`)
	})
	n, err := store.DeleteByQuery(context.Background(), "events-*-acme", map[string]any{"query": map[string]any{"match_all": map[string]any{}}}, true)
	if err != nil || n != 7 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	c := (*calls)[0]
	if c.path != "/events-%2A-acme/_delete_by_query" && c.path != "/events-*-acme/_delete_by_query" {
		t.Errorf("path = %s", c.path)
	}
	if !strings.Contains(c.query, "conflicts=proceed") || !strings.Contains(c.query, "refresh=true") {
		t.Errorf("query = %s", c.query)
	}
}
