package eventmetric

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	elasticsearch "github.com/elastic/go-elasticsearch/v8"
)

func newTestStore(t *testing.T, handler http.HandlerFunc) *Store {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		w.Header().Set("Content-Type", "application/json")
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	client, err := elasticsearch.NewClient(elasticsearch.Config{Addresses: []string{server.URL}})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	return NewStore(client)
}

func TestStoreNilClient(t *testing.T) {
	store := NewStore(nil)
	ctx := context.Background()
	if _, err := store.IndexExists(ctx, "a"); err == nil {
		t.Fatal("IndexExists: expected error")
	}
	if _, err := store.Search(ctx, "a", nil, SearchOptions{}); err == nil {
		t.Fatal("Search: expected error")
	}
	if _, err := store.Scroll(ctx, "id", "1h"); err == nil {
		t.Fatal("Scroll: expected error")
	}
	if err := store.ClearScroll(ctx, "id"); err == nil {
		t.Fatal("ClearScroll: expected error")
	}
	if _, err := store.Count(ctx, "a", nil); err == nil {
		t.Fatal("Count: expected error")
	}
}

func TestStoreIndexExists(t *testing.T) {
	tests := []struct {
		name   string
		status int
		want   bool
	}{
		{"exists", http.StatusOK, true},
		{"missing", http.StatusNotFound, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newTestStore(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodHead || r.URL.Path != "/events-plot-c1" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				w.WriteHeader(tc.status)
			})
			got, err := store.IndexExists(context.Background(), "events-plot-c1")
			if err != nil || got != tc.want {
				t.Fatalf("got %v, %v want %v", got, err, tc.want)
			}
		})
	}
}

func TestStoreSearchScrollAndCount(t *testing.T) {
	store := newTestStore(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/events-plot-c1,events-plot-c2/_search":
			if r.URL.Query().Get("scroll") != "3600000ms" {
				t.Errorf("scroll query = %q", r.URL.Query().Get("scroll"))
			}
			body, _ := io.ReadAll(r.Body)
			var parsed map[string]any
			if err := json.Unmarshal(body, &parsed); err != nil || parsed["size"] == nil {
				t.Errorf("unexpected body %s (%v)", body, err)
			}
			_, _ = w.Write([]byte(`{"_scroll_id":"s1","hits":{"total":{"value":3},"hits":[{"_source":{"iter":9007199254740993}}]}}`))
		case r.URL.Path == "/_search/scroll":
			_, _ = w.Write([]byte(`{"_scroll_id":"s2","hits":{"total":{"value":3},"hits":[]}}`))
		case r.URL.Path == "/events-plot-c1/_count":
			_, _ = w.Write([]byte(`{"count":42}`))
		case r.URL.Path == "/missing/_search":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"no such index"}`))
		case r.URL.Path == "/_search/scroll" && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
		}
	})
	ctx := context.Background()

	res, err := store.Search(ctx, "events-plot-c1,events-plot-c2", map[string]any{"size": 1}, SearchOptions{Scroll: "1h"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if res["_scroll_id"] != "s1" {
		t.Fatalf("scroll id = %v", res["_scroll_id"])
	}
	source := res["hits"].(map[string]any)["hits"].([]any)[0].(map[string]any)["_source"].(map[string]any)
	if source["iter"].(json.Number).String() != "9007199254740993" {
		t.Fatalf("number precision lost: %v", source["iter"])
	}

	next, err := store.Scroll(ctx, "s1", "1h")
	if err != nil || next["_scroll_id"] != "s2" {
		t.Fatalf("scroll: %v %v", next, err)
	}

	count, err := store.Count(ctx, "events-plot-c1", map[string]any{"query": map[string]any{}})
	if err != nil || count != 42 {
		t.Fatalf("count = %d, %v", count, err)
	}

	empty, err := store.Search(ctx, "missing", map[string]any{}, SearchOptions{IgnoreMissing: true})
	if err != nil || len(empty) != 0 {
		t.Fatalf("ignore missing: %v %v", empty, err)
	}
	if _, err := store.Search(ctx, "missing", map[string]any{}, SearchOptions{}); err == nil {
		t.Fatal("expected error for 404 without IgnoreMissing")
	}
}

func TestStoreClearScroll(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		wantErr bool
	}{
		{"ok", http.StatusOK, false},
		{"not found is ignored", http.StatusNotFound, false},
		{"server error", http.StatusInternalServerError, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newTestStore(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodDelete {
					t.Errorf("method = %s", r.Method)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(`{}`))
			})
			err := store.ClearScroll(context.Background(), "abc")
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}
