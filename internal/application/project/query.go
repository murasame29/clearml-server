package project

import (
	"fmt"
	"sort"
	"strings"

	"github.com/clearml/clearml-server/internal/application/project/domain"
)

const (
	opAnd = "and"
	opOr  = "or"

	opPrefix    = "__$"
	resetOp     = "__$nop"
	maxPageSize = 500
)

var (
	patternFields = []string{"name", "basename", "description"}
	listFields    = []string{"tags", "system_tags", "id", "parent", "path"}
	rangeFields   = []string{"last_update"}

	// excludedByDefault lists fields hidden unless explicitly projected.
	excludedByDefault = []string{"company_origin", "logo_blob", "path"}

	projectFields = map[string]bool{
		"id": true, "company": true, "user": true, "name": true, "basename": true, "description": true,
		"created": true, "tags": true, "system_tags": true, "default_output_destination": true,
		"last_update": true, "featured": true, "logo_url": true, "logo_blob": true,
		"company_origin": true, "parent": true, "path": true,
	}
)

// bucket is the parsed form of a list-field filter (NewListFieldBucketHelper).
type bucket struct {
	globalOp   string
	actions    map[string][]string
	order      []string
	allowEmpty bool
}

type term struct {
	op      string
	reset   bool
	include bool
	value   *string
}

func parseBucket(field string, data []any, legacy bool) (*bucket, *apiError) {
	b := &bucket{actions: map[string][]string{}}
	terms, err := nextTerms(field, data, legacy)
	if err != nil {
		return nil, err
	}
	current := opOr
	for _, t := range terms {
		if t.op != "" {
			current = t.op
			if b.globalOp == "" {
				b.globalOp = t.op
			}
			continue
		}
		if b.globalOp == "" {
			b.globalOp = opAnd
		}
		if t.reset {
			current = opOr
			continue
		}
		if t.value == nil {
			b.allowEmpty = true
			continue
		}
		action := bucketModifier(current, t.include)
		if _, ok := b.actions[action]; !ok {
			b.order = append(b.order, action)
		}
		b.actions[action] = append(b.actions[action], *t.value)
	}
	if b.globalOp == "" {
		b.globalOp = opAnd
	}
	return b, nil
}

func bucketModifier(ctx string, include bool) string {
	if ctx == opAnd {
		if include {
			return "all"
		}
		return "nin"
	}
	if include {
		return "in"
	}
	return "nin"
}

func nextTerms(field string, data []any, legacy bool) ([]term, *apiError) {
	var out []term
	unary := ""
	support := legacy
	for _, raw := range data {
		if raw == nil {
			unary = ""
			out = append(out, term{include: true})
			continue
		}
		value, ok := raw.(string)
		if !ok {
			return nil, errFieldsValue("invalid value type, string expected", "field", field, "value", fmt.Sprint(raw))
		}
		if value == resetOp {
			unary = ""
			support = legacy
			out = append(out, term{reset: true})
			continue
		}
		if strings.HasPrefix(value, opPrefix) {
			if unary != "" {
				return nil, errFieldsValue("Value is expected after", "field", field, "operator", unary)
			}
			if value == "__$not" {
				unary = value
				continue
			}
			var op string
			switch value {
			case "__$all", "__$and":
				op = opAnd
			case "__$any", "__$or":
				op = opOr
			default:
				return nil, errFieldsValue("Unsupported operator", "field", field, "operator", value)
			}
			support = false
			out = append(out, term{op: op})
			continue
		}
		if unary == "" && support && strings.HasPrefix(value, "-") {
			value = value[1:]
			if value == "" {
				return nil, errFieldsValue("Missing value after the exclude prefix -", "field", field, "value", value)
			}
			v := value
			out = append(out, term{value: &v, include: false})
			continue
		}
		v := value
		t := term{value: &v, include: true}
		if unary != "" {
			t.include = false
			unary = ""
		}
		out = append(out, t)
	}
	if unary != "" {
		return nil, errFieldsValue("Value is expected after", "operator", unary)
	}
	return out, nil
}

