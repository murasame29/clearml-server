// Package project is the MongoDB implementation of the projects repository.
package project

import (
	"fmt"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/project/domain"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const textScoreField = "_text_score"

// dbField maps an API field name to its stored name.
func dbField(name string) string {
	if name == "id" {
		return "_id"
	}
	return name
}

// ToFilter converts a condition tree to a Mongo filter document.
func ToFilter(c domain.Cond) (bson.D, error) {
	switch t := c.(type) {
	case nil:
		return bson.D{}, nil
	case domain.And:
		parts, err := children(t)
		if err != nil || len(parts) == 0 {
			return bson.D{}, err
		}
		if len(parts) == 1 {
			return parts[0].(bson.D), nil
		}
		return bson.D{{Key: "$and", Value: parts}}, nil
	case domain.Or:
		parts, err := children(t)
		if err != nil {
			return nil, err
		}
		if len(parts) == 0 {
			return bson.D{{Key: "$nor", Value: bson.A{bson.D{}}}}, nil
		}
		return bson.D{{Key: "$or", Value: parts}}, nil
	case domain.Field:
		return fieldFilter(t)
	}
	return nil, fmt.Errorf("unsupported condition %T", c)
}

func children[T ~[]domain.Cond](items T) (bson.A, error) {
	out := bson.A{}
	for _, item := range items {
		f, err := ToFilter(item)
		if err != nil {
			return nil, err
		}
		if len(f) == 0 {
			continue
		}
		out = append(out, f)
	}
	return out, nil
}

func fieldFilter(f domain.Field) (bson.D, error) {
	name := dbField(f.Name)
	op := func(key string, value any) bson.D {
		return bson.D{{Key: name, Value: bson.D{{Key: key, Value: value}}}}
	}
	switch f.Op {
	case domain.OpEq:
		if f.Value == nil {
			return bson.D{{Key: name, Value: nil}}, nil
		}
		return bson.D{{Key: name, Value: array(f.Value)}}, nil
	case domain.OpNe:
		return op("$ne", array(f.Value)), nil
	case domain.OpIn:
		return op("$in", array(f.Value)), nil
	case domain.OpNin:
		return op("$nin", array(f.Value)), nil
	case domain.OpAll:
		return op("$all", array(f.Value)), nil
	case domain.OpNotAll:
		return bson.D{{Key: name, Value: bson.D{{Key: "$not", Value: bson.D{{Key: "$all", Value: array(f.Value)}}}}}}, nil
	case domain.OpSize:
		return op("$size", f.Value), nil
	case domain.OpNotSize:
		return bson.D{{Key: name, Value: bson.D{{Key: "$not", Value: bson.D{{Key: "$size", Value: f.Value}}}}}}, nil
	case domain.OpExists:
		return op("$exists", f.Value), nil
	case domain.OpGte:
		return op("$gte", f.Value), nil
	case domain.OpLte:
		return op("$lte", f.Value), nil
	case domain.OpRegex:
		re, ok := f.Value.(domain.Regex)
		if !ok {
			return nil, fmt.Errorf("regex condition requires a Regex value")
		}
		d := bson.D{{Key: "$regex", Value: re.Pattern}}
		if re.IgnoreCase {
			d = append(d, bson.E{Key: "$options", Value: "i"})
		}
		return bson.D{{Key: name, Value: d}}, nil
	}
	return nil, fmt.Errorf("unsupported operator %q", f.Op)
}

// array converts typed string slices to bson arrays and keeps other values.
func array(v any) any {
	switch t := v.(type) {
	case []string:
		out := make(bson.A, len(t))
		for i, s := range t {
			out[i] = s
		}
		return out
	case []any:
		out := make(bson.A, len(t))
		for i, s := range t {
			out[i] = array(s)
		}
		return out
	}
	return v
}

// normalize converts decoded bson values to plain Go values; "_id" becomes "id".
func normalize(v any) any {
	switch t := v.(type) {
	case bson.M:
		return normalizeMap(map[string]any(t))
	case map[string]any:
		return normalizeMap(t)
	case bson.D:
		m := make(map[string]any, len(t))
		for _, e := range t {
			m[e.Key] = e.Value
		}
		return normalizeMap(m)
	case bson.A:
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = normalize(item)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = normalize(item)
		}
		return out
	case bson.DateTime:
		return t.Time().UTC()
	case time.Time:
		return t.UTC()
	case int32:
		return int(t)
	}
	return v
}

func normalizeMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		if k == textScoreField {
			continue
		}
		if k == "_id" {
			k = "id"
		}
		out[k] = normalize(v)
	}
	return out
}

// toDBDoc converts a domain document to its stored form.
func toDBDoc(doc domain.Doc) bson.D {
	out := make(bson.D, 0, len(doc))
	if id, ok := doc["id"]; ok {
		out = append(out, bson.E{Key: "_id", Value: id})
	}
	for k, v := range doc {
		if k == "id" || v == nil {
			continue
		}
		out = append(out, bson.E{Key: k, Value: array(v)})
	}
	return out
}

// projectionDoc builds the Find projection from include and exclude lists.
func projectionDoc(include, exclude []string, text bool) bson.D {
	out := bson.D{}
	skip := map[string]bool{}
	for _, f := range exclude {
		skip[f] = true
	}
	if len(include) > 0 {
		for _, f := range include {
			if !skip[f] || f == "id" {
				out = append(out, bson.E{Key: dbField(f), Value: 1})
			}
		}
	} else {
		for _, f := range exclude {
			if f != "id" {
				out = append(out, bson.E{Key: dbField(f), Value: 0})
			}
		}
	}
	if text {
		out = append(out, bson.E{Key: textScoreField, Value: bson.D{{Key: "$meta", Value: "textScore"}}})
	}
	return out
}

func sortDoc(sorts []domain.Sort) bson.D {
	out := bson.D{}
	for _, s := range sorts {
		dir := 1
		if s.Desc {
			dir = -1
		}
		if s.TextScore {
			out = append(out, bson.E{Key: textScoreField, Value: bson.D{{Key: "$meta", Value: "textScore"}}})
			continue
		}
		out = append(out, bson.E{Key: dbField(strings.TrimPrefix(s.Field, "+")), Value: dir})
	}
	return out
}

// ScopeMatch builds the match document selecting the entities of a scope.
func ScopeMatch(s domain.Scope) bson.D {
	out := bson.D{}
	if s.AllowPublic {
		out = append(out, bson.E{Key: "company", Value: bson.D{{Key: "$in", Value: bson.A{"", s.Company}}}})
	} else {
		out = append(out, bson.E{Key: "company", Value: s.Company})
	}
	denied := s.DeniedProjects
	if s.NoProjectFilter {
		return withDenied(out, nil, denied)
	}
	ids := array(append([]string(nil), s.Projects...)).(bson.A)
	if s.NullProject {
		ids = append(ids, nil)
	}
	if len(ids) == 0 {
		return withDenied(out, nil, denied)
	}
	return withDenied(out, ids, denied)
}

// withDenied adds the project clause: $in when ids are given and $nin when projects are denied, in one document.
func withDenied(out bson.D, ids bson.A, denied []string) bson.D {
	if len(ids) == 0 && len(denied) == 0 {
		return out
	}
	clause := bson.D{}
	if len(ids) > 0 {
		clause = append(clause, bson.E{Key: "$in", Value: ids})
	}
	if len(denied) > 0 {
		clause = append(clause, bson.E{Key: "$nin", Value: array(append([]string(nil), denied...))})
	}
	return append(out, bson.E{Key: "project", Value: clause})
}

// rawMatch converts a raw match map (already using Mongo operators) to bson.
func rawMatch(m map[string]any) bson.D {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sortStrings(keys)
	out := make(bson.D, 0, len(keys))
	for _, k := range keys {
		out = append(out, bson.E{Key: k, Value: rawValue(m[k])})
	}
	return out
}

func rawValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		return rawMatch(t)
	case []any:
		out := make(bson.A, len(t))
		for i, item := range t {
			out[i] = rawValue(item)
		}
		return out
	case []string:
		return array(t)
	}
	return v
}

func sortStrings(items []string) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j-1] > items[j]; j-- {
			items[j-1], items[j] = items[j], items[j-1]
		}
	}
}
