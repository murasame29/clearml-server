package esmetrics

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/queue/domain"
)

func TestBuildDoc(t *testing.T) {
	now := time.Date(2024, 1, 1, 0, 0, 30, 0, time.UTC)
	q := domain.Queue{ID: "q", Entries: []domain.Entry{
		{Task: "a", Added: now.Add(-10 * time.Second)},
		{Task: "b", Added: now.Add(-20 * time.Second)},
		{Task: "c"},
	}}
	doc := BuildDoc(q, now)
	if doc.Queue != "q" || doc.QueueLength != 2 || doc.AvgWaitingTime != 15 || doc.Timestamp != now.UnixMilli() {
		t.Errorf("doc = %+v", doc)
	}
	if empty := BuildDoc(domain.Queue{ID: "e"}, now); empty.QueueLength != 0 || empty.AvgWaitingTime != 0 {
		t.Errorf("empty doc = %+v", empty)
	}
}

func TestIndexPrefix(t *testing.T) {
	if got := IndexPrefix("AbC"); got != "queue_metrics_abc_" {
		t.Errorf("prefix = %s", got)
	}
}

func TestSearchBody(t *testing.T) {
	body := SearchBody(domain.MetricsQuery{From: 100.9, To: 200, Interval: 30, QueueIDs: []string{"q1"}})
	raw, _ := json.Marshal(body)
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)
	must := parsed["query"].(map[string]any)["bool"].(map[string]any)["must"].([]any)
	rng := must[0].(map[string]any)["range"].(map[string]any)["timestamp"].(map[string]any)
	if rng["gte"] != 100.0 || rng["lte"] != 200.0 || rng["format"] != "epoch_second" {
		t.Errorf("range = %v", rng)
	}
	if !reflect.DeepEqual(must[1], map[string]any{"terms": map[string]any{"queue": []any{"q1"}}}) {
		t.Errorf("terms = %v", must[1])
	}
	hist := parsed["aggs"].(map[string]any)["dates"].(map[string]any)["date_histogram"].(map[string]any)
	if hist["fixed_interval"] != "30s" || hist["min_doc_count"] != 1.0 {
		t.Errorf("histogram = %v", hist)
	}
}

func TestParseBuckets(t *testing.T) {
	data := []byte(`{"aggregations":{"dates":{"buckets":[
	  {"key":1000,"doc_count":2,"queues":{"buckets":[
	    {"key":"q1","doc_count":1,"top_avg_waiting":{"hits":{"hits":[{"_source":{"average_waiting_time":12.5,"queue_length":4}}]}}},
	    {"key":"q2","doc_count":0,"top_avg_waiting":{"hits":{"hits":[]}}}]}},
	  {"key":2000,"doc_count":0,"queues":{"buckets":[]}}]}}}`)
	got, err := ParseBuckets(data)
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.DateBucket{{Timestamp: 1000, Queues: []domain.QueueMetric{{Queue: "q1", QueueLength: 4, AvgWaitingTime: 12.5}}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("buckets = %+v", got)
	}
	none, err := ParseBuckets([]byte(`{"hits":{}}`))
	if err != nil || none != nil {
		t.Errorf("no aggregations must give nil, got %v %v", none, err)
	}
	if _, err := ParseBuckets([]byte(`{`)); err == nil {
		t.Error("invalid json must fail")
	}
}
