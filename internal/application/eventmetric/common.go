package eventmetric

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
)

func eventIndexName(companies []string, eventType EventType) string {
	et := strings.ReplaceAll(strings.ToLower(string(eventType)), " ", "_")
	names := make([]string, 0, len(companies))
	for _, c := range companies {
		names = append(names, fmt.Sprintf("events-%s-%s", et, strings.ToLower(c)))
	}
	return strings.Join(names, ",")
}

func (s *Service) isEmpty(ctx context.Context, companies []string, eventType EventType) (bool, error) {
	exists, err := s.store.IndexExists(ctx, eventIndexName(companies, eventType))
	return !exists, err
}

func (s *Service) search(ctx context.Context, companies []string, eventType EventType, body obj, opts SearchOptions) (obj, error) {
	return s.store.Search(ctx, eventIndexName(companies, eventType), body, opts)
}

// nonEmptyCompanies returns the distinct companies that have an index for the event type.
func (s *Service) nonEmptyCompanies(ctx context.Context, companies []string, eventType EventType) ([]string, error) {
	unique := uniqueStrings(companies)
	sort.Strings(unique)
	out := make([]string, 0, len(unique))
	for _, company := range unique {
		empty, err := s.isEmpty(ctx, []string{company}, eventType)
		if err != nil {
			return nil, err
		}
		if !empty {
			out = append(out, company)
		}
	}
	return out, nil
}

func metricVariantsCondition(mv MetricVariants) obj {
	conditions := make([]any, 0, len(mv))
	for _, item := range mv {
		if len(item.Variants) > 0 {
			conditions = append(conditions, obj{"bool": obj{"must": []any{
				obj{"term": obj{"metric": item.Metric}},
				obj{"terms": obj{"variant": item.Variants}},
			}}})
			continue
		}
		conditions = append(conditions, obj{"term": obj{"metric": item.Metric}})
	}
	return obj{"bool": obj{"should": conditions}}
}

func termsAgg(field string, size int, order obj) obj {
	return obj{"field": field, "size": size, "order": order}
}

func keyAsc() obj { return obj{"_key": "asc"} }

// metricVariantCounts returns max metric and variant counts for aggregations.
func (s *Service) metricVariantCounts(ctx context.Context, companies []string, eventType EventType, query obj) (int, int, error) {
	if !s.settings.DynamicMetricsCount {
		return s.settings.MaxMetricsCount, s.settings.MaxVariantsCount, nil
	}
	body := obj{
		"size":             0,
		"track_total_hits": false,
		"query":            query,
		"aggs":             obj{"metrics_count": obj{"cardinality": obj{"field": "metric"}}},
	}
	res, err := s.search(ctx, companies, eventType, body, SearchOptions{})
	if err != nil {
		return 0, 0, err
	}
	count := intOr(nget(res, "aggregations", "metrics_count", "value"), int64(s.settings.MaxMetricsCount))
	if count <= 0 {
		return s.settings.MaxMetricsCount, s.settings.MaxVariantsCount, nil
	}
	return int(count), s.settings.maxESBuckets() / int(count), nil
}

// maxPlotBytes bounds the inflated size of one stored plot.
const maxPlotBytes = 64 << 20

// uncompressPlot expands plot_data into plot_str and removes the compressed field.
func uncompressPlot(event obj) {
	data, had := event["plot_data"]
	if !had {
		return
	}
	delete(event, "plot_data")
	encoded, ok := data.(string)
	if !ok || encoded == "" || event["plot_str"] != nil {
		return
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return
	}
	reader, err := zlib.NewReader(bytes.NewReader(raw))
	if err != nil {
		return
	}
	defer reader.Close()
	plain, err := io.ReadAll(io.LimitReader(reader, maxPlotBytes+1))
	if err != nil || len(plain) > maxPlotBytes {
		return
	}
	event["plot_str"] = string(plain)
}

func uncompressPlots(events []obj) {
	for _, event := range events {
		uncompressPlot(event)
	}
}

// parallelMap runs fn for each index with at most workers goroutines and keeps result order.
func parallelMap[T any](workers, count int, fn func(i int) (T, error)) ([]T, error) {
	results := make([]T, count)
	errs := make([]error, count)
	if workers < 1 {
		workers = 1
	}
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for i := range count {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			results[i], errs[i] = fn(i)
		}(i)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return results, nil
}

type scalarKeyName string

const (
	scalarKeyIter      scalarKeyName = "iter"
	scalarKeyTimestamp scalarKeyName = "timestamp"
	scalarKeyISOTime   scalarKeyName = "iso_time"
)

func validScalarKey(s string) bool {
	switch scalarKeyName(s) {
	case scalarKeyIter, scalarKeyTimestamp, scalarKeyISOTime:
		return true
	}
	return false
}

// scalarKey describes an X axis type used in scalar aggregations.
type scalarKey struct {
	enum scalarKeyName
	name string
	// field is the event field to aggregate by.
	field string
}

func resolveScalarKey(key scalarKeyName) scalarKey {
	switch key {
	case scalarKeyTimestamp:
		return scalarKey{enum: key, name: "timestamp", field: "timestamp"}
	case scalarKeyISOTime:
		return scalarKey{enum: key, name: "iso_time", field: "timestamp"}
	}
	return scalarKey{enum: scalarKeyIter, name: "iters", field: "iter"}
}

func (k scalarKey) aggregation(interval int64) obj {
	switch k.enum {
	case scalarKeyTimestamp:
		return obj{k.name: obj{"date_histogram": obj{
			"field": "timestamp", "fixed_interval": fmt.Sprintf("%dms", interval), "min_doc_count": 1,
		}}}
	case scalarKeyISOTime:
		return obj{k.name: obj{"date_histogram": obj{
			"field": "timestamp", "fixed_interval": fmt.Sprintf("%dms", interval), "min_doc_count": 1,
			"format": "strict_date_time",
		}}}
	}
	return obj{k.name: obj{"histogram": obj{"field": "iter", "interval": interval, "min_doc_count": 1}}}
}

// iterationsData converts the histogram buckets of a variant into x and y arrays.
func (k scalarKey) iterationsData(buckets []HistogramBucket) obj {
	ys := make([]any, len(buckets))
	if k.enum == scalarKeyISOTime {
		xs := make([]any, len(buckets))
		for i, bucket := range buckets {
			xs[i] = bucket.KeyAsString
			ys[i] = bucket.Avg
		}
		return obj{"x": xs, "y": ys}
	}
	xs := make([]int64, len(buckets))
	for i, bucket := range buckets {
		xs[i] = intOr(bucket.Key, 0)
		ys[i] = bucket.Avg
	}
	return obj{"x": xs, "y": ys}
}

// castValue converts a scroll key value back to the key type.
func (k scalarKey) castValue(v any) any {
	if k.enum == scalarKeyISOTime {
		return v
	}
	if i, ok := asInt(v); ok {
		return i
	}
	return v
}
