package taskedit

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sort"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/taskedit/domain"
	"github.com/clearml/clearml-server/internal/model"
)

const (
	hyperparamsDefaultSection = "Args"
	hyperparamsLegacyType     = "legacy"
	tfDefineSection           = "TF_DEFINE"
	defaultArtifactMode       = "output"
	opPrefix                  = "__$"
)

var (
	v23  = model.Version{Major: 2, Minor: 3}
	v29  = model.Version{Major: 2, Minor: 9}
	v213 = model.Version{Major: 2, Minor: 13}
)

type fieldKind int

const (
	kindAny fieldKind = iota
	kindList
	kindDict
	kindTask
	kindProject
)

type fieldSpec struct {
	name string
	kind fieldKind
}

// createFields lists the request fields accepted by create/validate/edit, in parse order.
var createFields = []fieldSpec{
	{"name", kindAny}, {"tags", kindList}, {"system_tags", kindList}, {"type", kindAny},
	{"error", kindAny}, {"comment", kindAny}, {"parent", kindTask}, {"project", kindProject},
	{"input", kindAny}, {"models", kindAny}, {"container", kindDict}, {"output_dest", kindAny},
	{"execution", kindAny}, {"hyperparams", kindDict}, {"configuration", kindDict},
	{"script", kindAny}, {"runtime", kindDict},
}

// updateFields lists the request fields accepted by update and update_batch.
var updateFields = []fieldSpec{
	{"name", kindAny}, {"tags", kindList}, {"system_tags", kindList}, {"comment", kindAny},
	{"project", kindProject}, {"status", kindAny}, {"status_reason", kindAny},
	{"status_message", kindAny}, {"output__error", kindAny},
}

// taskFieldNames are the top-level Task fields (plus the virtual output_dest and output__error).
var taskFieldNames = map[string]bool{
	"_id": true, "id": true, "company": true, "user": true, "name": true, "type": true, "status": true,
	"status_reason": true, "status_message": true, "status_changed": true, "comment": true,
	"report": true, "report_assets": true, "created": true, "started": true, "completed": true,
	"published": true, "active_duration": true, "parent": true, "project": true, "output": true,
	"execution": true, "tags": true, "system_tags": true, "script": true, "last_worker": true,
	"last_worker_report": true, "last_update": true, "last_change": true, "last_iteration": true,
	"last_metrics": true, "unique_metrics": true, "metric_stats": true, "company_origin": true,
	"duration": true, "hyperparams": true, "configuration": true, "runtime": true, "models": true,
	"container": true, "enqueue_status": true, "last_changed_by": true,
	"output_dest": true, "output__error": true,
}

// userSetAllowed are the fields a user may set with tasks.update.
var userSetAllowed = []string{
	"name", "status_message", "comment", "created", "project", "tags", "system_tags", "output__error",
}

func pyList(v any) bool {
	switch v.(type) {
	case []any, []string, string, map[string]any:
		return true
	}
	return false
}

func pyDictError(v any) error {
	switch t := v.(type) {
	case map[string]any:
		return nil
	case string:
		if t == "" {
			return nil
		}
		return fmt.Errorf("dictionary update sequence element #0 has length 1; 2 is required")
	}
	items, ok := asList(v)
	if !ok {
		return errTypeDict
	}
	for i, item := range items {
		pair, ok := asList(item)
		if s, isStr := item.(string); isStr {
			if len([]rune(s)) != 2 {
				return fmt.Errorf("dictionary update sequence element #%d has length %d; 2 is required", i, len([]rune(s)))
			}
			continue
		}
		if !ok {
			return errTypeDict
		}
		if len(pair) != 2 {
			return fmt.Errorf("dictionary update sequence element #%d has length %d; 2 is required", i, len(pair))
		}
	}
	return nil
}

var errTypeDict = fmt.Errorf("expecting dict")

