package eventmetric

import "context"

// ReportTaskEvents builds the events sections of reports.get_task_data.
func (s *Service) ReportTaskEvents(ctx context.Context, company string, taskIDs []string, request map[string]any) (map[string]any, error) {
	out := map[string]any{}
	modelEvents := boolValue(request["model_events"])

	if raw, ok := request["debug_images"].(map[string]any); ok {
		metrics := taskMetricsRequest(taskIDs, raw["metrics"])
		result, err := s.metricEventsEndpoint(debugImagesKind)(ctx, company, newReader(map[string]any{
			"metrics":      metrics,
			"iters":        intValue(raw["iters"], 1),
			"model_events": modelEvents,
		}))
		if err != nil {
			return nil, err
		}
		if data, ok := result.(obj); ok {
			out["debug_images"] = data["metrics"]
		}
	}

	if raw, ok := request["plots"].(map[string]any); ok {
		result, err := s.multiTaskPlots(ctx, company, newReader(map[string]any{
			"tasks":                      taskIDs,
			"iters":                      intValue(raw["iters"], 1),
			"metrics":                    raw["metrics"],
			"last_iters_per_task_metric": boolValueDefault(raw["last_iters_per_task_metric"], true),
			"model_events":               modelEvents,
		}))
		if err != nil {
			return nil, err
		}
		if data, ok := result.(obj); ok {
			out["plots"] = data["plots"]
		}
	}

	if raw, ok := request["scalar_metrics_iter_histogram"].(map[string]any); ok {
		result, err := s.multiTaskScalarHistogram(ctx, company, newReader(map[string]any{
			"tasks":        taskIDs,
			"samples":      intValue(raw["samples"], 2000),
			"key":          raw["key"],
			"metrics":      raw["metrics"],
			"model_events": modelEvents,
		}))
		if err != nil {
			return nil, err
		}
		if data, ok := result.(obj); ok {
			out["scalar_metrics_iter_histogram"] = data["metrics"]
		}
	}

	if _, ok := request["single_value_metrics"].(map[string]any); ok {
		result, err := s.taskSingleValueMetricsEndpoint(ctx, company, newReader(map[string]any{
			"tasks":        taskIDs,
			"model_events": modelEvents,
		}))
		if err != nil {
			return nil, err
		}
		if data, ok := result.(obj); ok {
			out["single_value_metrics"] = data["tasks"]
		}
	}
	return out, nil
}

func taskMetricsRequest(taskIDs []string, raw any) []any {
	metrics, _ := raw.([]any)
	var result []any
	for _, taskID := range taskIDs {
		if len(metrics) == 0 {
			result = append(result, map[string]any{"task": taskID})
			continue
		}
		for _, item := range metrics {
			entry, _ := item.(map[string]any)
			request := map[string]any{"task": taskID}
			if metric, ok := entry["metric"]; ok {
				request["metric"] = metric
			}
			if variants, ok := entry["variants"]; ok {
				request["variants"] = variants
			}
			result = append(result, request)
		}
	}
	return result
}

func intValue(value any, fallback int64) int64 {
	switch v := value.(type) {
	case int:
		return int64(v)
	case int64:
		return v
	case float64:
		return int64(v)
	case jsonNumber:
		n, _ := v.Int64()
		return n
	}
	return fallback
}

type jsonNumber interface {
	Int64() (int64, error)
}

func boolValue(value any) bool {
	return boolValueDefault(value, false)
}

func boolValueDefault(value any, fallback bool) bool {
	if b, ok := value.(bool); ok {
		return b
	}
	return fallback
}
