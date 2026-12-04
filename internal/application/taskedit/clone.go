package taskedit

import (
	"context"
	"strings"

	"github.com/clearml/clearml-server/internal/application/taskedit/domain"
)

type cloneRequest struct {
	task                string
	name, comment       string
	tags, systemTags    []string
	parent, project     string
	hyperparams         map[string]any
	configuration       map[string]any
	container           map[string]any
	inputModels         []map[string]any
	executionOverrides  map[string]any
	scriptOverrides     map[string]any
	validateReferences  bool
	newProjectName      string
	hasTags, hasSysTags bool
}

func parseCloneRequest(data map[string]any) (r cloneRequest, err error) {
	if r.task, err = reqString(data, "task", true); err != nil {
		return
	}
	if r.name, err = reqString(data, "new_task_name", false); err != nil {
		return
	}
	if r.comment, err = reqString(data, "new_task_comment", false); err != nil {
		return
	}
	if r.tags, err = reqStringList(data, "new_task_tags", 0); err != nil {
		return
	}
	if r.systemTags, err = reqStringList(data, "new_task_system_tags", 0); err != nil {
		return
	}
	if r.parent, err = reqString(data, "new_task_parent", false); err != nil {
		return
	}
	if r.project, err = reqString(data, "new_task_project", false); err != nil {
		return
	}
	if r.hyperparams, err = reqMap(data, "new_task_hyperparams", false); err != nil {
		return
	}
	if r.configuration, err = reqMap(data, "new_task_configuration", false); err != nil {
		return
	}
	if r.container, err = reqMap(data, "new_task_container", false); err != nil {
		return
	}
	if r.inputModels, err = reqItems(data, "new_task_input_models", 0); err != nil {
		return
	}
	if r.executionOverrides, err = reqMap(data, "execution_overrides", false); err != nil {
		return
	}
	if r.scriptOverrides, err = reqMap(data, "script_overrides", false); err != nil {
		return
	}
	if r.validateReferences, err = reqBool(data, "validate_references", false); err != nil {
		return
	}
	r.newProjectName, err = reqString(data, "new_project_name", false)
	return
}

func cleanSystemTags(tags []string) []string {
	out := []string{}
	for _, t := range tags {
		if t != systemTagDevelopment && t != systemTagArchived {
			out = append(out, t)
		}
	}
	return out
}

func firstTruthy(values ...any) any {
	for _, v := range values {
		if truthy(v) {
			return v
		}
	}
	return values[len(values)-1]
}

