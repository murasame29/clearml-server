package eventmetric

import (
	"context"
	"sort"
	"strconv"
)

type taskMetricKey struct{ Task, Metric string }

type taskEventsResult struct {
	TotalEvents  int64
	NextScrollID string
	Events       []obj
}

// getEventsFromResponse extracts events and handles scroll release when exhausted.
func (s *Service) getEventsFromResponse(ctx context.Context, res obj) (events []obj, total int64, next string) {
	total = totalOf(res)
	events = eventSources(res)
	if events == nil {
		events = []obj{}
	}
	next, _ = res["_scroll_id"].(string)
	if next != "" && len(events) == 0 {
		s.clearScroll(ctx, next)
		next = emptyScroll
	}
	return events, total, next
}

func (s *Service) clearScroll(ctx context.Context, scrollID string) {
	if scrollID == emptyScroll || scrollID == "" {
		return
	}
	if err := s.store.ClearScroll(ctx, scrollID); err != nil {
		s.logger.Warn("failed clearing scroll", "scroll_id", scrollID, "error", err)
	}
}

type taskEventsQuery struct {
	Companies              []string
	Tasks                  []string
	EventType              EventType
	Metrics                MetricVariants
	LastIterCount          *int
	Sort                   []any
	Size                   int
	ScrollID               string
	NoScroll               bool
	LastItersPerTaskMetric bool
}

func (s *Service) getTaskEvents(ctx context.Context, q taskEventsQuery) (taskEventsResult, error) {
	if q.ScrollID == emptyScroll {
		return taskEventsResult{Events: []obj{}}, nil
	}
	var res obj
	if q.ScrollID != "" {
		var err error
		if res, err = s.store.Scroll(ctx, q.ScrollID, scrollKeepAlive); err != nil {
			return taskEventsResult{}, err
		}
	} else {
		companies, err := s.nonEmptyCompanies(ctx, q.Companies, q.EventType)
		if err != nil {
			return taskEventsResult{}, err
		}
		if len(companies) == 0 {
			return taskEventsResult{Events: []obj{}}, nil
		}
		must := []any{}
		if len(q.Metrics) > 0 {
			must = append(must, metricVariantsCondition(q.Metrics))
		}
		if q.LastIterCount == nil {
			must = append(must, obj{"terms": obj{"task": q.Tasks}})
		} else {
			should, err := s.lastItersCondition(ctx, companies, q)
			if err != nil {
				return taskEventsResult{}, err
			}
			if len(should) == 0 {
				return taskEventsResult{Events: []obj{}}, nil
			}
			must = append(must, obj{"bool": obj{"should": should}})
		}
		sortSpec := q.Sort
		if sortSpec == nil {
			sortSpec = []any{obj{"timestamp": obj{"order": "asc"}}}
		}
		body := obj{
			"sort":  sortSpec,
			"size":  minInt(q.Size, 10000),
			"query": obj{"bool": obj{"must": must}},
		}
		opts := SearchOptions{IgnoreMissing: true}
		if !q.NoScroll {
			opts.Scroll = scrollKeepAlive
		}
		if res, err = s.search(ctx, companies, q.EventType, body, opts); err != nil {
			return taskEventsResult{}, err
		}
	}
	events, total, next := s.getEventsFromResponse(ctx, res)
	if q.EventType == EventTypePlot || q.EventType == EventTypeAll {
		uncompressPlots(events)
	}
	return taskEventsResult{Events: events, TotalEvents: total, NextScrollID: next}, nil
}

func (s *Service) lastItersCondition(ctx context.Context, companies []string, q taskEventsQuery) ([]any, error) {
	should := []any{}
	if q.LastItersPerTaskMetric {
		perMetric, err := s.lastItersPerMetric(ctx, companies, q.EventType, q.Tasks, *q.LastIterCount, q.Metrics)
		if err != nil {
			return nil, err
		}
		keys := make([]taskMetricKey, 0, len(perMetric))
		for k := range perMetric {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			if keys[i].Task != keys[j].Task {
				return keys[i].Task < keys[j].Task
			}
			return keys[i].Metric < keys[j].Metric
		})
		for _, key := range keys {
			iters := perMetric[key]
			if len(iters) == 0 {
				continue
			}
			should = append(should, obj{"bool": obj{"must": []any{
				obj{"term": obj{"task": key.Task}},
				obj{"term": obj{"metric": key.Metric}},
				obj{"terms": obj{"iter": iters}},
			}}})
		}
		return should, nil
	}
	perTask, err := s.lastIters(ctx, companies, q.EventType, q.Tasks, *q.LastIterCount, q.Metrics)
	if err != nil {
		return nil, err
	}
	for _, task := range sortedKeys(perTask) {
		if len(perTask[task]) == 0 {
			continue
		}
		should = append(should, obj{"bool": obj{"must": []any{
			obj{"term": obj{"task": task}},
			obj{"terms": obj{"iter": perTask[task]}},
		}}})
	}
	return should, nil
}

