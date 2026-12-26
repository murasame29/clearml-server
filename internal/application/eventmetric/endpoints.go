package eventmetric

import (
	"context"
	"maps"
	"math"
	"sort"
)

func (s *Service) metricsAndVariants(eventType EventType) endpointFunc {
	return func(ctx context.Context, company string, r *reader) (any, error) {
		task := r.str("task", true)
		modelEvents := r.boolean("model_events", false)
		if r.err != nil {
			return nil, r.err
		}
		entity, err := s.singleEntity(ctx, company, task, modelEvents)
		if err != nil {
			return nil, err
		}
		metrics, err := s.getMetricsAndVariants(ctx, entity.IndexCompany(), task, eventType)
		if err != nil {
			return nil, err
		}
		return obj{"metrics": metrics}, nil
	}
}

func (s *Service) vectorMetricsIterHistogram(ctx context.Context, company string, r *reader) (any, error) {
	task := r.str("task", true)
	metric := r.str("metric", true)
	variant := r.str("variant", true)
	modelEvents := r.boolean("model_events", false)
	if r.err != nil {
		return nil, r.err
	}
	entity, err := s.singleEntity(ctx, company, task, modelEvents)
	if err != nil {
		return nil, err
	}
	iterations, vectors, err := s.getVectorMetricsPerIter(ctx, entity.IndexCompany(), task, metric, variant)
	if err != nil {
		return nil, err
	}
	return obj{"metric": metric, "variant": variant, "vectors": vectors, "iterations": iterations}, nil
}

func makeResponse(total any, returned int, scrollID any, extra obj) obj {
	out := obj{"returned": returned, "total": total, "scroll_id": scrollID}
	maps.Copy(out, extra)
	return out
}

type taskEventsRequest struct {
	Task        string
	BatchSize   int64
	Metrics     MetricVariants
	EventType   EventType
	Order       string
	CountTotal  bool
	ModelEvents bool
}

func (t taskEventsRequest) toStruct() obj {
	return obj{
		"task": t.Task, "batch_size": t.BatchSize, "metrics": metricVariantsToStruct(t.Metrics),
		"event_type": string(t.EventType), "order": t.Order, "count_total": t.CountTotal, "model_events": t.ModelEvents,
	}
}

func taskEventsRequestFromStruct(m obj) taskEventsRequest {
	return taskEventsRequest{
		Task:        asString(m["task"]),
		BatchSize:   intOr(m["batch_size"], 500),
		Metrics:     metricVariantsFromStruct(m["metrics"]),
		EventType:   EventType(asString(m["event_type"])),
		Order:       asString(m["order"]),
		CountTotal:  m["count_total"] == true,
		ModelEvents: m["model_events"] == true,
	}
}

func (s *Service) scrollError(scrollID string) error { return invalidScrollIDError("", scrollID) }

