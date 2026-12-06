package taskedit

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/taskedit/domain"
)

var (
	taskTypes = []string{
		"training", "testing", "inference", "data_processing", "application", "monitor",
		"controller", "report", "optimizer", "service", "qc", "custom",
	}
	taskStatuses = []string{
		"created", "queued", "in_progress", "stopped", "publishing", "published",
		"closed", "failed", "completed", "unknown",
	}
	artifactModes = []string{"input", "output"}
	outputResults = []string{"success", "failure"}
)

var embeddedFields = map[string][]string{
	"Execution":         {"test_split", "parameters", "model_desc", "model_labels", "framework", "artifacts", "queue"},
	"Output":            {"destination", "error", "result"},
	"Script":            {"binary", "repository", "tag", "branch", "version_num", "entry_point", "working_dir", "requirements", "diff"},
	"Models":            {"input", "output"},
	"ModelItem":         {"name", "model", "updated"},
	"Artifact":          {"key", "type", "mode", "uri", "hash", "content_size", "timestamp", "type_data", "display_data"},
	"ArtifactTypeData":  {"preview", "content_type", "data_hash"},
	"ParamsItem":        {"section", "name", "value", "type", "description"},
	"ConfigurationItem": {"name", "value", "type", "description"},
}

func strictError(document string, fields []string) error {
	sort.Strings(fields)
	key := "field"
	value := any(fields[0])
	if len(fields) > 1 {
		key = "fields"
		value = "(" + strings.Join(fields, ", ") + ")"
	}
	return domain.ValidationError("", domain.A("document", document), domain.A(key, value))
}

