package project

import (
	"sort"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/project/domain"
	"github.com/clearml/clearml-server/internal/model"
)

var (
	version23 = model.Version{Major: 2, Minor: 3}
	// projectSystemTagNames are the tags moved to system_tags for pre 2.3 clients.
	projectSystemTagNames = map[string]bool{
		"archived": true, "-archived": true, "public": true, "-public": true, "default": true, "-default": true,
	}
)

// partitionTags splits tags into user and system tags for the project entity.
func partitionTags(tags, systemTags []string) (user, system []string) {
	system = append(system, systemTags...)
	seen := map[string]bool{}
	for _, t := range systemTags {
		seen[t] = true
	}
	for _, t := range tags {
		if projectSystemTagNames[t] {
			if !seen[t] {
				seen[t] = true
				system = append(system, t)
			}
			continue
		}
		user = append(user, t)
	}
	return uniqueStrings(user), system
}

// conformTagFields upgrades old client tags in place (services.utils.conform_tag_fields).
func conformTagFields(req *model.Request, doc map[string]any, validate bool) *apiError {
	raw, ok := doc["tags"]
	if !ok {
		return nil
	}
	tags, _ := asStringList(raw)
	system, _ := asStringList(doc["system_tags"])
	if validate {
		var unsupported []string
		for _, values := range [][]string{tags, system} {
			for _, v := range values {
				if strings.HasPrefix(v, opPrefix) {
					unsupported = append(unsupported, v)
				}
			}
		}
		if len(unsupported) > 0 {
			return errFieldsValue("unsupported tag prefix", "values", unsupported)
		}
	}
	if req.RequestedVersion.Compare(version23) < 0 && raw != nil && len(system) == 0 {
		newTags, newSystem := partitionTags(tags, nil)
		doc["tags"] = toAny(newTags)
		doc["system_tags"] = toAny(newSystem)
	}
	return nil
}

func asStringList(v any) ([]string, bool) {
	items, ok := domain.AsSlice(v)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out, true
}

// conformOutputTags sorts tags and merges system tags into tags for old clients.
func conformOutputTags(req *model.Request, docs ...map[string]any) {
	merge := req.RequestedVersion.Compare(version23) < 0
	for _, doc := range docs {
		if merge {
			if system, _ := asStringList(doc["system_tags"]); len(system) > 0 {
				tags, _ := asStringList(doc["tags"])
				doc["tags"] = toAny(uniqueStrings(append(append([]string(nil), tags...), system...)))
			}
		}
		for _, field := range []string{"system_tags", "tags"} {
			if tags, ok := asStringList(doc[field]); ok && len(tags) > 0 {
				sort.Strings(tags)
				doc[field] = toAny(tags)
			}
		}
	}
}

// withDefaults fills the field defaults a loaded mongoengine document would carry.
func withDefaults(doc domain.Doc) domain.Doc {
	if _, ok := doc["featured"]; !ok {
		doc["featured"] = 9999
	}
	for _, f := range []string{"tags", "system_tags", "path"} {
		if v, ok := doc[f]; !ok || v == nil {
			doc[f] = []any{}
		}
	}
	return doc
}

// properDict applies defaults, then the include and exclude projection (to_proper_dict).
func properDict(doc domain.Doc, include, exclude []string) domain.Doc {
	doc = withDefaults(copyMap(doc))
	for k := range doc {
		if strings.HasPrefix(k, "_") {
			delete(doc, k)
		}
	}
	if len(include) > 0 {
		keep := make(map[string]bool, len(include))
		for _, f := range include {
			keep[strings.SplitN(f, ".", 2)[0]] = true
		}
		for k := range doc {
			if !keep[k] {
				delete(doc, k)
			}
		}
	}
	for _, f := range exclude {
		delete(doc, f)
	}
	return doc
}

// formatTime renders a timestamp like the Python API (ISO 8601 with +00:00).
func formatTime(t time.Time) string {
	t = t.UTC()
	if t.Nanosecond()/1000 == 0 {
		return t.Format("2006-01-02T15:04:05") + "+00:00"
	}
	return t.Format("2006-01-02T15:04:05.000000") + "+00:00"
}

// jsonSafe converts storage values (times, typed slices) to JSON-ready values.
func jsonSafe(v any) any {
	switch t := v.(type) {
	case time.Time:
		return formatTime(t)
	case map[string]any:
		for k, item := range t {
			t[k] = jsonSafe(item)
		}
		return t
	case []any:
		for i, item := range t {
			t[i] = jsonSafe(item)
		}
		return t
	case []string:
		return toAny(t)
	case []domain.Doc:
		out := make([]any, len(t))
		for i, d := range t {
			out[i] = jsonSafe(d)
		}
		return out
	}
	return v
}
