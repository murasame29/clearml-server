// Package esmetrics stores and reads queue metrics in the workers Elasticsearch cluster.
package esmetrics

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/queue/domain"
	redisqueue "github.com/clearml/clearml-server/internal/infrastructure/redis/queue"
	elasticsearch "github.com/elastic/go-elasticsearch/v8"
)

// Repository implements domain.MetricsRepository.
type Repository struct {
	es    *elasticsearch.Client
	cache *redisqueue.MetricsCache
}

func New(es *elasticsearch.Client, cache *redisqueue.MetricsCache) *Repository {
	return &Repository{es: es, cache: cache}
}

// IndexPrefix is the per-company index prefix.
func IndexPrefix(company string) string {
	return "queue_metrics_" + strings.ToLower(company) + "_"
}

// BuildDoc computes the metrics document of a queue.
func BuildDoc(q domain.Queue, now time.Time) redisqueue.MetricsDoc {
	var total float64
	n := 0
	for _, e := range q.Entries {
		if e.Added.IsZero() {
			continue
		}
		total += now.Sub(e.Added).Seconds()
		n++
	}
	avg := 0.0
	if n > 0 {
		avg = total / float64(n)
	}
	return redisqueue.MetricsDoc{Timestamp: now.UnixMilli(), Queue: q.ID, AvgWaitingTime: avg, QueueLength: n}
}

func (r *Repository) Record(ctx context.Context, company string, queues []domain.Queue, now time.Time) error {
	index := IndexPrefix(company) + now.UTC().Format("2006-01")
	for _, q := range queues {
		doc := BuildDoc(q, now)
		body, err := json.Marshal(doc)
		if err != nil {
			return fmt.Errorf("record: marshal: %w", err)
		}
		res, err := r.es.Index(index, bytes.NewReader(body), r.es.Index.WithContext(ctx))
		if err != nil {
			return fmt.Errorf("record: index: %w", err)
		}
		_ = res.Body.Close()
		if res.IsError() {
			return fmt.Errorf("index queue metrics: %s", res.Status())
		}
		if err := r.cache.Set(ctx, doc); err != nil {
			return err
		}
	}
	return nil
}

// SearchBody builds the date histogram request for the query.
func SearchBody(q domain.MetricsQuery) map[string]any {
	rng := map[string]any{"format": "epoch_second"}
	if q.From != 0 {
		rng["gte"] = int64(q.From)
	}
	if q.To != 0 {
		rng["lte"] = int64(q.To)
	}
	must := []any{map[string]any{"range": map[string]any{"timestamp": rng}}}
	if len(q.QueueIDs) > 0 {
		must = append(must, map[string]any{"terms": map[string]any{"queue": q.QueueIDs}})
	}
	return map[string]any{
		"size":  0,
		"query": map[string]any{"bool": map[string]any{"must": must}},
		"aggs": map[string]any{"dates": map[string]any{
			"date_histogram": map[string]any{
				"field": "timestamp", "fixed_interval": fmt.Sprintf("%ds", q.Interval), "min_doc_count": 1,
			},
			"aggs": map[string]any{"queues": map[string]any{
				"terms": map[string]any{"field": "queue"},
				"aggs": map[string]any{"top_avg_waiting": map[string]any{"top_hits": map[string]any{
					"sort": []any{
						map[string]any{"average_waiting_time": map[string]any{"order": "desc"}},
						map[string]any{"queue_length": map[string]any{"order": "desc"}},
					},
					"_source": map[string]any{"includes": []string{"average_waiting_time", "queue_length"}},
					"size":    1,
				}}},
			}},
		}},
	}
}

type searchResponse struct {
	Aggregations *struct {
		Dates struct {
			Buckets []struct {
				Key      int64 `json:"key"`
				DocCount int   `json:"doc_count"`
				Queues   struct {
					Buckets []struct {
						Key      string `json:"key"`
						DocCount int    `json:"doc_count"`
						Top      struct {
							Hits struct {
								Hits []struct {
									Source struct {
										Avg    float64 `json:"average_waiting_time"`
										Length int     `json:"queue_length"`
									} `json:"_source"`
								} `json:"hits"`
							} `json:"hits"`
						} `json:"top_avg_waiting"`
					} `json:"buckets"`
				} `json:"queues"`
			} `json:"buckets"`
		} `json:"dates"`
	} `json:"aggregations"`
}

// ParseBuckets converts a search response body to date buckets (nil without aggregations).
func ParseBuckets(data []byte) ([]domain.DateBucket, error) {
	var resp searchResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("parse buckets: unmarshal: %w", err)
	}
	if resp.Aggregations == nil {
		return nil, nil
	}
	out := []domain.DateBucket{}
	for _, d := range resp.Aggregations.Dates.Buckets {
		if d.DocCount <= 0 {
			continue
		}
		b := domain.DateBucket{Timestamp: d.Key}
		for _, qb := range d.Queues.Buckets {
			if qb.DocCount == 0 || len(qb.Top.Hits.Hits) == 0 {
				continue
			}
			src := qb.Top.Hits.Hits[0].Source
			b.Queues = append(b.Queues, domain.QueueMetric{Queue: qb.Key, QueueLength: src.Length, AvgWaitingTime: src.Avg})
		}
		out = append(out, b)
	}
	return out, nil
}

func (r *Repository) Query(ctx context.Context, q domain.MetricsQuery) ([]domain.DateBucket, error) {
	body, err := json.Marshal(SearchBody(q))
	if err != nil {
		return nil, fmt.Errorf("query: marshal: %w", err)
	}
	res, err := r.es.Search(
		r.es.Search.WithContext(ctx),
		r.es.Search.WithIndex(IndexPrefix(q.Company)+"*"),
		r.es.Search.WithBody(bytes.NewReader(body)),
	)
	if err != nil {
		return nil, fmt.Errorf("query: search: %w", err)
	}
	defer res.Body.Close()
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(res.Body); err != nil {
		return nil, fmt.Errorf("query: read from: %w", err)
	}
	if res.IsError() {
		return nil, fmt.Errorf("search queue metrics: %s", res.Status())
	}
	return ParseBuckets(buf.Bytes())
}
