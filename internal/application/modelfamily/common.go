package modelfamily

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	store "github.com/clearml/clearml-server/internal/infrastructure/mongo/modelfamily"
)

const deletedPrefix = "__DELETED__"

var (
	errRequired = func(field string) *APIError { return store.ValidationError("field is required!", "field", field) }
	modelFields = map[string]bool{
		"id": true, "name": true, "parent": true, "project": true, "created": true, "task": true, "comment": true,
		"tags": true, "system_tags": true, "uri": true, "framework": true, "design": true, "labels": true, "ready": true,
		"last_update": true, "last_change": true, "last_changed_by": true, "ui_cache": true, "company_origin": true,
		"metadata": true, "last_iteration": true, "last_metrics": true, "unique_metrics": true, "company": true, "user": true,
	}
	// userSetAllowed lists the fields accepted by Model.safe_update.
	userSetAllowed   = []string{"name", "project", "created", "comment", "tags", "system_tags", "uri", "ui_cache", "metadata"}
	lastUpdateFields = []string{"uri", "framework", "design", "labels", "ready", "metadata", "system_tags", "tags"}
	createFields     = []struct{ name, kind string }{
		{"name", ""}, {"tags", "list"}, {"system_tags", "list"}, {"task", "Task"}, {"comment", ""}, {"uri", ""},
		{"project", "Project"}, {"parent", "Model"}, {"framework", ""}, {"design", "dict"}, {"labels", "dict"},
		{"ready", ""}, {"metadata", "list"},
	}
)

// args reads typed request fields and collects the first validation error.
type args struct {
	d   map[string]any
	err error
}

func (a *args) fail(err error) {
	if a.err == nil {
		a.err = err
	}
}

func (a *args) str(key string, required bool) string {
	v, ok := a.d[key]
	if !ok || v == nil {
		if required {
			a.fail(errRequired(key))
		}
		return ""
	}
	s, ok := v.(string)
	if !ok {
		a.fail(store.ValidationError("string expected", "field", key))
	}
	return s
}

func (a *args) hasStr(key string) bool {
	v, ok := a.d[key].(string)
	return ok && v != ""
}

func (a *args) boolean(key string, def bool) bool {
	v, ok := a.d[key]
	if !ok || v == nil {
		return def
	}
	b, ok := v.(bool)
	if !ok {
		a.fail(store.ValidationError("boolean expected", "field", key))
	}
	return b
}

func (a *args) integer(key string) *int64 {
	v, ok := a.d[key]
	if !ok || v == nil {
		return nil
	}
	switch n := v.(type) {
	case float64:
		if n != math.Trunc(n) {
			a.fail(store.ValidationError("integer expected", "field", key))
			return nil
		}
		value := int64(n)
		return &value
	case json.Number:
		value, err := n.Int64()
		if err != nil {
			a.fail(store.ValidationError("integer expected", "field", key))
			return nil
		}
		return &value
	}
	a.fail(store.ValidationError("integer expected", "field", key))
	return nil
}

func (a *args) strList(key string, required bool, minLen int) []string {
	v, ok := a.d[key]
	if !ok || v == nil {
		if required || minLen > 0 {
			a.fail(errRequired(key))
		}
		return nil
	}
	list, ok := v.([]any)
	if !ok {
		a.fail(store.ValidationError("list expected", "field", key))
		return nil
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		s, ok := item.(string)
		if !ok {
			a.fail(store.ValidationError("string items expected", "field", key))
			return nil
		}
		out = append(out, s)
	}
	if len(out) < minLen {
		a.fail(store.ValidationError(fmt.Sprintf("value '%v' length is lower than allowed minimum '%d'.", list, minLen), "field", key))
	}
	return out
}

func (a *args) dict(key string) map[string]any {
	v, ok := a.d[key]
	if !ok || v == nil {
		return nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		a.fail(store.ValidationError("dictionary expected", "field", key))
	}
	return m
}

func cloneMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func anyList(values []string) []any {
	out := make([]any, len(values))
	for i, s := range values {
		out[i] = s
	}
	return out
}