func checkEmbedded(document string, v any) (map[string]any, error) {
	if v == nil {
		return nil, nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, domain.ValidationError("", domain.A("document", document))
	}
	var unknown []string
	for k := range m {
		found := slices.Contains(embeddedFields[document], k)
		if !found {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		return nil, strictError(document, unknown)
	}
	return m, nil
}

func checkItems(document string, v any) error {
	items, ok := asList(v)
	if !ok {
		return nil
	}
	for _, item := range items {
		if _, err := checkEmbedded(document, item); err != nil {
			return err
		}
	}
	return nil
}

// checkStrict rejects unknown fields in embedded documents like mongoengine strict mode.
func checkStrict(doc map[string]any) error {
	if _, err := checkEmbedded("Output", doc["output"]); err != nil {
		return err
	}
	if _, err := checkEmbedded("Script", doc["script"]); err != nil {
		return err
	}
	exec, err := checkEmbedded("Execution", doc["execution"])
	if err != nil {
		return err
	}
	if arts, ok := exec["artifacts"].(map[string]any); ok {
		for _, k := range sortedKeys(arts) {
			a, err := checkEmbedded("Artifact", arts[k])
			if err != nil {
				return err
			}
			if _, err := checkEmbedded("ArtifactTypeData", a["type_data"]); err != nil {
				return err
			}
		}
	}
	models, err := checkEmbedded("Models", doc["models"])
	if err != nil {
		return err
	}
	for _, kind := range []string{"input", "output"} {
		if err := checkItems("ModelItem", models[kind]); err != nil {
			return err
		}
	}
	if hp, ok := doc["hyperparams"].(map[string]any); ok {
		for _, sec := range sortedKeys(hp) {
			inner, _ := hp[sec].(map[string]any)
			for _, k := range sortedKeys(inner) {
				if _, err := checkEmbedded("ParamsItem", inner[k]); err != nil {
					return err
				}
			}
		}
	}
	if cfg, ok := doc["configuration"].(map[string]any); ok {
		for _, k := range sortedKeys(cfg) {
			if _, err := checkEmbedded("ConfigurationItem", cfg[k]); err != nil {
				return err
			}
		}
	}
	return nil
}

// applyTaskDefaults fills the mongoengine field defaults of a new task document.
func applyTaskDefaults(doc map[string]any) {
	setDefault := func(m map[string]any, key string, value any) {
		if v, ok := m[key]; !ok || v == nil {
			m[key] = value
		}
	}
	setDefault(doc, "status", "created")
	setDefault(doc, "last_iteration", int64(0))
	setDefault(doc, "tags", []any{})
	setDefault(doc, "system_tags", []any{})
	setDefault(doc, "report_assets", []any{})
	setDefault(doc, "unique_metrics", []any{})
	for _, key := range []string{"hyperparams", "configuration", "runtime", "container", "last_metrics", "metric_stats"} {
		setDefault(doc, key, map[string]any{})
	}
	setDefault(doc, "output", map[string]any{})
	for _, key := range []string{"tags", "system_tags"} {
		doc[key] = sortedTags(doc[key])
	}
	if out, ok := doc["output"].(map[string]any); ok {
		if d, ok := out["destination"].(string); ok {
			out["destination"] = strings.TrimSpace(d)
		}
	}
	if name, ok := doc["name"].(string); ok {
		doc["name"] = strings.TrimSpace(name)
	}

	setDefault(doc, "execution", map[string]any{})
	exec, _ := doc["execution"].(map[string]any)
	if exec != nil {
		setDefault(exec, "test_split", int64(0))
		for _, key := range []string{"parameters", "model_desc", "model_labels", "artifacts"} {
			setDefault(exec, key, map[string]any{})
		}
		if arts, ok := exec["artifacts"].(map[string]any); ok {
			for _, a := range arts {
				if am, ok := a.(map[string]any); ok {
					setDefault(am, "mode", defaultArtifactMode)
					if dd, ok := asList(am["display_data"]); ok {
						am["display_data"] = safeSort(dd)
					}
				}
			}
		}
	}
	setDefault(doc, "script", map[string]any{})
	if script, ok := doc["script"].(map[string]any); ok {
		setDefault(script, "binary", "python")
		setDefault(script, "repository", "")
		setDefault(script, "entry_point", "")
		stripScriptFields(script)
	}
	setDefault(doc, "models", map[string]any{})
	if models, ok := doc["models"].(map[string]any); ok {
		setDefault(models, "input", []any{})
		setDefault(models, "output", []any{})
	}
}

type validationErrors struct{ items []domain.Arg }

func (v *validationErrors) add(field, msg string) {
	v.items = append(v.items, domain.A(field, msg))
}

func (v *validationErrors) err() error {
	if len(v.items) == 0 {
		return nil
	}
	return domain.DataValidationError("", v.items...)
}

func checkString(v *validationErrors, field string, value any, required bool, minLen int, choices []string) {
	if value == nil {
		if required {
			v.add(field, "Field is required")
		}
		return
	}
	s, ok := value.(string)
	if !ok {
		v.add(field, "StringField only accepts string values")
		return
	}
	if minLen > 0 && len(s) < minLen {
		v.add(field, "String value is too short")
		return
	}
	if len(choices) > 0 && !containsString(choices, s) {
		v.add(field, fmt.Sprintf("Value must be one of %v", choices))
	}
}

func checkStringList(v *validationErrors, field string, value any) {
	if value == nil {
		return
	}
	items, ok := asList(value)
	if !ok {
		v.add(field, "Only lists and tuples may be used in a list field")
		return
	}
	for _, item := range items {
		if _, ok := item.(string); !ok {
			v.add(field, "StringField only accepts string values")
			return
		}
	}
}

func checkMapKeys(v *validationErrors, field string, value any) (map[string]any, bool) {
	if value == nil {
		return nil, false
	}
	m, ok := value.(map[string]any)
	if !ok {
		v.add(field, "Only dictionaries may be used in a DictField")
		return nil, false
	}
	for k := range m {
		if k == "" {
			v.add(field, "Empty keys are not allowed in a MapField")
			return nil, false
		}
	}
	return m, true
}

func checkTime(v *validationErrors, field string, value any, required bool) {
	if value == nil {
		if required {
			v.add(field, "Field is required")
		}
		return
	}
	if _, ok := value.(domain.NowStamp); ok {
		return
	}
	if _, ok := value.(time.Time); !ok {
		v.add(field, "cannot parse date")
	}
}

// validateTaskDoc applies the mongoengine validation rules of the Task document.
func validateTaskDoc(doc map[string]any) error {
	v := &validationErrors{}
	checkString(v, "company", doc["company"], true, 0, nil)
	checkString(v, "user", doc["user"], false, 0, nil)
	checkString(v, "name", doc["name"], true, 3, nil)
	checkString(v, "type", doc["type"], true, 0, taskTypes)
	checkString(v, "status", doc["status"], false, 0, taskStatuses)
	for _, f := range []string{"status_reason", "status_message", "comment", "report", "parent", "project", "last_worker", "last_changed_by", "enqueue_status"} {
		checkString(v, f, doc[f], false, 0, nil)
	}
	// created is stamped by the repository on insert, so it is not required here.
	checkTime(v, "created", doc["created"], false)
	checkStringList(v, "tags", doc["tags"])
	checkStringList(v, "system_tags", doc["system_tags"])

	if out, ok := doc["output"].(map[string]any); ok {
		checkString(v, "output.destination", out["destination"], false, 0, nil)
		checkString(v, "output.error", out["error"], false, 0, nil)
		checkString(v, "output.result", out["result"], false, 0, outputResults)
	}
	if exec, ok := doc["execution"].(map[string]any); ok {
		validateExecution(v, exec)
	}
	if script, ok := doc["script"].(map[string]any); ok {
		for _, f := range []string{"binary", "repository", "tag", "branch", "version_num", "entry_point", "working_dir", "diff"} {
			checkString(v, "script."+f, script[f], false, 0, nil)
		}
		if script["requirements"] != nil {
			checkMapKeys(v, "script.requirements", script["requirements"])
		}
	}
	if models, ok := doc["models"].(map[string]any); ok {
		for _, kind := range []string{"input", "output"} {
			items, _ := asList(models[kind])
			for _, item := range items {
				m, _ := item.(map[string]any)
				checkString(v, "models."+kind+".name", m["name"], true, 0, nil)
				checkString(v, "models."+kind+".model", m["model"], true, 0, nil)
				checkTime(v, "models."+kind+".updated", m["updated"], false)
			}
		}
	}
	if container, ok := checkMapKeys(v, "container", doc["container"]); ok {
		for _, val := range container {
			if val != nil {
				if _, ok := val.(string); !ok {
					v.add("container", "StringField only accepts string values")
					break
				}
			}
		}
	}
	if hp, ok := checkMapKeys(v, "hyperparams", doc["hyperparams"]); ok {
		for _, sec := range sortedKeys(hp) {
			inner, ok := checkMapKeys(v, "hyperparams", hp[sec])
			if !ok {
				continue
			}
			for _, k := range sortedKeys(inner) {
				item, _ := inner[k].(map[string]any)
				checkString(v, "hyperparams.section", item["section"], true, 0, nil)
				checkString(v, "hyperparams.name", item["name"], true, 0, nil)
				checkString(v, "hyperparams.value", item["value"], true, 0, nil)
			}
		}
	}
	if cfg, ok := checkMapKeys(v, "configuration", doc["configuration"]); ok {
		for _, k := range sortedKeys(cfg) {
			item, _ := cfg[k].(map[string]any)
			checkString(v, "configuration.name", item["name"], true, 0, nil)
			checkString(v, "configuration.value", item["value"], true, 0, nil)
		}
	}
	checkMapKeys(v, "runtime", doc["runtime"])
	return v.err()
}

func validateExecution(v *validationErrors, exec map[string]any) {
	if ts := exec["test_split"]; ts != nil {
		if _, ok := toInt(ts); !ok {
			v.add("execution.test_split", "IntField only accepts integer values")
		}
	}
	checkMapKeys(v, "execution.parameters", exec["parameters"])
	checkString(v, "execution.framework", exec["framework"], false, 0, nil)
	checkString(v, "execution.queue", exec["queue"], false, 0, nil)
	if desc, ok := checkMapKeys(v, "execution.model_desc", exec["model_desc"]); ok {
		for _, val := range desc {
			if _, ok := val.(string); !ok {
				v.add("execution.model_desc", "StringField only accepts string values")
				break
			}
		}
	}
	if labels, ok := checkMapKeys(v, "execution.model_labels", exec["model_labels"]); ok {
		seen := map[int64]bool{}
		for _, val := range labels {
			if val == nil {
				continue
			}
			i, ok := toInt(val)
			if !ok {
				v.add("execution.model_labels", "Expected int or NoneType")
				break
			}
			if i != 0 {
				if seen[i] {
					v.add("execution.model_labels", "Same label id appears more than once in model labels")
					break
				}
				seen[i] = true
			}
		}
	}
	if arts, ok := checkMapKeys(v, "execution.artifacts", exec["artifacts"]); ok {
		for _, k := range sortedKeys(arts) {
			a, _ := arts[k].(map[string]any)
			checkString(v, "execution.artifacts.key", a["key"], true, 0, nil)
			checkString(v, "execution.artifacts.type", a["type"], true, 0, nil)
			checkString(v, "execution.artifacts.mode", a["mode"], false, 0, artifactModes)
		}
	}
}