func (s *Service) getTaskEventsEndpoint(ctx context.Context, company string, r *reader) (any, error) {
	req := taskEventsRequest{
		Task:        r.str("task", true),
		BatchSize:   r.integer("batch_size", 500),
		Metrics:     r.metricVariants("metrics"),
		EventType:   r.eventType("event_type", EventTypeAll, false),
		Order:       r.order("order", "asc"),
		CountTotal:  r.boolean("count_total", true),
		ModelEvents: r.boolean("model_events", false),
	}
	scrollID := r.str("scroll_id", false)
	if r.err != nil {
		return nil, r.err
	}
	entity, err := s.singleEntity(ctx, company, req.Task, req.ModelEvents)
	if err != nil {
		return nil, err
	}
	key := resolveScalarKey(scalarKeyIter)
	var fromKey any
	var total *int64
	if scrollID == "" {
		if req.Order != "desc" {
			fromKey = int64(0)
		}
	} else {
		payload, err := decodeScrollID(s.settings.ScrollIDKey, scrollID)
		if err != nil {
			return nil, s.scrollError(scrollID)
		}
		totalValue, hasTotal := asInt(payload["total"])
		if hasTotal {
			total = &totalValue
		}
		if payload["from_key_value"] == nil {
			var t any
			if total != nil {
				t = *total
			}
			return makeResponse(t, 0, scrollID, obj{"events": []obj{}}), nil
		}
		fromKey = key.castValue(payload["from_key_value"])
		saved := taskEventsRequestFromStruct(asMap(payload["request"]))
		if saved.Task != req.Task || saved.ModelEvents != req.ModelEvents {
			return nil, s.scrollError(scrollID) // restored state must match the authorized subject
		}
		if req.BatchSize != 0 {
			saved.BatchSize = req.BatchSize
		}
		req = saved
	}
	navigateEarlier := req.Order == "desc"
	if req.CountTotal && total == nil {
		count, err := s.countTaskEvents(ctx, req.EventType, entity.IndexCompany(), []string{req.Task}, req.Metrics)
		if err != nil {
			return nil, err
		}
		total = &count
	}
	batch := int(math.Min(float64(req.BatchSize), float64(s.settings.MaxRawScalarsSize)))
	events, _, err := s.getIterEvents(ctx, req.EventType, entity.IndexCompany(), req.Task, batch, navigateEarlier, fromKey, req.Metrics, key)
	if err != nil {
		return nil, err
	}
	next := obj{"total": nil, "request": req.toStruct()}
	if total != nil {
		next["total"] = *total
	}
	if len(events) > 0 {
		next["from_key_value"] = keyString(events[len(events)-1][key.field])
	}
	if total == nil {
		delete(next, "total")
	}
	token, err := encodeScrollID(s.settings.ScrollIDKey, next)
	if err != nil {
		return nil, err
	}
	var totalOut any
	if total != nil {
		totalOut = *total
	}
	return makeResponse(totalOut, len(events), token, obj{"events": events}), nil
}

func (s *Service) getScalarMetricData(ctx context.Context, company string, r *reader) (any, error) {
	task := r.str("task", true)
	metric := r.str("metric", true)
	scrollID := r.str("scroll_id", false)
	noScroll := r.boolean("no_scroll", false)
	modelEvents := r.boolean("model_events", false)
	if r.err != nil {
		return nil, r.err
	}
	entity, err := s.singleEntity(ctx, company, task, modelEvents)
	if err != nil {
		return nil, err
	}
	result, err := s.getTaskEvents(ctx, taskEventsQuery{
		Companies: []string{entity.IndexCompany()},
		Tasks:     []string{task},
		EventType: EventTypeScalar,
		Sort:      []any{obj{"iter": obj{"order": "desc"}}},
		Metrics:   MetricVariants{{Metric: metric}},
		Size:      500,
		ScrollID:  scrollID,
		NoScroll:  noScroll,
	})
	if err != nil {
		return nil, err
	}
	return obj{
		"events": result.Events, "returned": len(result.Events),
		"total": result.TotalEvents, "scroll_id": nilIfEmpty(result.NextScrollID),
	}, nil
}

func (s *Service) getTaskLatestScalarValuesEndpoint(ctx context.Context, company string, r *reader) (any, error) {
	task := r.str("task", true)
	if r.err != nil {
		return nil, r.err
	}
	entity, err := s.singleEntity(ctx, company, task, false)
	if err != nil {
		return nil, err
	}
	index := entity.IndexCompany()
	metrics, lastTimestamp, err := s.getTaskLatestScalarValues(ctx, index, task)
	if err != nil {
		return nil, err
	}
	lastIter, err := s.taskLastIter(ctx, index, task)
	if err != nil {
		return nil, err
	}
	return obj{
		"metrics": metrics, "last_iter": lastIter, "name": entity.Name,
		"status": entity.Status, "last_timestamp": lastTimestamp,
	}, nil
}

