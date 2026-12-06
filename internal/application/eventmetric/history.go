package eventmetric

import (
	"context"
)

type debugVariantState struct {
	Name         string  `json:"name"`
	Metric       *string `json:"metric,omitempty"`
	MinIteration int64   `json:"min_iteration"`
	MaxIteration int64   `json:"max_iteration"`
}

func (v debugVariantState) metric() string {
	if v.Metric == nil {
		return ""
	}
	return *v.Metric
}

type debugSampleState struct {
	ID                    string              `json:"id"`
	Iteration             int64               `json:"iteration"`
	Variant               string              `json:"variant,omitempty"`
	Task                  string              `json:"task,omitempty"`
	Metric                string              `json:"metric,omitempty"`
	VariantStates         []debugVariantState `json:"variant_states"`
	Warning               string              `json:"warning,omitempty"`
	NavigateCurrentMetric bool                `json:"navigate_current_metric"`
}

type sampleResult struct {
	ScrollID     any
	Event        any
	MinIteration any
	MaxIteration any
}

func (r sampleResult) toMap() obj {
	return obj{"scroll_id": r.ScrollID, "event": r.Event, "min_iteration": r.MinIteration, "max_iteration": r.MaxIteration}
}

//go:fix inline
func strPtr(s string) *string { return new(s) }

// debugImageNextSample is HistoryDebugImageIterator.get_next_sample.
func (s *Service) debugImageNextSample(ctx context.Context, company, task, stateID string, navigateEarlier, nextIteration bool) (sampleResult, error) {
	res := sampleResult{ScrollID: stateID}
	state, err := loadState[debugSampleState](ctx, s, debugSampleStateClass, stateID)
	if err != nil {
		return res, err
	}
	if state == nil || state.Task != task {
		return res, invalidScrollIDError("", stateID)
	}
	empty, err := s.isEmpty(ctx, []string{company}, EventTypeImage)
	if err != nil || empty {
		return res, err
	}
	var event obj
	if nextIteration {
		event, err = s.debugNextForAnotherIteration(ctx, company, navigateEarlier, state)
	} else {
		if event, err = s.debugNextForCurrentIteration(ctx, company, navigateEarlier, state); err == nil && event == nil {
			event, err = s.debugNextForAnotherIteration(ctx, company, navigateEarlier, state)
		}
	}
	if err != nil || event == nil {
		return res, err
	}
	fillDebugResult(event, &res, state)
	return res, saveState(ctx, s, debugSampleStateClass, state.ID, state)
}

func fillDebugResult(event obj, res *sampleResult, state *debugSampleState) {
	state.Variant = asString(event["variant"])
	state.Metric = asString(event["metric"])
	state.Iteration = intOr(event["iter"], 0)
	res.Event = event
	for _, vs := range state.VariantStates {
		if vs.Name == state.Variant && vs.metric() == state.Metric {
			res.MinIteration, res.MaxIteration = vs.MinIteration, vs.MaxIteration
			break
		}
	}
}

func debugMetricConditions(variants []debugVariantState) obj {
	var metrics []string
	byMetric := map[string][]debugVariantState{}
	for _, v := range variants {
		m := v.metric()
		if _, ok := byMetric[m]; !ok {
			metrics = append(metrics, m)
		}
		byMetric[m] = append(byMetric[m], v)
	}
	conditions := make([]any, 0, len(metrics))
	for _, metric := range metrics {
		variantConds := make([]any, 0, len(byMetric[metric]))
		for _, v := range byMetric[metric] {
			variantConds = append(variantConds, obj{"bool": obj{"must": []any{
				obj{"term": obj{"variant": v.Name}},
				obj{"range": obj{"iter": obj{"gte": v.MinIteration}}},
			}}})
		}
		conditions = append(conditions, obj{"bool": obj{"must": []any{
			obj{"term": obj{"metric": metric}},
			obj{"bool": obj{"should": variantConds}},
		}}})
	}
	return obj{"bool": obj{"should": conditions}}
}

