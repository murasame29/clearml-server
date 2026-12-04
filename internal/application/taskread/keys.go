package taskread

import (
	"sort"
	"strings"

	"github.com/clearml/clearml-server/internal/application/taskread/contract"
)

const (
	hyperparamsDefaultSection = "Args"
	legacyParamType           = "legacy"
	tfDefineSection           = "TF_DEFINE"
)

// escapeKey ports ParameterKeyEscaper.escape.
func escapeKey(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", contract.ValidationError("Empty key is not allowed")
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

func processPath(path string) (string, error) {
	parts := strings.Split(path, ".")
	if len(parts) < 2 || len(parts) > 4 {
		return "", contract.ValidationError("invalid task field", contract.KV{Key: "path", Value: path})
	}
	for i, p := range parts {
		e, err := escapeKey(unescapeKey(p))
		if err != nil {
			return "", err
		}
		parts[i] = e
	}
	return strings.Join(parts, "."), nil
}

// escapePaths ports param_utils.escape_paths.
func escapePaths(paths []string) ([]string, error) {
	out := append([]string(nil), paths...)
	for _, m := range [][2]string{
		{"execution.parameters", "hyperparams." + hyperparamsDefaultSection},
		{"execution.model_desc", "configuration"},
		{"execution.docker_cmd", "container"},
	} {
		for i := range out {
			out[i] = strings.ReplaceAll(out[i], m[0], m[1])
		}
	}
	for _, prefix := range []string{"hyperparams.", "-hyperparams.", "configuration.", "-configuration."} {
		for i := range out {
			if strings.HasPrefix(out[i], prefix) {
				p, err := processPath(out[i])
				if err != nil {
					return nil, err
				}
				out[i] = p
			}
		}
	}
	return out, nil
}

func asStringList(v any) ([]string, bool) {
	switch t := v.(type) {
	case []string:
		return t, true
	case []any:
		out := make([]string, 0, len(t))
		for _, item := range t {
			s, ok := item.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	}
	return nil, false
}

func truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != ""
	case float64:
		return t != 0
	case int:
		return t != 0
	case []any:
		return len(t) > 0
	case []string:
		return len(t) > 0
	case map[string]any:
		return len(t) > 0
	}
	return true
}

// escapeExecutionParameters ports tasks.escape_execution_parameters.
func escapeExecutionParameters(data map[string]any) (map[string]any, error) {
	if len(data) == 0 {
		return data, nil
	}
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	safe, err := escapePaths(keys)
	if err != nil {
		return nil, err
	}
	out := make(map[string]any, len(data))
	for i, k := range keys {
		out[safe[i]] = data[k]
	}

	projection := out["projection"]
	if !truthy(projection) {
		projection = out["only_fields"]
	}
	if truthy(projection) {
		list, ok := asStringList(projection)
		if !ok {
			return nil, contract.ValidationError("projection must be a list of strings")
		}
		escaped, err := escapePaths(list)
		if err != nil {
			return nil, err
		}
		delete(out, "only_fields")
		out["projection"] = toAnyList(escaped)
	}

	if order := out["order_by"]; truthy(order) {
		list, ok := asStringList(order)
		if !ok {
			if s, isStr := order.(string); isStr {
				list = []string{s}
			} else {
				return nil, contract.ValidationError("order_by must be a list of strings")
			}
		}
		escaped, err := escapePaths(list)
		if err != nil {
			return nil, err
		}
		for i, p := range escaped {
			escaped[i] = orderValuePath(p)
		}
		out["order_by"] = toAnyList(escaped)
	}
	return out, nil
}

// orderValuePath sorts hyperparams by their value field, matching the
// parameter document layout used by the Python server.
func orderValuePath(path string) string {
	prefix := ""
	if strings.HasPrefix(path, "-") {
		prefix, path = "-", path[1:]
	}
	if strings.HasPrefix(path, "hyperparams.") && len(strings.Split(path, ".")) == 3 {
		path += ".value"
	}
	return prefix + path
}

func toAnyList(in []string) []any {
	out := make([]any, len(in))
	for i, s := range in {
		out[i] = s
	}
	return out
}
