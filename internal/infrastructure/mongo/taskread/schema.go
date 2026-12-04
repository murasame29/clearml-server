package taskread

import (
	"sort"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// classSpec describes one Mongo document class the task reads can touch (fields, references, defaults).
type classSpec struct {
	name       string
	collection string
	fields     []string
	exclude    []string
	// refs maps reference field paths to the referenced class name.
	refs map[string]string
	// listPaths are paths of lists of embedded documents (a "*" step is inserted when searching).
	listPaths  []string
	noCompany  bool
	defaults   func(doc map[string]any)
	collations []collationPrefix
}

type collationPrefix struct{ prefix string }

func (c *classSpec) hasField(name string) bool {
	for _, f := range c.fields {
		if f == name {
			return true
		}
	}
	return false
}

func (c *classSpec) excludedByDefault(name string) bool {
	for _, f := range c.exclude {
		if f == name {
			return true
		}
	}
	return false
}

// sortedRefs returns the reference field paths in the order of get_reference_fields().
func (c *classSpec) sortedRefs() []string {
	keys := make([]string, 0, len(c.refs))
	for k := range c.refs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// translatePath mirrors get_dpath_translated_path: "*" follows every list of embedded documents.
func (c *classSpec) translatePath(path string) []string {
	parts := strings.Split(path, ".")
	var out, prefix []string
	for _, p := range parts {
		out = append(out, p)
		prefix = append(prefix, p)
		joined := strings.Join(prefix, ".")
		for _, lp := range c.listPaths {
			if lp == joined {
				out = append(out, "*")
			}
		}
	}
	return out
}

var taskClass = &classSpec{
	name:       "Task",
	collection: "task",
	fields: []string{
		"id", "company", "user", "name", "type", "status", "status_reason", "status_message", "status_changed",
		"comment", "report", "report_assets", "created", "started", "completed", "published", "active_duration",
		"parent", "project", "output", "execution", "tags", "system_tags", "script", "last_worker",
		"last_worker_report", "last_update", "last_change", "last_iteration", "last_metrics", "unique_metrics",
		"metric_stats", "company_origin", "duration", "hyperparams", "configuration", "runtime", "models",
		"container", "enqueue_status", "last_changed_by",
	},
	exclude: []string{"unique_metrics", "company_origin", "enqueue_status"},
	refs: map[string]string{
		"company":             "Company",
		"user":                "User",
		"parent":              "Task",
		"project":             "Project",
		"execution.queue":     "Queue",
		"models.input.model":  "Model",
		"models.output.model": "Model",
	},
	listPaths: []string{"models.input", "models.output"},
	defaults:  taskDefaults,
	collations: []collationPrefix{
		{"execution.parameters."}, {"last_metrics."}, {"hyperparams."},
	},
}

var projectClass = &classSpec{
	name:       "Project",
	collection: "project",
	fields: []string{
		"id", "company", "user", "name", "basename", "description", "created", "tags", "system_tags",
		"default_output_destination", "last_update", "featured", "logo_url", "logo_blob", "company_origin",
		"parent", "path",
	},
	exclude: []string{"logo_blob", "company_origin", "path"},
	refs:    map[string]string{"company": "Company", "user": "User", "parent": "Project"},
	defaults: func(d map[string]any) {
		setDefault(d, "tags", emptyList)
		setDefault(d, "system_tags", emptyList)
		setDefault(d, "featured", int32(9999))
		setDefault(d, "path", emptyList)
	},
}

var queueClass = &classSpec{
	name:       "Queue",
	collection: "queue",
	fields: []string{
		"id", "name", "display_name", "company", "created", "tags", "system_tags", "entries", "last_update",
		"metadata", "resources",
	},
	refs:       map[string]string{"company": "Company", "entries.task": "Task"},
	listPaths:  []string{"entries"},
	collations: []collationPrefix{{"metadata."}},
	defaults: func(d map[string]any) {
		setDefault(d, "tags", emptyList)
		setDefault(d, "system_tags", emptyList)
		setDefault(d, "entries", emptyList)
		setDefault(d, "metadata", emptyMap)
	},
}

var modelClass = &classSpec{
	name:       "Model",
	collection: "model",
	fields: []string{
		"id", "company", "user", "name", "parent", "project", "created", "task", "comment", "tags", "system_tags",
		"uri", "framework", "design", "labels", "ready", "last_update", "last_change", "last_changed_by",
		"ui_cache", "company_origin", "metadata", "last_iteration", "last_metrics", "unique_metrics",
	},
	exclude: []string{"ui_cache", "company_origin", "unique_metrics"},
	refs: map[string]string{
		"company": "Company", "user": "User", "parent": "Model", "project": "Project", "task": "Task",
	},
	defaults: func(d map[string]any) {
		setDefault(d, "tags", emptyList)
		setDefault(d, "system_tags", emptyList)
		setDefault(d, "uri", "")
		setDefault(d, "design", emptyMap)
		setDefault(d, "labels", emptyMap)
		setDefault(d, "ui_cache", emptyMap)
		setDefault(d, "metadata", emptyMap)
		setDefault(d, "last_iteration", int32(0))
		setDefault(d, "last_metrics", emptyMap)
		setDefault(d, "unique_metrics", emptyList)
	},
}

var userClass = &classSpec{
	name:       "User",
	collection: "user",
	fields: []string{
		"id", "company", "name", "family_name", "given_name", "avatar", "preferences", "created_in_version", "created",
	},
	exclude:  []string{"preferences"},
	refs:     map[string]string{"company": "Company"},
	defaults: func(d map[string]any) { setDefault(d, "preferences", "") },
}

var companyClass = &classSpec{
	name:       "Company",
	collection: "company",
	fields:     []string{"id", "name", "defaults"},
	noCompany:  true,
	defaults: func(d map[string]any) {
		def, ok := d["defaults"].(map[string]any)
		if !ok {
			def = map[string]any{}
			d["defaults"] = def
		}
		stats, ok := def["stats_option"].(map[string]any)
		if !ok {
			stats = map[string]any{}
			def["stats_option"] = stats
		}
		setDefault(stats, "enabled", false)
	},
}

func classByName(name string) *classSpec {
	switch name {
	case "Task":
		return taskClass
	case "Project":
		return projectClass
	case "Queue":
		return queueClass
	case "Model":
		return modelClass
	case "User":
		return userClass
	case "Company":
		return companyClass
	}
	return nil
}

func emptyList() any { return []any{} }
func emptyMap() any  { return map[string]any{} }

// setDefault sets d[key] when absent; def is a value or a factory func() any.
func setDefault(d map[string]any, key string, def any) {
	if _, ok := d[key]; ok {
		return
	}
	if f, ok := def.(func() any); ok {
		d[key] = f()
		return
	}
	d[key] = def
}

func subDoc(d map[string]any, key string) map[string]any {
	m, ok := d[key].(map[string]any)
	if !ok {
		m = map[string]any{}
		d[key] = m
	}
	return m
}

// taskDefaults mirrors the mongoengine field defaults applied when a Task is loaded.
func taskDefaults(d map[string]any) {
	setDefault(d, "status", "created")
	setDefault(d, "report_assets", emptyList)
	setDefault(d, "tags", emptyList)
	setDefault(d, "system_tags", emptyList)
	setDefault(d, "last_iteration", int32(0))
	setDefault(d, "last_metrics", emptyMap)
	setDefault(d, "unique_metrics", emptyList)
	setDefault(d, "metric_stats", emptyMap)
	setDefault(d, "hyperparams", emptyMap)
	setDefault(d, "configuration", emptyMap)
	setDefault(d, "runtime", emptyMap)
	setDefault(d, "container", emptyMap)

	subDoc(d, "output")

	exec := subDoc(d, "execution")
	setDefault(exec, "test_split", int32(0))
	setDefault(exec, "parameters", emptyMap)
	setDefault(exec, "model_desc", emptyMap)
	setDefault(exec, "model_labels", emptyMap)
	setDefault(exec, "artifacts", emptyMap)
	if arts, ok := exec["artifacts"].(map[string]any); ok {
		for _, a := range arts {
			if art, isMap := a.(map[string]any); isMap {
				setDefault(art, "mode", "output")
				setDefault(art, "display_data", emptyList)
			}
		}
	}

	script := subDoc(d, "script")
	setDefault(script, "binary", "python")
	setDefault(script, "repository", "")
	setDefault(script, "entry_point", "")
	setDefault(script, "requirements", emptyMap)

	models := subDoc(d, "models")
	setDefault(models, "input", emptyList)
	setDefault(models, "output", emptyList)
}

// toProperDoc converts a raw Mongo document into the API shape (defaults, id rename, private keys stripped).
func toProperDoc(spec *classSpec, raw bson.M) map[string]any {
	d, _ := normalize(raw).(map[string]any)
	if d == nil {
		d = map[string]any{}
	}
	if id, ok := d["_id"]; ok {
		d["id"] = id
	}
	for k := range d {
		if strings.HasPrefix(k, "_") || (k != "id" && !spec.hasField(k)) {
			delete(d, k)
		}
	}
	if spec.defaults != nil {
		spec.defaults(d)
	}
	return d
}
