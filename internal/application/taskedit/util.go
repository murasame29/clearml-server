package taskedit

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/taskedit/domain"
	"github.com/clearml/clearml-server/internal/model"
)

const deletedPrefix = "__DELETED__"

func asMap(v any) (map[string]any, bool) {
	m, ok := v.(map[string]any)
	return m, ok
}

// asList converts supported slice types to []any.
func asList(v any) ([]any, bool) {
	switch t := v.(type) {
	case []any:
		return t, true
	case []string:
		out := make([]any, len(t))
		for i, s := range t {
			out[i] = s
		}
		return out, true
	case []map[string]any:
		out := make([]any, len(t))
		for i, s := range t {
			out[i] = s
		}
		return out, true
	}
	return nil, false
}

func asString(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok
}

func strList(v any) []string {
	items, ok := asList(v)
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

func toAnyList(items []string) []any {
	out := make([]any, len(items))
	for i, s := range items {
		out[i] = s
	}
	return out
}

func docString(d map[string]any, key string) string {
	s, _ := d[key].(string)
	return s
}

func toInt(v any) (int64, bool) {
	switch t := v.(type) {
	case int:
		return int64(t), true
	case int32:
		return int64(t), true
	case int64:
		return t, true
	case float64:
		if t == float64(int64(t)) {
			return int64(t), true
		}
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return i, true
		}
		if f, err := t.Float64(); err == nil && f == float64(int64(f)) {
			return int64(f), true
		}
	}
	return 0, false
}

// truthy follows Python truthiness for decoded JSON values.
func truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != ""
	case map[string]any:
		return len(t) > 0
	case []any:
		return len(t) > 0
	case []string:
		return len(t) > 0
	case json.Number:
		f, err := t.Float64()
		return err != nil || f != 0
	case int:
		return t != 0
	case int32:
		return t != 0
	case int64:
		return t != 0
	case float64:
		return t != 0
	}
	return true
}

// normalize deep-copies a value, turning json.Number into int64 or float64.
func normalize(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = normalize(val)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = normalize(val)
		}
		return out
	case []string:
		return append([]string(nil), t...)
	case []map[string]any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = normalize(val)
		}
		return out
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return i
		}
		f, _ := t.Float64()
		return f
	}
	return v
}

func deepCopy(v any) any { return normalize(v) }

func copyMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	return deepCopy(m).(map[string]any)
}

func nestedGet(m map[string]any, path ...string) (any, bool) {
	var node any = m
	for _, key := range path {
		cur, ok := node.(map[string]any)
		if !ok || len(cur) == 0 {
			return nil, false
		}
		next, ok := cur[key]
		if !ok {
			return nil, false
		}
		node = next
	}
	return node, true
}

func nestedSet(m map[string]any, path []string, value any) {
	node := m
	for _, key := range path[:len(path)-1] {
		next, ok := node[key].(map[string]any)
		if !ok {
			next = map[string]any{}
			node[key] = next
		}
		node = next
	}
	node[path[len(path)-1]] = value
}

func nestedDelete(m map[string]any, path ...string) bool {
	parent := m
	if len(path) > 1 {
		v, ok := nestedGet(m, path[:len(path)-1]...)
		if !ok {
			return false
		}
		parent, ok = v.(map[string]any)
		if !ok {
			return false
		}
	}
	last := path[len(path)-1]
	if _, ok := parent[last]; !ok {
		return false
	}
	delete(parent, last)
	return true
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func uniqueStrings(items []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if !seen[item] {
			seen[item] = true
			out = append(out, item)
		}
	}
	return out
}

func containsString(items []string, s string) bool {
	return slices.Contains(items, s)
}

// pyStr mimics Python str() for decoded JSON values.
func pyStr(v any) string {
	switch t := v.(type) {
	case nil:
		return "None"
	case string:
		return t
	case bool:
		if t {
			return "True"
		}
		return "False"
	case json.Number:
		return t.String()
	case float64:
		s := strconv.FormatFloat(t, 'f', -1, 64)
		if !strings.ContainsAny(s, ".eE") {
			s += ".0"
		}
		return s
	}
	return fmt.Sprint(v)
}

func hashFieldName(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

// escapeKey mirrors ParameterKeyEscaper.escape.
func escapeKey(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", domain.ValidationError("Empty key is not allowed")
	}
	value = strings.ReplaceAll(value, "%", "%%")
	value = strings.ReplaceAll(value, ".", "%2E")
	value = strings.ReplaceAll(value, "$", "%24")
	value = strings.ReplaceAll(value, "__", "%_%_")
	if strings.HasPrefix(value, "_") {
		value = "%_" + value[1:]
	}
	return value, nil
}

func unescapeKey(value string) string {
	parts := strings.Split(value, "%%")
	for i, p := range parts {
		p = strings.ReplaceAll(p, "%2E", ".")
		p = strings.ReplaceAll(p, "%24", "$")
		parts[i] = strings.ReplaceAll(p, "%_%_", "__")
	}
	value = strings.Join(parts, "%")
	if strings.HasPrefix(value, "%_") {
		value = "_" + value[2:]
	}
	return value
}

func escapeMapKeys(m map[string]any) (map[string]any, error) {
	if len(m) == 0 {
		return m, nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		ek, err := escapeKey(k)
		if err != nil {
			return nil, err
		}
		out[ek] = v
	}
	return out, nil
}

func unescapeMapKeys(m map[string]any) map[string]any {
	if len(m) == 0 {
		return m
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[unescapeKey(k)] = v
	}
	return out
}

// formatTime renders a time like the legacy server JSON encoder (fraction only when set).
func formatTime(t time.Time) string { return model.FormatTime(t) }

// jsonSafe converts values in a response so that datetimes are serialized as strings.
func jsonSafe(v any) any {
	switch t := v.(type) {
	case time.Time:
		return formatTime(t)
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = jsonSafe(val)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = jsonSafe(val)
		}
		return out
	case []string:
		return jsonSafe(toAnyList(t))
	}
	return v
}

// safeSort sorts list items, falling back to string order for mixed types.
func safeSort(items []any) []any {
	out := make([]any, len(items))
	copy(out, items)
	allStr := true
	for _, it := range out {
		if _, ok := it.(string); !ok {
			allStr = false
		}
	}
	if allStr {
		sort.SliceStable(out, func(i, j int) bool { return out[i].(string) < out[j].(string) })
		return out
	}
	sort.SliceStable(out, func(i, j int) bool { return fmt.Sprint(out[i]) < fmt.Sprint(out[j]) })
	return out
}

func sortedTags(v any) []any {
	items, ok := asList(v)
	if !ok {
		return nil
	}
	return safeSort(items)
}

// stampFields resolves NowStamp values and sets the named fields to the repository time at.
func stampFields(fields map[string]any, names []string, at time.Time) map[string]any {
	out, _ := domain.ResolveNow(fields, at).(map[string]any)
	for _, name := range names {
		out[name] = at
	}
	return out
}