// parseFromCall returns the known, valid fields found in data.
func (s *Service) parseFromCall(ctx context.Context, data map[string]any, spec []fieldSpec) (map[string]any, error) {
	res := map[string]any{}
	for _, f := range spec {
		if !taskFieldNames[f.name] {
			continue
		}
		value, ok := data[f.name]
		if !ok || value == nil {
			continue
		}
		switch f.kind {
		case kindList:
			if !pyList(value) {
				return nil, domain.FieldsValueError("expecting list", domain.A("field", f.name))
			}
		case kindDict:
			if err := pyDictError(value); err != nil {
				if errors.Is(err, errTypeDict) {
					return nil, domain.FieldsValueError("expecting dict", domain.A("field", f.name))
				}
				return nil, domain.FieldsValueError(err.Error(), domain.A("field", f.name))
			}
		case kindTask, kindProject:
			id, _ := value.(string)
			var docs []domain.Doc
			var err error
			name := "Task"
			if f.kind == kindTask {
				docs, err = s.Tasks.Find(ctx, domain.Filter{IDs: []string{id}})
			} else {
				name = "Project"
				docs, err = s.Projects.Find(ctx, domain.Filter{IDs: []string{id}})
			}
			if err != nil {
				return nil, err
			}
			if id == "" || len(docs) == 0 {
				return nil, domain.FieldsValueError("expecting "+name+" id", domain.A("id", value), domain.A("field", f.name))
			}
		}
		res[f.name] = value
	}
	return res, nil
}

func validateTags(tags, systemTags any) error {
	for _, values := range []any{tags, systemTags} {
		var unsupported []any
		for _, t := range strList(values) {
			if strings.HasPrefix(t, opPrefix) {
				unsupported = append(unsupported, t)
			}
		}
		if len(unsupported) > 0 {
			return domain.FieldsValueError("unsupported tag prefix", domain.A("values", unsupported))
		}
	}
	return nil
}

var (
	systemTagNames    = map[string]bool{"active": true, "archived": true, "development": true}
	systemTagPrefixes = []string{"annotat", "-annotat"}
)

// partitionTaskTags splits tags into user tags and system tags.
func partitionTaskTags(tags []string) ([]string, []string) {
	var user, system []string
	for _, t := range uniqueStrings(tags) {
		lower := strings.ToLower(t)
		isSystem := systemTagNames[t] || systemTagNames[strings.TrimPrefix(t, "-")]
		for _, p := range systemTagPrefixes {
			if strings.HasPrefix(lower, p) {
				isSystem = true
			}
		}
		if isSystem {
			system = append(system, t)
		} else {
			user = append(user, t)
		}
	}
	sort.Strings(user)
	sort.Strings(system)
	return user, system
}

// conformTagFields upgrades the tags of old clients in place.
func conformTagFields(c *call, doc map[string]any, validate bool) error {
	tags, ok := doc["tags"]
	if !ok {
		return nil
	}
	systemTags := doc["system_tags"]
	if validate {
		if err := validateTags(tags, systemTags); err != nil {
			return err
		}
	}
	if c.version.Compare(v23) < 0 && tags != nil && !truthy(systemTags) {
		user, system := partitionTaskTags(strList(tags))
		doc["tags"] = toAnyList(user)
		doc["system_tags"] = toAnyList(system)
	}
	return nil
}

func artifactID(a map[string]any) (string, error) {
	key, ok := a["key"].(string)
	if !ok {
		return "", vErr("artifact key is required")
	}
	mode, ok := a["mode"].(string)
	if !ok {
		mode = defaultArtifactMode
	}
	return hashFieldName(key) + "_" + mode, nil
}

func artifactsPrepareForSave(fields map[string]any) error {
	v, ok := nestedGet(fields, "execution", "artifacts")
	if !ok || v == nil {
		return nil
	}
	items, ok := asList(v)
	if !ok {
		return vErr("artifacts should be a list")
	}
	out := map[string]any{}
	for _, item := range items {
		a, ok := item.(map[string]any)
		if !ok {
			return vErr("artifact should be an object")
		}
		id, err := artifactID(a)
		if err != nil {
			return err
		}
		out[id] = a
	}
	nestedSet(fields, []string{"execution", "artifacts"}, out)
	return nil
}

func artifactsUnprepareFromSaved(fields map[string]any) {
	v, ok := nestedGet(fields, "execution", "artifacts")
	if !ok || v == nil {
		return
	}
	m, ok := v.(map[string]any)
	if !ok {
		return
	}
	list := make([]any, 0, len(m))
	for _, k := range sortedKeys(m) {
		list = append(list, m[k])
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, _ := list[i].(map[string]any)
		b, _ := list[j].(map[string]any)
		return fmt.Sprint(a["key"]) < fmt.Sprint(b["key"])
	})
	nestedSet(fields, []string{"execution", "artifacts"}, list)
}

