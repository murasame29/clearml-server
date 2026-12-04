package project

import (
	"sort"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/project/domain"
)

const nameSeparator = "/"

// str returns a string field or "".
func str(d domain.Doc, key string) string {
	s, _ := d[key].(string)
	return s
}

// strs returns a list-of-strings field.
func strs(d domain.Doc, key string) []string {
	items, ok := domain.AsSlice(d[key])
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func toAny(items []string) []any {
	out := make([]any, len(items))
	for i, s := range items {
		out[i] = s
	}
	return out
}

func contains(items []string, v string) bool {
	for _, i := range items {
		if i == v {
			return true
		}
	}
	return false
}

func sortedUnique(items []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(items))
	for _, i := range items {
		if !seen[i] {
			seen[i] = true
			out = append(out, i)
		}
	}
	sort.Strings(out)
	return out
}

func idsOf(docs []domain.Doc) []string {
	out := make([]string, 0, len(docs))
	for _, d := range docs {
		out = append(out, str(d, "id"))
	}
	return out
}

func eqCond(field string, v any) domain.Cond {
	return domain.Field{Name: field, Op: domain.OpEq, Value: v}
}

func inCond(field string, vals []string) domain.Cond {
	return domain.Field{Name: field, Op: domain.OpIn, Value: toAny(vals)}
}

func ninCond(field string, vals ...string) domain.Cond {
	return domain.Field{Name: field, Op: domain.OpNin, Value: toAny(vals)}
}

// projectDepth counts non-empty name segments.
func projectDepth(name string) int {
	n := 0
	for _, p := range strings.Split(name, nameSeparator) {
		if p != "" {
			n++
		}
	}
	return n
}

// validateProjectName removes redundant separators and returns the cleaned name and its location.
func validateProjectName(name string, raiseIfEmpty bool) (string, string, *apiError) {
	var parts []string
	for _, p := range strings.Split(name, nameSeparator) {
		if p != "" {
			parts = append(parts, strings.TrimSpace(p))
		}
	}
	if len(parts) == 0 {
		if raiseIfEmpty {
			return "", "", errInvalidProjectName(name)
		}
		return "", "", nil
	}
	return strings.Join(parts, nameSeparator), strings.Join(parts[:len(parts)-1], nameSeparator), nil
}

func basenameOf(name string) (string, *apiError) {
	parts := strings.Split(name, nameSeparator)
	base := strings.TrimSpace(parts[len(parts)-1])
	if len([]rune(base)) < minNameLength {
		return "", errValidation("Project name should be at least 1 characters", "name", base)
	}
	return base, nil
}

const minNameLength = 1

func utcMillis(t time.Time) time.Time {
	return t.UTC().Truncate(time.Millisecond)
}
