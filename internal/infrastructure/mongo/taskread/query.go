package taskread

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/taskread/contract"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// Task query options (database/model/task/task.py get_all_query_options).
var (
	taskListFields     = []string{"id", "user", "tags", "system_tags", "type", "status", "project", "parent", "hyperparams.*", "execution.queue", "models.input.model"}
	taskRangeFields    = []string{"created", "started", "active_duration", "last_metrics.*", "last_iteration"}
	taskDatetimeFields = []string{"status_changed", "last_update", "last_change"}
	taskPatternFields  = []string{"name", "comment", "report"}
	taskPlainFields    = []string{"runtime.*"}
)

var datetimeTaskFields = map[string]bool{
	"created": true, "started": true, "completed": true, "published": true, "status_changed": true,
	"last_update": true, "last_change": true, "last_worker_report": true,
}

var accessRegex = regexp.MustCompile(`^(>=|>|<=|<)?(?s:(.*))$`)

var accessModifier = map[string]string{">=": "gte", ">": "gt", "<=": "lte", "<": "lt"}

// popMatching ports GetMixin._pop_matching_params (None values are dropped).
func popMatching(patterns []string, params map[string]any) map[string]any {
	fields := map[string]struct{}{}
	for _, pattern := range patterns {
		if strings.HasSuffix(pattern, "*") {
			prefix := pattern[:len(pattern)-1]
			for f := range params {
				if strings.HasPrefix(f, prefix) {
					fields[f] = struct{}{}
				}
			}
		} else if _, ok := params[pattern]; ok {
			fields[pattern] = struct{}{}
		}
	}
	out := map[string]any{}
	for f := range fields {
		val := params[f]
		delete(params, f)
		if val != nil {
			out[f] = val
		}
	}
	return out
}

func tryConvertNumeric(v any) any {
	conv := func(s string) any {
		if f, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil {
			return f
		}
		return s
	}
	switch t := v.(type) {
	case string:
		return conv(t)
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			if s, ok := item.(string); ok {
				out[i] = conv(s)
			} else {
				out[i] = item
			}
		}
		return out
	}
	return v
}

var datetimeLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02T15:04:05.999999999",
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02T15:04Z07:00",
	"2006-01-02T15:04",
	"2006-01-02 15:04",
	"2006-01-02",
	"2006/01/02",
	"20060102T150405",
	"20060102",
}

func parseDateTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range datetimeLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// coerceQueryValue converts values the way mongoengine field.prepare_query_value does for typed fields.
func coerceQueryValue(field string, v any) any {
	if !datetimeTaskFields[field] {
		return v
	}
	if s, ok := v.(string); ok {
		if t, parsed := parseDateTime(s); parsed {
			return t
		}
	}
	return v
}

// rangeFieldQuery ports GetMixin.get_range_field_query.
func rangeFieldQuery(field string, data any) (bson.M, error) {
	list, ok := data.([]any)
	if !ok || len(list) != 2 {
		return nil, contract.ValidationError("Min and max values should be specified for range field " + field)
	}
	minVal, maxVal := list[0], list[1]
	if minVal == nil && maxVal == nil {
		return nil, contract.ValidationError("At least one of min or max values should be provided for field " + field)
	}
	cond := bson.M{}
	if minVal != nil {
		cond["$gte"] = coerceQueryValue(field, minVal)
	}
	if maxVal != nil {
		cond["$lte"] = coerceQueryValue(field, maxVal)
	}
	q := bson.M{fieldPath(field): cond}
	if minVal == nil {
		q = combine(opOr, q, bson.M{fieldPath(field): nil})
	}
	return q, nil
}

// datesQuery ports GetMixin._get_dates_query.
func datesQuery(field string, data any) (bson.M, error) {
	list, ok := data.([]any)
	if !ok {
		list = []any{data}
	}
	if len(list) == 2 {
		simple := true
		for _, d := range list {
			if d == nil {
				continue
			}
			s, isStr := d.(string)
			if !isStr {
				return nil, errParsingDates
			}
			for mod := range accessModifier {
				if strings.HasPrefix(s, mod) {
					simple = false
				}
			}
		}
		if simple {
			return rangeFieldQuery(field, list)
		}
	}
	conds := bson.M{}
	for _, d := range list {
		s, isStr := d.(string)
		if !isStr {
			return nil, errParsingDates
		}
		m := accessRegex.FindStringSubmatch(s)
		t, parsed := parseDateTime(m[2])
		if !parsed {
			continue
		}
		op := "$eq"
		if mod, found := accessModifier[m[1]]; found {
			op = "$" + mod
		}
		conds[op] = t
	}
	if len(conds) == 0 {
		return bson.M{}, nil
	}
	return bson.M{fieldPath(field): conds}, nil
}

var errParsingDates = contract.FieldsValueError("failed parsing query field")

type multiFieldParams struct {
	fields   []string
	pattern  *string
	datetime any
}