func splitParamName(fullName string, defaultSection string, hasDefault bool) (string, bool, string, error) {
	if !hasDefault {
		return "", false, fullName, nil
	}
	section, name, _ := strings.Cut(fullName, "/")
	if section != tfDefineSection {
		return defaultSection, true, fullName, nil
	}
	if name == "" {
		return "", false, "", vErr("Parameter name cannot be empty")
	}
	return section, true, name, nil
}

func fullParamName(p map[string]any) string {
	section, _ := p["section"].(string)
	name, _ := p["name"].(string)
	if section != tfDefineSection {
		return name
	}
	return section + "/" + name
}

func removeLegacyParams(data map[string]any, withSections bool) int {
	removed := 0
	if len(data) == 0 {
		return 0
	}
	if withSections {
		for section, sd := range data {
			sm, _ := sd.(map[string]any)
			removed += removeLegacyParams(sm, false)
			if len(sm) == 0 {
				delete(data, section)
			}
		}
		return removed
	}
	for key, p := range data {
		if pm, ok := p.(map[string]any); ok && pm["type"] == hyperparamsLegacyType {
			removed++
			delete(data, key)
		}
	}
	return removed
}

func getLegacyParams(data map[string]any, withSections bool) []map[string]any {
	if len(data) == 0 {
		return nil
	}
	var out []map[string]any
	if withSections {
		for _, k := range sortedKeys(data) {
			sm, _ := data[k].(map[string]any)
			out = append(out, getLegacyParams(sm, false)...)
		}
		return out
	}
	for _, k := range sortedKeys(data) {
		if pm, ok := data[k].(map[string]any); ok && pm["type"] == hyperparamsLegacyType {
			out = append(out, pm)
		}
	}
	return out
}

// paramsPrepareForSave folds legacy params into the new structure and escapes the keys.
func paramsPrepareForSave(fields map[string]any, previous map[string]any) error {
	type legacySpec struct {
		oldPath    []string
		newField   string
		section    string
		hasSection bool
	}
	for _, spec := range []legacySpec{
		{[]string{"execution", "parameters"}, "hyperparams", hyperparamsDefaultSection, true},
		{[]string{"execution", "model_desc"}, "configuration", "", false},
	} {
		legacyV, ok := nestedGet(fields, spec.oldPath...)
		if !ok || legacyV == nil {
			continue
		}
		legacy, ok := legacyV.(map[string]any)
		if !ok {
			return vErr("legacy params should be an object")
		}
		if !truthy(fields[spec.newField]) && previous != nil && truthy(previous[spec.newField]) {
			previousData, _ := copyMap(map[string]any{"v": previous[spec.newField]})["v"].(map[string]any)
			removed := removeLegacyParams(previousData, spec.hasSection)
			if len(legacy) == 0 && removed == 0 {
				continue
			}
			update := map[string]any{spec.newField: previousData}
			paramsUnprepareFromSaved(update, false)
			maps.Copy(fields, update)
		}
		for _, fullName := range sortedKeys(legacy) {
			section, hasSection, name, err := splitParamName(fullName, spec.section, spec.hasSection)
			if err != nil {
				return err
			}
			path := []string{spec.newField}
			if hasSection && section != "" {
				path = append(path, section)
			}
			if name != "" {
				path = append(path, name)
			}
			param := map[string]any{"name": name, "type": hyperparamsLegacyType, "value": pyStr(legacy[fullName])}
			if hasSection {
				param["section"] = section
			}
			nestedSet(fields, path, param)
		}
		nestedDelete(fields, spec.oldPath...)
	}
	return escapeParams(fields)
}

func nonEmptyKey(k, desc string) (string, error) {
	if k == "" {
		return "", vErr(fmt.Sprintf("Empty %s name is not allowed", desc))
	}
	return k, nil
}

