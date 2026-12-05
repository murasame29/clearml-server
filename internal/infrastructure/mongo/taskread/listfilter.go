package taskread

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/clearml/clearml-server/internal/application/taskread/contract"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	opAnd = "&&"
	opOr  = "||"
)

// pyStr renders a decoded JSON value like Python's str().
func pyStr(v any) string {
	switch t := v.(type) {
	case nil:
		return "None"
	case bool:
		if t {
			return "True"
		}
		return "False"
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'g', -1, 64)
	default:
		return fmt.Sprint(t)
	}
}

func fieldPath(field string) string {
	if field == "id" {
		return "_id"
	}
	return field
}

func fieldCond(field, action string, value any) bson.M {
	p := fieldPath(field)
	switch action {
	case "in", "nin", "all", "gte", "lte", "gt", "lt", "size":
		return bson.M{p: bson.M{"$" + action: value}}
	case "not__size":
		return bson.M{p: bson.M{"$not": bson.M{"$size": value}}}
	case "not__all":
		return bson.M{p: bson.M{"$not": bson.M{"$all": value}}}
	}
	return bson.M{p: value}
}

// combine ports RegexMixin._combine: an empty side yields the other side.
func combine(op string, nodes ...bson.M) bson.M {
	var parts []bson.M
	for _, n := range nodes {
		if len(n) > 0 {
			parts = append(parts, n)
		}
	}
	switch len(parts) {
	case 0:
		return bson.M{}
	case 1:
		return parts[0]
	}
	key := "$and"
	if op == opOr {
		key = "$or"
	}
	return bson.M{key: parts}
}

type bucketTerm struct {
	operator string
	reset    bool
	include  bool
	value    *string
	isNone   bool
}

// bucketHelper ports GetMixin.NewListFieldBucketHelper.
type bucketHelper struct {
	field          string
	allowEmpty     bool
	globalOperator string
	actions        map[string][]string
	actionOrder    []string
}

var unaryOperators = map[string]bool{"__$not": false}

var binaryOperators = map[string]string{
	"__$all": opAnd, "__$and": opAnd, "__$any": opOr, "__$or": opOr,
}

const (
	resetOperator = "__$nop"
	opPrefix      = "__$"
)

func newBucketHelper(field string, data []any, legacy bool) (*bucketHelper, error) {
	h := &bucketHelper{field: field, actions: map[string][]string{}}
	terms, err := h.terms(data, legacy)
	if err != nil {
		return nil, err
	}
	context := opOr
	for _, t := range terms {
		if t.operator != "" {
			context = t.operator
			if h.globalOperator == "" {
				h.globalOperator = t.operator
			}
			continue
		}
		if h.globalOperator == "" {
			h.globalOperator = opAnd
		}
		if t.reset {
			context = opOr
			continue
		}
		if t.isNone {
			h.allowEmpty = true
			continue
		}
		action := "nin"
		if t.include {
			action = "in"
			if context == opAnd {
				action = "all"
			}
		}
		if _, ok := h.actions[action]; !ok {
			h.actionOrder = append(h.actionOrder, action)
		}
		h.actions[action] = append(h.actions[action], *t.value)
	}
	if h.globalOperator == "" {
		h.globalOperator = opAnd
	}
	return h, nil
}

// terms tokenises the values; the legacy flag is re-evaluated per term like the Python generator.
func (h *bucketHelper) terms(data []any, legacy bool) ([]bucketTerm, error) {
	var out []bucketTerm
	supportLegacy := legacy
	unary := ""
	for _, raw := range data {
		if raw == nil {
			unary = ""
			out = append(out, bucketTerm{include: true, isNone: true})
			continue
		}
		value, ok := raw.(string)
		if !ok {
			return nil, contract.FieldsValueError("invalid value type, string expected",
				contract.KV{Key: "field", Value: h.field}, contract.KV{Key: "value", Value: pyStr(raw)})
		}
		if value == resetOperator {
			unary = ""
			supportLegacy = legacy
			out = append(out, bucketTerm{reset: true, include: true})
			continue
		}
		if strings.HasPrefix(value, opPrefix) {
			if unary != "" {
				return nil, contract.FieldsValueError("Value is expected after",
					contract.KV{Key: "field", Value: h.field}, contract.KV{Key: "operator", Value: unary})
			}
			if _, isUnary := unaryOperators[value]; isUnary {
				unary = value
				continue
			}
			op, found := binaryOperators[value]
			if !found {
				return nil, contract.FieldsValueError("Unsupported operator",
					contract.KV{Key: "field", Value: h.field}, contract.KV{Key: "operator", Value: value})
			}
			supportLegacy = false
			out = append(out, bucketTerm{operator: op, include: true})
			continue
		}
		if unary == "" && supportLegacy && strings.HasPrefix(value, "-") {
			value = value[1:]
			if value == "" {
				return nil, contract.FieldsValueError("Missing value after the exclude prefix -",
					contract.KV{Key: "field", Value: h.field}, contract.KV{Key: "value", Value: value})
			}
			val := value
			out = append(out, bucketTerm{value: &val, include: false})
			continue
		}
		val := value
		term := bucketTerm{value: &val, include: true}
		if unary != "" {
			term.include = unaryOperators[unary]
			unary = ""
		}
		out = append(out, term)
	}
	if unary != "" {
		return nil, contract.FieldsValueError("Value is expected after", contract.KV{Key: "operator", Value: unary})
	}
	return out, nil
}