func (s *Service) scalarMetricsIterHistogram(ctx context.Context, company string, r *reader) (any, error) {
	task := r.str("task", true)
	samples := int(r.intRange("samples", 2000, 1, 6000))
	key := r.scalarKey("key", scalarKeyIter)
	metrics := r.metricVariants("metrics")
	modelEvents := r.boolean("model_events", false)
	if r.err != nil {
		return nil, r.err
	}
	entity, err := s.singleEntity(ctx, company, task, modelEvents)
	if err != nil {
		return nil, err
	}
	return s.scalarAveragePerIter(ctx, entity.IndexCompany(), task, samples, key, metrics, modelEvents)
}

func (s *Service) multiTaskScalarHistogram(ctx context.Context, company string, r *reader) (any, error) {
	tasks := r.tasks("tasks", 1, maxHistogramTasks)
	samples := int(r.intRange("samples", 2000, 1, 6000))
	key := r.scalarKey("key", scalarKeyIter)
	metrics := r.metricVariants("metrics")
	modelEvents := r.boolean("model_events", false)
	if r.err != nil {
		return nil, r.err
	}
	companies, err := s.indexCompanies(ctx, company, tasks, modelEvents)
	if err != nil {
		return nil, err
	}
	res, err := s.compareScalarAveragePerIter(ctx, companies, samples, key, metrics, modelEvents)
	if err != nil {
		return nil, err
	}
	return obj{"metrics": res}, nil
}

func (s *Service) taskSingleValueMetricsEndpoint(ctx context.Context, company string, r *reader) (any, error) {
	tasks := r.tasks("tasks", 1, 0)
	metrics := r.metricVariants("metrics")
	modelEvents := r.boolean("model_events", false)
	if r.err != nil {
		return nil, r.err
	}
	companies, err := s.indexCompanies(ctx, company, tasks, modelEvents)
	if err != nil {
		return nil, err
	}
	values, err := s.taskSingleValueMetrics(ctx, companies, metrics)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, entities := range companies {
		for _, e := range entities {
			names[e.ID] = e.Name
		}
	}
	out := []any{}
	for _, item := range values {
		out = append(out, obj{"task": item.Task, "task_name": nameOrNil(names, item.Task), "values": item.Values})
	}
	return obj{"tasks": out}, nil
}

func nameOrNil(names map[string]string, id string) any {
	if name, ok := names[id]; ok {
		return name
	}
	return nil
}

func taskNamesOf(companies map[string][]Entity) (map[string]string, []string) {
	names := map[string]string{}
	var ids []string
	for _, company := range sortedKeys(companies) {
		for _, e := range companies[company] {
			if _, ok := names[e.ID]; !ok {
				ids = append(ids, e.ID)
			}
			names[e.ID] = e.Name
		}
	}
	return names, ids
}

func (s *Service) multiTaskPlotsLegacy(ctx context.Context, company string, r *reader) (any, error) {
	tasks := r.tasks("tasks", 1, 0)
	iters := int(r.intRange("iters", 1, 1, math.MaxInt32))
	scrollID := r.str("scroll_id", false)
	if r.err != nil {
		return nil, r.err
	}
	companies, err := s.indexCompanies(ctx, company, tasks, false)
	if err != nil {
		return nil, err
	}
	names, _ := taskNamesOf(companies)
	result, err := s.getTaskEvents(ctx, taskEventsQuery{
		Companies: sortedKeys(companies),
		Tasks:     tasks,
		EventType: EventTypePlot,
		Sort:      []any{obj{"iter": obj{"order": "desc"}}},
		Size:      10000,
		ScrollID:  scrollID,
	})
	if err != nil {
		return nil, err
	}
	plots := topIterUniqueEventsPerTask(result.Events, iters, names)
	return obj{
		"plots": plots, "returned": len(plots), "total": result.TotalEvents,
		"scroll_id": nilIfEmpty(result.NextScrollID),
	}, nil
}

