package taskread

import (
	"slices"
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
	listPaths []string
	noCompany bool
	// defaults fills mongoengine defaults for the top-level fields w selects.
	defaults   func(doc map[string]any, w fieldSet)
	collations []collationPrefix
}

type collationPrefix struct{ prefix string }

func (c *classSpec) hasField(name string) bool {
	return slices.Contains(c.fields, name)
}

func (c *classSpec) excludedByDefault(name string) bool {
	return slices.Contains(c.exclude, name)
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
	defaults: func(d map[string]any, w fieldSet) {
		w.setDefault(d, "tags", emptyList)
		w.setDefault(d, "system_tags", emptyList)
		w.setDefault(d, "featured", int32(9999))
		w.setDefault(d, "path", emptyList)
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
	defaults: func(d map[string]any, w fieldSet) {
		w.setDefault(d, "tags", emptyList)
		w.setDefault(d, "system_tags", emptyList)
		w.setDefault(d, "entries", emptyList)
		w.setDefault(d, "metadata", emptyMap)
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
	defaults: func(d map[string]any, w fieldSet) {
		w.setDefault(d, "tags", emptyList)
		w.setDefault(d, "system_tags", emptyList)
		w.setDefault(d, "uri", "")
		w.setDefault(d, "design", emptyMap)
		w.setDefault(d, "labels", emptyMap)
		w.setDefault(d, "ui_cache", emptyMap)
		w.setDefault(d, "metadata", emptyMap)
		w.setDefault(d, "last_iteration", int32(0))
		w.setDefault(d, "last_metrics", emptyMap)
		w.setDefault(d, "unique_metrics", emptyList)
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
	defaults: func(d map[string]any, w fieldSet) { w.setDefault(d, "preferences", "") },
}

var companyClass = &classSpec{
	name:       "Company",
	collection: "company",
	fields:     []string{"id", "name", "defaults"},
	noCompany:  true,
	defaults: func(d map[string]any, w fieldSet) {
		if !w.has("defaults") {
			return
		}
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

// fieldSet selects top-level fields; nil selects every field.
type fieldSet map[string]struct{}

func (w fieldSet) has(key string) bool {
	if w == nil {
		return true
	}
	_, ok := w[key]
	return ok
}

func (w fieldSet) setDefault(d map[string]any, key string, def any) {
	if w.has(key) {
		setDefault(d, key, def)
	}
}

// topFields returns the first path segments of an include projection, or nil when there is none.
func topFields(include []string) fieldSet {
	if len(include) == 0 {
		return nil
	}
	w := make(fieldSet, len(include))
	for _, p := range include {
		first, _, _ := strings.Cut(p, ".")
		w[first] = struct{}{}
	}
	return w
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
func taskDefaults(d map[string]any, w fieldSet) {
	w.setDefault(d, "status", "created")
	w.setDefault(d, "report_assets", emptyList)
	w.setDefault(d, "tags", emptyList)
	w.setDefault(d, "system_tags", emptyList)
	w.setDefault(d, "last_iteration", int32(0))
	w.setDefault(d, "last_metrics", emptyMap)
	w.setDefault(d, "unique_metrics", emptyList)
	w.setDefault(d, "metric_stats", emptyMap)
	w.setDefault(d, "hyperparams", emptyMap)
	w.setDefault(d, "configuration", emptyMap)
	w.setDefault(d, "runtime", emptyMap)
	w.setDefault(d, "container", emptyMap)

	if w.has("output") {
		subDoc(d, "output")
	}

	if w.has("execution") {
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
	}

	if w.has("script") {
		script := subDoc(d, "script")
		setDefault(script, "binary", "python")
		setDefault(script, "repository", "")
		setDefault(script, "entry_point", "")
		setDefault(script, "requirements", emptyMap)
	}

	if w.has("models") {
		models := subDoc(d, "models")
		setDefault(models, "input", emptyList)
		setDefault(models, "output", emptyList)
	}
}

// toProperDoc converts a raw Mongo document into the API shape (defaults, id rename, private keys stripped).
func toProperDoc(spec *classSpec, raw bson.M) map[string]any { return toProperDocFor(spec, raw, nil) }

// toProperDocFor is toProperDoc that fills defaults only for the top-level fields in w. Defaults of one field
// never depend on another, so a doc later cut by an include projection on w is unchanged.
func toProperDocFor(spec *classSpec, raw bson.M, w fieldSet) map[string]any {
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
		spec.defaults(d, w)
	}
	return d
}
