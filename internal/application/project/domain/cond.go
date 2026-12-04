// Package domain holds the storage-neutral types shared by the projects service and its repositories.
package domain

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"time"
)

// Op is a field-level comparison operator (mongoengine-style).
type Op string

const (
	OpEq      Op = "eq"
	OpNe      Op = "ne"
	OpIn      Op = "in"
	OpNin     Op = "nin"
	OpAll     Op = "all"
	OpNotAll  Op = "not_all"
	OpSize    Op = "size"
	OpNotSize Op = "not_size"
	OpExists  Op = "exists"
	OpGte     Op = "gte"
	OpLte     Op = "lte"
	OpRegex   Op = "regex"
)

// Cond is a node of the query tree: Field, And or Or.
type Cond interface{ isCond() }

// Field compares a document field with a value. A nil Value for OpEq matches missing or null.
type Field struct {
	Name  string
	Op    Op
	Value any
}

// And matches when all children match (an empty And matches everything).
type And []Cond

// Or matches when any child matches (an empty Or matches nothing).
type Or []Cond

// Regex is the value of an OpRegex condition.
type Regex struct {
	Pattern    string
	IgnoreCase bool
}

func (Field) isCond() {}
func (And) isCond()   {}
func (Or) isCond()    {}

// Doc is a storage-neutral document; the primary key is stored under "id".
type Doc = map[string]any

// AndOf drops nil and empty children and flattens trivial cases.
func AndOf(conds ...Cond) Cond {
	out := make(And, 0, len(conds))
	for _, c := range conds {
		if c == nil {
			continue
		}
		if a, ok := c.(And); ok && len(a) == 0 {
			continue
		}
		out = append(out, c)
	}
	if len(out) == 1 {
		return out[0]
	}
	return out
}

// Match evaluates the condition against a document with Mongo query semantics.
func Match(doc Doc, c Cond) (bool, error) {
	switch t := c.(type) {
	case nil:
		return true, nil
	case And:
		for _, child := range t {
			ok, err := Match(doc, child)
			if err != nil || !ok {
				return false, err
			}
		}
		return true, nil
	case Or:
		for _, child := range t {
			ok, err := Match(doc, child)
			if err != nil {
				return false, err
			}
			if ok {
				return true, nil
			}
		}
		return false, nil
	case Field:
		return matchField(doc, t)
	}
	return false, fmt.Errorf("unsupported condition %T", c)
}

func matchField(doc Doc, f Field) (bool, error) {
	v, present := doc[f.Name]
	switch f.Op {
	case OpExists:
		want, _ := f.Value.(bool)
		return present == want, nil
	case OpEq:
		return eq(v, f.Value), nil
	case OpNe:
		return !eq(v, f.Value), nil
	case OpIn:
		return anyEq(v, f.Value), nil
	case OpNin:
		return !anyEq(v, f.Value), nil
	case OpAll:
		return all(v, f.Value), nil
	case OpNotAll:
		return !all(v, f.Value), nil
	case OpSize:
		arr, ok := asSlice(v)
		return ok && len(arr) == toInt(f.Value), nil
	case OpNotSize:
		arr, ok := asSlice(v)
		return !(ok && len(arr) == toInt(f.Value)), nil
	case OpGte, OpLte:
		if v == nil {
			return false, nil
		}
		cmp, ok := compare(v, f.Value)
		if !ok {
			return false, nil
		}
		if f.Op == OpGte {
			return cmp >= 0, nil
		}
		return cmp <= 0, nil
	case OpRegex:
		re, ok := f.Value.(Regex)
		if !ok {
			return false, fmt.Errorf("regex condition requires a Regex value")
		}
		pattern := re.Pattern
		if re.IgnoreCase {
			pattern = "(?i)" + pattern
		}
		compiled, err := regexp.Compile(pattern)
		if err != nil {
			return false, err
		}
		if arr, ok := asSlice(v); ok {
			for _, item := range arr {
				if s, ok := item.(string); ok && compiled.MatchString(s) {
					return true, nil
				}
			}
			return false, nil
		}
		s, ok := v.(string)
		return ok && compiled.MatchString(s), nil
	}
	return false, fmt.Errorf("unsupported operator %q", f.Op)
}

func eq(v, want any) bool {
	if want == nil {
		return v == nil
	}
	if arr, ok := asSlice(v); ok {
		if wantArr, ok := asSlice(want); ok {
			return reflect.DeepEqual(normalize(arr), normalize(wantArr))
		}
		for _, item := range arr {
			if scalarEq(item, want) {
				return true
			}
		}
		return false
	}
	return scalarEq(v, want)
}

func anyEq(v, list any) bool {
	items, _ := asSlice(list)
	for _, item := range items {
		if eq(v, item) {
			return true
		}
	}
	return false
}

func all(v, list any) bool {
	items, _ := asSlice(list)
	if len(items) == 0 {
		return false
	}
	arr, ok := asSlice(v)
	if !ok {
		arr = []any{v}
	}
	for _, want := range items {
		found := false
		for _, item := range arr {
			if scalarEq(item, want) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func scalarEq(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if ta, ok := a.(time.Time); ok {
		tb, ok := b.(time.Time)
		return ok && ta.Equal(tb)
	}
	return reflect.DeepEqual(a, b)
}

func compare(a, b any) (int, bool) {
	switch x := a.(type) {
	case time.Time:
		y, ok := b.(time.Time)
		if !ok {
			return 0, false
		}
		return x.Compare(y), true
	case string:
		y, ok := b.(string)
		if !ok {
			return 0, false
		}
		return strings.Compare(x, y), true
	}
	fa, ok1 := toFloat(a)
	fb, ok2 := toFloat(b)
	if !ok1 || !ok2 {
		return 0, false
	}
	switch {
	case fa < fb:
		return -1, true
	case fa > fb:
		return 1, true
	}
	return 0, true
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}

func toInt(v any) int {
	f, _ := toFloat(v)
	return int(f)
}

// AsSlice converts any slice value to []any.
func AsSlice(v any) ([]any, bool) { return asSlice(v) }

func asSlice(v any) ([]any, bool) {
	switch t := v.(type) {
	case nil:
		return nil, false
	case []any:
		return t, true
	case []string:
		out := make([]any, len(t))
		for i, s := range t {
			out[i] = s
		}
		return out, true
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Slice {
		out := make([]any, rv.Len())
		for i := range out {
			out[i] = rv.Index(i).Interface()
		}
		return out, true
	}
	return nil, false
}

func normalize(arr []any) []any {
	if arr == nil {
		return []any{}
	}
	return arr
}