func (s *Service) multiTaskPlots(ctx context.Context, company string, r *reader) (any, error) {
	tasks := r.tasks("tasks", 1, 0)
	modelEvents := r.boolean("model_events", false)
	iters := int(r.integer("iters", 1))
	scrollID := r.str("scroll_id", false)
	noScroll := r.boolean("no_scroll", false)
	perTaskMetric := r.boolean("last_iters_per_task_metric", true)
	metrics := r.metricVariants("metrics")
	if r.err != nil {
		return nil, r.err
	}
	companies, err := s.indexCompanies(ctx, company, tasks, modelEvents)
	if err != nil {
		return nil, err
	}
	names, ids := taskNamesOf(companies)
	result, err := s.getTaskEvents(ctx, taskEventsQuery{
		Companies:              sortedKeys(companies),
		Tasks:                  ids,
		EventType:              EventTypePlot,
		Metrics:                metrics,
		LastIterCount:          &iters,
		Sort:                   []any{obj{"iter": obj{"order": "desc"}}},
		ScrollID:               scrollID,
		NoScroll:               noScroll,
		Size:                   s.settings.MultiPlotsBatchSize,
		LastItersPerTaskMetric: perTaskMetric,
	})
	if err != nil {
		return nil, err
	}
	plots := topIterUniqueEventsPerTask(result.Events, iters, names)
	return obj{
		"plots": plots, "returned": len(plots), "total": result.TotalEvents,
		"scroll_id": nilIfEmpty(result.NextScrollID),
	}, nil
}

func (s *Service) taskPlotsLegacy(ctx context.Context, company string, r *reader) (any, error) {
	task := r.str("task", true)
	iters := int(r.intRange("iters", 1, 1, math.MaxInt32))
	scrollID := r.str("scroll_id", false)
	if r.err != nil {
		return nil, r.err
	}
	entity, err := s.singleEntity(ctx, company, task, false)
	if err != nil {
		return nil, err
	}
	result, err := s.getTaskEvents(ctx, taskEventsQuery{
		Companies: []string{entity.IndexCompany()},
		Tasks:     []string{task},
		EventType: EventTypePlot,
		Sort:      []any{obj{"iter": obj{"order": "desc"}}},
		Size:      10000,
		ScrollID:  scrollID,
	})
	if err != nil {
		return nil, err
	}
	events := topIterUniqueEvents(result.Events, iters)
	return obj{
		"plots": events, "returned": len(events), "total": result.TotalEvents,
		"scroll_id": nilIfEmpty(result.NextScrollID),
	}, nil
}

func (s *Service) taskPlots(ctx context.Context, company string, r *reader) (any, error) {
	task := r.str("task", true)
	iters := int(r.integer("iters", 1))
	r.str("scroll_id", false)
	r.boolean("no_scroll", false)
	metrics := r.metricVariants("metrics")
	modelEvents := r.boolean("model_events", false)
	if r.err != nil {
		return nil, r.err
	}
	entity, err := s.singleEntity(ctx, company, task, modelEvents)
	if err != nil {
		return nil, err
	}
	result, err := s.getTaskPlots(ctx, entity.IndexCompany(), task, iters, metrics)
	if err != nil {
		return nil, err
	}
	return obj{
		"plots": result.Events, "returned": len(result.Events), "total": result.TotalEvents,
		"scroll_id": nilIfEmpty(result.NextScrollID),
	}, nil
}

