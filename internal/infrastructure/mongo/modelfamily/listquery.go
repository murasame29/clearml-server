package modelfamily

import (
	"errors"
	"fmt"
	app "github.com/clearml/clearml-server/internal/application/modelfamily"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	opPrefix      = "__$"
	opNot         = "__$not"
	opReset       = "__$nop"
	opAnd         = "$and"
	opOr          = "$or"
	defaultGlobal = opAnd
)

var (
	patternFields  = []string{"name", "comment"}
	equalityFields = []string{"ready"}
	listFields     = []string{"tags", "system_tags", "framework", "uri", "id", "user", "project", "task", "parent", "metadata.*"}
	rangeFields    = []string{"created", "last_metrics.*", "last_iteration"}
	datetimeFields = []string{"last_update", "last_change"}
	dateTypedField = map[string]bool{"created": true, "last_update": true, "last_change": true}

	modelFields = []string{
		"id", "name", "parent", "project", "created", "task", "comment", "tags", "system_tags", "uri",
		"framework", "design", "labels", "ready", "last_update", "last_change", "last_changed_by",
		"ui_cache", "company_origin", "metadata", "last_iteration", "last_metrics", "unique_metrics",
		"company", "user",
	}
	excludeByDefault = []string{"ui_cache", "company_origin", "unique_metrics"}
	arrayFields      = map[string]bool{"tags": true, "system_tags": true, "unique_metrics": true}
	stringFields     = map[string]bool{"id": true, "name": true, "parent": true, "project": true, "task": true, "comment": true,
		"uri": true, "framework": true, "last_changed_by": true, "company_origin": true, "company": true, "user": true}
	referenceFields = map[string]string{"company": "company", "user": "user", "parent": "model", "project": "project", "task": "task"}
)

func dbField(name string) string {
	if name == "id" {
		return "_id"
	}
	return name
}

func matchesPattern(pattern, field string) bool {
	if before, ok := strings.CutSuffix(pattern, "*"); ok {
		return strings.HasPrefix(field, before)
	}
	return pattern == field
}

type kvPair struct {
	key string
	val any
}

// popMatching removes and returns the non-nil params matching the patterns, ordered by key.
func popMatching(patterns []string, params map[string]any) []kvPair {
	var keys []string
	for field := range params {
		for _, p := range patterns {
			if matchesPattern(p, field) {
				keys = append(keys, field)
				break
			}
		}
	}
	sort.Strings(keys)
	var out []kvPair
	for _, k := range keys {
		v := params[k]
		delete(params, k)
		if v != nil {
			out = append(out, kvPair{k, v})
		}
	}
	return out
}

func toStringSlice(data any) []any {
	if list, ok := data.([]any); ok {
		return list
	}
	if list, ok := data.([]string); ok {
		out := make([]any, len(list))
		for i, s := range list {
			out[i] = s
		}
		return out
	}
	return []any{data}
}