func (state *debugSampleState) candidateVariants() []debugVariantState {
	if !state.NavigateCurrentMetric {
		return state.VariantStates
	}
	var out []debugVariantState
	for _, vs := range state.VariantStates {
		if vs.metric() == state.Metric {
			out = append(out, vs)
		}
	}
	return out
}

func tupleLess(m1, v1, m2, v2 string) bool {
	if m1 != m2 {
		return m1 < m2
	}
	return v1 < v2
}

func (s *Service) firstHitSource(ctx context.Context, company string, eventType EventType, body obj) (obj, error) {
	res, err := s.search(ctx, []string{company}, eventType, body, SearchOptions{})
	if err != nil {
		return nil, err
	}
	sources := eventSources(res)
	if len(sources) == 0 {
		return nil, nil
	}
	return sources[0], nil
}

func (s *Service) debugNextForCurrentIteration(ctx context.Context, company string, navigateEarlier bool, state *debugSampleState) (obj, error) {
	var variants []debugVariantState
	for _, vs := range state.candidateVariants() {
		var cmp bool
		if navigateEarlier {
			cmp = tupleLess(vs.metric(), vs.Name, state.Metric, state.Variant)
		} else {
			cmp = tupleLess(state.Metric, state.Variant, vs.metric(), vs.Name)
		}
		if cmp && vs.MinIteration <= state.Iteration {
			variants = append(variants, vs)
		}
	}
	if len(variants) == 0 {
		return nil, nil
	}
	order := "asc"
	if navigateEarlier {
		order = "desc"
	}
	body := obj{
		"size": 1,
		"sort": []any{obj{"metric": order}, obj{"variant": order}, obj{"url": "desc"}},
		"query": obj{"bool": obj{"must": []any{
			obj{"term": obj{"task": state.Task}},
			obj{"term": obj{"iter": state.Iteration}},
			debugMetricConditions(variants),
			obj{"exists": obj{"field": "url"}},
		}}},
	}
	return s.firstHitSource(ctx, company, EventTypeImage, body)
}

func (s *Service) debugNextForAnotherIteration(ctx context.Context, company string, navigateEarlier bool, state *debugSampleState) (obj, error) {
	variants := state.candidateVariants()
	rangeOp, order := "gt", "asc"
	if navigateEarlier {
		rangeOp, order = "lt", "desc"
		var filtered []debugVariantState
		for _, vs := range variants {
			if vs.MinIteration < state.Iteration {
				filtered = append(filtered, vs)
			}
		}
		variants = filtered
	}
	if len(variants) == 0 {
		return nil, nil
	}
	body := obj{
		"size": 1,
		"sort": []any{obj{"iter": order}, obj{"metric": order}, obj{"variant": order}, obj{"url": "desc"}},
		"query": obj{"bool": obj{"must": []any{
			obj{"term": obj{"task": state.Task}},
			debugMetricConditions(variants),
			obj{"range": obj{"iter": obj{rangeOp: state.Iteration}}},
			obj{"exists": obj{"field": "url"}},
		}}},
	}
	return s.firstHitSource(ctx, company, EventTypeImage, body)
}

// debugImageSampleForVariant is HistoryDebugImageIterator.get_sample_for_variant.
func (s *Service) debugImageSampleForVariant(ctx context.Context, company, task, metric, variant string, iteration *int64, refresh bool, stateID string, navigateCurrent bool) (sampleResult, error) {
	res := sampleResult{}
	empty, err := s.isEmpty(ctx, []string{company}, EventTypeImage)
	if err != nil || empty {
		return res, err
	}
	state, err := loadState[debugSampleState](ctx, s, debugSampleStateClass, stateID)
	if err != nil {
		return res, err
	}
	if state == nil {
		state = &debugSampleState{ID: newStateID(), Task: task, Metric: metric, NavigateCurrentMetric: navigateCurrent}
		if err := s.resetDebugVariantStates(ctx, company, state); err != nil {
			return res, err
		}
	} else {
		if state.Task != task || state.NavigateCurrentMetric != navigateCurrent || (state.NavigateCurrentMetric && state.Metric != metric) {
			return res, invalidScrollIDError("Task and metric stored in the state do not match the passed ones", state.ID)
		}
		for i := range state.VariantStates {
			if state.VariantStates[i].Metric == nil {
				state.VariantStates[i].Metric = new(metric)
			}
		}
		if refresh {
			if err := s.resetDebugVariantStates(ctx, company, state); err != nil {
				return res, err
			}
		}
	}
	res.ScrollID = state.ID
	if err := s.fillDebugSampleForVariant(ctx, company, task, metric, variant, iteration, state, &res); err != nil {
		_ = saveState(ctx, s, debugSampleStateClass, state.ID, state)
		return res, err
	}
	return res, saveState(ctx, s, debugSampleStateClass, state.ID, state)
}