func (s *Service) metricEventsEndpoint(kind metricEventsKind) endpointFunc {
	return func(ctx context.Context, company string, r *reader) (any, error) {
		items := r.taskMetrics("metrics")
		iters := int(r.intRange("iters", 1, 1, math.MaxInt32))
		navigateEarlier := r.boolean("navigate_earlier", true)
		refresh := r.boolean("refresh", false)
		scrollID := r.str("scroll_id", false)
		modelEvents := r.boolean("model_events", false)
		if r.err != nil {
			return nil, r.err
		}
		taskMetrics := buildTaskMetrics(items)
		ids := make([]string, 0, len(taskMetrics))
		for _, tm := range taskMetrics {
			ids = append(ids, tm.Task)
		}
		entities, err := s.assertExists(ctx, company, ids, modelEvents)
		if err != nil {
			return nil, err
		}
		companies := make(map[string]string, len(entities))
		for _, e := range entities {
			companies[e.ID] = e.IndexCompany()
		}
		result, err := s.metricEvents(ctx, kind, companies, taskMetrics, iters, navigateEarlier, refresh, scrollID)
		if err != nil {
			return nil, err
		}
		return metricEventsResponse(result), nil
	}
}

func metricEventsResponse(result metricEventsResult) obj {
	metrics := make([]any, 0, len(result.MetricEvents))
	for _, item := range result.MetricEvents {
		iterations := make([]any, 0, len(item.Iterations))
		for _, it := range item.Iterations {
			iterations = append(iterations, obj{"iter": it.Iter, "events": it.Events})
		}
		metrics = append(metrics, obj{"task": item.Task, "iterations": iterations})
	}
	out := obj{"metrics": metrics}
	if result.NextScrollID != "" {
		out["scroll_id"] = result.NextScrollID
	}
	return out
}

func (s *Service) debugImagesV17(ctx context.Context, company string, r *reader) (any, error) {
	task := r.str("task", true)
	iters := int(r.intRange("iters", 1, 1, math.MaxInt32))
	scrollID := r.str("scroll_id", false)
	if r.err != nil {
		return nil, r.err
	}
	entity, err := s.singleEntity(ctx, company, task, false)
	if err != nil {
		return nil, err
	}
	result, err := s.getTaskEvents(ctx, taskEventsQuery{
		Companies: []string{entity.IndexCompany()},
		Tasks:     []string{task},
		EventType: EventTypeImage,
		Sort:      []any{obj{"iter": obj{"order": "desc"}}},
		Size:      10000,
		ScrollID:  scrollID,
	})
	if err != nil {
		return nil, err
	}
	images := topIterUniqueEvents(result.Events, iters)
	return obj{
		"task": task, "images": images, "returned": len(images),
		"total": result.TotalEvents, "scroll_id": nilIfEmpty(result.NextScrollID),
	}, nil
}

func (s *Service) debugImagesV18(ctx context.Context, company string, r *reader) (any, error) {
	task := r.str("task", true)
	iters := int(r.intRange("iters", 1, 1, math.MaxInt32))
	scrollID := r.str("scroll_id", false)
	modelEvents := r.boolean("model_events", false)
	if r.err != nil {
		return nil, r.err
	}
	entity, err := s.singleEntity(ctx, company, task, modelEvents)
	if err != nil {
		return nil, err
	}
	result, err := s.getTaskEvents(ctx, taskEventsQuery{
		Companies:     []string{entity.IndexCompany()},
		Tasks:         []string{task},
		EventType:     EventTypeImage,
		Sort:          []any{obj{"iter": obj{"order": "desc"}}},
		LastIterCount: &iters,
		Size:          500,
		ScrollID:      scrollID,
	})
	if err != nil {
		return nil, err
	}
	return obj{
		"task": task, "images": result.Events, "returned": len(result.Events),
		"total": result.TotalEvents, "scroll_id": nilIfEmpty(result.NextScrollID),
	}, nil
}