func (s *Service) cloneTask(ctx context.Context, c *call) (any, error) {
	req, err := parseCloneRequest(c.data)
	if err != nil {
		return nil, err
	}
	if err := validateTags(toAnyList(req.tags), toAnyList(req.systemTags)); err != nil {
		return nil, err
	}
	docs, err := s.Tasks.Find(ctx, domain.Filter{IDs: []string{req.task}, Companies: []string{c.company, ""}})
	if err != nil {
		return nil, err
	}
	if len(docs) == 0 {
		return nil, domain.InvalidTaskID("", domain.A("id", req.task))
	}
	src := copyMap(docs[0])
	applyTaskDefaults(src)
	now := s.now()

	params := map[string]any{}
	if len(req.hyperparams) > 0 {
		params["hyperparams"] = req.hyperparams
	}
	if len(req.configuration) > 0 {
		params["configuration"] = req.configuration
	}

	var inputModels []any
	for _, m := range req.inputModels {
		inputModels = append(inputModels, map[string]any{"model": m["model"], "name": m["name"], "updated": now})
	}

	script, _ := src["script"].(map[string]any)
	script = copyMap(script)
	if script == nil {
		script = map[string]any{}
	}
	if len(req.scriptOverrides) > 0 {
		stripScriptFields(req.scriptOverrides)
		for k, val := range req.scriptOverrides {
			script[k] = val
		}
	}

	execution, _ := src["execution"].(map[string]any)
	execution = copyMap(execution)
	if execution == nil {
		execution = map[string]any{}
	}
	container := req.container
	if len(req.executionOverrides) > 0 {
		overrides := req.executionOverrides
		model := overrides["model"]
		delete(overrides, "model")
		if len(inputModels) == 0 && truthy(model) {
			inputModels = []any{map[string]any{"model": model, "name": taskModelNames["input"], "updated": now}}
		}
		dockerCmd, _ := overrides["docker_cmd"].(string)
		delete(overrides, "docker_cmd")
		if len(container) == 0 && dockerCmd != "" {
			image, args, _ := strings.Cut(dockerCmd, " ")
			container = map[string]any{"image": image, "arguments": args}
		}
		holder := map[string]any{"execution": overrides}
		if err := artifactsPrepareForSave(holder); err != nil {
			return nil, err
		}
		params["execution"] = map[string]any{}
		for _, legacy := range []string{"parameters", "configuration"} {
			if val, ok := overrides[legacy]; ok && val != nil {
				params["execution"] = val
			}
			delete(overrides, legacy)
		}
		if err := escapeDictField(overrides, "model_labels"); err != nil {
			return nil, err
		}
		for k, val := range overrides {
			execution[k] = val
		}
	}

	if err := paramsPrepareForSave(params, src); err != nil {
		return nil, err
	}

	if arts, ok := execution["artifacts"].(map[string]any); ok && len(arts) > 0 {
		kept := map[string]any{}
		for k, a := range arts {
			am, _ := a.(map[string]any)
			mode, ok := am["mode"].(string)
			if !ok {
				mode = defaultArtifactMode
			}
			if mode != "output" {
				kept[k] = a
			}
		}
		execution["artifacts"] = kept
	}
	delete(execution, "queue")

	var newProject map[string]any
	project := req.project
	if project == "" && req.newProjectName != "" {
		id, err := s.Projects.FindOrCreate(ctx, c.user, c.company, "", req.newProjectName)
		if err != nil {
			return nil, err
		}
		project = id
		newProject = map[string]any{"id": id, "name": req.newProjectName}
	}

	parentTask := docString(src, "_id")
	if p := docString(src, "parent"); p != "" && !strings.HasPrefix(p, deletedPrefix) {
		parentTask = p
	}
	if labels, ok := execution["model_labels"].(map[string]any); ok && len(labels) > 0 {
		converted := map[string]any{}
		for k, val := range labels {
			n, ok := toInt(val)
			if !ok {
				return nil, domain.InternalError("", domain.A("err", "invalid literal for int(): "+pyStr(val)))
			}
			converted[k] = n
		}
		execution["model_labels"] = converted
	}

	output := map[string]any{}
	if out, ok := src["output"].(map[string]any); ok {
		if d, ok := out["destination"]; ok && d != nil {
			output["destination"] = d
		}
	}
	srcModels, _ := nestedGet(src, "models", "input")
	escapedContainer, err := escapeMapKeys(container)
	if err != nil {
		return nil, err
	}

	pick := func(first any, second any) any {
		if truthy(first) {
			return first
		}
		return second
	}
	tags := pick(toAnyList(req.tags), src["tags"])
	systemTags := pick(toAnyList(req.systemTags), toAnyList(cleanSystemTags(strList(src["system_tags"]))))
	newTask := domain.Doc{
		"_id": s.newID(), "user": c.user, "company": c.company, "created": now,
		"last_update": now, "last_change": now, "last_changed_by": c.user,
		"name":          pick(req.name, src["name"]),
		"comment":       pick(req.comment, src["comment"]),
		"parent":        pick(req.parent, parentTask),
		"project":       pick(project, src["project"]),
		"tags":          tags,
		"system_tags":   systemTags,
		"type":          src["type"],
		"script":        script,
		"output":        output,
		"models":        map[string]any{"input": pick(inputModels, srcModels)},
		"container":     pick(escapedContainer, src["container"]),
		"execution":     execution,
		"configuration": pick(params["configuration"], src["configuration"]),
		"hyperparams":   pick(params["hyperparams"], src["hyperparams"]),
	}
	for _, key := range []string{"name", "comment", "parent", "project", "type"} {
		if newTask[key] == nil || newTask[key] == "" {
			delete(newTask, key)
		}
	}
	if err := checkStrict(newTask); err != nil {
		return nil, err
	}
	if err := s.validateTask(ctx, newTask,
		req.validateReferences || len(inputModels) > 0,
		req.validateReferences || req.parent != "",
		req.validateReferences || req.project != ""); err != nil {
		return nil, err
	}
	applyTaskDefaults(newTask)
	if err := validateTaskDoc(newTask); err != nil {
		return nil, err
	}
	if err := s.Tasks.Insert(ctx, newTask); err != nil {
		return nil, err
	}

	updatedTags, updatedSystemTags := newTask["tags"], newTask["system_tags"]
	if docString(src, "project") == docString(newTask, "project") {
		updatedTags, updatedSystemTags = nilIfEmpty(req.tags), nilIfEmpty(req.systemTags)
	}
	newProjectID := docString(newTask, "project")
	var projects []string
	if newProjectID != "" {
		projects = []string{newProjectID}
	}
	if err := s.Tags.UpdateTags(ctx, c.company, projects, updatedTags != nil, updatedSystemTags != nil); err != nil {
		return nil, err
	}
	if err := s.touchProjects(ctx, newProjectID); err != nil {
		return nil, err
	}

	res := map[string]any{"id": docString(newTask, "_id")}
	if newProject != nil {
		res["new_project"] = newProject
	}
	return res, nil
}

func nilIfEmpty(items []string) any {
	if items == nil {
		return nil
	}
	return toAnyList(items)
}
