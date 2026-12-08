package eventmetric

import (
	"context"
	"maps"
	"math"
	"sort"
)

const (
	maxAggsElementsCount = 50
	maxSampleBuckets     = 6000
)

type metricInterval struct {
	Metric   string
	Variant  string
	Interval int64
	Size     int64
}

type intervalGroup struct {
	Interval int64
	Metrics  []MetricKey
}

// scalarAveragePerIter returns {metric: {variant: {name, x, y, x_axis_label?}}} for the task.
func (s *Service) scalarAveragePerIter(ctx context.Context, company, task string, samples int, key scalarKeyName, metrics MetricVariants, modelEvents bool) (obj, error) {
	empty, err := s.isEmpty(ctx, []string{company}, EventTypeScalar)
	if err != nil || empty {
		return obj{}, err
	}
	return s.scalarAverageCore(ctx, company, task, samples, resolveScalarKey(key), metrics, modelEvents, true)
}

func (s *Service) scalarAverageCore(ctx context.Context, company, task string, samples int, key scalarKey, metrics MetricVariants, modelEvents, parallel bool) (obj, error) {
	intervals, err := s.taskMetricIntervals(ctx, company, EventTypeScalar, task, samples, key.field, metrics)
	if err != nil {
		return nil, err
	}
	if len(intervals) == 0 {
		return obj{}, nil
	}
	groups := groupMetricIntervals(intervals)
	workers := 1
	if parallel {
		workers = s.settings.MaxWorkers
	}
	results, err := parallelMap(workers, len(groups), func(i int) ([]metricData, error) {
		return s.scalarAverage(ctx, groups[i], task, company, key)
	})
	if err != nil {
		return nil, err
	}
	labels, err := s.entities.XAxisLabels(ctx, task, modelEvents)
	if err != nil {
		return nil, err
	}
	ret := obj{}
	for _, group := range results {
		for _, md := range group {
			variants := asMap(ret[md.Metric])
			if variants == nil {
				variants = obj{}
				ret[md.Metric] = variants
			}
			for variant, data := range md.Variants {
				if label, ok := labels[MetricKey{Metric: md.Metric, Variant: variant}]; ok {
					data["x_axis_label"] = label
				}
				variants[variant] = data
			}
		}
	}
	return ret, nil
}

type metricData struct {
	Metric   string
	Variants map[string]obj
}

// compareScalarAveragePerIter returns {metric: {variant: {task: data}}} over several tasks.
func (s *Service) compareScalarAveragePerIter(ctx context.Context, companies map[string][]Entity, samples int, key scalarKeyName, metrics MetricVariants, modelEvents bool) (obj, error) {
	filtered := map[string][]Entity{}
	for company, tasks := range companies {
		empty, err := s.isEmpty(ctx, []string{company}, EventTypeScalar)
		if err != nil {
			return nil, err
		}
		if !empty {
			filtered[company] = tasks
		}
	}
	if len(filtered) == 0 {
		return obj{}, nil
	}
	var tasks []Entity
	for _, company := range sortedKeys(filtered) {
		tasks = append(tasks, filtered[company]...)
	}
	scalar := resolveScalarKey(key)
	results, err := parallelMap(s.settings.MaxWorkers, len(tasks), func(i int) (obj, error) {
		return s.scalarAverageCore(ctx, tasks[i].Company, tasks[i].ID, samples, scalar, metrics, modelEvents, false)
	})
	if err != nil {
		return nil, err
	}
	res := obj{}
	for i, task := range tasks {
		for metric, metricVariants := range results[i] {
			for variant, data := range asMap(metricVariants) {
				variantData := asMap(data)
				variantData["name"] = task.Name
				byVariant := asMap(res[metric])
				if byVariant == nil {
					byVariant = obj{}
					res[metric] = byVariant
				}
				byTask := asMap(byVariant[variant])
				if byTask == nil {
					byTask = obj{}
					byVariant[variant] = byTask
				}
				byTask[task.ID] = variantData
			}
		}
	}
	return res, nil
}

type singleValueResult struct {
	Task   string
	Values []obj
}

