package elasticstats

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/clearml/clearml-server/internal/application/platformapi/apierr"
	"github.com/clearml/clearml-server/internal/application/platformapi/port"
)

func workerStatsPrefix(companyID string) string {
	return "worker_stats_" + strings.ToLower(companyID) + "_"
}

func (s *Store) searchWorkerStats(ctx context.Context, companyID string, body map[string]any) (map[string]any, error) {
	return s.search(ctx, workerStatsPrefix(companyID)+"*", body)
}

// MetricKeys returns the worker metric names grouped by category.
func (s WorkerStats) MetricKeys(ctx context.Context, companyID string, workerIDs []string) ([]port.MetricCategory, error) {
	body := map[string]any{
		"size": 0,
		"aggs": map[string]any{"categories": map[string]any{
			"terms": map[string]any{"field": "category"},
			"aggs":  map[string]any{"metrics": map[string]any{"terms": map[string]any{"field": "metric"}}},
		}},
	}
	if len(workerIDs) > 0 {
		body["query"] = terms("worker", workerIDs)
	}
	res, err := s.searchWorkerStats(ctx, companyID, body)
	if err != nil {
		return nil, err
	}
	if numberOr(get(res, "hits", "total", "value"), 0) == 0 {
		ids := "None"
		if len(workerIDs) > 0 {
			ids = "['" + strings.Join(workerIDs, "', '") + "']"
		}
		return nil, apierr.WorkerStatsNotFound(fmt.Sprintf("No statistic metrics found for the company %s and workers %s", companyID, ids))
	}
	categories := []port.MetricCategory{}
	for _, bucket := range list(get(res, "aggregations", "categories", "buckets")) {
		category := port.MetricCategory{Name: fmt.Sprint(get(bucket, "key")), MetricKeys: []string{}}
		for _, metric := range list(get(bucket, "metrics", "buckets")) {
			category.MetricKeys = append(category.MetricKeys, fmt.Sprint(get(metric, "key")))
		}
		categories = append(categories, category)
	}
	return categories, nil
}

// ItemStats returns the date histogram of one metric item for every worker.
func (s WorkerStats) ItemStats(ctx context.Context, companyID string, req port.StatsRequest, item port.StatItem) ([]port.WorkerItemStats, error) {
	agg := map[string]any{item.Aggregation: map[string]any{item.Aggregation: map[string]any{"field": "value", "missing": 0.0}}}
	splitByResource := req.SplitByResource && strings.HasPrefix(item.Key, "gpu_")
	datesAggs := map[string]any{item.Aggregation: agg[item.Aggregation]}
	if splitByResource {
		datesAggs["split"] = map[string]any{"terms": map[string]any{"field": "variant"}, "aggs": agg}
	}
	body := map[string]any{
		"size": 0,
		"aggs": map[string]any{"workers": map[string]any{
			"terms": map[string]any{"field": "worker"},
			"aggs": map[string]any{"dates": map[string]any{
				"date_histogram": map[string]any{
					"field":          "timestamp",
					"fixed_interval": fmt.Sprintf("%ds", req.Interval),
					"extended_bounds": map[string]any{
						"min": int64(req.FromDate) * 1000,
						"max": int64(req.ToDate) * 1000,
					},
				},
				"aggs": datesAggs,
			}},
		}},
	}
	must := []any{datesRange(req.FromDate, req.ToDate), term("metric", item.Key)}
	if len(req.WorkerIDs) > 0 {
		must = append(must, terms("worker", req.WorkerIDs))
	}
	body["query"] = map[string]any{"bool": map[string]any{"must": must}}

	res, err := s.searchWorkerStats(ctx, companyID, body)
	if err != nil {
		return nil, err
	}
	cutoff := (req.ToDate - 0.9*float64(req.Interval)) * 1000
	var out []port.WorkerItemStats
	for _, worker := range list(get(res, "aggregations", "workers", "buckets")) {
		out = append(out, extractWorkerSeries(worker, item, splitByResource, cutoff))
	}
	return out, nil
}

func extractWorkerSeries(worker any, item port.StatItem, splitByResource bool, cutoff float64) port.WorkerItemStats {
	buckets := list(get(worker, "dates", "buckets"))
	length := len(buckets)
	for length > 0 && numberOr(get(buckets[length-1], "key"), 0) >= cutoff {
		length--
	}
	dates := make([]int64, length)
	values := make([]float64, length)
	resources := map[string][]float64{}
	var order []string
	for i := 0; i < length; i++ {
		bucket := buckets[i]
		dates[i] = int64(numberOr(get(bucket, "key"), 0))
		values[i] = numberOr(get(bucket, item.Aggregation, "value"), 0)
		if !splitByResource {
			continue
		}
		for _, resource := range list(get(bucket, "split", "buckets")) {
			name := fmt.Sprint(get(resource, "key"))
			series, ok := resources[name]
			if !ok {
				series = make([]float64, length)
				resources[name] = series
				order = append(order, name)
			}
			series[i] = numberOr(get(resource, item.Aggregation, "value"), 0)
		}
	}
	result := port.WorkerItemStats{
		Worker: fmt.Sprint(get(worker, "key")), Metric: item.Key, Aggregation: item.Aggregation,
		Dates: dates, Values: values, ResourceSeries: []port.ResourceSeries{},
	}
	if len(order) != 1 {
		for _, name := range order {
			result.ResourceSeries = append(result.ResourceSeries, port.ResourceSeries{Name: name, Values: resources[name]})
		}
	}
	return result
}