func uniq(values []string) []any {
	seen := map[string]bool{}
	out := make([]any, 0, len(values))
	for _, v := range values {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func combine(op string, children []domain.Cond) domain.Cond {
	if len(children) == 1 {
		return children[0]
	}
	if op == opOr {
		return domain.Or(children)
	}
	return domain.And(children)
}

func actionOp(action string) (domain.Op, bool) {
	switch action {
	case "all":
		return domain.OpAll, true
	case "nin":
		return domain.OpNin, true
	case "in":
		return domain.OpIn, true
	}
	return "", false
}

// listFieldCond converts a list-field request value to a condition (GetMixin.get_list_field_query).
func listFieldCond(field string, data any) (domain.Cond, *apiError) {
	items, ok := data.([]any)
	if !ok {
		if strs, isStr := data.([]string); isStr {
			items, _ = asAnySlice(strs)
		} else {
			items = []any{data}
		}
	}
	b, err := parseBucket(field, items, true)
	if err != nil {
		return nil, err
	}
	var queries []domain.Cond
	for _, action := range b.order {
		op, _ := actionOp(action)
		queries = append(queries, domain.Field{Name: field, Op: op, Value: uniq(b.actions[action])})
	}
	var q domain.Cond
	if len(queries) > 0 {
		q = combine(b.globalOp, queries)
	}
	if !b.allowEmpty {
		return q, nil
	}
	empty := []domain.Cond{
		domain.Field{Name: field, Op: domain.OpExists, Value: false},
		domain.Field{Name: field, Op: domain.OpEq, Value: []any{}},
		domain.Field{Name: field, Op: domain.OpEq, Value: nil},
	}
	if q != nil {
		return domain.Or(append([]domain.Cond{q}, empty...)), nil
	}
	return domain.Or(empty), nil
}

// listFilter is the parsed {any, all, op} filter object.
type listFilter struct {
	db map[string]map[string]any
	// order keeps the evaluation order of the "any" and "all" parts.
	order []string
	op    string
}

func parseListFilter(field string, data any) (*listFilter, *apiError) {
	m, ok := data.(map[string]any)
	if !ok {
		return nil, errValidation("invalid filter for field, dictionary expected", "field", field, "value", fmt.Sprint(data))
	}
	for k := range m {
		if k != "any" && k != "all" && k != "op" {
			return nil, errValidation("", "field", field, "value", fmt.Sprintf("__init__() got an unexpected keyword argument '%s'", k))
		}
	}
	f := &listFilter{db: map[string]map[string]any{}, op: opAnd}
	if v, ok := m["op"]; ok {
		s, _ := v.(string)
		if s != opAnd && s != opOr {
			return nil, errValidation("", "field", field,
				"value", fmt.Sprintf("Invalid list query filter operator: %v. Should be one of ['and', 'or']", v))
		}
		f.op = s
	}
	for _, part := range []struct{ key, op string }{{"any", opOr}, {"all", opAnd}} {
		raw, ok := m[part.key]
		if !ok || raw == nil {
			continue
		}
		pm, ok := raw.(map[string]any)
		if !ok {
			return nil, errValidation("", "field", field, "value", fmt.Sprintf("%s must be an object", part.key))
		}
		for k := range pm {
			if k != "include" && k != "exclude" {
				return nil, errValidation("", "field", field, "value", fmt.Sprintf("__init__() got an unexpected keyword argument '%s'", k))
			}
		}
		ops := map[string]any{}
		for _, side := range []struct {
			key     string
			include bool
		}{{"include", true}, {"exclude", false}} {
			items, _ := asAnySlice(pm[side.key])
			if len(items) == 0 {
				continue
			}
			var vals []any
			seen := map[string]bool{}
			hasNil := false
			for _, item := range items {
				if item == nil {
					hasNil = true
					continue
				}
				s := fmt.Sprint(item)
				if !seen[s] {
					seen[s] = true
					vals = append(vals, item)
				}
			}
			if hasNil {
				if side.include {
					ops["size"] = 0
				} else {
					ops["not__size"] = 0
				}
			}
			if len(vals) == 0 {
				continue
			}
			ops[filterModifier(part.op, side.include)] = vals
		}
		f.db[part.op] = ops
		f.order = append(f.order, part.op)
	}
	return f, nil
}

func filterModifier(op string, include bool) string {
	switch {
	case op == opOr && include:
		return "in"
	case op == opOr:
		return "not__all"
	case include:
		return "all"
	}
	return "nin"
}

var filterActionOps = map[string]domain.Op{
	"in": domain.OpIn, "not__all": domain.OpNotAll, "all": domain.OpAll, "nin": domain.OpNin,
	"size": domain.OpSize, "not__size": domain.OpNotSize,
}

// listFilterCond converts a {any, all, op} filter to a condition (GetMixin.get_list_filter_query).
func listFilterCond(field string, data any) (domain.Cond, *apiError) {
	if m, ok := data.(map[string]any); ok && len(m) == 0 {
		return nil, nil
	}
	if data == nil {
		return nil, nil
	}
	f, err := parseListFilter(field, data)
	if err != nil {
		return nil, err
	}
	var queries []domain.Cond
	for _, op := range f.order {
		actions := f.db[op]
		keys := sortedKeys(actions)
		var ops []domain.Cond
		for _, action := range keys {
			vals := actions[action]
			if list, ok := vals.([]any); ok && len(list) == 0 {
				continue
			}
			ops = append(ops, domain.Field{Name: field, Op: filterActionOps[action], Value: vals})
		}
		if len(ops) == 0 {
			continue
		}
		queries = append(queries, combine(op, ops))
	}
	if len(queries) == 0 {
		return nil, nil
	}
	if f.op == opAnd {
		return combine(opAnd, queries), nil
	}
	return combine(opOr, queries), nil
}

// rangeCond converts [min, max] to a range condition (GetMixin.get_range_field_query).
func rangeCond(field string, data any) (domain.Cond, *apiError) {
	items, ok := data.([]any)
	if !ok || len(items) != 2 {
		return nil, errValidation(fmt.Sprintf("Min and max values should be specified for range field %s", field))
	}
	lo, hi := items[0], items[1]
	if lo == nil && hi == nil {
		return nil, errValidation(fmt.Sprintf("At least one of min or max values should be provided for field %s", field))
	}
	var conds []domain.Cond
	if lo != nil {
		conds = append(conds, domain.Field{Name: field, Op: domain.OpGte, Value: lo})
	}
	if hi != nil {
		conds = append(conds, domain.Field{Name: field, Op: domain.OpLte, Value: hi})
	}
	q := combine(opAnd, conds)
	if lo == nil {
		return domain.Or{q, domain.Field{Name: field, Op: domain.OpEq, Value: nil}}, nil
	}
	return q, nil
}

// popMatching removes and returns non-nil params whose names match the field patterns.
func popMatching(patterns []string, params map[string]any) map[string]any {
	out := map[string]any{}
	for _, pattern := range patterns {
		if strings.HasSuffix(pattern, "*") {
			prefix := strings.TrimSuffix(pattern, "*")
			for k := range params {
				if strings.HasPrefix(k, prefix) {
					out[k] = params[k]
				}
			}
			continue
		}
		if _, ok := params[pattern]; ok {
			out[pattern] = params[pattern]
		}
	}
	for k, v := range out {
		delete(params, k)
		if v == nil {
			delete(out, k)
		}
	}
	return out
}

func copyMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// buildQuery converts get_all style request parameters to a condition (GetMixin.prepare_query without company).
func buildQuery(parameters map[string]any) (domain.Cond, *apiError) {
	params := copyMap(parameters)
	var conds []domain.Cond

	filters := map[string]any{}
	if raw, ok := params["filters"]; ok {
		delete(params, "filters")
		m, ok := raw.(map[string]any)
		if !ok {
			return nil, errFieldsValue("invalid value type, string expected", "field", raw, "value", fmt.Sprint(raw))
		}
		filters = copyMap(m)
	}

	for _, field := range patternFields {
		pattern, present := params[field]
		delete(params, field)
		if !present || pattern == nil || pattern == "" {
			continue
		}
		s, ok := pattern.(string)
		if !ok {
			return nil, errFieldsValue("failed parsing query field",
				"error", "first argument must be string or compiled pattern", "field", field)
		}
		conds = append(conds, domain.Field{Name: field, Op: domain.OpRegex, Value: domain.Regex{Pattern: s}})
	}

	filterData := popMatching(listFields, filters)
	for _, field := range sortedKeys(filterData) {
		c, err := listFilterCond(field, filterData[field])
		if err != nil {
			return nil, err
		}
		if c != nil {
			conds = append(conds, c)
		}
		delete(params, field)
	}
	listData := popMatching(listFields, params)
	for _, field := range sortedKeys(listData) {
		c, err := listFieldCond(field, listData[field])
		if err != nil {
			return nil, err
		}
		if c != nil {
			conds = append(conds, c)
		}
	}
	rangeData := popMatching(rangeFields, params)
	for _, field := range sortedKeys(rangeData) {
		c, err := rangeCond(field, rangeData[field])
		if err != nil {
			return nil, err
		}
		conds = append(conds, c)
	}

	for _, key := range sortedKeys(params) {
		var and bool
		switch key {
		case "_any_", "_or_":
		case "_all_", "_and_":
			and = true
		default:
			continue
		}
		c, err := multiFieldCond(key, params[key], and)
		if err != nil {
			return nil, err
		}
		if c != nil {
			conds = append(conds, c)
		}
	}
	return domain.AndOf(conds...), nil
}

func multiFieldCond(key string, value any, and bool) (domain.Cond, *apiError) {
	m, ok := value.(map[string]any)
	incorrect := errValidation("incorrect field format", "field", key)
	if !ok {
		return nil, incorrect
	}
	for k := range m {
		if k != "fields" && k != "pattern" && k != "datetime" {
			return nil, incorrect
		}
	}
	rawFields, ok := asAnySlice(m["fields"])
	if _, present := m["fields"]; !present || (!ok && m["fields"] != nil) {
		return nil, incorrect
	}
	pattern, hasPattern := m["pattern"]
	_, hasDatetime := m["datetime"]
	hasPattern = hasPattern && pattern != nil
	hasDatetime = hasDatetime && m["datetime"] != nil
	if hasPattern == hasDatetime {
		return nil, incorrect
	}
	if len(rawFields) == 0 {
		return nil, nil
	}
	if !hasPattern {
		return nil, errFieldsValue("failed parsing query field", "error", "argument of type 'NoneType' is not iterable", "field", key)
	}
	pstr, ok := pattern.(string)
	if !ok {
		return nil, errFieldsValue("failed parsing query field", "error", "first argument must be string or compiled pattern", "field", key)
	}
	var children []domain.Cond
	for _, raw := range rawFields {
		name, ok := raw.(string)
		if !ok || !projectFields[name] {
			return nil, errInvalidFields("probably an invalid field name or unsupported nested field").
				withReplacement("Lookup error").withKwargs("err", fmt.Sprint(raw))
		}
		children = append(children, domain.Field{Name: name, Op: domain.OpRegex, Value: domain.Regex{Pattern: pstr, IgnoreCase: true}})
	}
	if and {
		return combine(opAnd, children), nil
	}
	return combine(opOr, children), nil
}

func (e *apiError) withKwargs(pairs ...any) *apiError {
	cp := *e
	cp.kwargs = copyMap(e.kwargs)
	cp.keys = append([]string(nil), e.keys...)
	for i := 0; i+1 < len(pairs); i += 2 {
		k := pairs[i].(string)
		if _, ok := cp.kwargs[k]; !ok {
			cp.keys = append(cp.keys, k)
		}
		cp.kwargs[k] = pairs[i+1]
	}
	return &cp
}

// companyCond limits documents to the company and, optionally, public ones.
func companyCond(company string, allowPublic bool) domain.Cond {
	if allowPublic {
		vals := []any{company}
		if company != "" {
			vals = append(vals, "")
		}
		return domain.Field{Name: "company", Op: domain.OpIn, Value: vals}
	}
	return domain.Field{Name: "company", Op: domain.OpEq, Value: company}
}

// orderBy validates and normalizes order_by (GetMixin.validate_order_by).
func orderBy(params map[string]any, searchText string) ([]string, *apiError) {
	raw := params["order_by"]
	if raw == nil || raw == "" {
		return nil, nil
	}
	var order []string
	switch t := raw.(type) {
	case string:
		order = []string{t}
	default:
		items, ok := asAnySlice(raw)
		if !ok {
			return nil, errFieldsValue("failed parsing query field", "field", "order_by")
		}
		for _, item := range items {
			s, ok := item.(string)
			if !ok {
				return nil, errFieldsValue("failed parsing query field", "field", "order_by")
			}
			order = append(order, s)
		}
	}
	if len(order) == 0 {
		return nil, nil
	}
	hasScore := false
	for i, o := range order {
		if o == "@text_score" {
			order[i] = "$text_score"
			hasScore = true
		}
	}
	if searchText == "" && hasScore {
		return nil, errFieldsValue("text score cannot be used in order_by when search text is not used")
	}
	hasID := false
	for _, o := range order {
		if o == "id" || o == "-id" {
			hasID = true
		}
	}
	if !hasID {
		order = append(order, "id")
	}
	return order, nil
}

// paging validates page/page_size/start/size (GetMixin.validate_paging); size 0 means unlimited.
func paging(params map[string]any) (start int64, size int64, hasPaging bool, err *apiError) {
	if v, ok := params["start"]; ok && v != nil {
		n, ok := toInt(v)
		if !ok {
			return 0, 0, false, errValidation("start must be an integer")
		}
		size, err := scrollSize(params)
		return int64(n), size, true, err
	}
	page, pageSet := 0, true
	if v, ok := params["page"]; ok {
		if v == nil {
			pageSet = false
		} else if n, isInt := toInt(v); isInt {
			page = n
		} else {
			return 0, 0, false, errValidation("page must be an integer", "field", "page")
		}
	}
	if pageSet && page < 0 {
		return 0, 0, false, errValidation("page must be >=0", "field", "page")
	}
	pageSize, sizeSet := maxPageSize, true
	if v, ok := params["page_size"]; ok {
		if v == nil {
			sizeSet = false
		} else if n, isInt := toInt(v); isInt {
			pageSize = n
		} else {
			return 0, 0, false, errValidation("page_size must be an integer", "field", "page_size")
		}
	}
	if sizeSet && pageSize < 1 {
		return 0, 0, false, errValidation("page_size must be >0", "field", "page_size")
	}
	if sizeSet {
		if pageSize > maxPageSize {
			pageSize = maxPageSize
		}
		return int64(page * pageSize), int64(pageSize), true, nil
	}
	if pageSet {
		return 0, 0, false, newErr(bad, 11, "missing required fields", "field", "page_size").
			withExtra("page_size is required when page is requested")
	}
	return 0, 0, false, nil
}

func scrollSize(params map[string]any) (int64, *apiError) {
	n, ok := toInt(params["size"])
	if !ok || n < 1 {
		return 0, errValidation("Integer size parameter greater than 1 should be provided when working with scroll")
	}
	return int64(n), nil
}

// projection returns the requested projection (projection or only_fields).
func projection(params map[string]any) []string {
	for _, key := range []string{"projection", "only_fields"} {
		if items, ok := asAnySlice(params[key]); ok && len(items) > 0 {
			out := make([]string, 0, len(items))
			for _, item := range items {
				if s, ok := item.(string); ok {
					out = append(out, s)
				}
			}
			return out
		}
	}
	return nil
}

// splitProjection returns include and exclude field sets (GetMixin.split_projection).
func splitProjection(fields []string) (include, exclude []string) {
	inc := map[string]bool{}
	exc := map[string]bool{}
	for _, f := range excludedByDefault {
		exc[f] = true
	}
	for _, f := range fields {
		if strings.HasPrefix(f, "-") {
			exc[strings.TrimLeft(f, "-")] = true
			continue
		}
		inc[f] = true
		include = append(include, f)
	}
	for f := range exc {
		if !inc[f] {
			exclude = append(exclude, f)
		}
	}
	sort.Strings(exclude)
	return include, exclude
}

func sortSpec(order []string) []domain.Sort {
	out := make([]domain.Sort, 0, len(order))
	for _, o := range order {
		switch {
		case o == "$text_score":
			out = append(out, domain.Sort{TextScore: true})
		case strings.HasPrefix(o, "-"):
			out = append(out, domain.Sort{Field: o[1:], Desc: true})
		case strings.HasPrefix(o, "+"):
			out = append(out, domain.Sort{Field: o[1:]})
		default:
			out = append(out, domain.Sort{Field: o})
		}
	}
	return out
}
