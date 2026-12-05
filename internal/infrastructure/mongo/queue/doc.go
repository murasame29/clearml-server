package mongoqueue

import (
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/queue/domain"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	queueCollection   = "queue"
	taskCollection    = "task"
	projectCollection = "project"
)

type entryDoc struct {
	Task  string    `bson:"task"`
	Added time.Time `bson:"added,omitempty"`
}

type metadataDoc struct {
	Key   string `bson:"key"`
	Type  string `bson:"type"`
	Value string `bson:"value"`
}

type queueDoc struct {
	ID          string                 `bson:"_id"`
	Name        string                 `bson:"name"`
	DisplayName string                 `bson:"display_name,omitempty"`
	Company     string                 `bson:"company"`
	Created     time.Time              `bson:"created"`
	Tags        []string               `bson:"tags"`
	SystemTags  []string               `bson:"system_tags"`
	Entries     []entryDoc             `bson:"entries"`
	LastUpdate  time.Time              `bson:"last_update,omitempty"`
	Metadata    map[string]metadataDoc `bson:"metadata,omitempty"`
}

func toDoc(q domain.Queue) queueDoc {
	d := queueDoc{
		ID: q.ID, Name: q.Name, DisplayName: q.DisplayName, Company: q.Company,
		Created: q.Created, LastUpdate: q.LastUpdate, Tags: q.Tags, SystemTags: q.SystemTags,
		Entries: make([]entryDoc, 0, len(q.Entries)),
	}
	for _, e := range q.Entries {
		d.Entries = append(d.Entries, entryDoc{Task: e.Task, Added: e.Added})
	}
	if len(q.Metadata) > 0 {
		d.Metadata = make(map[string]metadataDoc, len(q.Metadata))
		for k, v := range q.Metadata {
			d.Metadata[k] = metadataDoc(v)
		}
	}
	return d
}

func (d queueDoc) toDomain() domain.Queue {
	q := domain.Queue{
		ID: d.ID, Name: d.Name, DisplayName: d.DisplayName, Company: d.Company,
		Created: d.Created, LastUpdate: d.LastUpdate, Tags: d.Tags, SystemTags: d.SystemTags,
	}
	for _, e := range d.Entries {
		q.Entries = append(q.Entries, domain.Entry{Task: e.Task, Added: e.Added})
	}
	if len(d.Metadata) > 0 {
		q.Metadata = make(map[string]domain.MetadataItem, len(d.Metadata))
		for k, v := range d.Metadata {
			q.Metadata[k] = domain.MetadataItem(v)
		}
	}
	return q
}

// normalize converts decoded BSON values into plain Go maps, slices and times.
func normalize(v any) any {
	switch t := v.(type) {
	case bson.M:
		out := make(map[string]any, len(t))
		for k, item := range t {
			out[k] = normalize(item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, item := range t {
			out[k] = normalize(item)
		}
		return out
	case bson.D:
		out := make(map[string]any, len(t))
		for _, e := range t {
			out[e.Key] = normalize(e.Value)
		}
		return out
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

// properDoc renames _id to id and drops private fields.
func properDoc(raw bson.M) map[string]any {
	doc, _ := normalize(raw).(map[string]any)
	if id, ok := doc["_id"]; ok {
		doc["id"] = id
	}
	for k := range doc {
		if strings.HasPrefix(k, "_") {
			delete(doc, k)
		}
	}
	return doc
}

// projectPaths keeps only the given dotted paths, descending into lists.
func projectPaths(src any, paths [][]string) any {
	switch t := src.(type) {
	case map[string]any:
		groups := map[string][][]string{}
		whole := map[string]bool{}
		for _, p := range paths {
			if len(p) == 1 {
				whole[p[0]] = true
			} else {
				groups[p[0]] = append(groups[p[0]], p[1:])
			}
		}
		out := map[string]any{}
		for key, val := range t {
			switch {
			case whole[key]:
				out[key] = val
			case len(groups[key]) > 0:
				out[key] = projectPaths(val, groups[key])
			}
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = projectPaths(item, paths)
		}
		return out
	}
	return src
}

// excludePaths removes the given dotted paths, descending into lists.
func excludePaths(src any, paths [][]string) {
	switch t := src.(type) {
	case map[string]any:
		for _, p := range paths {
			if len(p) == 1 {
				delete(t, p[0])
			} else if child, ok := t[p[0]]; ok {
				excludePaths(child, [][]string{p[1:]})
			}
		}
	case []any:
		for _, item := range t {
			excludePaths(item, paths)
		}
	}
}

func splitPaths(fields []string) [][]string {
	out := make([][]string, 0, len(fields))
	for _, f := range fields {
		out = append(out, strings.Split(f, "."))
	}
	return out
}