func parseMultiField(value any) (multiFieldParams, bool) {
	m, ok := value.(map[string]any)
	if !ok {
		return multiFieldParams{}, false
	}
	var p multiFieldParams
	rawFields, ok := m["fields"].([]any)
	if !ok {
		return multiFieldParams{}, false
	}
	for _, f := range rawFields {
		s, isStr := f.(string)
		if !isStr {
			return multiFieldParams{}, false
		}
		p.fields = append(p.fields, s)
	}
	if pat, has := m["pattern"]; has && pat != nil {
		s, isStr := pat.(string)
		if !isStr {
			return multiFieldParams{}, false
		}
		p.pattern = &s
	}
	if dt, has := m["datetime"]; has && dt != nil {
		p.datetime = dt
	}
	if (p.pattern == nil) == (p.datetime == nil) {
		return multiFieldParams{}, false
	}
	return p, true
}

func isDatetimeField(f string) bool {
	for _, d := range taskDatetimeFields {
		if d == f {
			return true
		}
	}
	return false
}

// buildTaskFilter ports GetMixin._prepare_query_no_company for the Task query options.
func buildTaskFilter(rawParams map[string]any) (bson.M, error) {
	params := make(map[string]any, len(rawParams))
	for k, v := range rawParams {
		if strings.HasPrefix(k, "last_metrics.") {
			v = tryConvertNumeric(v)
		}
		params[k] = v
	}
	var parts []bson.M
	add := func(q bson.M) {
		if len(q) > 0 {
			parts = append(parts, q)
		}
	}
	plain := bson.M{}

	filters := map[string]any{}
	if f, present := params["filters"]; present {
		delete(params, "filters")
		m, ok := f.(map[string]any)
		if !ok {
			return nil, contract.FieldsValueError("invalid value type, string expected",
				contract.KV{Key: "field", Value: pyStr(f)}, contract.KV{Key: "value", Value: pyStr(f)})
		}
		filters = m
	}

	for _, field := range taskPatternFields {
		pattern, ok := params[field]
		delete(params, field)
		if ok && truthyValue(pattern) {
			plain[field] = bson.Regex{Pattern: pyStr(pattern)}
		}
	}

	fromFilters := popMatching(taskListFields, filters)
	for _, field := range sortedKeys(fromFilters) {
		q, err := listFilterQuery(field, fromFilters[field])
		if err != nil {
			return nil, err
		}
		add(q)
		delete(params, field)
	}
	listParams := popMatching(taskListFields, params)
	for _, field := range sortedKeys(listParams) {
		q, err := listFieldQuery(field, listParams[field])
		if err != nil {
			return nil, err
		}
		add(q)
	}

	rangeParams := popMatching(taskRangeFields, params)
	for _, field := range sortedKeys(rangeParams) {
		q, err := rangeFieldQuery(field, rangeParams[field])
		if err != nil {
			return nil, err
		}
		add(q)
	}

	for field, data := range popMatching(taskPlainFields, params) {
		plain[field] = data
	}

	for _, field := range taskDatetimeFields {
		data, ok := params[field]
		delete(params, field)
		if !ok || data == nil {
			continue
		}
		q, err := datesQuery(field, data)
		if err != nil {
			return nil, parsingError(err, field)
		}
		add(q)
	}

	for _, field := range sortedKeys(params) {
		var op string
		var isAny bool
		switch field {
		case "_any_", "_or_":
			op, isAny = opOr, true
		case "_all_", "_and_":
			op, isAny = opAnd, true
		}
		if !isAny {
			continue
		}
		data, ok := parseMultiField(params[field])
		if !ok {
			return nil, contract.FieldsValueError("failed parsing query field",
				contract.KV{Key: "error", Value: "incorrect field format: field=" + field},
				contract.KV{Key: "field", Value: field})
		}
		if len(data.fields) == 0 {
			continue
		}
		var q bson.M
		if data.pattern != nil {
			q = bson.M{}
			for _, f := range data.fields {
				q = combine(op, q, bson.M{fieldPath(f): bson.Regex{Pattern: *data.pattern, Options: "i"}})
			}
		} else {
			var dateFields []string
			for _, f := range data.fields {
				if isDatetimeField(f) {
					dateFields = append(dateFields, f)
				}
			}
			if len(dateFields) == 0 {
				continue
			}
			q = bson.M{}
			for _, f := range dateFields {
				dq, err := datesQuery(f, data.datetime)
				if err != nil {
					return nil, parsingError(err, field)
				}
				q = combine(op, q, dq)
			}
		}
		add(q)
	}

	add(plain)
	return combine(opAnd, parts...), nil
}

func parsingError(err error, field string) error {
	if _, ok := err.(*contract.Error); ok && err != errParsingDates {
		return err
	}
	return contract.FieldsValueError("failed parsing query field",
		contract.KV{Key: "error", Value: "unsupported value"}, contract.KV{Key: "field", Value: field})
}

func truthyValue(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case string:
		return t != ""
	case bool:
		return t
	case float64:
		return t != 0
	}
	return true
}