func (s *Service) debugImageSample(ctx context.Context, company string, r *reader) (any, error) {
	task := r.str("task", true)
	metric := r.str("metric", true)
	variant := r.str("variant", true)
	iteration := r.optInteger("iteration")
	refresh := r.boolean("refresh", false)
	scrollID := r.str("scroll_id", false)
	navigateCurrent := r.boolean("navigate_current_metric", true)
	modelEvents := r.boolean("model_events", false)
	if r.err != nil {
		return nil, r.err
	}
	entity, err := s.singleEntity(ctx, company, task, modelEvents)
	if err != nil {
		return nil, err
	}
	res, err := s.debugImageSampleForVariant(ctx, entity.IndexCompany(), task, metric, variant, iteration, refresh, scrollID, navigateCurrent)
	if err != nil {
		return nil, err
	}
	return res.toMap(), nil
}

func (s *Service) nextDebugImageSample(ctx context.Context, company string, r *reader) (any, error) {
	task := r.str("task", true)
	scrollID := r.str("scroll_id", false)
	navigateEarlier := r.boolean("navigate_earlier", true)
	nextIteration := r.boolean("next_iteration", false)
	modelEvents := r.boolean("model_events", false)
	if r.err != nil {
		return nil, r.err
	}
	entity, err := s.singleEntity(ctx, company, task, modelEvents)
	if err != nil {
		return nil, err
	}
	res, err := s.debugImageNextSample(ctx, entity.IndexCompany(), task, scrollID, navigateEarlier, nextIteration)
	if err != nil {
		return nil, err
	}
	return res.toMap(), nil
}

func (s *Service) plotSample(ctx context.Context, company string, r *reader) (any, error) {
	task := r.str("task", true)
	metric := r.str("metric", true)
	iteration := r.optInteger("iteration")
	refresh := r.boolean("refresh", false)
	scrollID := r.str("scroll_id", false)
	navigateCurrent := r.boolean("navigate_current_metric", true)
	modelEvents := r.boolean("model_events", false)
	if r.err != nil {
		return nil, r.err
	}
	entity, err := s.singleEntity(ctx, company, task, modelEvents)
	if err != nil {
		return nil, err
	}
	res, err := s.plotSamplesForMetric(ctx, entity.IndexCompany(), task, metric, iteration, refresh, scrollID, navigateCurrent)
	if err != nil {
		return nil, err
	}
	return res.toMap(), nil
}

func (s *Service) nextPlotSample(ctx context.Context, company string, r *reader) (any, error) {
	task := r.str("task", true)
	scrollID := r.str("scroll_id", false)
	navigateEarlier := r.boolean("navigate_earlier", true)
	nextIteration := r.boolean("next_iteration", false)
	modelEvents := r.boolean("model_events", false)
	if r.err != nil {
		return nil, r.err
	}
	entity, err := s.singleEntity(ctx, company, task, modelEvents)
	if err != nil {
		return nil, err
	}
	res, err := s.plotNextSample(ctx, entity.IndexCompany(), task, scrollID, navigateEarlier, nextIteration)
	if err != nil {
		return nil, err
	}
	return res.toMap(), nil
}

func (s *Service) getTaskMetricsEndpoint(ctx context.Context, company string, r *reader) (any, error) {
	tasks := r.tasks("tasks", 1, 0)
	eventType := r.eventType("event_type", EventTypeAll, true)
	modelEvents := r.boolean("model_events", false)
	if r.err != nil {
		return nil, r.err
	}
	entities, err := s.assertExists(ctx, company, tasks, modelEvents)
	if err != nil {
		return nil, err
	}
	res, err := s.taskMetrics(ctx, entities[0].IndexCompany(), tasks, eventType)
	if err != nil {
		return nil, err
	}
	metrics := []any{}
	for _, item := range res {
		metrics = append(metrics, obj{"task": item.Task, "metrics": item.Metrics})
	}
	return obj{"metrics": metrics}, nil
}

