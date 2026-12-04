package mongoqueue

import (
	"fmt"
	"sort"
	"strings"

	"github.com/clearml/clearml-server/internal/application/queue/domain"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	opPrefix   = "__$"
	notOp      = "__$not"
	resetOp    = "__$nop"
	opAnd      = "and"
	opOr       = "or"
	maxPageDef = 500
)

var listFields = []string{"tags", "system_tags", "id", "metadata.*"}

func mongoField(field string) string {
	if field == "id" {
		return "_id"
	}
	return field
}

func matchesPattern(pattern, field string) bool {
	if strings.HasSuffix(pattern, "*") {
		return strings.HasPrefix(field, strings.TrimSuffix(pattern, "*"))
	}
	return pattern == field
}

// popMatching removes and returns non-nil params matching the list field patterns.
func popMatching(patterns []string, params map[string]any) map[string]any {
	found := map[string]any{}
	for key := range params {
		for _, p := range patterns {
			if matchesPattern(p, key) {
				if v := params[key]; v != nil {
					found[key] = v
				}
				delete(params, key)
				break
			}
		}
	}
	return found
}

func combine(op string, children []bson.D) bson.D {
	switch len(children) {
	case 0:
		return nil
	case 1:
		return children[0]
	}
	arr := make(bson.A, len(children))
	for i, c := range children {
		arr[i] = c
	}
	key := "$and"
	if op == opOr {
		key = "$or"
	}
	return bson.D{{Key: key, Value: arr}}
}

