package taskread

import (
	"sort"
	"strings"

	"github.com/clearml/clearml-server/internal/model"
)

var (
	version23  = model.Version{Major: 2, Minor: 3}
	version29  = model.Version{Major: 2, Minor: 9}
	version213 = model.Version{Major: 2, Minor: 13}
)

type doc = map[string]any

func nestedGet(d doc, path ...string) (any, bool) {
	var node any = d
	for _, key := range path {
		m, ok := node.(map[string]any)
		if !ok || len(m) == 0 {
			return nil, false
		}
		v, found := m[key]
		if !found {
			return nil, false
		}
		node = v
	}
	return node, true
}

func nestedSet(d doc, path []string, value any) {
	node := d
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

func stringsOf(v any) []string {
	list, _ := asStringList(v)
	return list
}

// conformOutputTags sorts tags and merges system tags into tags for clients older than 2.3.
func conformOutputTags(version model.Version, docs []doc) {
	merge := version.Compare(version23) < 0
	for _, d := range docs {
		if merge {
			if sys := stringsOf(d["system_tags"]); len(sys) > 0 {
				set := map[string]struct{}{}
				for _, t := range stringsOf(d["tags"]) {
					set[t] = struct{}{}
				}
				for _, t := range sys {
					set[t] = struct{}{}
				}
				merged := make([]any, 0, len(set))
				for t := range set {
					merged = append(merged, t)
				}
				d["tags"] = merged
			}
		}
		for _, field := range []string{"system_tags", "tags"} {
			if tags := stringsOf(d[field]); len(tags) > 0 {
				sorted := append([]string(nil), tags...)
				sort.Strings(sorted)
				d[field] = toAnyList(sorted)
			}
		}
	}
}

func unescapeDictField(d doc, path ...string) {
	v, ok := nestedGet(d, path...)
	if !ok {
		return
	}
	m, isMap := v.(map[string]any)
	if !isMap || len(m) == 0 {
		return
	}
	out := make(map[string]any, len(m))
	for k, val := range m {
		out[unescapeKey(k)] = val
	}
	nestedSet(d, path, out)
}

func unescapeParams(d doc) {
	for _, field := range []string{"hyperparams", "configuration"} {
		params, ok := d[field].(map[string]any)
		if !ok || len(params) == 0 {
			continue
		}
		out := make(map[string]any, len(params))
		for key, value := range params {
			if inner, isMap := value.(map[string]any); isMap {
				m := make(map[string]any, len(inner))
				for k, v := range inner {
					m[unescapeKey(k)] = v
				}
				out[unescapeKey(key)] = m
			} else {
				out[unescapeKey(key)] = value
			}
		}
		d[field] = out
	}
}

func legacyParams(data any, withSections bool) []map[string]any {
	m, ok := data.(map[string]any)
	if !ok || len(m) == 0 {
		return nil
	}
	var out []map[string]any
	for _, v := range m {
		item, isMap := v.(map[string]any)
		if !isMap {
			continue
		}
		if withSections {
			out = append(out, legacyParams(item, false)...)
		} else if item["type"] == legacyParamType {
			out = append(out, item)
		}
	}
	return out
}

func fullParamName(p map[string]any) string {
	name, _ := p["name"].(string)
	if section, _ := p["section"].(string); section == tfDefineSection {
		return section + "/" + name
	}
	return name
}

func copyToLegacy(d doc) {
	for _, c := range []struct {
		field    string
		path     []string
		sections bool
	}{
		{"hyperparams", []string{"execution", "parameters"}, true},
		{"configuration", []string{"execution", "model_desc"}, false},
	} {
		params := legacyParams(d[c.field], c.sections)
		if len(params) == 0 {
			continue
		}
		out := make(map[string]any, len(params))
		for _, p := range params {
			out[fullParamName(p)] = p["value"]
		}
		nestedSet(d, c.path, out)
	}
}

func unprepareArtifacts(d doc) {
	v, ok := nestedGet(d, "execution", "artifacts")
	if !ok {
		return
	}
	m, isMap := v.(map[string]any)
	if !isMap {
		return
	}
	items := make([]map[string]any, 0, len(m))
	for _, a := range m {
		if item, isItem := a.(map[string]any); isItem {
			items = append(items, item)
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		ki, _ := items[i]["key"].(string)
		kj, _ := items[j]["key"].(string)
		return ki < kj
	})
	out := make([]any, len(items))
	for i, it := range items {
		out[i] = it
	}
	nestedSet(d, []string{"execution", "artifacts"}, out)
}

func unprepareModels(version model.Version, docs []doc) {
	if version.Compare(version213) >= 0 {
		return
	}
	for _, d := range docs {
		for _, mode := range []struct {
			name string
			path []string
		}{
			{"input", []string{"execution", "model"}},
			{"output", []string{"output", "model"}},
		} {
			v, _ := nestedGet(d, "models", mode.name)
			models, _ := v.([]any)
			if len(models) == 0 {
				continue
			}
			pick := models[len(models)-1]
			if mode.name == "input" {
				pick = models[0]
			}
			if m, ok := pick.(map[string]any); ok && len(m) > 0 {
				nestedSet(d, mode.path, m["model"])
			}
		}
	}
}

func unprepareDockerCmd(version model.Version, docs []doc) {
	if version.Compare(version213) >= 0 {
		return
	}
	for _, d := range docs {
		container, ok := d["container"].(map[string]any)
		if !ok || container["image"] == nil || container["image"] == "" {
			continue
		}
		var parts []string
		for _, k := range []string{"image", "arguments"} {
			if s, isStr := container[k].(string); isStr && s != "" {
				parts = append(parts, s)
			}
		}
		if cmd := strings.Join(parts, " "); cmd != "" {
			nestedSet(d, []string{"execution", "docker_cmd"}, cmd)
		}
	}
}

// conformTaskData ports tasks.conform_task_data for the requested API version.
func conformTaskData(version model.Version, docs []doc) {
	conformOutputTags(version, docs)
	for _, d := range docs {
		unescapeDictField(d, "execution", "model_labels")
		unescapeDictField(d, "container")
	}
	unprepareModels(version, docs)
	unprepareDockerCmd(version, docs)
	legacy := version.Compare(version29) < 0
	for _, d := range docs {
		unescapeParams(d)
		if legacy {
			copyToLegacy(d)
		}
		unprepareArtifacts(d)
		if value, ok := d["active_duration"].(float64); ok {
			d["active_duration"] = int64(value)
		}
	}
}

// conformTagFields upgrades old client tags in place (API < 2.3).
func conformTagFields(version model.Version, d map[string]any) {
	tagsVal, present := d["tags"]
	if !present {
		return
	}
	if version.Compare(version23) >= 0 {
		return
	}
	if tagsVal == nil || truthy(d["system_tags"]) {
		return
	}
	tags, ok := asStringList(tagsVal)
	if !ok {
		return
	}
	user, system := partitionTaskTags(tags)
	d["tags"] = toAnyList(user)
	d["system_tags"] = toAnyList(system)
}

var taskSystemTagNames = map[string]struct{}{"active": {}, "archived": {}, "development": {}}

func partitionTaskTags(tags []string) (user, system []string) {
	seen := map[string]struct{}{}
	for _, t := range tags {
		if _, dup := seen[t]; dup {
			continue
		}
		seen[t] = struct{}{}
		_, isName := taskSystemTagNames[t]
		if !isName {
			_, isName = taskSystemTagNames[strings.TrimPrefix(t, "-")]
		}
		if isName || strings.HasPrefix(strings.ToLower(strings.TrimPrefix(t, "-")), "annotat") {
			system = append(system, t)
		} else {
			user = append(user, t)
		}
	}
	return user, system
}