func (s *Service) getMultiTaskMetricsEndpoint(ctx context.Context, company string, r *reader) (any, error) {
	tasks := r.tasks("tasks", 1, 0)
	eventType := r.eventType("event_type", EventTypeAll, false)
	modelEvents := r.boolean("model_events", false)
	if r.err != nil {
		return nil, r.err
	}
	companies, err := s.indexCompanies(ctx, company, tasks, modelEvents)
	if err != nil {
		return nil, err
	}
	if len(companies) == 0 {
		return obj{"metrics": []any{}}, nil
	}
	metrics, err := s.multiTaskMetrics(ctx, companies, eventType)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(metrics))
	for _, metric := range sortedKeys(metrics) {
		variants := append([]string{}, metrics[metric]...)
		sort.Strings(variants)
		out = append(out, obj{"metric": metric, "variants": variants})
	}
	return obj{"metrics": out}, nil
}

type scalarRawRequest struct {
	Task        string
	BatchSize   int64
	Key         scalarKeyName
	Metric      MetricVariant
	CountTotal  bool
	ModelEvents bool
}

func (q scalarRawRequest) toStruct() obj {
	variants := q.Metric.Variants
	if variants == nil {
		variants = []string{}
	}
	return obj{
		"task": q.Task, "batch_size": q.BatchSize, "key": string(q.Key),
		"metric":      obj{"metric": q.Metric.Metric, "variants": variants},
		"count_total": q.CountTotal, "model_events": q.ModelEvents,
	}
}

