package eventmetric

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
)

const (
	metricEventsStateClass = "<class 'apiserver.bll.event.metric_events_iterator.MetricEventsScrollState'>"
	debugSampleStateClass  = "<class 'apiserver.bll.event.history_debug_image_iterator.DebugImageSampleState'>"
	plotsSampleStateClass  = "<class 'apiserver.bll.event.history_plots_iterator.PlotsSampleState'>"
)

type variantState struct {
	Variant              string `json:"variant"`
	LastInvalidIteration *int64 `json:"last_invalid_iteration,omitempty"`
}

type metricState struct {
	Metric    string         `json:"metric"`
	Variants  []variantState `json:"variants"`
	Timestamp int64          `json:"timestamp"`
}

type taskScrollState struct {
	Task        string        `json:"task"`
	Metrics     []metricState `json:"metrics"`
	LastMinIter *int64        `json:"last_min_iter,omitempty"`
	LastMaxIter *int64        `json:"last_max_iter,omitempty"`
}

type metricEventsState struct {
	ID      string            `json:"id"`
	Tasks   []taskScrollState `json:"tasks,omitempty"`
	Warning string            `json:"warning,omitempty"`
}

// metricEventsKind captures what differs between the debug image and plot iterators.
type metricEventsKind struct {
	eventType      EventType
	extraCondition []any
	// variantAggs returns extra variant aggregations and a function filling the variant state.
	variantAggs func() (obj, func(bucket obj, state *variantState))
	process     func(event obj) obj
	sameOrder   obj
}

var debugImagesKind = metricEventsKind{
	eventType:      EventTypeImage,
	extraCondition: []any{obj{"exists": obj{"field": "url"}}},
	variantAggs: func() (obj, func(obj, *variantState)) {
		aggs := obj{"urls": obj{
			"terms": obj{"field": "url", "order": obj{"max_iter": "desc"}, "size": 1},
			"aggs": obj{
				"max_iter": obj{"max": obj{"field": "iter"}},
				"iters": obj{"top_hits": obj{
					"sort":    obj{"iter": obj{"order": "desc"}},
					"size":    2,
					"_source": "iter",
				}},
			},
		}}
		fill := func(bucket obj, state *variantState) {
			urls := bucketsOf(bucket["urls"])
			if len(urls) == 0 {
				return
			}
			iters := asSlice(nget(urls[0], "iters", "hits", "hits"))
			if len(iters) > 1 {
				if v, ok := asInt(nget(iters[1], "_source", "iter")); ok {
					state.LastInvalidIteration = &v
				}
			}
		}
		return aggs, fill
	},
	process:   func(event obj) obj { return event },
	sameOrder: obj{"url": obj{"order": "desc"}},
}

var plotsKind = metricEventsKind{
	eventType: EventTypePlot,
	process: func(event obj) obj {
		uncompressPlot(event)
		return event
	},
	sameOrder: obj{"timestamp": obj{"order": "desc"}},
}

type iterationEvents struct {
	Iter   int64 `json:"iter"`
	Events []obj `json:"events"`
}

type taskIterations struct {
	Task       string
	Iterations []iterationEvents
}

type metricEventsResult struct {
	MetricEvents []taskIterations
	NextScrollID string
}

func stateKey(class, id string) string { return class + "/" + id }

func newStateID() string { return newUUIDHex() }

func loadState[T any](ctx context.Context, s *Service, class, id string) (*T, error) {
	if id == "" {
		return nil, nil
	}
	raw, ok, err := s.states.Get(ctx, stateKey(class, id))
	if err != nil || !ok {
		return nil, err
	}
	var state T
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		return nil, nil
	}
	return &state, nil
}

func saveState(ctx context.Context, s *Service, class, id string, state any) error {
	raw, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("encode state: %w", err)
	}
	return s.states.Set(ctx, stateKey(class, id), string(raw), s.settings.StateExpiration)
}

// metricEvents is the MetricEventsIterator.get_task_events port.
func (s *Service) metricEvents(ctx context.Context, kind metricEventsKind, companies map[string]string, taskMetrics []taskMetricSet, iterCount int, navigateEarlier, refresh bool, stateID string) (metricEventsResult, error) {
	active := map[string]string{}
	for task, company := range companies {
		empty, err := s.isEmpty(ctx, []string{company}, kind.eventType)
		if err != nil {
			return metricEventsResult{}, err
		}
		if !empty {
			active[task] = company
		}
	}
	if len(active) == 0 {
		return metricEventsResult{}, nil
	}

	state, err := loadState[metricEventsState](ctx, s, metricEventsStateClass, stateID)
	if err != nil {
		return metricEventsResult{}, err
	}
	if state != nil {
		if refresh {
			if err := s.reinitOutdatedStates(ctx, kind, active, state, taskMetrics); err != nil {
				return metricEventsResult{}, err
			}
		}
	} else {
		state = &metricEventsState{ID: newStateID()}
		if state.Tasks, err = s.initTaskStates(ctx, kind, active, taskMetrics); err != nil {
			return metricEventsResult{}, err
		}
	}

	specific := false
	for _, tm := range taskMetrics {
		for _, mv := range tm.Metrics {
			if len(mv.Variants) > 0 {
				specific = true
			}
		}
	}
	events, evErr := parallelMap(s.settings.MaxWorkers, len(state.Tasks), func(i int) (taskIterations, error) {
		return s.taskMetricEvents(ctx, kind, &state.Tasks[i], active, iterCount, navigateEarlier, specific)
	})
	if saveErr := saveState(ctx, s, metricEventsStateClass, state.ID, state); saveErr != nil && evErr == nil {
		evErr = saveErr
	}
	if evErr != nil {
		return metricEventsResult{}, evErr
	}
	return metricEventsResult{MetricEvents: events, NextScrollID: state.ID}, nil
}