func uniqueStrings(in []string) []any {
	seen := map[string]struct{}{}
	out := make([]any, 0, len(in))
	for _, s := range in {
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

// listFieldQuery ports GetMixin.get_list_field_query.
func listFieldQuery(field string, data any) (bson.M, error) {
	list, ok := data.([]any)
	if !ok {
		if strs, isStrs := data.([]string); isStrs {
			for _, s := range strs {
				list = append(list, s)
			}
		} else {
			list = []any{data}
		}
	}
	h, err := newBucketHelper(field, list, true)
	if err != nil {
		return nil, err
	}
	var children []bson.M
	for _, action := range h.actionOrder {
		children = append(children, fieldCond(field, action, uniqueStrings(h.actions[action])))
	}
	q := combine(h.globalOperator, children...)
	if !h.allowEmpty {
		return q, nil
	}
	p := fieldPath(field)
	return combine(opOr, q,
		bson.M{p: bson.M{"$exists": false}},
		bson.M{p: bson.A{}},
		bson.M{p: nil},
	), nil
}

// listFilterQuery ports GetMixin.get_list_filter_query (the "filters" request parameter).
func listFilterQuery(field string, data any) (bson.M, error) {
	m, ok := data.(map[string]any)
	if !ok {
		return nil, contract.ValidationError("invalid filter for field, dictionary expected",
			contract.KV{Key: "field", Value: field}, contract.KV{Key: "value", Value: pyStr(data)})
	}
	invalid := func(err error) error {
		return contract.ValidationError("", contract.KV{Key: "field", Value: field}, contract.KV{Key: "value", Value: err.Error()})
	}
	op := opAnd
	for k, val := range m {
		switch k {
		case "any", "all":
			if _, isMap := val.(map[string]any); !isMap && val != nil {
				return nil, invalid(fmt.Errorf("argument after ** must be a mapping, not %T", val))
			}
		case "op":
			s, _ := val.(string)
			switch s {
			case "and":
				op = opAnd
			case "or":
				op = opOr
			default:
				return nil, invalid(fmt.Errorf("Invalid list query filter operator: %s. Should be one of ['and', 'or']", pyStr(val)))
			}
		default:
			return nil, invalid(fmt.Errorf("__init__() got an unexpected keyword argument '%s'", k))
		}
	}

	var queries []bson.M
	for _, part := range []struct {
		key string
		op  string
	}{{"any", opOr}, {"all", opAnd}} {
		conds, _ := m[part.key].(map[string]any)
		if conds == nil {
			continue
		}
		for k := range conds {
			if k != "include" && k != "exclude" {
				return nil, invalid(fmt.Errorf("__init__() got an unexpected keyword argument '%s'", k))
			}
		}
		actions := map[string]any{}
		var order []string
		for _, side := range []struct {
			key     string
			include bool
		}{{"include", true}, {"exclude", false}} {
			vals, _ := conds[side.key].([]any)
			if len(vals) == 0 {
				continue
			}
			var strs []string
			hasNone := false
			for _, v := range vals {
				if v == nil {
					hasNone = true
					continue
				}
				strs = append(strs, pyStr(v))
			}
			if hasNone {
				name := "not__size"
				if side.include {
					name = "size"
				}
				actions[name] = 0
				order = append(order, name)
			}
			if len(strs) == 0 {
				continue
			}
			name := dbModifier(part.op, side.include)
			actions[name] = uniqueStrings(strs)
			order = append(order, name)
		}
		var ops []bson.M
		for _, name := range order {
			ops = append(ops, fieldCond(field, name, actions[name]))
		}
		switch len(ops) {
		case 0:
		case 1:
			queries = append(queries, ops...)
		default:
			queries = append(queries, combine(part.op, ops...))
		}
	}
	return combine(op, queries...), nil
}

func dbModifier(op string, include bool) string {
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

// sortedKeys returns the map keys in order (Python sets iterate arbitrarily; we keep it stable).
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
