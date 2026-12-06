package organization

import (
	"fmt"
	"github.com/clearml/clearml-server/internal/model/apierr"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Options mirrors GetMixin.QueryParameterOptions. Names ending with * match by prefix.
type Options struct {
	PatternFields  []string
	ListFields     []string
	RangeFields    []string
	DatetimeFields []string
	Fields         []string
}

var (
	TaskOptions = Options{
		ListFields: []string{"id", "user", "tags", "system_tags", "type", "status", "project", "parent",
			"hyperparams.*", "execution.queue", "models.input.model"},
		RangeFields:    []string{"created", "started", "active_duration", "last_metrics.*", "last_iteration"},
		DatetimeFields: []string{"status_changed", "last_update", "last_change"},
		PatternFields:  []string{"name", "comment", "report"},
		Fields:         []string{"runtime.*"},
	}
	ModelOptions = Options{
		PatternFields: []string{"name", "comment"},
		Fields:        []string{"ready"},
		ListFields: []string{"tags", "system_tags", "framework", "uri", "id", "user", "project", "task",
			"parent", "metadata.*"},
		RangeFields:    []string{"created", "last_metrics.*", "last_iteration"},
		DatetimeFields: []string{"last_update", "last_change"},
	}
	ProjectOptions = Options{
		PatternFields: []string{"name", "basename", "description"},
		ListFields:    []string{"tags", "system_tags", "id", "parent", "path"},
		RangeFields:   []string{"last_update"},
	}
)

var dateFields = map[string]bool{
	"created": true, "started": true, "completed": true, "published": true,
	"last_update": true, "last_change": true, "status_changed": true,
}

// DBField maps an API field path to its Mongo path.
func DBField(f string) string {
	if f == "id" {
		return "_id"
	}
	return f
}

func matchFields(patterns []string, params map[string]any) map[string]any {
	out := map[string]any{}
	for _, p := range patterns {
		if prefix, ok := strings.CutSuffix(p, "*"); ok {
			for k := range params {
				if strings.HasPrefix(k, prefix) {
					out[k] = nil
				}
			}
		} else if _, ok := params[p]; ok {
			out[p] = nil
		}
	}
	for k := range out {
		v := params[k]
		delete(params, k)
		if v == nil {
			delete(out, k)
			continue
		}
		out[k] = v
	}
	return out
}

func and(clauses ...bson.M) bson.M {
	var nz []bson.M
	for _, c := range clauses {
		if inner, ok := c["$and"].([]bson.M); ok && len(c) == 1 {
			nz = append(nz, inner...)
		} else if len(c) > 0 {
			nz = append(nz, c)
		}
	}
	switch len(nz) {
	case 0:
		return bson.M{}
	case 1:
		return nz[0]
	}
	return bson.M{"$and": nz}
}

func or(clauses ...bson.M) bson.M {
	var nz []bson.M
	for _, c := range clauses {
		if len(c) > 0 {
			nz = append(nz, c)
		}
	}
	switch len(nz) {
	case 0:
		return bson.M{}
	case 1:
		return nz[0]
	}
	return bson.M{"$or": nz}
}

func combine(isAnd bool, clauses ...bson.M) bson.M {
	if isAnd {
		return and(clauses...)
	}
	return or(clauses...)
}

// PermQuery limits results to the company (and public) entities.
func PermQuery(company string, allowPublic bool) bson.M {
	if allowPublic {
		ids := []string{company}
		if company != "" {
			ids = append(ids, "")
		}
		return bson.M{"company": bson.M{"$in": ids}}
	}
	return bson.M{"company": company}
}

// BuildQuery ports GetMixin.prepare_query. params is consumed.
func BuildQuery(company string, params map[string]any, opts Options, allowPublic bool) (query bson.M, err error) {
	perm := PermQuery(company, allowPublic)
	q, err := buildParamsQuery(params, opts)
	if err != nil {
		return nil, err
	}
	return and(q, perm), nil
}

func buildParamsQuery(in map[string]any, opts Options) (query bson.M, err error) {
	if len(in) == 0 {
		return bson.M{}, nil
	}
	params := make(map[string]any, len(in))
	for k, v := range in {
		if strings.HasPrefix(k, "last_metrics.") {
			v = tryConvertNumeric(v)
		}
		params[k] = v
	}
	var field string
	defer func() {
		if r := recover(); r != nil {
			err = apierr.FieldsValueError.New("failed parsing query field", appendField(field, "error", fmt.Sprint(r))...)
		}
	}()
	fail := func(e error) { panic(e.Error()) }

	var filters map[string]any
	if f, ok := params["filters"]; ok {
		delete(params, "filters")
		if f != nil {
			m, ok := f.(map[string]any)
			if !ok {
				return nil, apierr.FieldsValueError.New("invalid value type, string expected", "field", f, "value", fmt.Sprint(f))
			}
			filters = m
		}
	}
	var clauses []bson.M
	for _, f := range opts.PatternFields {
		pattern := params[f]
		delete(params, f)
		if s, ok := pattern.(string); ok && s != "" {
			clauses = append(clauses, bson.M{DBField(f): bson.M{"$regex": s}})
		}
	}
	for f, data := range matchFields(opts.ListFields, filters) {
		field = f
		delete(params, f)
		c, e := ListFilterQuery(f, data)
		if e != nil {
			return nil, e
		}
		clauses = append(clauses, c)
	}
	for f, data := range matchFields(opts.ListFields, params) {
		field = f
		c, e := ListFieldQuery(f, data)
		if e != nil {
			return nil, e
		}
		clauses = append(clauses, c)
	}
	for f, data := range matchFields(opts.RangeFields, params) {
		field = f
		c, e := RangeFieldQuery(f, data)
		if e != nil {
			return nil, e
		}
		clauses = append(clauses, c)
	}
	for f, data := range matchFields(opts.Fields, params) {
		clauses = append(clauses, bson.M{DBField(f): data})
	}
	for _, f := range opts.DatetimeFields {
		data, ok := params[f]
		delete(params, f)
		if !ok || data == nil {
			continue
		}
		field = f
		c, e := datesQuery(f, data)
		if e != nil {
			fail(e)
		}
		clauses = append(clauses, c)
	}
	for f, value := range params {
		isAny := f == "_any_" || f == "_or_"
		isAll := f == "_all_" || f == "_and_"
		if !isAny && !isAll {
			continue
		}
		field = f
		c, e := multiFieldQuery(value, isAll, opts)
		if e != nil {
			return nil, e
		}
		clauses = append(clauses, c)
	}
	return and(clauses...), nil
}

func appendField(field string, kv ...any) []any {
	if field == "" {
		return kv
	}
	return append(kv, "field", field)
}

func multiFieldQuery(value any, isAll bool, opts Options) (bson.M, error) {
	m, ok := value.(map[string]any)
	bad := apierr.FieldsValueError.New("incorrect field format", "field", "_any_")
	if !ok {
		return nil, bad
	}
	fields := stringList(m["fields"])
	pattern, hasPattern := m["pattern"]
	dt, hasDT := m["datetime"]
	if hasPattern && pattern == nil {
		hasPattern = false
	}
	if hasDT && dt == nil {
		hasDT = false
	}
	if hasPattern == hasDT {
		return nil, bad
	}
	if len(fields) == 0 {
		return bson.M{}, nil
	}
	var parts []bson.M
	if hasPattern {
		ps, ok := pattern.(string)
		if !ok {
			return nil, bad
		}
		for _, f := range fields {
			parts = append(parts, bson.M{DBField(f): bson.M{"$regex": ps, "$options": "i"}})
		}
		return combine(isAll, parts...), nil
	}
	for _, f := range fields {
		if !contains(opts.DatetimeFields, f) {
			continue
		}
		c, err := datesQuery(f, dt)
		if err != nil {
			return nil, err
		}
		parts = append(parts, c)
	}
	if len(parts) == 0 {
		return bson.M{}, nil
	}
	return combine(isAll, parts...), nil
}

func contains(list []string, s string) bool {
	return slices.Contains(list, s)
}

func tryConvertNumeric(v any) any {
	conv := func(s string) any {
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return f
		}
		return s
	}
	switch t := v.(type) {
	case string:
		return conv(t)
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			if s, ok := x.(string); ok {
				out[i] = conv(s)
			} else {
				out[i] = x
			}
		}
		return out
	}
	return v
}

