package prepopulate

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func jsonUnmarshal(raw []byte, out any) error {
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("unmarshal json: %w", err)
	}
	return nil
}

func asMap(value any) (map[string]any, bool) {
	switch typed := value.(type) {
	case bson.M:
		return map[string]any(typed), true
	case map[string]any:
		return typed, true
	case bson.D:
		out := make(map[string]any, len(typed))
		for _, item := range typed {
			out[item.Key] = item.Value
		}
		return out, true
	}
	return nil, false
}

func asList(value any) ([]any, bool) {
	switch typed := value.(type) {
	case bson.A:
		return []any(typed), true
	case []any:
		return typed, true
	}
	return nil, false
}

func nestedGet(doc map[string]any, path ...string) (any, bool) {
	var current any = doc
	for _, part := range path {
		m, ok := asMap(current)
		if !ok {
			return nil, false
		}
		current, ok = m[part]
		if !ok {
			return nil, false
		}
	}
	return current, true
}

func setNested(doc map[string]any, path []string, value any) {
	current := doc
	for _, part := range path[:len(path)-1] {
		next, ok := asMap(current[part])
		if !ok {
			next = map[string]any{}
		}
		current[part] = next
		current = next
	}
	current[path[len(path)-1]] = value
}

func deleteNested(doc map[string]any, path ...string) {
	if len(path) == 0 {
		return
	}
	current := doc
	for _, part := range path[:len(path)-1] {
		next, ok := asMap(current[part])
		if !ok {
			return
		}
		current[part] = next
		current = next
	}
	delete(current, path[len(path)-1])
}

func truthy(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		return typed != ""
	case int:
		return typed != 0
	case int32:
		return typed != 0
	case int64:
		return typed != 0
	case float64:
		return typed != 0
	}
	if list, ok := asList(value); ok {
		return len(list) > 0
	}
	if m, ok := asMap(value); ok {
		return len(m) > 0
	}
	return true
}

func pythonString(value any) string {
	switch typed := value.(type) {
	case nil:
		return "None"
	case string:
		return typed
	case bool:
		if typed {
			return "True"
		}
		return "False"
	case int:
		return strconv.Itoa(typed)
	case int32:
		return strconv.FormatInt(int64(typed), 10)
	case int64:
		return strconv.FormatInt(typed, 10)
	case float64:
		if typed == math.Trunc(typed) && math.Abs(typed) < 1e16 {
			return strconv.FormatFloat(typed, 'f', -1, 64)
		}
		return strconv.FormatFloat(typed, 'g', -1, 64)
	}
	return fmt.Sprint(value)
}

