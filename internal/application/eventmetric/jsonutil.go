package eventmetric

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

type obj = map[string]any

func asMap(v any) obj {
	m, _ := v.(map[string]any)
	return m
}

func asSlice(v any) []any {
	switch s := v.(type) {
	case []any:
		return s
	case []obj:
		out := make([]any, len(s))
		for i := range s {
			out[i] = s[i]
		}
		return out
	}
	return nil
}

func asString(v any) string {
	switch s := v.(type) {
	case string:
		return s
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}

func asFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f, err == nil
	}
	return 0, false
}

func asInt(v any) (int64, bool) {
	switch n := v.(type) {
	case int:
		return int64(n), true
	case int32:
		return int64(n), true
	case int64:
		return n, true
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return i, true
		}
	case string:
		if i, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64); err == nil {
			return i, true
		}
	}
	f, ok := asFloat(v)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return int64(f), true
}

func intOr(v any, def int64) int64 {
	if i, ok := asInt(v); ok {
		return i
	}
	return def
}

// nget walks nested maps and returns nil if any step is missing.
func nget(v any, path ...string) any {
	cur := v
	for _, key := range path {
		m := asMap(cur)
		if m == nil {
			return nil
		}
		cur = m[key]
	}
	return cur
}

func sourcesOf(hits any) []obj {
	items := asSlice(hits)
	out := make([]obj, 0, len(items))
	for _, item := range items {
		if src := asMap(nget(item, "_source")); src != nil {
			out = append(out, src)
		}
	}
	return out
}

func hitsOf(res obj) []any { return asSlice(nget(res, "hits", "hits")) }

func totalOf(res obj) int64 { return intOr(nget(res, "hits", "total", "value"), 0) }

func eventSources(res obj) []obj { return sourcesOf(hitsOf(res)) }

func bucketsOf(v any) []obj {
	items := asSlice(nget(v, "buckets"))
	out := make([]obj, 0, len(items))
	for _, item := range items {
		if m := asMap(item); m != nil {
			out = append(out, m)
		}
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, v := range values {
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}