// ParseDateTime parses ClearML API date-time strings (dates, ISO 8601, with optional zone).
func ParseDateTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	layouts := []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02"}
	for _, l := range layouts {
		if t, err := time.Parse(l, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid date-time %q", s)
}

func fieldValue(field string, v any) (any, error) {
	if s, ok := v.(string); ok && dateFields[field] {
		return ParseDateTime(s)
	}
	return v, nil
}

// RangeFieldQuery ports get_range_field_query.
func RangeFieldQuery(field string, data any) (bson.M, error) {
	list, ok := data.([]any)
	if !ok || len(list) != 2 {
		return nil, apierr.ValidationError.New(fmt.Sprintf("Min and max values should be specified for range field %s", field))
	}
	minV, maxV := list[0], list[1]
	if minV == nil && maxV == nil {
		return nil, apierr.ValidationError.New(fmt.Sprintf("At least one of min or max values should be provided for field %s", field))
	}
	cond := bson.M{}
	for op, v := range map[string]any{"$gte": minV, "$lte": maxV} {
		if v == nil {
			continue
		}
		cv, err := fieldValue(field, v)
		if err != nil {
			return nil, err
		}
		cond[op] = cv
	}
	q := bson.M{DBField(field): cond}
	if minV == nil {
		return or(q, bson.M{DBField(field): nil}), nil
	}
	return q, nil
}

var accessRegex = regexp.MustCompile(`^(?P<prefix>>=|<=|<|>)?(?P<value>.*)$`)
var accessOps = map[string]string{">=": "$gte", ">": "$gt", "<=": "$lte", "<": "$lt"}

func datesQuery(field string, data any) (bson.M, error) {
	list, ok := data.([]any)
	if !ok {
		list = []any{data}
	}
	if len(list) == 2 {
		plain := true
		for _, d := range list {
			if s, ok := d.(string); ok && accessRegex.FindStringSubmatch(s)[1] != "" {
				plain = false
			}
		}
		if plain {
			return RangeFieldQuery(field, list)
		}
	}
	cond := bson.M{}
	for _, d := range list {
		s, ok := d.(string)
		if !ok {
			continue
		}
		m := accessRegex.FindStringSubmatch(s)
		t, err := ParseDateTime(m[2])
		if err != nil {
			continue
		}
		if op := accessOps[m[1]]; op != "" {
			cond[op] = t
		} else {
			return bson.M{DBField(field): t}, nil
		}
	}
	if len(cond) == 0 {
		return bson.M{}, nil
	}
	return bson.M{DBField(field): cond}, nil
}

const opPrefix = "__$"

// ListFieldQuery ports get_list_field_query (including the __$not/__$all/__$any operators).
func ListFieldQuery(field string, data any) (bson.M, error) {
	list, ok := data.([]any)
	if !ok {
		list = []any{data}
	}
	const (
		legacy    = true
		defaultOp = "or"
	)
	var (
		globalOp    string
		allowEmpty  bool
		support     = legacy
		context     = defaultOp
		actions     = map[string][]string{}
		actionOrder []string
		unary       bool
	)
	modifiers := map[string]map[bool]string{
		"and": {true: "all", false: "nin"},
		"or":  {true: "in", false: "nin"},
	}
	for _, item := range list {
		if item == nil {
			unary = false
			if globalOp == "" {
				globalOp = "and"
			}
			allowEmpty = true
			continue
		}
		s, ok := item.(string)
		if !ok {
			return nil, apierr.FieldsValueError.New("invalid value type, string expected", "field", field, "value", fmt.Sprint(item))
		}
		if s == opPrefix+"nop" {
			unary = false
			if globalOp == "" {
				globalOp = "and"
			}
			context, support = defaultOp, legacy
			continue
		}
		include := true
		if strings.HasPrefix(s, opPrefix) {
			if unary {
				return nil, apierr.FieldsValueError.New("Value is expected after", "field", field, "operator", opPrefix+"not")
			}
			switch s {
			case opPrefix + "not":
				unary = true
			case opPrefix + "all", opPrefix + "and":
				context, support = "and", false
				if globalOp == "" {
					globalOp = "and"
				}
			case opPrefix + "any", opPrefix + "or":
				context, support = "or", false
				if globalOp == "" {
					globalOp = "or"
				}
			default:
				return nil, apierr.FieldsValueError.New("Unsupported operator", "field", field, "operator", s)
			}
			continue
		}
		if globalOp == "" {
			globalOp = "and"
		}
		if !unary && support && strings.HasPrefix(s, "-") {
			s = s[1:]
			if s == "" {
				return nil, apierr.FieldsValueError.New("Missing value after the exclude prefix -", "field", field, "value", s)
			}
			include = false
		} else if unary {
			include, unary = false, false
		}
		mod := modifiers[context][include]
		if _, seen := actions[mod]; !seen {
			actionOrder = append(actionOrder, mod)
		}
		actions[mod] = append(actions[mod], s)
	}
	if unary {
		return nil, apierr.FieldsValueError.New("Value is expected after", "operator", opPrefix+"not")
	}
	if globalOp == "" {
		globalOp = "and"
	}
	dbField := DBField(field)
	var queries []bson.M
	for _, mod := range actionOrder {
		queries = append(queries, bson.M{dbField: bson.M{"$" + mod: uniq(actions[mod])}})
	}
	q := combine(globalOp == "and", queries...)
	if !allowEmpty {
		return q, nil
	}
	return or(q, bson.M{dbField: bson.M{"$exists": false}}, bson.M{dbField: bson.A{}}, bson.M{dbField: nil}), nil
}

func uniq(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// ListFilterQuery ports get_list_filter_query (the "filters" request parameter).
func ListFilterQuery(field string, data any) (bson.M, error) {
	m, ok := data.(map[string]any)
	if !ok {
		return nil, apierr.ValidationError.New("invalid filter for field, dictionary expected", "field", field, "value", fmt.Sprint(data))
	}
	if len(m) == 0 {
		return bson.M{}, nil
	}
	op := "and"
	if v, ok := m["op"]; ok && v != nil {
		op, _ = v.(string)
		if op != "and" && op != "or" {
			return nil, apierr.ValidationError.New("", "field", field,
				"value", fmt.Sprintf("Invalid list query filter operator: %v. Should be one of ['and', 'or']", v))
		}
	}
	for k := range m {
		if k != "any" && k != "all" && k != "op" {
			return nil, apierr.ValidationError.New("", "field", field, "value", fmt.Sprintf("unexpected keyword argument '%s'", k))
		}
	}
	dbField := DBField(field)
	var queries []bson.M
	for _, part := range []struct {
		name  string
		isAnd bool
	}{{"any", false}, {"all", true}} {
		cond, ok := m[part.name].(map[string]any)
		if !ok {
			continue
		}
		var ops []bson.M
		for _, side := range []struct {
			key     string
			include bool
		}{{"include", true}, {"exclude", false}} {
			vals := uniq(stringList(cond[side.key]))
			hasNone := false
			if raw, ok := cond[side.key].([]any); ok {
				for _, x := range raw {
					if x == nil {
						hasNone = true
					}
				}
			}
			if hasNone {
				if side.include {
					ops = append(ops, bson.M{dbField: bson.M{"$size": 0}})
				} else {
					ops = append(ops, bson.M{dbField: bson.M{"$not": bson.M{"$size": 0}}})
				}
			}
			if len(vals) == 0 {
				continue
			}
			switch {
			case !part.isAnd && side.include:
				ops = append(ops, bson.M{dbField: bson.M{"$in": vals}})
			case !part.isAnd:
				ops = append(ops, bson.M{dbField: bson.M{"$not": bson.M{"$all": vals}}})
			case side.include:
				ops = append(ops, bson.M{dbField: bson.M{"$all": vals}})
			default:
				ops = append(ops, bson.M{dbField: bson.M{"$nin": vals}})
			}
		}
		if len(ops) > 0 {
			queries = append(queries, combine(part.isAnd, ops...))
		}
	}
	return combine(op == "and", queries...), nil
}