// lastItersPerMetric returns the last iterations per task and metric.
func (s *Service) lastItersPerMetric(ctx context.Context, companies []string, eventType EventType, tasks []string, iters int, metrics MetricVariants) (map[taskMetricKey][]any, error) {
	companies, err := s.nonEmptyCompanies(ctx, companies, eventType)
	if err != nil || len(companies) == 0 {
		return map[taskMetricKey][]any{}, err
	}
	must := []any{obj{"terms": obj{"task": tasks}}}
	if len(metrics) > 0 {
		must = append(must, metricVariantsCondition(metrics))
	}
	maxTasks := minInt(len(tasks), 1000)
	if maxTasks < 1 || iters < 1 {
		return map[taskMetricKey][]any{}, nil
	}
	maxMetrics := 10000 / (maxTasks * iters)
	body := obj{
		"size": 0,
		"aggs": obj{"tasks": obj{
			"terms": obj{"field": "task", "size": maxTasks},
			"aggs": obj{"metrics": obj{
				"terms": obj{"field": "metric", "size": maxMetrics},
				"aggs":  obj{"iters": obj{"terms": termsAgg("iter", iters, obj{"_key": "desc"})}},
			}},
		}},
		"query": obj{"bool": obj{"must": must}},
	}
	res, err := s.search(ctx, companies, eventType, body, SearchOptions{})
	if err != nil {
		return nil, err
	}
	out := map[taskMetricKey][]any{}
	for _, tb := range bucketsOf(nget(res, "aggregations", "tasks")) {
		for _, mb := range bucketsOf(tb["metrics"]) {
			key := taskMetricKey{Task: asString(tb["key"]), Metric: asString(mb["key"])}
			for _, ib := range bucketsOf(mb["iters"]) {
				out[key] = append(out[key], ib["key"])
			}
		}
	}
	return out, nil
}

func (s *Service) lastIters(ctx context.Context, companies []string, eventType EventType, tasks []string, iters int, metrics MetricVariants) (map[string][]any, error) {
	companies, err := s.nonEmptyCompanies(ctx, companies, eventType)
	if err != nil || len(companies) == 0 {
		return map[string][]any{}, err
	}
	must := []any{obj{"terms": obj{"task": tasks}}}
	if len(metrics) > 0 {
		must = append(must, metricVariantsCondition(metrics))
	}
	body := obj{
		"size": 0,
		"aggs": obj{"tasks": obj{
			"terms": obj{"field": "task", "size": minInt(len(tasks), 1000)},
			"aggs":  obj{"iters": obj{"terms": termsAgg("iter", iters, obj{"_key": "desc"})}},
		}},
		"query": obj{"bool": obj{"must": must}},
	}
	res, err := s.search(ctx, companies, eventType, body, SearchOptions{})
	if err != nil {
		return nil, err
	}
	out := map[string][]any{}
	for _, tb := range bucketsOf(nget(res, "aggregations", "tasks")) {
		task := asString(tb["key"])
		out[task] = []any{}
		for _, ib := range bucketsOf(tb["iters"]) {
			out[task] = append(out[task], ib["key"])
		}
	}
	return out, nil
}

func (s *Service) getTaskPlots(ctx context.Context, company, task string, lastIterations int, metrics MetricVariants) (taskEventsResult, error) {
	empty, err := s.isEmpty(ctx, []string{company}, EventTypePlot)
	if err != nil || empty {
		return taskEventsResult{Events: []obj{}}, err
	}
	validPlot := obj{"bool": obj{"should": []any{
		obj{"term": obj{"valid_plot": true}},
		obj{"bool": obj{"must_not": obj{"exists": obj{"field": "valid_plot"}}}},
	}}}
	must := []any{validPlot, obj{"term": obj{"task": task}}}
	if len(metrics) > 0 {
		must = append(must, metricVariantsCondition(metrics))
	}
	query := obj{"bool": obj{"must": must}}
	maxMetrics, maxVariants, err := s.metricVariantCounts(ctx, []string{company}, EventTypePlot, query)
	if err != nil {
		return taskEventsResult{}, err
	}
	if lastIterations < 1 {
		lastIterations = 1
	}
	maxVariants /= lastIterations
	body := obj{
		"sort":  []any{obj{"iter": obj{"order": "desc"}}},
		"size":  0,
		"query": query,
		"aggs": obj{"metrics": obj{
			"terms": termsAgg("metric", maxMetrics, keyAsc()),
			"aggs": obj{"variants": obj{
				"terms": termsAgg("variant", maxVariants, keyAsc()),
				"aggs": obj{"events": obj{"top_hits": obj{
					"sort": obj{"iter": obj{"order": "desc"}},
					"size": lastIterations,
				}}},
			}},
		}},
	}
	res, err := s.search(ctx, []string{company}, EventTypePlot, body, SearchOptions{IgnoreMissing: true})
	if err != nil {
		return taskEventsResult{}, err
	}
	events := []obj{}
	for _, mb := range bucketsOf(nget(res, "aggregations", "metrics")) {
		for _, vb := range bucketsOf(mb["variants"]) {
			events = append(events, sourcesOf(nget(vb, "events", "hits", "hits"))...)
		}
	}
	uncompressPlots(events)
	return taskEventsResult{Events: events, TotalEvents: int64(len(events))}, nil
}