func (s *Service) fillDebugSampleForVariant(ctx context.Context, company, task, metric, variant string, iteration *int64, state *debugSampleState, res *sampleResult) error {
	var varState *debugVariantState
	for i := range state.VariantStates {
		vs := &state.VariantStates[i]
		if vs.Name == variant && vs.metric() == metric {
			varState = vs
			break
		}
	}
	if varState == nil {
		return nil
	}
	res.MinIteration, res.MaxIteration = varState.MinIteration, varState.MaxIteration
	iterRange := obj{"gte": varState.MinIteration}
	if iteration != nil {
		iterRange["lte"] = *iteration
	}
	body := obj{
		"size": 1,
		"sort": []any{obj{"iter": "desc"}, obj{"url": "desc"}},
		"query": obj{"bool": obj{"must": []any{
			obj{"term": obj{"task": task}},
			obj{"term": obj{"metric": metric}},
			obj{"term": obj{"variant": variant}},
			obj{"exists": obj{"field": "url"}},
			obj{"range": obj{"iter": iterRange}},
		}}},
	}
	event, err := s.firstHitSource(ctx, company, EventTypeImage, body)
	if err != nil || event == nil {
		return err
	}
	fillDebugResult(event, res, state)
	return nil
}

func (s *Service) resetDebugVariantStates(ctx context.Context, company string, state *debugSampleState) error {
	metric := ""
	filter := false
	if state.NavigateCurrentMetric {
		metric, filter = state.Metric, true
	}
	must := []any{obj{"term": obj{"task": state.Task}}, obj{"exists": obj{"field": "url"}}}
	if filter {
		must = append(must, obj{"term": obj{"metric": metric}})
	}
	query := obj{"bool": obj{"must": must}}
	maxMetrics, maxVariants, err := s.metricVariantCounts(ctx, []string{company}, EventTypeImage, query)
	if err != nil {
		return err
	}
	maxVariants /= 2
	body := obj{
		"size":  0,
		"query": query,
		"aggs": obj{"metrics": obj{
			"terms": termsAgg("metric", maxMetrics, keyAsc()),
			"aggs": obj{"variants": obj{
				"terms": termsAgg("variant", maxVariants, keyAsc()),
				"aggs": obj{
					"last_iter": obj{"max": obj{"field": "iter"}},
					"urls": obj{
						"terms": obj{"field": "url", "order": obj{"max_iter": "asc"}, "size": 1},
						"aggs":  obj{"max_iter": obj{"max": obj{"field": "iter"}}},
					},
				},
			}},
		}},
	}
	res, err := s.search(ctx, []string{company}, EventTypeImage, body, SearchOptions{})
	if err != nil {
		return err
	}
	states := []debugVariantState{}
	for _, mb := range bucketsOf(nget(res, "aggregations", "metrics")) {
		metricName := asString(mb["key"])
		for _, vb := range bucketsOf(mb["variants"]) {
			urls := bucketsOf(vb["urls"])
			if len(urls) == 0 {
				continue
			}
			states = append(states, debugVariantState{
				Name:         asString(vb["key"]),
				Metric:       new(metricName),
				MinIteration: intOr(nget(urls[0], "max_iter", "value"), 0),
				MaxIteration: intOr(nget(vb, "last_iter", "value"), 0),
			})
		}
	}
	state.VariantStates = states
	return nil
}