func containsStr(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func asStrings(v any) []string {
	switch t := v.(type) {
	case []string:
		return t
	case []any:
		out := make([]string, 0, len(t))
		for _, item := range t {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// escapeKey ports ParameterKeyEscaper.escape.
func escapeKey(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", store.ValidationError("Empty key is not allowed")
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

// unescapeKey ports ParameterKeyEscaper.unescape.
func unescapeKey(value string) string {
	parts := strings.Split(value, "%%")
	for i, p := range parts {
		p = strings.ReplaceAll(p, "%2E", ".")
		p = strings.ReplaceAll(p, "%24", "$")
		p = strings.ReplaceAll(p, "%_%_", "__")
		parts[i] = p
	}
	value = strings.Join(parts, "%")
	if strings.HasPrefix(value, "%_") {
		value = "_" + value[2:]
	}
	return value
}

func escapeMetadata(fields map[string]any) error {
	md, ok := fields["metadata"].(map[string]any)
	if !ok || len(md) == 0 {
		return nil
	}
	out := make(map[string]any, len(md))
	for k, val := range md {
		ek, err := escapeKey(k)
		if err != nil {
			return err
		}
		out[ek] = val
	}
	fields["metadata"] = out
	return nil
}

func processMetadataPath(path string) (string, error) {
	parts := strings.Split(path, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return "", store.ValidationError("invalid field", "path", path)
	}
	for i, p := range parts {
		ek, err := escapeKey(unescapeKey(p))
		if err != nil {
			return "", err
		}
		parts[i] = ek
	}
	return strings.Join(parts, "."), nil
}

func escapePaths(paths []string) ([]string, error) {
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = p
		if strings.HasPrefix(p, "metadata.") || strings.HasPrefix(p, "-metadata.") {
			e, err := processMetadataPath(p)
			if err != nil {
				return nil, err
			}
			out[i] = e
		}
	}
	return out, nil
}

// escapeQueryParameters ports Metadata.escape_query_parameters.
func escapeQueryParameters(data map[string]any) (map[string]any, error) {
	if len(data) == 0 {
		return data, nil
	}
	out := make(map[string]any, len(data))
	for k, val := range data {
		key := k
		if strings.HasPrefix(k, "metadata.") || strings.HasPrefix(k, "-metadata.") {
			e, err := processMetadataPath(k)
			if err != nil {
				return nil, err
			}
			key = e
		}
		out[key] = val
	}
	proj, _ := out["projection"].([]any)
	if len(proj) == 0 {
		proj, _ = out["only_fields"].([]any)
	}
	if len(proj) > 0 {
		delete(out, "only_fields")
		if err := escapeListField(out, "projection", proj); err != nil {
			return nil, err
		}
	}
	if list, ok := out["order_by"].([]any); ok {
		if err := escapeListField(out, "order_by", list); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func escapeListField(out map[string]any, key string, list []any) error {
	strs := asStrings(list)
	if len(strs) != len(list) || len(strs) == 0 {
		return nil
	}
	escaped, err := escapePaths(strs)
	if err != nil {
		return err
	}
	out[key] = anyList(escaped)
	return nil
}

var systemTagNames = map[string]bool{"active": true, "archived": true}

// conformTagFields ports conform_tag_fields: upgrades the tags of clients older than 2.3 in place.
func (c *call) conformTagFields(doc map[string]any, validate bool) error {
	if _, ok := doc["tags"]; !ok {
		return nil
	}
	tags, hasTags := doc["tags"].([]any)
	system, _ := doc["system_tags"].([]any)
	if validate {
		for _, list := range [][]any{tags, system} {
			var bad []string
			for _, t := range list {
				if s, ok := t.(string); ok && strings.HasPrefix(s, "__$") {
					bad = append(bad, s)
				}
			}
			if len(bad) > 0 {
				return store.FieldsValueError("unsupported tag prefix", "values", bad)
			}
		}
	}
	if !c.atLeast(2, 3) && hasTags && len(system) == 0 {
		userTags, sysTags := partitionTags(asStrings(tags), asStrings(system))
		doc["tags"] = anyList(userTags)
		doc["system_tags"] = anyList(sysTags)
	}
	return nil
}

func partitionTags(tags, system []string) ([]string, []string) {
	sys := map[string]bool{}
	for _, s := range system {
		sys[s] = true
	}
	user := map[string]bool{}
	for _, t := range tags {
		name := strings.TrimPrefix(t, "-")
		if systemTagNames[t] || systemTagNames[name] {
			sys[t] = true
		} else {
			user[t] = true
		}
	}
	return sortedSet(user), sortedSet(sys)
}

func sortedSet(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// conformModelData ports conform_model_data: sorted tags for output and metadata unescaping.
func (c *call) conformModelData(docs ...map[string]any) {
	mergeTags := !c.atLeast(2, 3)
	oldClient := c.version.Compare(v(2, 16)) <= 0
	for _, doc := range docs {
		if mergeTags {
			if sys := asStrings(doc["system_tags"]); len(sys) > 0 {
				set := map[string]bool{}
				for _, t := range asStrings(doc["tags"]) {
					set[t] = true
				}
				for _, t := range sys {
					set[t] = true
				}
				doc["tags"] = anyList(sortedSet(set))
			}
		}
		for _, f := range []string{"system_tags", "tags"} {
			if list := asStrings(doc[f]); len(list) > 0 {
				sorted := append([]string{}, list...)
				sort.Strings(sorted)
				doc[f] = anyList(sorted)
			}
		}
		if _, ok := doc["metadata"]; ok && oldClient {
			doc["metadata"] = []any{}
			continue
		}
		if md, ok := doc["metadata"].(map[string]any); ok && len(md) > 0 {
			out := make(map[string]any, len(md))
			for k, val := range md {
				out[unescapeKey(k)] = val
			}
			doc["metadata"] = out
		}
	}
}

func docsToMaps(docs []Doc) []map[string]any {
	out := make([]map[string]any, len(docs))
	for i, d := range docs {
		out[i] = d
	}
	return out
}

func asBool(v any) bool {
	b, _ := v.(bool)
	return b
}