func (s *Service) reinitOutdatedStates(ctx context.Context, kind metricEventsKind, companies map[string]string, state *metricEventsState, taskMetrics []taskMetricSet) error {
	requested := map[string]MetricVariants{}
	ids := make([]string, 0, len(taskMetrics))
	for _, tm := range taskMetrics {
		requested[tm.Task] = tm.Metrics
		ids = append(ids, tm.Task)
	}
	times, err := s.entities.MetricUpdateTimes(ctx, ids, kind.eventType)
	if err != nil {
		return err
	}
	oldStates := map[string]map[string]metricState{}
	for _, ts := range state.Tasks {
		m := map[string]metricState{}
		for _, ms := range ts.Metrics {
			m[ms.Metric] = ms
		}
		oldStates[ts.Task] = m
	}
	toRecalc := []taskMetricSet{}
	for _, task := range sortedKeys(times) {
		reqMetrics := requested[task]
		var recalc MetricVariants
		for _, metric := range sortedKeys(times[task]) {
			if len(reqMetrics) > 0 && !hasMetric(reqMetrics, metric) {
				continue
			}
			old, exists := oldStates[task][metric]
			if exists && old.Timestamp >= times[task][metric] {
				continue
			}
			recalc = append(recalc, MetricVariant{Metric: metric, Variants: variantsOf(reqMetrics, metric)})
		}
		if len(recalc) > 0 {
			toRecalc = append(toRecalc, taskMetricSet{Task: task, Metrics: recalc})
		}
	}
	updated, err := s.initTaskStates(ctx, kind, companies, toRecalc)
	if err != nil {
		return err
	}
	for i := range state.Tasks {
		old := &state.Tasks[i]
		var upd *taskScrollState
		for j := range updated {
			if updated[j].Task == old.Task {
				upd = &updated[j]
				break
			}
		}
		if upd == nil {
			old.LastMinIter, old.LastMaxIter = nil, nil
			continue
		}
		updatedNames := map[string]bool{}
		for _, m := range upd.Metrics {
			updatedNames[m.Metric] = true
		}
		merged := append([]metricState{}, upd.Metrics...)
		for _, m := range old.Metrics {
			if !updatedNames[m.Metric] {
				merged = append(merged, m)
			}
		}
		state.Tasks[i] = taskScrollState{Task: old.Task, Metrics: merged}
	}
	return nil
}

func hasMetric(mv MetricVariants, metric string) bool {
	for _, item := range mv {
		if item.Metric == metric {
			return true
		}
	}
	return false
}

func variantsOf(mv MetricVariants, metric string) []string {
	for _, item := range mv {
		if item.Metric == metric {
			return item.Variants
		}
	}
	return nil
}

func (s *Service) initTaskStates(ctx context.Context, kind metricEventsKind, companies map[string]string, taskMetrics []taskMetricSet) ([]taskScrollState, error) {
	states, err := parallelMap(s.settings.MaxWorkers, len(taskMetrics), func(i int) ([]metricState, error) {
		return s.initMetricStates(ctx, kind, taskMetrics[i], companies)
	})
	if err != nil {
		return nil, err
	}
	out := make([]taskScrollState, len(taskMetrics))
	for i, tm := range taskMetrics {
		out[i] = taskScrollState{Task: tm.Task, Metrics: states[i]}
	}
	return out, nil
}

