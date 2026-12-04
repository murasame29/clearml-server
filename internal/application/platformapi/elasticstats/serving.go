package elasticstats

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/clearml/clearml-server/internal/application/platformapi/apierr"
	"github.com/clearml/clearml-server/internal/application/platformapi/port"
)

func servingStatsPrefix(companyID string) string {
	return "serving_stats_" + strings.ToLower(companyID) + "_"
}

// average returns the mean and count of a scalar or a vector (nil when there is no value).
func average(scalar *float64, vector []float64) (*float64, *int) {
	if scalar != nil {
		count := 1
		return scalar, &count
	}
	if len(vector) == 0 {
		return nil, nil
	}
	var sum float64
	for _, v := range vector {
		sum += v
	}
	mean, count := sum/float64(len(vector)), len(vector)
	return &mean, &count
}

func (s ServingStats) LogStats(ctx context.Context, entry *port.ServingContainer) error {
	if s.client == nil {
		return fmt.Errorf("elasticsearch client is not configured")
	}
	index := servingStatsPrefix(entry.CompanyID) + monthIndexSuffix(s.opts.Now())
	doc := map[string]any{
		"timestamp":    s.opts.Now().UnixMilli(),
		"container_id": entry.ContainerID,
		"company_id":   entry.CompanyID,
		"endpoint_url": entry.EndpointURL,
		"requests_num": entry.RequestsNum,
		"requests_min": entry.RequestsMin,
		"uptime_sec":   entry.UptimeSec,
		"latency_ms":   entry.LatencyMs,
	}
	if m := entry.MachineStats; m != nil {
		usage, num := average(nil, m.CPUUsage)
		doc["cpu_usage"], doc["cpu_num"] = usage, num
		usage, num = average(nil, m.GPUUsage)
		doc["gpu_usage"], doc["gpu_num"] = usage, num

		free, _ := average(m.MemoryFree, nil)
		used, _ := average(m.MemoryUsed, nil)
		setMemory(doc, "memory", free, used)
		free, _ = average(nil, m.GPUMemoryFree)
		used, _ = average(nil, m.GPUMemoryUsed)
		setMemory(doc, "gpu_memory", free, used)

		doc["disk_free_home"] = m.DiskFreeHome
		doc["network_rx"] = m.NetworkRX
		doc["network_tx"] = m.NetworkTX
	}
	payload, err := json.Marshal(doc)
	if err != nil {
		return fmt.Errorf("encode serving stats: %w", err)
	}
	res, err := s.client.Index(index, bytes.NewReader(payload), s.client.Index.WithContext(ctx))
	if err != nil {
		return fmt.Errorf("index serving stats: %w", err)
	}
	defer res.Body.Close()
	if res.IsError() {
		return fmt.Errorf("index serving stats: %s", res.String())
	}
	return nil
}

func setMemory(doc map[string]any, category string, free, used *float64) {
	doc[category+"_free"] = free
	doc[category+"_used"] = used
	var total float64
	if free != nil {
		total += *free
	}
	if used != nil {
		total += *used
	}
	doc[category+"_total"] = math.Round(total*1000) / 1000
}

type metricSpec struct {
	field      string
	title      string
	sum        bool
	multiplier float64
}

const mbToGB = 1.0 / 1024

var servingMetrics = map[string]metricSpec{
	"requests":      {"requests_num", "Number of Requests", true, 0},
	"requests_min":  {"requests_min", "Requests per Minute", true, 0},
	"latency_ms":    {"latency_ms", "Average Latency (ms)", false, 0},
	"cpu_count":     {"cpu_num", "CPU Count", true, 0},
	"gpu_count":     {"gpu_num", "GPU Count", true, 0},
	"cpu_util":      {"cpu_usage", "Average CPU Load (%)", false, 0},
	"gpu_util":      {"gpu_usage", "Average GPU Utilization (%)", false, 0},
	"ram_total":     {"memory_total", "RAM Total (GB)", true, mbToGB},
	"ram_used":      {"memory_used", "RAM Used (GB)", true, mbToGB},
	"ram_free":      {"memory_free", "RAM Free (GB)", true, mbToGB},
	"gpu_ram_total": {"gpu_memory_total", "GPU RAM Total (GB)", true, mbToGB},
	"gpu_ram_used":  {"gpu_memory_used", "GPU RAM Used (GB)", true, mbToGB},
	"gpu_ram_free":  {"gpu_memory_free", "GPU RAM Free (GB)", true, mbToGB},
	"network_rx":    {"network_rx", "Network Throughput RX (MBps)", true, 0},
	"network_tx":    {"network_tx", "Network Throughput TX (MBps)", true, 0},
}