func (s *Service) scalarMetricsIterRaw(ctx context.Context, company string, r *reader) (any, error) {
	req := scalarRawRequest{
		Task:        r.str("task", true),
		BatchSize:   r.integer("batch_size", 0),
		Key:         r.scalarKey("key", scalarKeyIter),
		CountTotal:  r.boolean("count_total", false),
		ModelEvents: r.boolean("model_events", false),
	}
	if metricData := asMap(r.data["metric"]); metricData != nil {
		mv, err := parseMetricVariant(metricData)
		if err != nil {
			return nil, err
		}
		req.Metric = mv
	} else if r.err == nil {
		r.fail("field 'metric' is required")
	}
	scrollID := r.str("scroll_id", false)
	if r.err != nil {
		return nil, r.err
	}
	key := resolveScalarKey(req.Key)
	if req.BatchSize < 0 {
		return nil, validationError("batch_size should be non negative number")
	}
	var fromKey any
	var total *int64
	if scrollID == "" {
		if req.BatchSize == 0 {
			req.BatchSize = 10000
		}
	} else {
		payload, err := decodeScrollID(s.settings.ScrollIDKey, scrollID)
		if err != nil {
			return nil, s.scrollError(scrollID)
		}
		if t, ok := asInt(payload["total"]); ok {
			total = &t
		}
		if payload["from_key_value"] == nil {
			var t any
			if total != nil {
				t = *total
			}
			return makeResponse(t, 0, scrollID, obj{"variants": obj{}}), nil
		}
		fromKey = key.castValue(payload["from_key_value"])
		if req.BatchSize == 0 {
			req.BatchSize = intOr(asMap(payload["request"])["batch_size"], 0)
		}
	}
	entity, err := s.singleEntity(ctx, company, req.Task, req.ModelEvents)
	if err != nil {
		return nil, err
	}
	index := entity.IndexCompany()
	metrics := MetricVariants{req.Metric}
	if req.CountTotal && total == nil {
		count, err := s.countTaskEvents(ctx, EventTypeScalar, index, []string{req.Task}, metrics)
		if err != nil {
			return nil, err
		}
		total = &count
	}
	batch := min(req.BatchSize, int64(s.settings.MaxRawScalarsSize))
	events := []obj{}
	for i := int64(0); i < (batch+9999)/10000; i++ {
		page, _, err := s.getIterEvents(ctx, EventTypeScalar, index, req.Task, int(minInt64(batch, 10000)), false, fromKey, metrics, key)
		if err != nil {
			return nil, err
		}
		if len(page) == 0 {
			break
		}
		events = append(events, page...)
		fromKey = keyString(events[len(events)-1][key.field])
	}
	variants := obj{}
	var order []string
	byVariant := map[string][]obj{}
	for _, event := range events {
		variant := asString(event["variant"])
		if _, ok := byVariant[variant]; !ok {
			order = append(order, variant)
		}
		byVariant[variant] = append(byVariant[variant], event)
	}
	for _, variant := range order {
		ys := make([]any, 0, len(byVariant[variant]))
		xs := make([]any, 0, len(byVariant[variant]))
		for _, event := range byVariant[variant] {
			ys = append(ys, event["value"])
			xs = append(xs, event[key.field])
		}
		variants[variant] = obj{"y": ys, string(req.Key): xs}
	}
	next := obj{"request": req.toStruct()}
	if total != nil {
		next["total"] = *total
	}
	if len(events) > 0 {
		next["from_key_value"] = keyString(events[len(events)-1][key.field])
	}
	token, err := encodeScrollID(s.settings.ScrollIDKey, next)
	if err != nil {
		return nil, err
	}
	var totalOut any
	if total != nil {
		totalOut = *total
	}
	return makeResponse(totalOut, len(events), token, obj{"variants": variants}), nil
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

type plotKey struct {
	metric, variant, task string
	iter                  int64
}

func plotKeyOf(e obj) plotKey {
	return plotKey{metric: asString(e["metric"]), variant: asString(e["variant"]), task: asString(e["task"]), iter: intOr(e["iter"], 0)}
}

func plotKeyLess(a, b plotKey) bool {
	switch {
	case a.metric != b.metric:
		return a.metric < b.metric
	case a.variant != b.variant:
		return a.variant < b.variant
	case a.task != b.task:
		return a.task < b.task
	}
	return a.iter < b.iter
}

// topIterUniqueEventsPerTask groups the latest events as {metric: {variant: {task: {iter: {name, plots}}}}}.
func topIterUniqueEventsPerTask(events []obj, maxIters int, names map[string]string) obj {
	sorted := append([]obj(nil), events...)
	sort.SliceStable(sorted, func(i, j int) bool { return plotKeyLess(plotKeyOf(sorted[j]), plotKeyOf(sorted[i])) })
	unique := []obj{}
	counts := map[[3]string]int{}
	for _, e := range sorted {
		k := plotKeyOf(e)
		group := [3]string{k.metric, k.variant, k.task}
		if counts[group] >= maxIters {
			continue
		}
		counts[group]++
		unique = append(unique, e)
	}
	out := obj{}
	for _, e := range unique {
		k := plotKeyOf(e)
		variants := asMap(out[k.metric])
		if variants == nil {
			variants = obj{}
			out[k.metric] = variants
		}
		tasks := asMap(variants[k.variant])
		if tasks == nil {
			tasks = obj{}
			variants[k.variant] = tasks
		}
		iters := asMap(tasks[k.task])
		if iters == nil {
			iters = obj{}
			tasks[k.task] = iters
		}
		iterKey := keyString(e["iter"])
		entry := asMap(iters[iterKey])
		if entry == nil {
			var name any
			if n, ok := names[k.task]; ok {
				name = n
			}
			entry = obj{"name": name, "plots": []obj{}}
			iters[iterKey] = entry
		}
		entry["plots"] = append(entry["plots"].([]obj), e)
	}
	return out
}

// topIterUniqueEvents keeps up to maxIters events per metric and variant, newest iteration first.
func topIterUniqueEvents(events []obj, maxIters int) []obj {
	var order []string
	groups := map[string][]obj{}
	for _, e := range events {
		key := asString(e["metric"]) + asString(e["variant"])
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		if len(groups[key]) < maxIters {
			groups[key] = append(groups[key], e)
		}
	}
	out := []obj{}
	for _, key := range order {
		out = append(out, groups[key]...)
	}
	sort.SliceStable(out, func(i, j int) bool { return intOr(out[i]["iter"], 0) > intOr(out[j]["iter"], 0) })
	return out
}
