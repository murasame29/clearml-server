package eventmetric

import (
	"fmt"
	"strconv"
	"strings"
)

// MetricVariant restricts events to a metric and optionally to some of its variants.
type MetricVariant struct {
	Metric   string
	Variants []string
}

// MetricVariants is an ordered metric filter. An empty value means no filter.
type MetricVariants []MetricVariant

type taskMetric struct {
	Task     string
	Metric   *string
	Variants []string
}

// reader extracts typed fields from request data and remembers the first error.
type reader struct {
	data obj
	err  *apiError
}

func newReader(data map[string]any) *reader {
	if data == nil {
		data = obj{}
	}
	return &reader{data: data}
}

func (r *reader) fail(format string, args ...any) {
	if r.err == nil {
		r.err = validationError(fmt.Sprintf(format, args...))
	}
}

func (r *reader) has(name string) bool {
	v, ok := r.data[name]
	return ok && v != nil
}

func (r *reader) str(name string, required bool) string {
	v, ok := r.data[name]
	if !ok || v == nil {
		if required && r.err == nil {
			r.err = validationError(fmt.Sprintf("field '%s' is required", name))
		}
		return ""
	}
	s, isString := v.(string)
	if !isString {
		r.fail("field '%s' should be a string", name)
		return ""
	}
	return s
}

func (r *reader) optString(name string) *string {
	if !r.has(name) {
		return nil
	}
	s := r.str(name, false)
	return &s
}

func (r *reader) boolean(name string, def bool) bool {
	v, ok := r.data[name]
	if !ok || v == nil {
		return def
	}
	switch b := v.(type) {
	case bool:
		return b
	case string:
		if parsed, err := strconv.ParseBool(strings.TrimSpace(b)); err == nil {
			return parsed
		}
	}
	r.fail("field '%s' should be a boolean", name)
	return def
}

func (r *reader) integer(name string, def int64) int64 {
	v, ok := r.data[name]
	if !ok || v == nil {
		return def
	}
	if i, ok := asInt(v); ok {
		return i
	}
	r.fail("field '%s' should be an integer", name)
	return def
}

func (r *reader) optInteger(name string) *int64 {
	if !r.has(name) {
		return nil
	}
	v := r.integer(name, 0)
	return &v
}

func (r *reader) intRange(name string, def, min, max int64) int64 {
	v := r.integer(name, def)
	if r.has(name) && (v < min || v > max) {
		r.fail("field '%s' should be between %d and %d", name, min, max)
	}
	return v
}

func (r *reader) strList(name string) []string {
	v, ok := r.data[name]
	if !ok || v == nil {
		return nil
	}
	items, ok := v.([]any)
	if !ok {
		if strs, isStrs := v.([]string); isStrs {
			return strs
		}
		r.fail("field '%s' should be a list", name)
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		s, isString := item.(string)
		if !isString {
			r.fail("field '%s' should contain strings", name)
			return nil
		}
		out = append(out, s)
	}
	return out
}

func (r *reader) objects(name string) []obj {
	v, ok := r.data[name]
	if !ok || v == nil {
		return nil
	}
	items, ok := v.([]any)
	if !ok {
		r.fail("field '%s' should be a list", name)
		return nil
	}
	out := make([]obj, 0, len(items))
	for _, item := range items {
		m, isMap := item.(map[string]any)
		if !isMap {
			r.fail("field '%s' should contain objects", name)
			return nil
		}
		out = append(out, m)
	}
	return out
}

func parseMetricVariant(item obj) (MetricVariant, *apiError) {
	sub := newReader(item)
	mv := MetricVariant{Metric: sub.str("metric", true), Variants: sub.strList("variants")}
	return mv, sub.err
}