type plotMetricState struct {
	Name         string `json:"name"`
	MinIteration int64  `json:"min_iteration"`
	MaxIteration int64  `json:"max_iteration"`
}

type plotsSampleState struct {
	ID                    string            `json:"id"`
	Iteration             int64             `json:"iteration"`
	Task                  string            `json:"task,omitempty"`
	Metric                string            `json:"metric,omitempty"`
	MetricStates          []plotMetricState `json:"metric_states"`
	Warning               string            `json:"warning,omitempty"`
	NavigateCurrentMetric bool              `json:"navigate_current_metric"`
}

type plotSamplesResult struct {
	ScrollID     any
	Events       []obj
	MinIteration any
	MaxIteration any
}

func (r plotSamplesResult) toMap() obj {
	events := r.Events
	if events == nil {
		events = []obj{}
	}
	return obj{"scroll_id": r.ScrollID, "events": events, "min_iteration": r.MinIteration, "max_iteration": r.MaxIteration}
}

func fillPlotResult(events []obj, res *plotSamplesResult, state *plotsSampleState) {
	for _, event := range events {
		uncompressPlot(event)
	}
	state.Metric = asString(events[0]["metric"])
	state.Iteration = intOr(events[0]["iter"], 0)
	res.Events = events
	for _, ms := range state.MetricStates {
		if ms.Name == state.Metric {
			res.MinIteration, res.MaxIteration = ms.MinIteration, ms.MaxIteration
			break
		}
	}
}

// plotNextSample is HistoryPlotsIterator.get_next_sample.
func (s *Service) plotNextSample(ctx context.Context, company, task, stateID string, navigateEarlier, nextIteration bool) (plotSamplesResult, error) {
	res := plotSamplesResult{ScrollID: stateID, Events: []obj{}}
	state, err := loadState[plotsSampleState](ctx, s, plotsSampleStateClass, stateID)
	if err != nil {
		return res, err
	}
	if state == nil || state.Task != task {
		return res, invalidScrollIDError("", stateID)
	}
	empty, err := s.isEmpty(ctx, []string{company}, EventTypePlot)
	if err != nil || empty {
		return res, err
	}
	rangeOp, order := "gt", "asc"
	if navigateEarlier {
		rangeOp, order = "lt", "desc"
	}
	must := []any{obj{"term": obj{"task": state.Task}}}
	if state.NavigateCurrentMetric {
		must = append(must, obj{"term": obj{"metric": state.Metric}})
	}
	iterCond := obj{"range": obj{"iter": obj{rangeOp: state.Iteration}}}
	if nextIteration || state.NavigateCurrentMetric {
		must = append(must, iterCond)
	} else {
		metricCond := obj{"bool": obj{"must": []any{
			obj{"term": obj{"iter": state.Iteration}},
			obj{"range": obj{"metric": obj{rangeOp: state.Metric}}},
		}}}
		must = append(must, obj{"bool": obj{"should": []any{metricCond, iterCond}}})
	}
	events, err := s.plotEventsForCondition(ctx, company, order, must)
	if err != nil || len(events) == 0 {
		return res, err
	}
	fillPlotResult(events, &res, state)
	return res, saveState(ctx, s, plotsSampleStateClass, state.ID, state)
}

