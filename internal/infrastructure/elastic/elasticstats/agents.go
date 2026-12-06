package elasticstats

import (
	"context"
	"fmt"

	"github.com/clearml/clearml-server/internal/application/platformapi/port"
)

// ResourceStats returns per-agent resource usage for the last intervalSec seconds.
func (s AgentStats) ResourceStats(ctx context.Context, companyID string, intervalSec float64) ([]port.AgentStats, error) {
	to := s.opts.Now().Unix()
	from := to - int64(intervalSec)
	body := map[string]any{
		"size":  0,
		"query": datesRange(float64(from), float64(to)),
		"aggs": map[string]any{"workers": map[string]any{
			"terms": map[string]any{"field": "worker"},
			"aggs": map[string]any{
				"categories": map[string]any{
					"terms": map[string]any{"field": "category"},
					"aggs":  map[string]any{"count": map[string]any{"cardinality": map[string]any{"field": "variant"}}},
				},
				"metrics": map[string]any{
					"terms": map[string]any{"field": "metric"},
					"aggs": map[string]any{
						"min": map[string]any{"min": map[string]any{"field": "value"}},
						"max": map[string]any{"max": map[string]any{"field": "value"}},
						"avg": map[string]any{"avg": map[string]any{"field": "value"}},
					},
				},
			},
		}},
	}
	res, err := s.searchWorkerStats(ctx, companyID, body)
	if err != nil {
		return nil, err
	}
	metricNames := map[string]string{"cpu_usage": "cpu_usage", "memory_used": "mem_used_gb", "memory_free": "mem_free_gb"}
	var out []port.AgentStats
	for _, bucket := range list(get(res, "aggregations", "workers", "buckets")) {
		data := map[string]any{"interval_sec": intervalSec}
		for _, category := range list(get(bucket, "categories", "buckets")) {
			if get(category, "key") == "cpu" {
				data["num_cores"] = get(category, "count", "value")
			}
		}
		for _, metric := range list(get(bucket, "metrics", "buckets")) {
			if name, ok := metricNames[fmt.Sprint(get(metric, "key"))]; ok {
				data[name] = map[string]any{
					"min": get(metric, "min", "value"),
					"max": get(metric, "max", "value"),
					"avg": get(metric, "avg", "value"),
				}
			}
		}
		out = append(out, port.AgentStats{ID: fmt.Sprint(get(bucket, "key")), Data: data})
	}
	return out, nil
}

// ActiveWorkers returns the last activity time of the workers reporting in the period.
func (s AgentStats) ActiveWorkers(ctx context.Context, companyID string, from, to int64) ([]port.AgentStats, error) {
	body := map[string]any{
		"size":  0,
		"query": datesRange(float64(from), float64(to)),
		"aggs": map[string]any{"workers": map[string]any{
			"terms": map[string]any{"field": "worker"},
			"aggs":  map[string]any{"last_activity_time": map[string]any{"max": map[string]any{"field": "timestamp"}}},
		}},
	}
	res, err := s.searchWorkerStats(ctx, companyID, body)
	if err != nil {
		return nil, err
	}
	var out []port.AgentStats
	for _, bucket := range list(get(res, "aggregations", "workers", "buckets")) {
		out = append(out, port.AgentStats{
			ID:   fmt.Sprint(get(bucket, "key")),
			Data: map[string]any{"last_activity_time": get(bucket, "last_activity_time", "value")},
		})
	}
	return out, nil
}