func (s *Service) getMetricsAndVariants(ctx context.Context, company, task string, eventType EventType) (obj, error) {
	empty, err := s.isEmpty(ctx, []string{company}, eventType)
	if err != nil || empty {
		return obj{}, err
	}
	query := obj{"bool": obj{"must": []any{obj{"term": obj{"task": task}}}}}
	maxMetrics, maxVariants, err := s.metricVariantCounts(ctx, []string{company}, eventType, query)
	if err != nil {
		return nil, err
	}
	body := obj{
		"size": 0,
		"aggs": obj{"metrics": obj{
			"terms": termsAgg("metric", maxMetrics, keyAsc()),
			"aggs":  obj{"variants": obj{"terms": termsAgg("variant", maxVariants, keyAsc())}},
		}},
		"query": query,
	}
	res, err := s.search(ctx, []string{company}, eventType, body, SearchOptions{})
	if err != nil {
		return nil, err
	}
	metrics := obj{}
	for _, mb := range bucketsOf(nget(res, "aggregations", "metrics")) {
		variants := []any{}
		for _, vb := range bucketsOf(mb["variants"]) {
			variants = append(variants, vb["key"])
		}
		metrics[asString(mb["key"])] = variants
	}
	return metrics, nil
}

func (s *Service) getTaskLatestScalarValues(ctx context.Context, company, task string) ([]any, float64, error) {
	empty, err := s.isEmpty(ctx, []string{company}, EventTypeScalar)
	if err != nil || empty {
		return []any{}, 0, err
	}
	query := obj{"bool": obj{"must": []any{
		obj{"query_string": obj{"query": "value:>0"}},
		obj{"term": obj{"task": task}},
	}}}
	maxMetrics, maxVariants, err := s.metricVariantCounts(ctx, []string{company}, EventTypeScalar, query)
	if err != nil {
		return nil, 0, err
	}
	maxVariants /= 2
	topValue := func(size int) obj {
		return obj{"top_hits": obj{
			"docvalue_fields": []any{"value"},
			"_source":         "value",
			"size":            size,
			"sort":            []any{obj{"iter": obj{"order": "desc"}}},
		}}
	}
	body := obj{
		"size":  0,
		"query": query,
		"aggs": obj{"metrics": obj{
			"terms": termsAgg("metric", maxMetrics, keyAsc()),
			"aggs": obj{"variants": obj{
				"terms": termsAgg("variant", maxVariants, keyAsc()),
				"aggs": obj{
					"last_value":     topValue(1),
					"last_timestamp": obj{"max": obj{"field": "@timestamp"}},
					"last_10_value":  topValue(10),
				},
			}},
		}},
		"_source": obj{"excludes": []any{}},
	}
	res, err := s.search(ctx, []string{company}, EventTypeScalar, body, SearchOptions{})
	if err != nil {
		return nil, 0, err
	}
	metrics := []any{}
	var maxTimestamp float64
	firstValue := func(bucket obj, agg string) any {
		hits := asSlice(nget(bucket, agg, "hits", "hits"))
		if len(hits) == 0 {
			return nil
		}
		values := asSlice(nget(hits[0], "fields", "value"))
		if len(values) == 0 {
			return nil
		}
		return values[0]
	}
	for _, mb := range bucketsOf(nget(res, "aggregations", "metrics")) {
		variants := []any{}
		for _, vb := range bucketsOf(mb["variants"]) {
			if ts, ok := asFloat(nget(vb, "last_timestamp", "value")); ok && ts > maxTimestamp {
				maxTimestamp = ts
			}
			variants = append(variants, obj{
				"name":          vb["key"],
				"last_value":    firstValue(vb, "last_value"),
				"last_10_value": firstValue(vb, "last_10_value"),
			})
		}
		metrics = append(metrics, obj{"name": mb["key"], "variants": variants})
	}
	return metrics, maxTimestamp, nil
}

