package queue

import (
	"sort"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/queue/domain"
	"github.com/clearml/clearml-server/internal/model"
)

var keyEscapes = [][2]string{{".", "%2E"}, {"$", "%24"}, {"__", "%_%_"}}

// escapeKey mirrors ParameterKeyEscaper.escape so metadata keys are safe mongo field names.
func escapeKey(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", domain.ErrValidation("Empty key is not allowed")
	}
	value = strings.ReplaceAll(value, "%", "%%")
	for _, e := range keyEscapes {
		value = strings.ReplaceAll(value, e[0], e[1])
	}
	if strings.HasPrefix(value, "_") {
		value = "%_" + value[1:]
	}
	return value, nil
}

func unescapeKey(value string) string {
	parts := strings.Split(value, "%%")
	for i, p := range parts {
		for _, e := range keyEscapes {
			p = strings.ReplaceAll(p, e[1], e[0])
		}
		parts[i] = p
	}
	value = strings.Join(parts, "%")
	if strings.HasPrefix(value, "%_") {
		value = "_" + value[2:]
	}
	return value
}

func escapeMetadataItems(items map[string]domain.MetadataItem) (map[string]domain.MetadataItem, error) {
	out := make(map[string]domain.MetadataItem, len(items))
	for k, v := range items {
		ek, err := escapeKey(k)
		if err != nil {
			return nil, err
		}
		out[ek] = v
	}
	return out, nil
}

func metadataItemDict(m domain.MetadataItem) map[string]any {
	return map[string]any{"key": m.Key, "type": m.Type, "value": m.Value}
}

// formatTime renders a datetime like the server JSON encoder (ISO 8601, UTC).
func formatTime(t time.Time) string {
	t = t.UTC()
	layout := "2006-01-02T15:04:05"
	if t.Nanosecond() >= 1000 {
		layout += ".000000"
	}
	return t.Format(layout) + "+00:00"
}

func stringsOrEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// queueDict builds the get_by_id style queue document.
func queueDict(q *domain.Queue) map[string]any {
	entries := make([]any, 0, len(q.Entries))
	for _, e := range q.Entries {
		entry := map[string]any{"task": e.Task}
		if !e.Added.IsZero() {
			entry["added"] = formatTime(e.Added)
		}
		entries = append(entries, entry)
	}
	doc := map[string]any{
		"id":          q.ID,
		"name":        q.Name,
		"company":     q.Company,
		"tags":        stringsOrEmpty(q.Tags),
		"system_tags": stringsOrEmpty(q.SystemTags),
		"entries":     entries,
		"metadata":    map[string]any{},
	}
	if q.DisplayName != "" {
		doc["display_name"] = q.DisplayName
	}
	if !q.Created.IsZero() {
		doc["created"] = formatTime(q.Created)
	}
	if !q.LastUpdate.IsZero() {
		doc["last_update"] = formatTime(q.LastUpdate)
	}
	if len(q.Metadata) > 0 {
		md := make(map[string]any, len(q.Metadata))
		for k, v := range q.Metadata {
			md[k] = metadataItemDict(v)
		}
		doc["metadata"] = md
	}
	return doc
}

// partitionQueueTags splits legacy client tags into user and system tags.
func partitionQueueTags(tags []string) (user, system []string) {
	systemNames := map[string]bool{"default": true, "-default": true}
	seen := map[string]bool{}
	for _, t := range tags {
		if seen[t] {
			continue
		}
		seen[t] = true
		if systemNames[t] {
			system = append(system, t)
		} else {
			user = append(user, t)
		}
	}
	return user, system
}

func legacyTags(req *model.Request) bool {
	return req.RequestedVersion.Compare(model.Version{Major: 2, Minor: 3}) < 0
}

// conformTags upgrades the tags of pre-2.3 clients and returns the effective pair.
func conformTags(req *model.Request, tags, systemTags []string) ([]string, []string) {
	if legacyTags(req) && tags != nil && len(systemTags) == 0 {
		return partitionQueueTags(tags)
	}
	return tags, systemTags
}

func toStringSlice(v any) []string {
	switch t := v.(type) {
	case []string:
		return t
	case []any:
		out := make([]string, 0, len(t))
		for _, i := range t {
			if s, ok := i.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// conformOutputTags sorts tags and merges system tags into tags for pre-2.3 clients.
func conformOutputTags(req *model.Request, doc map[string]any) {
	if legacyTags(req) {
		if system := toStringSlice(doc["system_tags"]); len(system) > 0 {
			merged := map[string]bool{}
			for _, t := range toStringSlice(doc["tags"]) {
				merged[t] = true
			}
			for _, t := range system {
				merged[t] = true
			}
			list := make([]string, 0, len(merged))
			for t := range merged {
				list = append(list, t)
			}
			doc["tags"] = list
		}
	}
	for _, field := range []string{"system_tags", "tags"} {
		if tags := toStringSlice(doc[field]); len(tags) > 0 {
			sorted := append([]string(nil), tags...)
			sort.Strings(sorted)
			doc[field] = sorted
		}
	}
}

// unescapeMetadata restores metadata keys; clients up to 2.16 get an empty list.
func unescapeMetadata(req *model.Request, doc map[string]any) {
	md, has := doc["metadata"]
	if !has {
		return
	}
	if req.RequestedVersion.Compare(model.Version{Major: 2, Minor: 16}) <= 0 {
		doc["metadata"] = []any{}
		return
	}
	obj, ok := md.(map[string]any)
	if !ok || len(obj) == 0 {
		return
	}
	out := make(map[string]any, len(obj))
	for k, v := range obj {
		out[unescapeKey(k)] = v
	}
	doc["metadata"] = out
}

func conformQueueDoc(req *model.Request, doc map[string]any) {
	conformOutputTags(req, doc)
	unescapeMetadata(req, doc)
}

// jsonValue converts times in a repository document to their JSON string form.
func jsonValue(v any) any {
	switch t := v.(type) {
	case time.Time:
		return formatTime(t)
	case map[string]any:
		for k, item := range t {
			t[k] = jsonValue(item)
		}
		return t
	case []any:
		for i, item := range t {
			t[i] = jsonValue(item)
		}
		return t
	}
	return v
}