func (s *Service) initMetricStates(ctx context.Context, kind metricEventsKind, tm taskMetricSet, companies map[string]string) ([]metricState, error) {
	company, ok := companies[tm.Task]
	if !ok {
		return []metricState{}, nil
	}
	must := append([]any{obj{"term": obj{"task": tm.Task}}}, kind.extraCondition...)
	if len(tm.Metrics) > 0 {
		must = append(must, metricVariantsCondition(tm.Metrics))
	}
	query := obj{"bool": obj{"must": must}}
	maxMetrics, maxVariants, err := s.metricVariantCounts(ctx, []string{company}, kind.eventType, query)
	if err != nil {
		return nil, err
	}
	maxVariants /= 2
	var variantAggs obj
	var fill func(obj, *variantState)
	if kind.variantAggs != nil {
		variantAggs, fill = kind.variantAggs()
	}
	variants := obj{"terms": termsAgg("variant", maxVariants, keyAsc())}
	if variantAggs != nil {
		variants["aggs"] = variantAggs
	}
	body := obj{
		"size":  0,
		"query": query,
		"aggs": obj{"metrics": obj{
			"terms": termsAgg("metric", maxMetrics, keyAsc()),
			"aggs": obj{
				"last_event_timestamp": obj{"max": obj{"field": "timestamp"}},
				"variants":             variants,
			},
		}},
	}
	res, err := s.search(ctx, []string{company}, kind.eventType, body, SearchOptions{})
	if err != nil {
		return nil, err
	}
	out := []metricState{}
	for _, mb := range bucketsOf(nget(res, "aggregations", "metrics")) {
		ts, _ := asFloat(nget(mb, "last_event_timestamp", "value"))
		ms := metricState{Metric: asString(mb["key"]), Timestamp: int64(ts), Variants: []variantState{}}
		for _, vb := range bucketsOf(mb["variants"]) {
			vs := variantState{Variant: asString(vb["key"])}
			if fill != nil {
				fill(vb, &vs)
			}
			ms.Variants = append(ms.Variants, vs)
		}
		out = append(out, ms)
	}
	return out, nil
}

func (s *Service) taskMetricEvents(ctx context.Context, kind metricEventsKind, ts *taskScrollState, companies map[string]string, iterCount int, navigateEarlier, specific bool) (taskIterations, error) {
	result := taskIterations{Task: ts.Task, Iterations: []iterationEvents{}}
	if len(ts.Metrics) == 0 {
		return result, nil
	}
	if ts.LastMaxIter == nil {
		navigateEarlier = true
	}
	names := make([]string, 0, len(ts.Metrics))
	for _, m := range ts.Metrics {
		names = append(names, m.Metric)
	}
	must := append([]any{obj{"term": obj{"task": ts.Task}}, obj{"terms": obj{"metric": names}}}, kind.extraCondition...)
	if navigateEarlier && ts.LastMinIter != nil {
		must = append(must, obj{"range": obj{"iter": obj{"lt": *ts.LastMinIter}}})
	} else if !navigateEarlier && ts.LastMaxIter != nil {
		must = append(must, obj{"range": obj{"iter": obj{"gt": *ts.LastMaxIter}}})
	}
	if iterCount < 1 {
		iterCount = 1
	}
	maxVariants := s.settings.maxESBuckets() / (len(ts.Metrics) * iterCount)
	order := "asc"
	if navigateEarlier {
		order = "desc"
	}
	body := obj{
		"size":  0,
		"query": obj{"bool": obj{"must": must}},
		"aggs": obj{"iters": obj{
			"terms": termsAgg("iter", iterCount, obj{"_key": order}),
			"aggs": obj{"metrics": obj{
				"terms": termsAgg("metric", len(ts.Metrics), keyAsc()),
				"aggs": obj{"variants": obj{
					"terms": termsAgg("variant", maxVariants, keyAsc()),
					"aggs": obj{"events": obj{"top_hits": obj{
						"sort": kind.sameOrder,
						"size": 1,
					}}},
				}},
			}},
		}},
	}
	res, err := s.search(ctx, []string{companies[ts.Task]}, kind.eventType, body, SearchOptions{})
	if err != nil {
		return result, err
	}
	if res["aggregations"] == nil {
		return result, nil
	}
	invalid := map[MetricKey]*int64{}
	for _, m := range ts.Metrics {
		for _, v := range m.Variants {
			invalid[MetricKey{Metric: m.Metric, Variant: v.Variant}] = v.LastInvalidIteration
		}
	}
	allowUninit := !specific && s.settings.AllowUninitVariants
	valid := func(event obj) bool {
		maxInvalid, known := invalid[MetricKey{Metric: asString(event["metric"]), Variant: asString(event["variant"])}]
		if !known {
			return allowUninit
		}
		if maxInvalid == nil {
			return true
		}
		iter, ok := asInt(event["iter"])
		return ok && iter > *maxInvalid
	}
	for _, ib := range bucketsOf(nget(res, "aggregations", "iters")) {
		events := []obj{}
		for _, mb := range bucketsOf(ib["metrics"]) {
			for _, vb := range bucketsOf(mb["variants"]) {
				for _, src := range sourcesOf(nget(vb, "events", "hits", "hits")) {
					if valid(src) {
						events = append(events, kind.process(src))
					}
				}
			}
		}
		if len(events) > 0 {
			result.Iterations = append(result.Iterations, iterationEvents{Iter: intOr(ib["key"], 0), Events: events})
		}
	}
	if !navigateEarlier {
		sort.SliceStable(result.Iterations, func(i, j int) bool { return result.Iterations[i].Iter > result.Iterations[j].Iter })
	}
	if len(result.Iterations) > 0 {
		maxIter := result.Iterations[0].Iter
		minIter := result.Iterations[len(result.Iterations)-1].Iter
		ts.LastMaxIter, ts.LastMinIter = &maxIter, &minIter
	}
	return result, nil
}