func uniqueStrings(values []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, v := range values {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}

// listFieldQuery mirrors get_list_field_query: "-" prefixes, __$ operators and null for "empty".
func listFieldQuery(field string, data any) (bson.D, error) {
	var values []any
	switch t := data.(type) {
	case []any:
		values = t
	case []string:
		for _, s := range t {
			values = append(values, s)
		}
	default:
		values = []any{data}
	}
	mf := mongoField(field)
	legacy := true
	context := opOr
	globalOp := ""
	allowEmpty := false
	actions := map[string][]string{}
	var actionOrder []string
	unary := ""
	add := func(action, value string) {
		if _, ok := actions[action]; !ok {
			actionOrder = append(actionOrder, action)
		}
		actions[action] = append(actions[action], value)
	}
	for _, raw := range values {
		if raw == nil {
			unary = ""
			if globalOp == "" {
				globalOp = opAnd
			}
			allowEmpty = true
			continue
		}
		value, ok := raw.(string)
		if !ok {
			return nil, domain.ErrFieldsValue("invalid value type, string expected",
				domain.KV{Key: "field", Value: field}, domain.KV{Key: "value", Value: fmt.Sprint(raw)})
		}
		if value == resetOp {
			unary = ""
			if globalOp == "" {
				globalOp = opAnd
			}
			context, legacy = opOr, true
			continue
		}
		if strings.HasPrefix(value, opPrefix) {
			if unary != "" {
				return nil, domain.ErrFieldsValue("Value is expected after",
					domain.KV{Key: "field", Value: field}, domain.KV{Key: "operator", Value: unary})
			}
			switch value {
			case notOp:
				unary = notOp
				continue
			case "__$all", "__$and":
				context = opAnd
			case "__$any", "__$or":
				context = opOr
			default:
				return nil, domain.ErrFieldsValue("Unsupported operator",
					domain.KV{Key: "field", Value: field}, domain.KV{Key: "operator", Value: value})
			}
			legacy = false
			if globalOp == "" {
				globalOp = context
			}
			continue
		}
		include := true
		if unary == "" && legacy && strings.HasPrefix(value, "-") {
			value = value[1:]
			if value == "" {
				return nil, domain.ErrFieldsValue("Missing value after the exclude prefix -",
					domain.KV{Key: "field", Value: field}, domain.KV{Key: "value", Value: value})
			}
			include = false
		} else if unary != "" {
			include = false
			unary = ""
		}
		if globalOp == "" {
			globalOp = opAnd
		}
		action := map[bool]string{true: "$in", false: "$nin"}[include]
		if context == opAnd && include {
			action = "$all"
		}
		add(action, value)
	}
	if unary != "" {
		return nil, domain.ErrFieldsValue("Value is expected after", domain.KV{Key: "operator", Value: unary})
	}
	if globalOp == "" {
		globalOp = opAnd
	}
	var queries []bson.D
	for _, action := range actionOrder {
		queries = append(queries, bson.D{{Key: mf, Value: bson.D{{Key: action, Value: uniqueStrings(actions[action])}}}})
	}
	q := combine(globalOp, queries)
	if !allowEmpty {
		return q, nil
	}
	empties := []bson.D{
		{{Key: mf, Value: bson.D{{Key: "$exists", Value: false}}}},
		{{Key: mf, Value: bson.A{}}},
		{{Key: mf, Value: nil}},
	}
	if q != nil {
		empties = append([]bson.D{q}, empties...)
	}
	return combine(opOr, empties), nil
}

type listFilter struct {
	Include []any
	Exclude []any
}

func parseListFilter(field string, data any) (any, error) {
	obj, ok := data.(map[string]any)
	if !ok {
		return nil, domain.ErrValidation("invalid filter for field, dictionary expected",
			domain.KV{Key: "field", Value: field}, domain.KV{Key: "value", Value: fmt.Sprint(data)})
	}
	return obj, nil
}

func readFilterPart(field string, raw any) (*listFilter, error) {
	if raw == nil {
		return nil, nil
	}
	obj, ok := raw.(map[string]any)
	if !ok {
		return nil, domain.ErrValidation("", domain.KV{Key: "field", Value: field}, domain.KV{Key: "value", Value: fmt.Sprint(raw)})
	}
	part := &listFilter{}
	part.Include, _ = obj["include"].([]any)
	part.Exclude, _ = obj["exclude"].([]any)
	return part, nil
}

// listFilterQuery mirrors get_list_filter_query for the "filters" request object.
func listFilterQuery(field string, data any) (bson.D, error) {
	obj, err := parseListFilter(field, data)
	if err != nil {
		return nil, err
	}
	filter := obj.(map[string]any)
	op := opAnd
	if v, ok := filter["op"].(string); ok {
		if v != opAnd && v != opOr {
			return nil, domain.ErrValidation("", domain.KV{Key: "field", Value: field},
				domain.KV{Key: "value", Value: "Invalid list query filter operator: " + v + ". Should be one of ['and', 'or']"})
		}
		op = v
	}
	mf := mongoField(field)
	var queries []bson.D
	for _, part := range []struct {
		name string
		op   string
	}{{"any", opOr}, {"all", opAnd}} {
		cond, err := readFilterPart(field, filter[part.name])
		if err != nil {
			return nil, err
		}
		if cond == nil {
			continue
		}
		var ops []bson.D
		for _, side := range []struct {
			vals    []any
			include bool
		}{{cond.Include, true}, {cond.Exclude, false}} {
			if len(side.vals) == 0 {
				continue
			}
			var vals []string
			hasNil := false
			seen := map[string]bool{}
			for _, v := range side.vals {
				s, isStr := v.(string)
				switch {
				case v == nil:
					hasNil = true
				case isStr && !seen[s]:
					seen[s] = true
					vals = append(vals, s)
				}
			}
			if hasNil {
				if side.include {
					ops = append(ops, bson.D{{Key: mf, Value: bson.D{{Key: "$size", Value: 0}}}})
				} else {
					ops = append(ops, bson.D{{Key: mf, Value: bson.D{{Key: "$not", Value: bson.D{{Key: "$size", Value: 0}}}}}})
				}
			}
			if len(vals) == 0 {
				continue
			}
			sort.Strings(vals)
			switch {
			case part.op == opOr && side.include:
				ops = append(ops, bson.D{{Key: mf, Value: bson.D{{Key: "$in", Value: vals}}}})
			case part.op == opOr:
				ops = append(ops, bson.D{{Key: mf, Value: bson.D{{Key: "$not", Value: bson.D{{Key: "$all", Value: vals}}}}}})
			case side.include:
				ops = append(ops, bson.D{{Key: mf, Value: bson.D{{Key: "$all", Value: vals}}}})
			default:
				ops = append(ops, bson.D{{Key: mf, Value: bson.D{{Key: "$nin", Value: vals}}}})
			}
		}
		if q := combine(part.op, ops); q != nil {
			queries = append(queries, q)
		}
	}
	return combine(op, queries), nil
}

type multiField struct {
	Fields  []string
	Pattern *string
}

func parseMultiField(key string, raw any) (*multiField, error) {
	bad := domain.ErrValidation("incorrect field format", domain.KV{Key: "field", Value: key})
	obj, ok := raw.(map[string]any)
	if !ok {
		return nil, bad
	}
	rawFields, ok := obj["fields"].([]any)
	if !ok {
		return nil, bad
	}
	mf := &multiField{}
	for _, f := range rawFields {
		s, ok := f.(string)
		if !ok {
			return nil, bad
		}
		mf.Fields = append(mf.Fields, s)
	}
	pattern, hasPattern := obj["pattern"]
	_, hasDatetime := obj["datetime"]
	if hasPattern == hasDatetime {
		return nil, bad
	}
	if hasDatetime {
		return nil, domain.ErrFieldsValue("failed parsing query field",
			domain.KV{Key: "error", Value: "argument of type 'NoneType' is not iterable"}, domain.KV{Key: "field", Value: key})
	}
	p, ok := pattern.(string)
	if !ok {
		return nil, bad
	}
	mf.Pattern = &p
	return mf, nil
}

// buildFilter builds the mongo filter for a get_all request.
func buildFilter(company string, params map[string]any, hiddenTags []string) (bson.D, error) {
	p := make(map[string]any, len(params))
	for k, v := range params {
		p[k] = v
	}
	var clauses []bson.D
	clauses = append(clauses, bson.D{{Key: "company", Value: company}})

	filters := map[string]any{}
	if raw, ok := p["filters"]; ok {
		delete(p, "filters")
		obj, isObj := raw.(map[string]any)
		if !isObj && raw != nil {
			return nil, domain.ErrFieldsValue("invalid value type, string expected",
				domain.KV{Key: "field", Value: fmt.Sprint(raw)}, domain.KV{Key: "value", Value: fmt.Sprint(raw)})
		}
		filters = obj
	}
	if pattern, ok := p["name"].(string); ok && pattern != "" {
		clauses = append(clauses, bson.D{{Key: "name", Value: bson.D{{Key: "$regex", Value: pattern}}}})
	}
	delete(p, "name")

	filtered := popMatching(listFields, filters)
	keys := make([]string, 0, len(filtered))
	for k := range filtered {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		q, err := listFilterQuery(k, filtered[k])
		if err != nil {
			return nil, err
		}
		if q != nil {
			clauses = append(clauses, q)
		}
		delete(p, k)
	}
	direct := popMatching(listFields, p)
	keys = keys[:0]
	for k := range direct {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		q, err := listFieldQuery(k, direct[k])
		if err != nil {
			return nil, err
		}
		if q != nil {
			clauses = append(clauses, q)
		}
	}
	multi := []struct {
		keys []string
		op   string
	}{{[]string{"_any_", "_or_"}, opOr}, {[]string{"_all_", "_and_"}, opAnd}}
	for _, m := range multi {
		for _, key := range m.keys {
			raw, ok := p[key]
			if !ok {
				continue
			}
			mfield, err := parseMultiField(key, raw)
			if err != nil {
				return nil, err
			}
			if len(mfield.Fields) == 0 {
				continue
			}
			var parts []bson.D
			for _, f := range mfield.Fields {
				parts = append(parts, bson.D{{Key: mongoField(f), Value: bson.D{
					{Key: "$regex", Value: *mfield.Pattern}, {Key: "$options", Value: "i"}}}})
			}
			if q := combine(m.op, parts); q != nil {
				clauses = append(clauses, q)
			}
		}
	}
	if len(hiddenTags) > 0 {
		clauses = append(clauses, bson.D{{Key: "system_tags", Value: bson.D{{Key: "$nin", Value: hiddenTags}}}})
	}
	return combine(opAnd, clauses), nil
}
