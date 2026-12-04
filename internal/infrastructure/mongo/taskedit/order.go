package taskedit

import (
	"sort"
	"strings"

	"github.com/clearml/clearml-server/internal/application/taskedit/domain"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// orderedTaskDoc returns a copy of doc whose hyperparams use the Python
// server's field order (section, name, value, type). Mongo compares embedded
// documents field-by-field, so this order affects order_by results.
func orderedTaskDoc(doc domain.Doc) domain.Doc {
	hp, ok := doc["hyperparams"].(map[string]any)
	if !ok {
		return doc
	}
	out := make(domain.Doc, len(doc))
	for k, v := range doc {
		out[k] = v
	}
	out["hyperparams"] = orderedParams(hp)
	return out
}

func orderedUpdateSet(set map[string]any) map[string]any {
	out := make(map[string]any, len(set))
	for k, v := range set {
		out[k] = v
	}
	for key, value := range set {
		if key == "hyperparams" {
			if m, ok := value.(map[string]any); ok {
				out[key] = orderedParams(m)
			}
			continue
		}
		if strings.HasPrefix(key, "hyperparams.") && strings.Count(key, ".") >= 2 {
			out[key] = orderedParamDoc(value)
		}
	}
	return out
}

func orderedParams(sections map[string]any) bson.D {
	out := bson.D{}
	for _, section := range sortedKeys(sections) {
		params, ok := sections[section].(map[string]any)
		if !ok {
			out = append(out, bson.E{Key: section, Value: sections[section]})
			continue
		}
		entries := bson.D{}
		for _, name := range sortedKeys(params) {
			entries = append(entries, bson.E{Key: name, Value: orderedParamDoc(params[name])})
		}
		out = append(out, bson.E{Key: section, Value: entries})
	}
	return out
}

func orderedParamDoc(value any) any {
	m, ok := value.(map[string]any)
	if !ok {
		return value
	}
	out := bson.D{}
	for _, key := range []string{"section", "name", "value", "type"} {
		if v, ok := m[key]; ok {
			out = append(out, bson.E{Key: key, Value: v})
		}
	}
	rest := map[string]any{}
	for k, v := range m {
		switch k {
		case "section", "name", "value", "type":
		default:
			rest[k] = v
		}
	}
	for _, k := range sortedKeys(rest) {
		out = append(out, bson.E{Key: k, Value: rest[k]})
	}
	return out
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