// metricVariants reads a list of {metric, variants} objects. Later entries replace earlier ones.
func (r *reader) metricVariants(name string) MetricVariants {
	items := r.objects(name)
	if r.err != nil {
		return nil
	}
	var out MetricVariants
	index := map[string]int{}
	for _, item := range items {
		mv, err := parseMetricVariant(item)
		if err != nil {
			r.err = err
			return nil
		}
		if i, ok := index[mv.Metric]; ok {
			out[i] = mv
			continue
		}
		index[mv.Metric] = len(out)
		out = append(out, mv)
	}
	return out
}

// tasks reads a task id list that may also be sent as a comma separated string.
func (r *reader) tasks(name string, minItems, maxItems int) []string {
	var out []string
	if s, ok := r.data[name].(string); ok {
		for part := range strings.SplitSeq(s, ",") {
			out = append(out, strings.TrimSpace(part))
		}
	} else {
		out = r.strList(name)
	}
	if r.err == nil && (len(out) < minItems || (maxItems > 0 && len(out) > maxItems)) {
		r.fail("field '%s' should contain at least %d items", name, minItems)
	}
	return out
}

func (r *reader) taskMetrics(name string) []taskMetric {
	items := r.objects(name)
	if r.err != nil {
		return nil
	}
	if len(items) == 0 {
		r.fail("field '%s' should contain at least 1 items", name)
		return nil
	}
	out := make([]taskMetric, 0, len(items))
	for _, item := range items {
		sub := newReader(item)
		tm := taskMetric{Task: sub.str("task", true), Metric: sub.optString("metric"), Variants: sub.strList("variants")}
		if sub.err != nil {
			r.err = sub.err
			return nil
		}
		out = append(out, tm)
	}
	return out
}

func (r *reader) scalarKey(name string, def scalarKeyName) scalarKeyName {
	v, ok := r.data[name]
	if !ok || v == nil {
		return def
	}
	s, isString := v.(string)
	if !isString || !validScalarKey(s) {
		r.fail("field '%s' should be one of: iter, timestamp, iso_time", name)
		return def
	}
	return scalarKeyName(s)
}

func (r *reader) eventType(name string, def EventType, required bool) EventType {
	v, ok := r.data[name]
	if !ok || v == nil {
		if required {
			r.fail("field '%s' is required", name)
		}
		return def
	}
	s, isString := v.(string)
	if isString {
		switch et := EventType(s); et {
		case EventTypeScalar, EventTypeVector, EventTypeImage, EventTypePlot, EventTypeLog, EventTypeAll:
			return et
		}
	}
	r.fail("field '%s' has an invalid event type", name)
	return def
}

func (r *reader) order(name string, def string) string {
	v, ok := r.data[name]
	if !ok || v == nil {
		return def
	}
	if s, isString := v.(string); isString && (s == "asc" || s == "desc") {
		return s
	}
	r.fail("field '%s' should be one of: asc, desc", name)
	return def
}

// taskMetricSet is the per-task metric filter of the metric events requests.
type taskMetricSet struct {
	Task    string
	AllAny  bool
	Metrics MetricVariants
}

// buildTaskMetrics mirrors _task_metrics_dict_from_request: a null metric clears the task filter.
func buildTaskMetrics(items []taskMetric) []taskMetricSet {
	var out []taskMetricSet
	index := map[string]int{}
	for _, tm := range items {
		i, ok := index[tm.Task]
		if !ok {
			i = len(out)
			index[tm.Task] = i
			out = append(out, taskMetricSet{Task: tm.Task})
		}
		set := &out[i]
		if tm.Metric == nil {
			set.AllAny = true
			continue
		}
		replaced := false
		for j := range set.Metrics {
			if set.Metrics[j].Metric == *tm.Metric {
				set.Metrics[j].Variants = tm.Variants
				replaced = true
			}
		}
		if !replaced {
			set.Metrics = append(set.Metrics, MetricVariant{Metric: *tm.Metric, Variants: tm.Variants})
		}
	}
	for i := range out {
		if out[i].AllAny {
			out[i].Metrics = nil
		}
	}
	return out
}
