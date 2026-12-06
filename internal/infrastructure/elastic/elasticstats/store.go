// Package elasticstats reads and writes the worker, serving and agent statistics kept in Elasticsearch.
package elasticstats

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	elasticsearch "github.com/elastic/go-elasticsearch/v8"
	"github.com/elastic/go-elasticsearch/v8/esapi"
)

// Options configures the store; zero values fall back to the ClearML defaults.
type Options struct {
	WorkersMinChartIntervalSec int
	ServingMinChartIntervalSec int
	Now                        func() time.Time
}

// Store implements the worker, serving and agent statistics ports on Elasticsearch.
type Store struct {
	client *elasticsearch.Client
	opts   Options
}

func New(client *elasticsearch.Client, opts Options) *Store {
	if opts.WorkersMinChartIntervalSec <= 0 {
		opts.WorkersMinChartIntervalSec = 40
	}
	if opts.ServingMinChartIntervalSec <= 0 {
		opts.ServingMinChartIntervalSec = 40
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Store{client: client, opts: opts}
}

// WorkerStats, ServingStats and AgentStats expose the Store through the corresponding ports.
type (
	WorkerStats  struct{ *Store }
	ServingStats struct{ *Store }
	AgentStats   struct{ *Store }
)

func (s *Store) Workers() WorkerStats  { return WorkerStats{s} }
func (s *Store) Serving() ServingStats { return ServingStats{s} }
func (s *Store) Agents() AgentStats    { return AgentStats{s} }

func (s *Store) search(ctx context.Context, index string, body map[string]any, filterPath ...string) (map[string]any, error) {
	if s.client == nil {
		return nil, fmt.Errorf("elasticsearch client is not configured")
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encode search request: %w", err)
	}
	req := s.client.Search
	options := []func(*esapi.SearchRequest){
		req.WithContext(ctx),
		req.WithIndex(index),
		req.WithBody(bytes.NewReader(payload)),
	}
	if len(filterPath) > 0 {
		options = append(options, req.WithFilterPath(filterPath...))
	}
	res, err := req(options...)
	if err != nil {
		return nil, fmt.Errorf("search %s: %w", index, err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, fmt.Errorf("read search response: %w", err)
	}
	if res.IsError() {
		return nil, fmt.Errorf("search %s: %s", index, strings.TrimSpace(string(data)))
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("parse search response: %w", err)
	}
	return out, nil
}

// datesRange mirrors QueryBuilder.dates_range (epoch seconds, zero bounds are ignored).
func datesRange(from, to float64) map[string]any {
	cond := map[string]any{"format": "epoch_second"}
	if from != 0 {
		cond["gte"] = int64(from)
	}
	if to != 0 {
		cond["lte"] = int64(to)
	}
	return map[string]any{"range": map[string]any{"timestamp": cond}}
}

func term(field string, value any) map[string]any {
	return map[string]any{"term": map[string]any{field: value}}
}

func terms(field string, values any) map[string]any {
	return map[string]any{"terms": map[string]any{field: values}}
}

// get walks nested maps and returns nil when a step is missing.
func get(value any, path ...string) any {
	for _, key := range path {
		m, ok := value.(map[string]any)
		if !ok {
			return nil
		}
		value = m[key]
	}
	return value
}

func list(value any) []any {
	items, _ := value.([]any)
	return items
}

func number(value any) (float64, bool) {
	n, ok := value.(float64)
	return n, ok
}

func numberOr(value any, def float64) float64 {
	if n, ok := number(value); ok {
		return n
	}
	return def
}

func monthIndexSuffix(now time.Time) string { return now.UTC().Format("2006-01") }
