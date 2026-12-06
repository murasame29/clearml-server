package organization

import (
	"github.com/clearml/clearml-server/internal/model/apierr"
	"sort"
	"strings"
)

// EscapeKey makes a parameter key safe for Mongo field names (ParameterKeyEscaper.escape).
func EscapeKey(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", apierr.ValidationError.New("Empty key is not allowed")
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

var unescaper = strings.NewReplacer("%2E", ".", "%24", "$", "%_%_", "__")

// UnescapeKey reverses EscapeKey.
func UnescapeKey(value string) string {
	parts := strings.Split(value, "%%")
	for i, p := range parts {
		parts[i] = unescaper.Replace(p)
	}
	value = strings.Join(parts, "%")
	if strings.HasPrefix(value, "%_") {
		value = "_" + value[2:]
	}
	return value
}

func processPath(path string, minParts, maxParts int, msg string) (string, error) {
	parts := strings.Split(path, ".")
	if len(parts) < minParts || len(parts) > maxParts {
		return "", apierr.ValidationError.New(msg, "path", path)
	}
	for i, p := range parts {
		esc, err := EscapeKey(UnescapeKey(p))
		if err != nil {
			return "", err
		}
		parts[i] = esc
	}
	return strings.Join(parts, "."), nil
}

func escapePaths(paths []string, prefixes []string, minParts, maxParts int, msg string) ([]string, error) {
	out := make([]string, len(paths))
	for i, path := range paths {
		out[i] = path
		for _, prefix := range prefixes {
			if strings.HasPrefix(path, prefix) {
				p, err := processPath(path, minParts, maxParts, msg)
				if err != nil {
					return nil, err
				}
				out[i] = p
				break
			}
		}
	}
	return out, nil
}

// EscapeTaskPaths ports param_utils.escape_paths for task hyperparams/configuration paths.
func EscapeTaskPaths(paths []string) ([]string, error) {
	repl := strings.NewReplacer(
		"execution.parameters", "hyperparams.Args",
		"execution.model_desc", "configuration",
		"execution.docker_cmd", "container",
	)
	mapped := make([]string, len(paths))
	for i, p := range paths {
		mapped[i] = repl.Replace(p)
	}
	return escapePaths(mapped, []string{"hyperparams.", "-hyperparams.", "configuration.", "-configuration."}, 2, 4, "invalid task field")
}

// EscapeMetadataPaths ports Metadata.escape_paths for model metadata paths.
func EscapeMetadataPaths(paths []string) ([]string, error) {
	return escapePaths(paths, []string{"metadata.", "-metadata."}, 2, 3, "invalid field")
}

// EscapeQuery rewrites the query keys, projection and ordering using the given path escaper.
func EscapeQuery(data map[string]any, escape func([]string) ([]string, error)) (map[string]any, error) {
	if len(data) == 0 {
		return data, nil
	}
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	esc, err := escape(keys)
	if err != nil {
		return nil, err
	}
	out := make(map[string]any, len(data))
	for i, k := range keys {
		out[esc[i]] = data[k]
	}
	if proj := Projection(out); len(proj) > 0 {
		if proj, err = escape(proj); err != nil {
			return nil, err
		}
		delete(out, "only_fields")
		out["projection"] = toAnySlice(proj)
	}
	if order := stringList(out["order_by"]); len(order) > 0 {
		if order, err = escape(order); err != nil {
			return nil, err
		}
		out["order_by"] = toAnySlice(order)
	}
	return out, nil
}

// Projection returns the requested projection list (projection or only_fields).
func Projection(params map[string]any) []string {
	if p := stringList(params["projection"]); len(p) > 0 {
		return p
	}
	return stringList(params["only_fields"])
}

func toAnySlice(in []string) []any {
	out := make([]any, len(in))
	for i, s := range in {
		out[i] = s
	}
	return out
}

func stringList(v any) []string {
	switch t := v.(type) {
	case nil:
		return nil
	case string:
		return []string{t}
	case []string:
		return t
	case []any:
		out := make([]string, 0, len(t))
		for _, x := range t {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func unescapeMapKeys(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[UnescapeKey(k)] = v
	}
	return out
}

func sortTags(doc map[string]any) {
	for _, f := range []string{"system_tags", "tags"} {
		tags := stringList(doc[f])
		if len(tags) == 0 {
			continue
		}
		sorted := append([]string(nil), tags...)
		sort.Strings(sorted)
		doc[f] = toAnySlice(sorted)
	}
}

func nestedMap(doc map[string]any, key string) map[string]any {
	m, _ := doc[key].(map[string]any)
	return m
}

// ConformTask makes a stored task document API ready (tags order, key unescaping, artifacts list).
func ConformTask(doc map[string]any) {
	sortTags(doc)
	for _, f := range []string{"hyperparams", "configuration"} {
		params := nestedMap(doc, f)
		if len(params) == 0 {
			continue
		}
		out := make(map[string]any, len(params))
		for key, value := range params {
			if inner, ok := value.(map[string]any); ok {
				value = unescapeMapKeys(inner)
			}
			out[UnescapeKey(key)] = value
		}
		doc[f] = out
	}
	if exec := nestedMap(doc, "execution"); exec != nil {
		if labels := nestedMap(exec, "model_labels"); len(labels) > 0 {
			exec["model_labels"] = unescapeMapKeys(labels)
		}
		if arts := nestedMap(exec, "artifacts"); arts != nil {
			items := make([]map[string]any, 0, len(arts))
			for _, a := range arts {
				if am, ok := a.(map[string]any); ok {
					items = append(items, am)
				}
			}
			sort.SliceStable(items, func(i, j int) bool {
				return strings.Compare(asString(items[i]["key"]), asString(items[j]["key"])) < 0
			})
			list := make([]any, len(items))
			for i, it := range items {
				list[i] = it
			}
			exec["artifacts"] = list
		}
	}
	if c := nestedMap(doc, "container"); len(c) > 0 {
		doc["container"] = unescapeMapKeys(c)
	}
}

// ConformModel makes a stored model document API ready.
func ConformModel(doc map[string]any) {
	sortTags(doc)
	if md := nestedMap(doc, "metadata"); len(md) > 0 {
		doc["metadata"] = unescapeMapKeys(md)
	}
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}