// ActivityReport returns the number of reporting workers per interval.
func (s WorkerStats) ActivityReport(ctx context.Context, companyID string, from, to float64, interval int, activeOnly bool) ([]port.ActivityPoint, error) {
	must := []any{datesRange(from, to)}
	if activeOnly {
		must = append(must, map[string]any{"exists": map[string]any{"field": "task"}})
	}
	body := map[string]any{
		"size": 0,
		"aggs": map[string]any{"dates": map[string]any{
			"date_histogram": map[string]any{
				"field":           "timestamp",
				"fixed_interval":  fmt.Sprintf("%ds", interval),
				"extended_bounds": map[string]any{"min": int64(from) * 1000, "max": int64(to) * 1000},
			},
			"aggs": map[string]any{"workers_count": map[string]any{"cardinality": map[string]any{"field": "worker"}}},
		}},
		"query": map[string]any{"bool": map[string]any{"must": must}},
	}
	res, err := s.searchWorkerStats(ctx, companyID, body)
	if err != nil {
		return nil, err
	}
	if res["aggregations"] == nil {
		return nil, nil
	}
	var points []port.ActivityPoint
	for _, bucket := range list(get(res, "aggregations", "dates", "buckets")) {
		points = append(points, port.ActivityPoint{
			Date:  int64(numberOr(get(bucket, "key"), 0)),
			Count: int(numberOr(get(bucket, "workers_count", "value"), 0)),
		})
	}
	// The Python server compares the millisecond key with a seconds threshold, so the last point is always dropped.
	if n := len(points); n > 0 && float64(points[n-1].Date) > to-0.9*float64(interval) {
		points = points[:n-1]
	}
	return points, nil
}

var machineStatFields = []struct {
	name  string
	value func(m *port.MachineStats) (scalar *float64, vector []float64)
}{
	{"cpu_usage", func(m *port.MachineStats) (*float64, []float64) { return nil, m.CPUUsage }},
	{"cpu_temperature", func(m *port.MachineStats) (*float64, []float64) { return nil, m.CPUTemperature }},
	{"gpu_usage", func(m *port.MachineStats) (*float64, []float64) { return nil, m.GPUUsage }},
	{"gpu_temperature", func(m *port.MachineStats) (*float64, []float64) { return nil, m.GPUTemperature }},
	{"gpu_memory_free", func(m *port.MachineStats) (*float64, []float64) { return nil, m.GPUMemoryFree }},
	{"gpu_memory_used", func(m *port.MachineStats) (*float64, []float64) { return nil, m.GPUMemoryUsed }},
	{"memory_used", func(m *port.MachineStats) (*float64, []float64) { return m.MemoryUsed, nil }},
	{"memory_free", func(m *port.MachineStats) (*float64, []float64) { return m.MemoryFree, nil }},
	{"network_tx", func(m *port.MachineStats) (*float64, []float64) { return m.NetworkTX, nil }},
	{"network_rx", func(m *port.MachineStats) (*float64, []float64) { return m.NetworkRX, nil }},
	{"disk_free_home", func(m *port.MachineStats) (*float64, []float64) { return m.DiskFreeHome, nil }},
	{"disk_free_temp", func(m *port.MachineStats) (*float64, []float64) { return m.DiskFreeTemp, nil }},
	{"disk_read", func(m *port.MachineStats) (*float64, []float64) { return m.DiskRead, nil }},
	{"disk_write", func(m *port.MachineStats) (*float64, []float64) { return m.DiskWrite, nil }},
}

// LogStats bulk-indexes the machine statistics of a worker report and returns the indexed count.
func (s WorkerStats) LogStats(ctx context.Context, companyID, workerID string, timestamp int64, task string, stats port.MachineStats) (int, error) {
	index := workerStatsPrefix(companyID) + monthIndexSuffix(s.opts.Now())
	var taskValue any
	if task != "" {
		taskValue = task
	}
	var docs []map[string]any
	add := func(metric, variant string, value float64) {
		category, _, _ := strings.Cut(metric, "_")
		docs = append(docs, map[string]any{
			"timestamp": timestamp, "worker": workerID, "task": taskValue,
			"category": category, "metric": metric, "variant": variant, "value": value,
		})
	}
	for _, field := range machineStatFields {
		scalar, vector := field.value(&stats)
		switch {
		case scalar != nil && *scalar != 0:
			add(field.name, "total", *scalar)
		case len(vector) > 0:
			for i, value := range vector {
				add(field.name, fmt.Sprint(i), value)
			}
		}
	}
	if len(docs) == 0 {
		return 0, nil
	}
	var body bytes.Buffer
	encoder := json.NewEncoder(&body)
	for _, doc := range docs {
		if err := encoder.Encode(map[string]any{"index": map[string]any{"_index": index}}); err != nil {
			return 0, fmt.Errorf("encode bulk action: %w", err)
		}
		if err := encoder.Encode(doc); err != nil {
			return 0, fmt.Errorf("encode bulk document: %w", err)
		}
	}
	return s.bulk(ctx, &body, len(docs))
}

func (s *Store) bulk(ctx context.Context, body io.Reader, count int) (int, error) {
	if s.client == nil {
		return 0, fmt.Errorf("elasticsearch client is not configured")
	}
	res, err := s.client.Bulk(body, s.client.Bulk.WithContext(ctx))
	if err != nil {
		return 0, fmt.Errorf("bulk index: %w", err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return 0, fmt.Errorf("read bulk response: %w", err)
	}
	if res.IsError() {
		return 0, fmt.Errorf("bulk index: %s", strings.TrimSpace(string(data)))
	}
	var parsed struct {
		Errors bool `json:"errors"`
	}
	if err := json.Unmarshal(data, &parsed); err == nil && parsed.Errors {
		return 0, fmt.Errorf("bulk index reported item errors")
	}
	return count, nil
}
