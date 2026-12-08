package eventmetric

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	eventapp "github.com/clearml/clearml-server/internal/application/eventmetric"
)

const histogramResponse = `{"took":3,"timed_out":false,"_shards":{"total":1},"hits":{"total":{"value":12,"relation":"eq"},"hits":[]},
"aggregations":{"metrics":{"doc_count_error_upper_bound":0,"buckets":[
 {"key":"loss","doc_count":8,"variants":{"buckets":[
   {"key":"train","doc_count":4,"iters":{"buckets":[{"key":0.0,"doc_count":2,"avg_val":{"value":0.5}},{"key":10.0,"doc_count":2,"avg_val":{"value":1.25E-7}}]}},
   {"key":"val","doc_count":4,"iters":{"buckets":[{"key":5.0,"doc_count":4,"avg_val":{"value":null}}]}}]}},
 {"key":"t\u00e9st","doc_count":4,"variants":{"buckets":[
   {"key":"x","iso_time":{"buckets":[{"key_as_string":"2026-01-01T00:00:00.000Z","key":1767225600000,"doc_count":4,"avg_val":{"value":3}}]},"iters":{"buckets":[]}}]}}]}}}`

// genericHistogram mirrors how the endpoints read the same response through Search.
func genericHistogram(t *testing.T, body, agg string) []eventapp.MetricHistogram {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(body))
	dec.UseNumber()
	var res map[string]any
	if err := dec.Decode(&res); err != nil {
		t.Fatal(err)
	}
	list := func(v any) []any {
		m, _ := v.(map[string]any)
		s, _ := m["buckets"].([]any)
		return s
	}
	var out []eventapp.MetricHistogram
	for _, mv := range list(res["aggregations"].(map[string]any)["metrics"]) {
		mb := mv.(map[string]any)
		m := eventapp.MetricHistogram{Key: mb["key"]}
		for _, vv := range list(mb["variants"]) {
			vb := vv.(map[string]any)
			v := eventapp.VariantHistogram{Key: vb["key"]}
			for _, bv := range list(vb[agg]) {
				b := bv.(map[string]any)
				avg, _ := b["avg_val"].(map[string]any)
				v.Buckets = append(v.Buckets, eventapp.HistogramBucket{Key: b["key"], KeyAsString: b["key_as_string"], Avg: avg["value"]})
			}
			m.Variants = append(m.Variants, v)
		}
		out = append(out, m)
	}
	return out
}

func TestParseHistogramMatchesGenericDecoding(t *testing.T) {
	for _, agg := range []string{"iters", "iso_time"} {
		got, err := parseHistogram([]byte(histogramResponse), agg)
		if err != nil {
			t.Fatalf("%s: %v", agg, err)
		}
		if want := genericHistogram(t, histogramResponse, agg); !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got  %#v\n want %#v", agg, got, want)
		}
	}
}

func TestParseHistogramNoAggregations(t *testing.T) {
	got, err := parseHistogram([]byte(`{"hits":{"hits":[]}}`), "iters")
	if err != nil || got != nil {
		t.Fatalf("got %v err %v", got, err)
	}
}

func TestStoreSearchHistogram(t *testing.T) {
	var gotPath, gotBody, gotTrackHits string
	store := newTestStore(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotTrackHits = r.URL.Query().Get("track_total_hits")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		_, _ = io.WriteString(w, histogramResponse)
	})
	got, err := store.SearchHistogram(context.Background(), "a,b", map[string]any{"size": 0}, "iters")
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/a,b/_search" || gotBody != `{"size":0}` {
		t.Fatalf("path %q body %q", gotPath, gotBody)
	}
	if gotTrackHits != "false" {
		t.Fatalf("track_total_hits %q", gotTrackHits)
	}
	if len(got) != 2 || len(got[0].Variants) != 2 || len(got[0].Variants[0].Buckets) != 2 {
		t.Fatalf("unexpected result %#v", got)
	}
}

func TestStoreSearchHistogramError(t *testing.T) {
	store := newTestStore(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":"bad"}`)
	})
	if _, err := store.SearchHistogram(context.Background(), "a", nil, "iters"); err == nil || !strings.Contains(err.Error(), "bad") {
		t.Fatalf("err %v", err)
	}
	if _, err := NewStore(nil).SearchHistogram(context.Background(), "a", nil, "iters"); err == nil {
		t.Fatal("nil client: expected error")
	}
}