func escapeParams(fields map[string]any) error {
	if params, ok := fields["hyperparams"]; ok && truthy(params) {
		pm, ok := params.(map[string]any)
		if !ok {
			return vErr("hyperparams should be an object")
		}
		out := map[string]any{}
		for _, key := range sortedKeys(pm) {
			sec, err := nonEmptyKey(key, "section")
			if err != nil {
				return err
			}
			sec, err = escapeKey(sec)
			if err != nil {
				return err
			}
			inner, ok := pm[key].(map[string]any)
			if !ok {
				return vErr("hyperparams section should be an object")
			}
			escaped := map[string]any{}
			for _, k := range sortedKeys(inner) {
				pk, err := nonEmptyKey(k, "parameter")
				if err != nil {
					return err
				}
				if pk, err = escapeKey(pk); err != nil {
					return err
				}
				escaped[pk] = inner[k]
			}
			out[sec] = escaped
		}
		fields["hyperparams"] = out
	}
	if params, ok := fields["configuration"]; ok && truthy(params) {
		pm, ok := params.(map[string]any)
		if !ok {
			return vErr("configuration should be an object")
		}
		out := map[string]any{}
		for _, key := range sortedKeys(pm) {
			k, err := nonEmptyKey(key, "configuration")
			if err != nil {
				return err
			}
			if k, err = escapeKey(k); err != nil {
				return err
			}
			out[k] = pm[key]
		}
		fields["configuration"] = out
	}
	return nil
}

// paramsUnprepareFromSaved unescapes keys and optionally copies legacy params to the old location.
func paramsUnprepareFromSaved(fields map[string]any, copyToLegacy bool) {
	for _, name := range []string{"hyperparams", "configuration"} {
		params, ok := fields[name].(map[string]any)
		if !ok || len(params) == 0 {
			continue
		}
		out := map[string]any{}
		for k, v := range params {
			if inner, ok := v.(map[string]any); ok {
				m := map[string]any{}
				for ik, iv := range inner {
					m[unescapeKey(ik)] = iv
				}
				out[unescapeKey(k)] = m
			} else {
				out[unescapeKey(k)] = v
			}
		}
		fields[name] = out
	}
	if !copyToLegacy {
		return
	}
	for _, spec := range []struct {
		newField    string
		oldPath     []string
		withSection bool
	}{
		{"hyperparams", []string{"execution", "parameters"}, true},
		{"configuration", []string{"execution", "model_desc"}, false},
	} {
		m, _ := fields[spec.newField].(map[string]any)
		legacy := getLegacyParams(m, spec.withSection)
		if len(legacy) == 0 {
			continue
		}
		out := map[string]any{}
		for _, p := range legacy {
			out[fullParamName(p)] = p["value"]
		}
		nestedSet(fields, spec.oldPath, out)
	}
}

var taskModelNames = map[string]string{"input": "Input Model", "output": "Output Model"}

func modelsPrepareForSave(c *call, fields map[string]any, now time.Time) {
	if c.version.Compare(v213) >= 0 {
		return
	}
	for _, mode := range []string{"input", "output"} {
		path := []string{"execution", "model"}
		if mode == "output" {
			path = []string{"output", "model"}
		}
		value, ok := nestedGet(fields, path...)
		if !ok || value == nil {
			continue
		}
		val := []any{}
		if truthy(value) {
			val = []any{map[string]any{"name": taskModelNames[mode], "model": value, "updated": now}}
		}
		nestedSet(fields, []string{"models", mode}, val)
		nestedDelete(fields, path...)
	}
}

func dockerCmdPrepareForSave(c *call, fields map[string]any) {
	if c.version.Compare(v213) >= 0 {
		return
	}
	if v, ok := nestedGet(fields, "execution", "docker_cmd"); ok && v != nil {
		image, args, _ := strings.Cut(pyStr(v), " ")
		nestedSet(fields, []string{"container", "image"}, image)
		nestedSet(fields, []string{"container", "arguments"}, args)
	}
	nestedDelete(fields, "execution", "docker_cmd")
}

var scriptStrippedFields = []string{"binary", "repository", "tag", "branch", "version_num", "entry_point", "working_dir"}

func stripScriptFields(script map[string]any) {
	for _, f := range scriptStrippedFields {
		if s, ok := script[f].(string); ok {
			script[f] = strings.TrimSpace(s)
		}
	}
}

func escapeDictField(fields map[string]any, path ...string) error {
	v, ok := nestedGet(fields, path...)
	if !ok {
		return nil
	}
	m, ok := v.(map[string]any)
	if !ok || len(m) == 0 {
		return nil
	}
	escaped, err := escapeMapKeys(m)
	if err != nil {
		return err
	}
	nestedSet(fields, path, escaped)
	return nil
}

