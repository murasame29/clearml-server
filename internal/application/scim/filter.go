package scim

import (
	"encoding/json"
	"fmt"
	"strings"

	filter "github.com/scim2/filter-parser/v2"
)

// lookup returns the values of attr (and its sub-attribute) of the resource being filtered.
type lookup func(attr, sub string) []any

// caseExact lists the attributes whose comparison is case sensitive (RFC 7643).
var caseExact = map[string]bool{"id": true, "externalid": true, "$ref": true}

func parseFilter(raw string) (filter.Expression, error) {
	expr, err := filter.ParseFilter([]byte(raw))
	if err != nil {
		return nil, badRequest("invalidFilter", "invalid filter: %v", err)
	}
	return expr, nil
}

// evalOn evaluates a filter or a value filter against one resource.
func evalOn(expr filter.Expression, get lookup) bool {
	switch e := expr.(type) {
	case *filter.AttributeExpression:
		attr := strings.ToLower(e.AttributePath.AttributeName)
		values := get(attr, strings.ToLower(e.AttributePath.SubAttributeName()))
		for i, v := range values {
			// A complex attribute compared as a whole (members eq "id") compares its value sub-attribute.
			if m, ok := v.(map[string]any); ok {
				values[i] = mapLookup(m)("value", "")
				if len(values[i].([]any)) > 0 {
					values[i] = values[i].([]any)[0]
				}
			}
		}
		return compare(e.Operator, values, e.CompareValue, caseExact[attr])
	case *filter.LogicalExpression:
		if e.Operator == filter.AND {
			return evalOn(e.Left, get) && evalOn(e.Right, get)
		}
		return evalOn(e.Left, get) || evalOn(e.Right, get)
	case *filter.NotExpression:
		return !evalOn(e.Expression, get)
	case *filter.ValuePath:
		attr := strings.ToLower(e.AttributePath.AttributeName)
		for _, el := range get(attr, "") {
			m, ok := el.(map[string]any)
			if ok && evalOn(e.ValueFilter, mapLookup(m)) {
				return true
			}
		}
	}
	return false
}

func mapLookup(m map[string]any) lookup {
	return func(attr, sub string) []any {
		for k, v := range m {
			if !strings.EqualFold(k, attr) {
				continue
			}
			return flatten(v, sub)
		}
		return nil
	}
}

// flatten returns the values of v, descending into sub for objects and lists of objects.
func flatten(v any, sub string) []any {
	switch t := v.(type) {
	case nil:
		return nil
	case []map[string]any:
		out := make([]any, 0, len(t))
		for _, m := range t {
			out = append(out, flatten(m, sub)...)
		}
		return out
	case []any:
		var out []any
		for _, x := range t {
			out = append(out, flatten(x, sub)...)
		}
		return out
	case map[string]any:
		if sub == "" {
			return []any{t}
		}
		return mapLookup(t)(sub, "")
	case []string:
		out := make([]any, 0, len(t))
		for _, s := range t {
			out = append(out, s)
		}
		return out
	}
	if sub != "" {
		return nil
	}
	return []any{v}
}

func compare(op filter.CompareOperator, values []any, want any, exact bool) bool {
	if op == filter.PR {
		for _, v := range values {
			if s, ok := v.(string); !ok || s != "" {
				return true
			}
		}
		return false
	}
	if op == filter.NE {
		return !compare(filter.EQ, values, want, exact)
	}
	for _, v := range values {
		if compareOne(op, v, want, exact) {
			return true
		}
	}
	return false
}

func number(v any) (float64, bool) {
	switch t := v.(type) {
	case int:
		return float64(t), true
	case float64:
		return t, true
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	}
	return 0, false
}

func compareOne(op filter.CompareOperator, have, want any, exact bool) bool {
	if hb, ok := have.(bool); ok {
		wb, ok := want.(bool)
		if !ok {
			if ws, isStr := want.(string); isStr {
				wb, ok = strings.EqualFold(ws, "true"), strings.EqualFold(ws, "true") || strings.EqualFold(ws, "false")
			}
		}
		return ok && op == filter.EQ && hb == wb
	}
	if hn, ok := number(have); ok {
		wn, ok := number(want)
		if !ok {
			return false
		}
		return cmpOrdered(op, hn, wn)
	}
	hs, ok := have.(string)
	if !ok {
		return false
	}
	ws := fmt.Sprint(want)
	if _, isStr := want.(string); !isStr && want == nil {
		return false
	}
	if !exact {
		hs, ws = strings.ToLower(hs), strings.ToLower(ws)
	}
	switch op {
	case filter.CO:
		return strings.Contains(hs, ws)
	case filter.SW:
		return strings.HasPrefix(hs, ws)
	case filter.EW:
		return strings.HasSuffix(hs, ws)
	}
	return cmpOrdered(op, hs, ws)
}

func cmpOrdered[T int | float64 | string](op filter.CompareOperator, a, b T) bool {
	switch op {
	case filter.EQ:
		return a == b
	case filter.GT:
		return a > b
	case filter.GE:
		return a >= b
	case filter.LT:
		return a < b
	case filter.LE:
		return a <= b
	}
	return false
}

// resourceLookup filters on the JSON form of a resource, including meta.lastModified.
func resourceLookup(res map[string]any) lookup { return mapLookup(res) }