func escapeKey(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", fmt.Errorf("empty key is not allowed")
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

func splitParamName(fullName string, defaultSection *string) (*string, string, error) {
	if defaultSection == nil {
		return nil, fullName, nil
	}
	head, tail, _ := strings.Cut(fullName, "/")
	if head != "TF_DEFINE" {
		return defaultSection, fullName, nil
	}
	if tail == "" {
		return nil, "", fmt.Errorf("parameter name cannot be empty")
	}
	return &head, tail, nil
}

func artifactID(artifact map[string]any) (string, error) {
	key, ok := artifact["key"].(string)
	if !ok {
		return "", fmt.Errorf("artifact has no key")
	}
	mode, _ := artifact["mode"].(string)
	if mode == "" {
		mode = "output"
	}
	sum := md5.Sum([]byte(key))
	return hex.EncodeToString(sum[:]) + "_" + mode, nil
}

func basename(name string) string {
	if i := strings.LastIndex(name, "/"); i >= 0 {
		return name[i+1:]
	}
	return name
}

func upgradeProject(doc bson.M) {
	if !truthy(doc["basename"]) {
		if name, _ := doc["name"].(string); name != "" {
			doc["basename"] = basename(name)
		}
	}
	if _, ok := doc["path"]; !ok {
		doc["path"] = []any{}
	}
	if _, ok := doc["tags"]; !ok {
		doc["tags"] = []any{}
	}
	if _, ok := doc["system_tags"]; !ok {
		doc["system_tags"] = []any{}
	}
}

func upgradeModel(doc bson.M) error {
	if metadata, ok := asList(doc["metadata"]); ok {
		converted := map[string]any{}
		for _, raw := range metadata {
			item, ok := asMap(raw)
			if !ok {
				continue
			}
			key, _ := item["key"].(string)
			if key == "" {
				continue
			}
			escaped, err := escapeKey(key)
			if err != nil {
				return err
			}
			converted[escaped] = item
		}
		doc["metadata"] = converted
	} else if _, ok := doc["metadata"]; !ok {
		doc["metadata"] = map[string]any{}
	}
	if _, ok := doc["last_iteration"]; !ok {
		doc["last_iteration"] = int32(0)
	}
	if _, ok := doc["last_metrics"]; !ok {
		doc["last_metrics"] = map[string]any{}
	}
	if _, ok := doc["unique_metrics"]; !ok {
		doc["unique_metrics"] = []any{}
	}
	if _, ok := doc["tags"]; !ok {
		doc["tags"] = []any{}
	}
	if _, ok := doc["system_tags"]; !ok {
		doc["system_tags"] = []any{}
	}
	return nil
}

func upgradeTask(doc bson.M, now time.Time) error {
	execution, _ := asMap(doc["execution"])
	if execution == nil {
		execution = map[string]any{}
	}
	doc["execution"] = execution

	for _, legacy := range []struct {
		path           []string
		target         string
		defaultSection *string
	}{
		{[]string{"execution", "parameters"}, "hyperparams", new("Args")},
		{[]string{"execution", "model_desc"}, "configuration", nil},
	} {
		values, ok := asMap(nestedValue(doc, legacy.path...))
		if !ok {
			continue
		}
		for fullName, raw := range values {
			section, name, err := splitParamName(fullName, legacy.defaultSection)
			if err != nil {
				return err
			}
			param := map[string]any{"name": name, "type": "legacy", "value": pythonString(raw)}
			path := []string{legacy.target}
			if section != nil {
				param["section"] = *section
				path = append(path, *section)
			}
			path = append(path, name)
			if existing, ok := nestedGet(doc, path...); !ok || !truthy(existing) {
				setNested(doc, path, param)
			}
		}
		delete(execution, legacy.path[len(legacy.path)-1])
	}

	if _, ok := execution["test_split"]; !ok {
		execution["test_split"] = int32(0)
	}
	execution["parameters"] = map[string]any{}
	execution["model_desc"] = map[string]any{}
	if _, ok := execution["model_labels"]; !ok {
		execution["model_labels"] = map[string]any{}
	}
	if _, ok := execution["artifacts"]; !ok {
		execution["artifacts"] = map[string]any{}
	}
	if artifacts, ok := asList(execution["artifacts"]); ok {
		converted := map[string]any{}
		for _, raw := range artifacts {
			artifact, ok := asMap(raw)
			if !ok {
				continue
			}
			id, err := artifactID(artifact)
			if err != nil {
				return err
			}
			converted[id] = artifact
		}
		execution["artifacts"] = converted
	}

	models, _ := asMap(doc["models"])
	if models == nil {
		models = map[string]any{}
	}
	for _, item := range []struct {
		path      []string
		modelType string
		name      string
	}{
		{[]string{"execution", "model"}, "input", "Input Model"},
		{[]string{"output", "model"}, "output", "Output Model"},
	} {
		oldModel, _ := nestedGet(doc, item.path...)
		oldID, _ := oldModel.(string)
		current, _ := asList(models[item.modelType])
		filtered := make([]any, 0, len(current))
		for _, raw := range current {
			model, ok := asMap(raw)
			if !ok {
				continue
			}
			if model["model"] == nil {
				continue
			}
			filtered = append(filtered, raw)
		}
		if oldID != "" {
			found := false
			for _, raw := range filtered {
				model, _ := asMap(raw)
				if model["model"] == oldID || model["name"] == item.name {
					found = true
					break
				}
			}
			if !found {
				entry := map[string]any{"model": oldID, "name": item.name, "updated": now}
				if item.modelType == "input" {
					filtered = append([]any{entry}, filtered...)
				} else {
					filtered = append(filtered, entry)
				}
			}
		}
		models[item.modelType] = filtered
		deleteNested(doc, item.path...)
	}
	doc["models"] = models

	if dockerCmd, _ := execution["docker_cmd"].(string); dockerCmd != "" && !truthy(doc["container"]) {
		image, arguments, _ := strings.Cut(dockerCmd, " ")
		doc["container"] = map[string]any{"image": image, "arguments": arguments}
	}
	deleteNested(doc, "execution", "docker_cmd")
	doc["execution"] = execution
	if _, ok := doc["last_iteration"]; !ok {
		doc["last_iteration"] = int32(0)
	}
	if _, ok := doc["last_metrics"]; !ok {
		doc["last_metrics"] = map[string]any{}
	}
	if _, ok := doc["metric_stats"]; !ok {
		doc["metric_stats"] = map[string]any{}
	}
	if _, ok := doc["hyperparams"]; !ok {
		doc["hyperparams"] = map[string]any{}
	}
	if _, ok := doc["configuration"]; !ok {
		doc["configuration"] = map[string]any{}
	}
	if _, ok := doc["container"]; !ok {
		doc["container"] = map[string]any{}
	}
	if _, ok := doc["report_assets"]; !ok {
		doc["report_assets"] = []any{}
	}
	if _, ok := doc["unique_metrics"]; !ok {
		doc["unique_metrics"] = []any{}
	}
	if _, ok := doc["runtime"]; !ok {
		doc["runtime"] = map[string]any{}
	}
	if _, ok := doc["output"]; !ok {
		doc["output"] = map[string]any{}
	}
	if _, ok := doc["script"]; !ok {
		doc["script"] = map[string]any{}
	}
	if _, ok := doc["tags"]; !ok {
		doc["tags"] = []any{}
	}
	if _, ok := doc["system_tags"]; !ok {
		doc["system_tags"] = []any{}
	}
	return nil
}

func nestedValue(doc map[string]any, path ...string) any {
	value, _ := nestedGet(doc, path...)
	return value
}

//go:fix inline
func stringPtr(value string) *string {
	return new(value)
}

func importEntity(
	ctx context.Context,
	backend *mongo.Database,
	events EventSink,
	opts Options,
	kind, companyID, userID string,
	userMapping map[string]string,
	metadata map[string]any,
	doc bson.M,
	projectCount *int,
) error {
	switch kind {
	case "project":
		upgradeProject(doc)
	case "model":
		if err := upgradeModel(doc); err != nil {
			return err
		}
	case "task":
		if err := upgradeTask(doc, opts.now()); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unknown entity kind %q", kind)
	}

	if user, _ := doc["user"].(string); user != "" {
		if mapped, ok := userMapping[user]; ok {
			doc["user"] = mapped
		} else {
			doc["user"] = userID
		}
	} else {
		doc["user"] = userID
	}
	doc["company"] = companyID

	if kind == "project" {
		if override, _ := metadata["project_name"].(string); override != "" {
			name := override
			if *projectCount > 0 {
				name = fmt.Sprintf("%s %d", override, *projectCount+1)
			}
			*projectCount++
			doc["name"] = name
		}
		if value, ok := metadata["logo_url"]; ok {
			doc["logo_url"] = value
		}
		if value, ok := metadata["logo_blob"]; ok {
			doc["logo_blob"] = value
		}
		if name, _ := doc["name"].(string); name != "" {
			if err := renameConflictingProjects(ctx, backend, companyID, name, stringField(doc, "_id"), opts.now()); err != nil {
				return err
			}
		}
	}

	collection := kind
	if _, err := backend.Collection(collection).InsertOne(ctx, doc); err != nil {
		return fmt.Errorf("insert %s %s: %w", kind, stringField(doc, "_id"), err)
	}
	if kind == "task" && events != nil {
		if err := events.DeleteTaskEvents(ctx, companyID, []string{stringField(doc, "_id")}); err != nil {
			return fmt.Errorf("import entity: delete task events: %w", err)
		}
	}
	return nil
}

func renameConflictingProjects(ctx context.Context, backend *mongo.Database, companyID, name, id string, now time.Time) error {
	suffix := now.Format("2006-01-02_15-04-05")
	_, err := backend.Collection("project").UpdateMany(ctx,
		bson.M{"company": companyID, "name": name, "_id": bson.M{"$ne": id}},
		bson.M{"$set": bson.M{"name": name + "_" + suffix}},
	)
	if err != nil {
		return fmt.Errorf("rename conflicting projects: update many: %w", err)
	}
	return nil
}

func ensureBackendUser(ctx context.Context, backend *mongo.Database, id, name, companyID string) error {
	count, err := backend.Collection("user").CountDocuments(ctx, bson.M{"_id": id})
	if err != nil {
		return fmt.Errorf("ensure backend user: count documents: %w", err)
	}
	if count > 0 {
		return nil
	}
	_, err = backend.Collection("user").InsertOne(ctx, bson.M{"_id": id, "name": name, "company": companyID})
	if err != nil {
		return fmt.Errorf("ensure backend user: insert one: %w", err)
	}
	return nil
}