// taskSingleValueMetrics returns the events reported for the single scalar iteration, grouped by task.
func (s *Service) taskSingleValueMetrics(ctx context.Context, companies map[string][]Entity, metrics MetricVariants) ([]singleValueResult, error) {
	var names []string
	for _, company := range sortedKeys(companies) {
		empty, err := s.isEmpty(ctx, []string{company}, EventTypeScalar)
		if err != nil {
			return nil, err
		}
		if !empty {
			names = append(names, company)
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	perCompany, err := parallelMap(s.settings.MaxWorkers, len(names), func(i int) ([]obj, error) {
		ids := make([]string, 0, len(companies[names[i]]))
		for _, t := range companies[names[i]] {
			ids = append(ids, t.ID)
		}
		must := []any{
			obj{"terms": obj{"task": ids}},
			obj{"term": obj{"iter": SingleScalarIteration}},
		}
		if len(metrics) > 0 {
			must = append(must, metricVariantsCondition(metrics))
		}
		res, err := s.search(ctx, []string{names[i]}, EventTypeScalar, obj{
			"size":  10000,
			"query": obj{"bool": obj{"must": must}},
		}, SearchOptions{})
		if err != nil {
			return nil, err
		}
		if totalOf(res) == 0 {
			return nil, nil
		}
		return eventSources(res), nil
	})
	if err != nil {
		return nil, err
	}
	var out []singleValueResult
	index := map[string]int{}
	for _, events := range perCompany {
		for _, event := range events {
			task := asString(event["task"])
			i, ok := index[task]
			if !ok {
				i = len(out)
				index[task] = i
				out = append(out, singleValueResult{Task: task})
			}
			out[i].Values = append(out[i].Values, obj{
				"metric":    event["metric"],
				"variant":   event["variant"],
				"value":     event["value"],
				"timestamp": event["timestamp"],
			})
		}
	}
	return out, nil
}

// groupMetricIntervals groups metrics with similar intervals so that aggregation limits are kept.
func groupMetricIntervals(intervals []metricInterval) []intervalGroup {
	sorted := append([]metricInterval(nil), intervals...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Interval < sorted[j].Interval })
	var groups []intervalGroup
	var current []MetricKey
	var upperBound, maxInterval, samples int64
	for _, mi := range sorted {
		if mi.Interval > upperBound || samples+mi.Size > maxSampleBuckets || len(current) >= maxAggsElementsCount {
			if len(current) > 0 {
				groups = append(groups, intervalGroup{Interval: maxInterval, Metrics: current})
				current = nil
			}
			maxInterval = mi.Interval
			upperBound = mi.Interval + int64(float64(mi.Interval)*0.1)
			samples = 0
		}
		current = append(current, MetricKey{Metric: mi.Metric, Variant: mi.Variant})
		samples += mi.Size
		if mi.Interval > maxInterval {
			maxInterval = mi.Interval
		}
	}
	if len(current) > 0 {
		groups = append(groups, intervalGroup{Interval: maxInterval, Metrics: current})
	}
	return groups
}

func taskConditions(task string) []any {
	return []any{
		obj{"term": obj{"task": task}},
		obj{"range": obj{"iter": obj{"gt": SingleScalarIteration}}},
	}
}

func (s *Service) taskMetricIntervals(ctx context.Context, company string, eventType EventType, task string, samples int, field string, metrics MetricVariants) ([]metricInterval, error) {
	must := taskConditions(task)
	if len(metrics) > 0 {
		must = append(must, metricVariantsCondition(metrics))
	}
	query := obj{"bool": obj{"must": must}}
	maxMetrics, maxVariants, err := s.metricVariantCounts(ctx, []string{company}, eventType, query)
	if err != nil {
		return nil, err
	}
	maxVariants /= 2
	body := obj{
		"size":             0,
		"track_total_hits": false,
		"query":            query,
		"aggs": obj{"metrics": obj{
			"terms": termsAgg("metric", maxMetrics, keyAsc()),
			"aggs": obj{"variants": obj{
				"terms": termsAgg("variant", maxVariants, keyAsc()),
				"aggs": obj{
					"count":     obj{"value_count": obj{"field": field}},
					"min_index": obj{"min": obj{"field": field}},
					"max_index": obj{"max": obj{"field": field}},
				},
			}},
		}},
	}
	res, err := s.search(ctx, []string{company}, eventType, body, SearchOptions{})
	if err != nil {
		return nil, err
	}
	var out []metricInterval
	for _, mb := range bucketsOf(nget(res, "aggregations", "metrics")) {
		for _, vb := range bucketsOf(mb["variants"]) {
			out = append(out, buildMetricInterval(asString(mb["key"]), asString(vb["key"]), vb, int64(samples)))
		}
	}
	return out, nil
}

func buildMetricInterval(metric, variant string, data obj, samples int64) metricInterval {
	count := intOr(nget(data, "count", "value"), 0)
	if count < samples {
		return metricInterval{metric, variant, 1, count}
	}
	minIndex, _ := asFloat(nget(data, "min_index", "value"))
	maxIndex, ok := asFloat(nget(data, "max_index", "value"))
	if !ok {
		maxIndex = minIndex
	}
	indexRange := maxIndex - minIndex + 1
	interval := int64(math.Max(1, math.Ceil(indexRange/float64(samples))))
	maxSamples := int64(math.Ceil(indexRange / float64(interval)))
	return metricInterval{metric, variant, interval, maxSamples}
}

func (s *Service) scalarAverage(ctx context.Context, group intervalGroup, task, company string, key scalarKey) ([]metricData, error) {
	aggregation := key.aggregation(group.Interval)
	for name, agg := range aggregation {
		withAvg := obj{}
		maps.Copy(withAvg, asMap(agg))
		withAvg["aggs"] = obj{"avg_val": obj{"avg": obj{"field": "value"}}}
		aggregation[name] = withAvg
	}
	must := taskConditions(task)
	if len(group.Metrics) > 0 {
		should := make([]any, 0, len(group.Metrics))
		for _, m := range group.Metrics {
			should = append(should, obj{"bool": obj{"must": []any{
				obj{"term": obj{"metric": m.Metric}},
				obj{"term": obj{"variant": m.Variant}},
			}}})
		}
		must = append(must, obj{"bool": obj{"should": should}})
	}
	query := obj{"bool": obj{"must": must}}
	maxMetrics, maxVariants, err := s.metricVariantCounts(ctx, []string{company}, EventTypeScalar, query)
	if err != nil {
		return nil, err
	}
	maxVariants /= 2
	body := obj{
		"size":  0,
		"query": query,
		"aggs": obj{"metrics": obj{
			"terms": termsAgg("metric", maxMetrics, keyAsc()),
			"aggs": obj{"variants": obj{
				"terms": termsAgg("variant", maxVariants, keyAsc()),
				"aggs":  aggregation,
			}},
		}},
	}
	res, err := s.store.SearchHistogram(ctx, eventIndexName([]string{company}, EventTypeScalar), body, key.name)
	if err != nil {
		return nil, err
	}
	out := make([]metricData, 0, len(res))
	for _, mb := range res {
		md := metricData{Metric: asString(mb.Key), Variants: make(map[string]obj, len(mb.Variants))}
		for _, vb := range mb.Variants {
			data := key.iterationsData(vb.Buckets)
			data["name"] = vb.Key
			md.Variants[asString(vb.Key)] = data
		}
		out = append(out, md)
	}
	return out, nil
}

// multiTaskMetrics returns {metric: variants} for the tasks grouped by company.
func (s *Service) multiTaskMetrics(ctx context.Context, companies map[string][]Entity, eventType EventType) (map[string][]string, error) {
	names := sortedKeys(companies)
	perCompany, err := parallelMap(s.settings.MaxWorkers, len(names), func(i int) (map[string][]string, error) {
		ids := make([]string, 0, len(companies[names[i]]))
		for _, t := range companies[names[i]] {
			ids = append(ids, t.ID)
		}
		return s.companyMultiTaskMetrics(ctx, names[i], ids, eventType)
	})
	if err != nil {
		return nil, err
	}
	merged := map[string]map[string]struct{}{}
	for _, res := range perCompany {
		for metric, variants := range res {
			set := merged[metric]
			if set == nil {
				set = map[string]struct{}{}
				merged[metric] = set
			}
			for _, v := range variants {
				set[v] = struct{}{}
			}
		}
	}
	out := make(map[string][]string, len(merged))
	for metric, set := range merged {
		out[metric] = sortedKeys(set)
	}
	return out, nil
}

func (s *Service) companyMultiTaskMetrics(ctx context.Context, company string, tasks []string, eventType EventType) (map[string][]string, error) {
	empty, err := s.isEmpty(ctx, []string{company}, eventType)
	if err != nil || empty {
		return map[string][]string{}, err
	}
	query := obj{"terms": obj{"task": tasks}}
	maxMetrics, maxVariants, err := s.metricVariantCounts(ctx, []string{company}, eventType, query)
	if err != nil {
		return nil, err
	}
	body := obj{
		"size":  0,
		"query": query,
		"aggs": obj{"metrics": obj{
			"terms": termsAgg("metric", maxMetrics, keyAsc()),
			"aggs":  obj{"variants": obj{"terms": termsAgg("variant", maxVariants, keyAsc())}},
		}},
	}
	res, err := s.search(ctx, []string{company}, eventType, body, SearchOptions{})
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, mb := range bucketsOf(nget(res, "aggregations", "metrics")) {
		variants := []string{}
		for _, vb := range bucketsOf(mb["variants"]) {
			variants = append(variants, asString(vb["key"]))
		}
		out[asString(mb["key"])] = variants
	}
	return out, nil
}

type taskMetricsResult struct {
	Task    string
	Metrics []string
}

// taskMetrics returns the reported metric names per requested task.
func (s *Service) taskMetrics(ctx context.Context, company string, tasks []string, eventType EventType) ([]taskMetricsResult, error) {
	empty, err := s.isEmpty(ctx, []string{company}, eventType)
	if err != nil || empty {
		return nil, err
	}
	res, err := parallelMap(s.settings.MaxWorkers, len(tasks), func(i int) ([]string, error) {
		body := obj{
			"size":  0,
			"query": obj{"bool": obj{"must": taskConditions(tasks[i])}},
			"aggs": obj{"metrics": obj{
				"terms": termsAgg("metric", s.settings.maxESBuckets(), keyAsc()),
			}},
		}
		out, err := s.search(ctx, []string{company}, eventType, body, SearchOptions{})
		if err != nil {
			return nil, err
		}
		metrics := []string{}
		for _, b := range bucketsOf(nget(out, "aggregations", "metrics")) {
			metrics = append(metrics, asString(b["key"]))
		}
		return metrics, nil
	})
	if err != nil {
		return nil, err
	}
	out := make([]taskMetricsResult, len(tasks))
	for i, task := range tasks {
		out[i] = taskMetricsResult{Task: task, Metrics: res[i]}
	}
	return out, nil
}