func unescapeDictField(fields map[string]any, path ...string) {
	v, ok := nestedGet(fields, path...)
	if !ok {
		return
	}
	if m, ok := v.(map[string]any); ok && len(m) > 0 {
		nestedSet(fields, path, unescapeMapKeys(m))
	}
}

func (s *Service) prepareForSave(c *call, fields map[string]any, previous map[string]any) error {
	if err := conformTagFields(c, fields, true); err != nil {
		return err
	}
	if err := paramsPrepareForSave(fields, previous); err != nil {
		return err
	}
	if err := artifactsPrepareForSave(fields); err != nil {
		return err
	}
	modelsPrepareForSave(c, fields, s.now())
	dockerCmdPrepareForSave(c, fields)
	if err := escapeDictField(fields, "execution", "model_labels"); err != nil {
		return err
	}
	if err := escapeDictField(fields, "container"); err != nil {
		return err
	}
	if script, ok := fields["script"].(map[string]any); ok && len(script) > 0 {
		stripScriptFields(script)
	}
	return nil
}

// conformTaskData converts saved task fields to the response format of the requested version.
func conformTaskData(c *call, data map[string]any) {
	if c.version.Compare(v23) < 0 {
		if system := strList(data["system_tags"]); len(system) > 0 {
			merged := uniqueStrings(append(strList(data["tags"]), system...))
			data["tags"] = toAnyList(merged)
		}
	}
	for _, f := range []string{"system_tags", "tags"} {
		if truthy(data[f]) {
			data[f] = sortedTags(data[f])
		}
	}
	unescapeDictField(data, "execution", "model_labels")
	unescapeDictField(data, "container")

	if c.version.Compare(v213) < 0 {
		for _, mode := range []string{"input", "output"} {
			models, _ := nestedGet(data, "models", mode)
			items, ok := asList(models)
			if !ok || len(items) == 0 {
				continue
			}
			item := items[0]
			path := []string{"execution", "model"}
			if mode == "output" {
				item = items[len(items)-1]
				path = []string{"output", "model"}
			}
			if m, ok := item.(map[string]any); ok && m != nil {
				nestedSet(data, path, m["model"])
			}
		}
		if container, ok := data["container"].(map[string]any); ok {
			if image, _ := container["image"].(string); image != "" {
				cmd := image
				if args := docString(container, "arguments"); args != "" {
					cmd += " " + args
				}
				nestedSet(data, []string{"execution", "docker_cmd"}, cmd)
			}
		}
	}
	paramsUnprepareFromSaved(data, c.version.Compare(v29) < 0)
	artifactsUnprepareFromSaved(data)
}

// prepareCreateFields parses and prepares the task fields of create-like requests.
func (s *Service) prepareCreateFields(ctx context.Context, c *call, data map[string]any, spec []fieldSpec, output map[string]any, previous map[string]any) (map[string]any, error) {
	fields, err := s.parseFromCall(ctx, data, spec)
	if err != nil {
		return nil, err
	}
	if dest, ok := fields["output_dest"]; ok {
		delete(fields, "output_dest")
		out := copyMap(output)
		if out == nil {
			out = map[string]any{}
		}
		out["destination"] = dest
		fields["output"] = out
	}
	if models, ok := fields["models"]; ok && truthy(models) {
		mm, ok := models.(map[string]any)
		if !ok {
			return nil, domain.InternalError("models should be an object")
		}
		now := s.now()
		for _, kind := range []string{"input", "output"} {
			items, _ := asList(mm[kind])
			for _, item := range items {
				if m, ok := item.(map[string]any); ok {
					m["updated"] = now
				}
			}
		}
	}
	if err := s.prepareForSave(c, fields, previous); err != nil {
		return nil, err
	}
	return fields, nil
}

// prepareUpdateFields parses the fields of update requests.
func (s *Service) prepareUpdateFields(ctx context.Context, c *call, data map[string]any) (map[string]any, error) {
	fields, err := s.parseFromCall(ctx, data, updateFields)
	if err != nil {
		return nil, err
	}
	if err := s.prepareForSave(c, fields, nil); err != nil {
		return nil, err
	}
	return fields, nil
}

// safeUpdateDict keeps only the user-settable fields.
func safeUpdateDict(fields map[string]any) map[string]any {
	out := map[string]any{}
	for _, name := range userSetAllowed {
		if v, ok := fields[name]; ok {
			out[name] = v
		}
	}
	return out
}