func roundSeries(values []float64, koeff float64) []float64 {
	out := make([]float64, len(values))
	for i, v := range values {
		if v != 0 {
			out[i] = math.RoundToEven(v*koeff*100) / 100
		}
	}
	return out
}

// EndpointMetrics returns the history of a serving endpoint metric.
func (s ServingStats) EndpointMetrics(ctx context.Context, companyID string, req port.MetricsHistoryRequest) (map[string]any, error) {
	if req.FromDate >= req.ToDate {
		return nil, apierr.FieldsValue("from_date must be less than to_date")
	}
	spec, ok := servingMetrics[req.MetricType]
	if !ok {
		return nil, apierr.NotImplemented(fmt.Sprintf("Charts for %s not implemented", req.MetricType))
	}
	interval := max(req.Interval, s.opts.ServingMinChartIntervalSec)
	result := map[string]any{
		"computed_interval": interval,
		"total":             map[string]any{"title": spec.title, "dates": []int64{}, "values": []float64{}},
		"instances":         map[string]any{},
	}
	must := []any{term("company_id", companyID), term("endpoint_url", req.EndpointURL), datesRange(req.FromDate, req.ToDate)}
	index := servingStatsPrefix(companyID) + "*"

	first, err := s.search(ctx, index, map[string]any{
		"size":  0,
		"query": map[string]any{"bool": map[string]any{"must": must}},
		"aggs":  map[string]any{"instances": map[string]any{"terms": map[string]any{"field": "container_id"}}},
	})
	if err != nil {
		return nil, err
	}
	var instanceKeys []string
	for _, bucket := range list(get(first, "aggregations", "instances", "buckets")) {
		instanceKeys = append(instanceKeys, fmt.Sprint(get(bucket, "key")))
	}
	if len(instanceKeys) == 0 {
		return result, nil
	}
	sort.Strings(instanceKeys)

	sumType := "avg_bucket"
	if spec.sum {
		sumType = "sum_bucket"
	}
	sample := "avg"
	if req.MetricType == "requests" {
		sample = "max"
	}
	histogram := map[string]any{"field": "timestamp", "fixed_interval": fmt.Sprintf("%ds", interval)}
	if req.MetricType == "requests" {
		histogram["min_doc_count"] = 1
	} else {
		histogram["extended_bounds"] = map[string]any{"min": int64(req.FromDate) * 1000, "max": int64(req.ToDate) * 1000}
	}
	must = append(must, terms("container_id", instanceKeys))
	body := map[string]any{
		"size":  0,
		"query": map[string]any{"bool": map[string]any{"must": must}},
		"aggs": map[string]any{"dates": map[string]any{
			"date_histogram": histogram,
			"aggs": map[string]any{
				"instances": map[string]any{
					"terms": map[string]any{"field": "container_id", "size": max(len(instanceKeys), 10)},
					"aggs":  map[string]any{"sample": map[string]any{sample: map[string]any{"field": spec.field}}},
				},
				"total_instances": map[string]any{sumType: map[string]any{"gap_policy": "insert_zeros", "buckets_path": "instances>sample"}},
			},
		}},
	}
	var filterPath []string
	if !req.InstanceCharts {
		filterPath = []string{"aggregations.dates.buckets.total_instances"}
	}
	data, err := s.search(ctx, index, body, filterPath...)
	if err != nil {
		return nil, err
	}
	if data["aggregations"] == nil {
		return result, nil
	}

	var dates []int64
	var total []float64
	instances := map[string][]float64{}
	lastValid := (req.ToDate - 0.9*float64(interval)) * 1000
	for _, point := range list(get(data, "aggregations", "dates", "buckets")) {
		date := numberOr(get(point, "key"), 0)
		if date > lastValid {
			break
		}
		dates = append(dates, int64(date))
		total = append(total, numberOr(get(point, "total_instances", "value"), 0))
		if !req.InstanceCharts {
			continue
		}
		found := map[string]struct{}{}
		for _, instance := range list(get(point, "instances", "buckets")) {
			key := fmt.Sprint(get(instance, "key"))
			instances[key] = append(instances[key], numberOr(get(instance, "sample", "value"), 0))
			found[key] = struct{}{}
		}
		for _, key := range instanceKeys {
			if _, ok := found[key]; !ok {
				instances[key] = append(instances[key], 0)
			}
		}
	}

	koeff := 1.0
	if spec.multiplier != 0 {
		koeff = spec.multiplier
	}
	if dates == nil {
		dates = []int64{}
	}
	result["total"] = map[string]any{"title": spec.title, "dates": dates, "values": roundSeries(total, koeff)}
	series := map[string]any{}
	for key, values := range instances {
		series[key] = map[string]any{"title": key, "dates": dates, "values": roundSeries(values, koeff)}
	}
	result["instances"] = series
	return result, nil
}