func uniqueValues(values []any) []any {
	seen := map[any]bool{}
	var out []any
	for _, v := range values {
		if seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// listFieldQuery ports GetMixin.get_list_field_query including the legacy "-" exclusion prefix.
func listFieldQuery(field string, raw any) (bson.D, error) {
	data := toStringSlice(raw)
	allowEmpty := false
	globalOp := ""
	actions := map[string][]any{}
	var actionOrder []string
	context := opOr
	legacy := true
	unary := ""
	addValue := func(value string, include bool) {
		modifier := modifierFor(context, include)
		if _, ok := actions[modifier]; !ok {
			actionOrder = append(actionOrder, modifier)
		}
		actions[modifier] = append(actions[modifier], value)
	}
	setGlobal := func(op string) {
		if globalOp == "" {
			globalOp = op
		}
	}
	for _, value := range data {
		if value == nil {
			unary = ""
			setGlobal(defaultGlobal)
			allowEmpty = true
			continue
		}
		str, ok := value.(string)
		if !ok {
			return nil, app.FieldsValueError("invalid value type, string expected", "field", field, "value", fmt.Sprint(value))
		}
		if str == opReset {
			unary = ""
			setGlobal(defaultGlobal)
			context = opOr
			legacy = true
			continue
		}
		if strings.HasPrefix(str, opPrefix) {
			if unary != "" {
				return nil, app.FieldsValueError("Value is expected after", "field", field, "operator", unary)
			}
			if str == opNot {
				unary = str
				continue
			}
			var op string
			switch str {
			case "__$all", "__$and":
				op = opAnd
			case "__$any", "__$or":
				op = opOr
			default:
				return nil, app.FieldsValueError("Unsupported operator", "field", field, "operator", str)
			}
			context = op
			legacy = false
			setGlobal(op)
			continue
		}
		setGlobal(defaultGlobal)
		if unary == "" && legacy && strings.HasPrefix(str, "-") {
			str = str[1:]
			if str == "" {
				return nil, app.FieldsValueError("Missing value after the exclude prefix -", "field", field, "value", str)
			}
			addValue(str, false)
			continue
		}
		addValue(str, unary == "")
		unary = ""
	}
	if unary != "" {
		return nil, app.FieldsValueError("Value is expected after", "operator", unary)
	}
	setGlobal(defaultGlobal)
	path := dbField(field)
	var queries []bson.D
	for _, action := range actionOrder {
		queries = append(queries, bson.D{{Key: path, Value: bson.D{{Key: action, Value: uniqueValues(actions[action])}}}})
	}
	q := combine(globalOp, queries)
	if !allowEmpty {
		return q, nil
	}
	empties := []bson.D{
		{{Key: path, Value: bson.D{{Key: "$exists", Value: false}}}},
		{{Key: path, Value: bson.A{}}},
		{{Key: path, Value: nil}},
	}
	if len(q) > 0 {
		empties = append([]bson.D{q}, empties...)
	}
	return bson.D{{Key: opOr, Value: empties}}, nil
}

func modifierFor(context string, include bool) string {
	if context == opAnd {
		if include {
			return "$all"
		}
		return "$nin"
	}
	if include {
		return "$in"
	}
	return "$nin"
}

func combine(op string, queries []bson.D) bson.D {
	switch len(queries) {
	case 0:
		return nil
	case 1:
		return queries[0]
	}
	return bson.D{{Key: op, Value: queries}}
}

// listFilterQuery ports GetMixin.get_list_filter_query for the "filters" request field.
func listFilterQuery(field string, data any) (bson.D, error) {
	m, ok := data.(map[string]any)
	if !ok {
		return nil, app.ValidationError("invalid filter for field, dictionary expected", "field", field, "value", fmt.Sprint(data))
	}
	op := "and"
	if v, ok := m["op"]; ok {
		s, _ := v.(string)
		if s != "and" && s != "or" {
			return nil, app.ValidationError("", "field", field,
				"value", fmt.Sprintf("Invalid list query filter operator: %v. Should be one of ['and', 'or']", v))
		}
		op = s
	}
	path := dbField(field)
	var queries []bson.D
	for _, group := range []struct {
		key string
		op  string
	}{{"any", opOr}, {"all", opAnd}} {
		raw, ok := m[group.key]
		if !ok || raw == nil {
			continue
		}
		cond, ok := raw.(map[string]any)
		if !ok {
			return nil, app.ValidationError("", "field", field, "value", "filter must be a dictionary")
		}
		var ops []bson.D
		for _, side := range []struct {
			key     string
			include bool
		}{{"include", true}, {"exclude", false}} {
			list, _ := cond[side.key].([]any)
			if len(list) == 0 {
				continue
			}
			vals := uniqueValues(list)
			var rest []any
			for _, v := range vals {
				if v == nil {
					if side.include {
						ops = append(ops, bson.D{{Key: path, Value: bson.D{{Key: "$size", Value: 0}}}})
					} else {
						ops = append(ops, bson.D{{Key: path, Value: bson.D{{Key: "$not", Value: bson.D{{Key: "$size", Value: 0}}}}}})
					}
					continue
				}
				rest = append(rest, v)
			}
			if len(rest) == 0 {
				continue
			}
			ops = append(ops, filterAction(path, group.op, side.include, rest))
		}
		if q := combine(group.op, ops); q != nil {
			queries = append(queries, q)
		}
	}
	filterOp := opAnd
	if op == "or" {
		filterOp = opOr
	}
	return combine(filterOp, queries), nil
}

func filterAction(path, op string, include bool, vals []any) bson.D {
	switch {
	case op == opOr && include:
		return bson.D{{Key: path, Value: bson.D{{Key: "$in", Value: vals}}}}
	case op == opOr:
		return bson.D{{Key: path, Value: bson.D{{Key: "$not", Value: bson.D{{Key: "$all", Value: vals}}}}}}
	case include:
		return bson.D{{Key: path, Value: bson.D{{Key: "$all", Value: vals}}}}
	}
	return bson.D{{Key: path, Value: bson.D{{Key: "$nin", Value: vals}}}}
}

var datePrefixes = []struct{ prefix, op string }{{">=", "$gte"}, {">", "$gt"}, {"<=", "$lte"}, {"<", "$lt"}}

func parseTime(s string) (time.Time, error) {
	layouts := []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05.999999999", "2006-01-02T15:04", "2006-01-02"}
	for _, l := range layouts {
		if t, err := time.Parse(l, strings.TrimSpace(s)); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("unknown string format: %s", s)
}

func fieldValue(field string, v any) (any, error) {
	if dateTypedField[field] {
		if s, ok := v.(string); ok {
			t, err := parseTime(s)
			if err != nil {
				return nil, err
			}
			return bson.NewDateTimeFromTime(t), nil
		}
	}
	return normalizeIn(v), nil
}

func rangeQuery(field string, data any) (bson.D, error) {
	list, ok := data.([]any)
	if !ok || len(list) != 2 {
		return nil, app.ValidationError(fmt.Sprintf("Min and max values should be specified for range field %s", field))
	}
	minVal, maxVal := list[0], list[1]
	if minVal == nil && maxVal == nil {
		return nil, app.ValidationError(fmt.Sprintf("At least one of min or max values should be provided for field %s", field))
	}
	cond := bson.D{}
	for _, b := range []struct {
		op string
		v  any
	}{{"$gte", minVal}, {"$lte", maxVal}} {
		if b.v == nil {
			continue
		}
		v, err := fieldValue(field, b.v)
		if err != nil {
			return nil, err
		}
		cond = append(cond, bson.E{Key: b.op, Value: v})
	}
	q := bson.D{{Key: dbField(field), Value: cond}}
	if minVal == nil {
		q = bson.D{{Key: opOr, Value: []bson.D{q, {{Key: dbField(field), Value: nil}}}}}
	}
	return q, nil
}

func datesQuery(field string, data any) (bson.D, error) {
	list, ok := data.([]any)
	if !ok {
		list = []any{data}
	}
	if len(list) == 2 {
		plain := true
		for _, d := range list {
			s, isStr := d.(string)
			if d == nil {
				continue
			}
			if !isStr {
				return nil, fmt.Errorf("expected string or bytes-like object")
			}
			for _, p := range datePrefixes {
				if strings.HasPrefix(s, p.prefix) {
					plain = false
				}
			}
		}
		if plain {
			return rangeQuery(field, list)
		}
	}
	conds := bson.D{}
	for _, d := range list {
		s, isStr := d.(string)
		if !isStr {
			return nil, fmt.Errorf("expected string or bytes-like object")
		}
		op := ""
		for _, p := range datePrefixes {
			if strings.HasPrefix(s, p.prefix) {
				op = p.op
				s = strings.TrimPrefix(s, p.prefix)
				break
			}
		}
		t, err := parseTime(s)
		if err != nil {
			continue
		}
		key := op
		if key == "" {
			key = "$eq"
		}
		conds = append(conds, bson.E{Key: key, Value: bson.NewDateTimeFromTime(t)})
	}
	if len(conds) == 0 {
		return nil, nil
	}
	return bson.D{{Key: dbField(field), Value: conds}}, nil
}

func fixLastMetrics(field string, v any) any {
	if !strings.HasPrefix(field, "last_metrics.") {
		return v
	}
	conv := func(x any) any {
		if s, ok := x.(string); ok {
			if f, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil {
				return f
			}
		}
		return x
	}
	if list, ok := v.([]any); ok {
		out := make([]any, len(list))
		for i, x := range list {
			out[i] = conv(x)
		}
		return out
	}
	return conv(v)
}

func regexCond(field, pattern string, ignoreCase bool) (bson.D, error) {
	if _, err := regexp.Compile(pattern); err != nil {
		return nil, app.InvalidRegex("", "pattern", pattern)
	}
	r := bson.Regex{Pattern: pattern}
	if ignoreCase {
		r.Options = "i"
	}
	return bson.D{{Key: dbField(field), Value: r}}, nil
}

func multiFieldQuery(key string, value any) (bson.D, error) {
	op := ""
	switch key {
	case "_any_", "_or_":
		op = opOr
	case "_all_", "_and_":
		op = opAnd
	default:
		return nil, nil
	}
	m, ok := value.(map[string]any)
	if !ok {
		return nil, app.ValidationError("incorrect field format", "field", key)
	}
	rawFields, _ := m["fields"].([]any)
	pattern, hasPattern := m["pattern"]
	dt, hasDate := m["datetime"]
	if !hasPattern && !hasDate || hasPattern && hasDate || pattern == nil && dt == nil {
		return nil, app.ValidationError("incorrect field format", "field", key)
	}
	if len(rawFields) == 0 {
		return nil, nil
	}
	var queries []bson.D
	if hasPattern && pattern != nil {
		ps, _ := pattern.(string)
		for _, f := range rawFields {
			name, _ := f.(string)
			q, err := regexCond(name, ps, true)
			if err != nil {
				return nil, err
			}
			queries = append(queries, q)
		}
		return combineKeep(op, queries), nil
	}
	for _, f := range rawFields {
		name, _ := f.(string)
		isDate := false
		for _, d := range datetimeFields {
			isDate = isDate || d == name
		}
		if !isDate {
			continue
		}
		q, err := datesQuery(name, dt)
		if err != nil {
			return nil, err
		}
		if q != nil {
			queries = append(queries, q)
		}
	}
	return combineKeep(op, queries), nil
}

func combineKeep(op string, queries []bson.D) bson.D {
	if len(queries) == 0 {
		return nil
	}
	if len(queries) == 1 {
		return queries[0]
	}
	return bson.D{{Key: op, Value: queries}}
}

// buildFilter ports GetMixin.prepare_query for the Model collection.
func buildFilter(p app.ListParams, searchText string) (bson.D, error) {
	params := map[string]any{}
	for k, v := range p.Params {
		params[k] = fixLastMetrics(k, v)
	}
	var conds []bson.D
	add := func(q bson.D) {
		if len(q) > 0 {
			conds = append(conds, q)
		}
	}
	filters := map[string]any{}
	if raw, ok := params["filters"]; ok {
		delete(params, "filters")
		m, isMap := raw.(map[string]any)
		if !isMap {
			return nil, app.FieldsValueError("invalid value type, string expected", "field", raw, "value", fmt.Sprint(raw))
		}
		filters = m
	}
	for _, f := range patternFields {
		pattern, ok := params[f]
		delete(params, f)
		if !ok {
			continue
		}
		s, isStr := pattern.(string)
		if !isStr {
			if pattern == nil || pattern == false || pattern == 0.0 {
				continue
			}
			return nil, app.FieldsValueError("failed parsing query field", "error", "expected string or bytes-like object", "field", f)
		}
		if s == "" {
			continue
		}
		q, err := regexCond(f, s, false)
		if err != nil {
			return nil, err
		}
		add(q)
	}
	for _, kv := range popMatching(listFields, filters) {
		q, err := listFilterQuery(kv.key, kv.val)
		if err != nil {
			return nil, err
		}
		add(q)
		delete(params, kv.key)
	}
	for _, kv := range popMatching(listFields, params) {
		q, err := listFieldQuery(kv.key, kv.val)
		if err != nil {
			return nil, err
		}
		add(q)
	}
	for _, kv := range popMatching(rangeFields, params) {
		q, err := rangeQuery(kv.key, kv.val)
		if err != nil {
			return nil, wrapQueryErr(err, kv.key)
		}
		add(q)
	}
	for _, kv := range popMatching(equalityFields, params) {
		add(bson.D{{Key: dbField(kv.key), Value: normalizeIn(kv.val)}})
	}
	for _, f := range datetimeFields {
		data, ok := params[f]
		delete(params, f)
		if !ok || data == nil {
			continue
		}
		q, err := datesQuery(f, data)
		if err != nil {
			return nil, wrapQueryErr(err, f)
		}
		add(q)
	}
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		q, err := multiFieldQuery(k, params[k])
		if err != nil {
			return nil, wrapQueryErr(err, k)
		}
		add(q)
	}
	if p.AllowPublic {
		companies := []string{p.Company}
		if p.Company != "" {
			companies = append(companies, "")
		}
		add(bson.D{{Key: "company", Value: bson.D{{Key: "$in", Value: companies}}}})
	} else {
		add(bson.D{{Key: "company", Value: p.Company}})
	}
	if len(p.DeniedProjects) > 0 {
		add(bson.D{{Key: "project", Value: bson.D{{Key: "$nin", Value: p.DeniedProjects}}}})
	}
	if len(p.IDs) > 0 {
		add(bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: p.IDs}}}})
	}
	if searchText != "" {
		add(bson.D{{Key: "$text", Value: bson.D{{Key: "$search", Value: searchText}}}})
	}
	switch len(conds) {
	case 0:
		return bson.D{}, nil
	case 1:
		return conds[0], nil
	}
	return bson.D{{Key: opAnd, Value: conds}}, nil
}

func wrapQueryErr(err error, field string) error {
	if _, ok := errors.AsType[*app.APIError](err); ok {
		return err
	}
	return app.FieldsValueError("failed parsing query field", "error", err.Error(), "field", field)
}