func (s *Service) getVectorMetricsPerIter(ctx context.Context, company, task, metric, variant string) ([]any, []any, error) {
	empty, err := s.isEmpty(ctx, []string{company}, EventTypeVector)
	if err != nil || empty {
		return []any{}, []any{}, err
	}
	body := obj{
		"size": 10000,
		"query": obj{"bool": obj{"must": []any{
			obj{"term": obj{"task": task}},
			obj{"term": obj{"metric": metric}},
			obj{"term": obj{"variant": variant}},
		}}},
		"_source": []any{"iter", "value"},
		"sort":    []any{"iter"},
	}
	res, err := s.search(ctx, []string{company}, EventTypeVector, body, SearchOptions{})
	if err != nil {
		return nil, nil, err
	}
	iterations := []any{}
	vectors := []any{}
	for _, src := range eventSources(res) {
		vectors = append(vectors, src["value"])
		iterations = append(iterations, src["iter"])
	}
	return iterations, vectors, nil
}

// taskLastIter returns the latest iteration of the task events of any type (0 if none).
func (s *Service) taskLastIter(ctx context.Context, company, task string) (int64, error) {
	iters, err := s.lastIters(ctx, []string{company}, EventTypeAll, []string{task}, 1, nil)
	if err != nil {
		return 0, err
	}
	if values := iters[task]; len(values) > 0 {
		return intOr(values[0], 0), nil
	}
	return 0, nil
}

// getIterEvents is the EventsIterator.get_task_events port.
func (s *Service) getIterEvents(ctx context.Context, eventType EventType, company, task string, batchSize int, navigateEarlier bool, fromKey any, metrics MetricVariants, key scalarKey) ([]obj, int64, error) {
	empty, err := s.isEmpty(ctx, []string{company}, eventType)
	if err != nil || empty {
		return []obj{}, 0, err
	}
	query, must := iterInitialQuery([]string{task}, metrics)
	order := "asc"
	if navigateEarlier {
		order = "desc"
	}
	body := obj{"size": batchSize, "query": query, "sort": obj{key.field: order}}
	if fromKey != nil && !isZeroKey(fromKey) {
		body["search_after"] = []any{fromKey}
	}
	res, err := s.search(ctx, []string{company}, eventType, body, SearchOptions{})
	if err != nil {
		return nil, 0, err
	}
	hits := hitsOf(res)
	total := totalOf(res)
	if len(hits) == 0 {
		return []obj{}, total, nil
	}
	events := eventSources(res)
	last := events[len(events)-1][key.field]
	leftoverBody := obj{
		"size":  10000,
		"query": obj{"bool": obj{"must": append(append([]any{}, must...), obj{"term": obj{key.field: last}})}},
	}
	leftover, err := s.search(ctx, []string{company}, eventType, leftoverBody, SearchOptions{})
	if err != nil {
		return nil, 0, err
	}
	lastHits := hitsOf(leftover)
	if len(lastHits) < 2 {
		return events, total, nil
	}
	present := map[string]bool{}
	for _, hit := range hits {
		present[asString(nget(hit, "_id"))] = true
	}
	for _, hit := range lastHits {
		if present[asString(nget(hit, "_id"))] {
			continue
		}
		if src := asMap(nget(hit, "_source")); src != nil {
			events = append(events, src)
		}
	}
	return events, total, nil
}

// isZeroKey mirrors the Python truthiness check on the search_after value.
func isZeroKey(v any) bool {
	switch n := v.(type) {
	case int64:
		return n == 0
	case int:
		return n == 0
	case string:
		return n == ""
	}
	return false
}

func iterInitialQuery(tasks []string, metrics MetricVariants) (obj, []any) {
	if len(metrics) == 0 {
		query := obj{"terms": obj{"task": tasks}}
		return query, []any{query}
	}
	must := []any{obj{"terms": obj{"task": tasks}}, metricVariantsCondition(metrics)}
	return obj{"bool": obj{"must": must}}, must
}

func (s *Service) countTaskEvents(ctx context.Context, eventType EventType, company string, tasks []string, metrics MetricVariants) (int64, error) {
	empty, err := s.isEmpty(ctx, []string{company}, eventType)
	if err != nil || empty {
		return 0, err
	}
	query, _ := iterInitialQuery(tasks, metrics)
	return s.store.Count(ctx, eventIndexName([]string{company}, eventType), obj{"query": query})
}

func keyString(v any) string {
	if i, ok := asInt(v); ok {
		return strconv.FormatInt(i, 10)
	}
	return asString(v)
}