// plotSamplesForMetric is HistoryPlotsIterator.get_samples_for_metric.
func (s *Service) plotSamplesForMetric(ctx context.Context, company, task, metric string, iteration *int64, refresh bool, stateID string, navigateCurrent bool) (result plotSamplesResult, retErr error) {
	res := plotSamplesResult{Events: []obj{}}
	empty, err := s.isEmpty(ctx, []string{company}, EventTypePlot)
	if err != nil || empty {
		return res, err
	}
	state, err := loadState[plotsSampleState](ctx, s, plotsSampleStateClass, stateID)
	if err != nil {
		return res, err
	}
	if state == nil {
		state = &plotsSampleState{ID: newStateID(), Task: task, Metric: metric, NavigateCurrentMetric: navigateCurrent}
		if err := s.resetPlotMetricStates(ctx, company, state); err != nil {
			return res, err
		}
	} else {
		if state.Task != task || state.NavigateCurrentMetric != navigateCurrent || (state.NavigateCurrentMetric && state.Metric != metric) {
			return res, invalidScrollIDError("Task and metric stored in the state do not match the passed ones", state.ID)
		}
		if refresh {
			if err := s.resetPlotMetricStates(ctx, company, state); err != nil {
				return res, err
			}
		}
	}
	res.ScrollID = state.ID
	defer func() {
		if saveErr := saveState(ctx, s, plotsSampleStateClass, state.ID, state); saveErr != nil && retErr == nil {
			retErr = saveErr
		}
	}()

	var metricState *plotMetricState
	for i := range state.MetricStates {
		if state.MetricStates[i].Name == metric {
			metricState = &state.MetricStates[i]
			break
		}
	}
	if metricState == nil {
		return res, nil
	}
	res.MinIteration, res.MaxIteration = metricState.MinIteration, metricState.MaxIteration
	must := []any{obj{"term": obj{"task": task}}, obj{"term": obj{"metric": metric}}}
	if iteration != nil {
		must = append(must, obj{"range": obj{"iter": obj{"lte": *iteration}}})
	}
	events, err := s.plotEventsForCondition(ctx, company, "desc", must)
	if err != nil || len(events) == 0 {
		return res, err
	}
	fillPlotResult(events, &res, state)
	return res, nil
}

func (s *Service) resetPlotMetricStates(ctx context.Context, company string, state *plotsSampleState) error {
	must := []any{obj{"term": obj{"task": state.Task}}}
	if state.NavigateCurrentMetric {
		must = append(must, obj{"term": obj{"metric": state.Metric}})
	}
	body := obj{
		"size":  0,
		"query": obj{"bool": obj{"must": must}},
		"aggs": obj{"metrics": obj{
			"terms": termsAgg("metric", 5000, keyAsc()),
			"aggs": obj{
				"last_iter":  obj{"max": obj{"field": "iter"}},
				"first_iter": obj{"min": obj{"field": "iter"}},
			},
		}},
	}
	res, err := s.search(ctx, []string{company}, EventTypePlot, body, SearchOptions{})
	if err != nil {
		return err
	}
	states := []plotMetricState{}
	for _, mb := range bucketsOf(nget(res, "aggregations", "metrics")) {
		states = append(states, plotMetricState{
			Name:         asString(mb["key"]),
			MinIteration: intOr(nget(mb, "first_iter", "value"), 0),
			MaxIteration: intOr(nget(mb, "last_iter", "value"), 0),
		})
	}
	state.MetricStates = states
	return nil
}

func (s *Service) plotEventsForCondition(ctx context.Context, company, order string, must []any) ([]obj, error) {
	body := obj{
		"size":  0,
		"query": obj{"bool": obj{"must": must}},
		"aggs": obj{"iters": obj{
			"terms": termsAgg("iter", 1, obj{"_key": order}),
			"aggs": obj{"metrics": obj{
				"terms": termsAgg("metric", 1, obj{"_key": order}),
				"aggs": obj{"events": obj{"top_hits": obj{
					"sort": obj{"variant": obj{"order": "asc"}},
					"size": 100,
				}}},
			}},
		}},
	}
	res, err := s.search(ctx, []string{company}, EventTypePlot, body, SearchOptions{})
	if err != nil {
		return nil, err
	}
	iters := bucketsOf(nget(res, "aggregations", "iters"))
	if len(iters) == 0 {
		return nil, nil
	}
	metrics := bucketsOf(iters[0]["metrics"])
	if len(metrics) == 0 {
		return nil, nil
	}
	return sourcesOf(nget(metrics[0], "events", "hits", "hits")), nil
}
