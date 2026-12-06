// Package taskops adapts registered task endpoints to the pipelines service.
package taskops

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"

	"github.com/clearml/clearml-server/internal/application/platformapi/port"
	"github.com/clearml/clearml-server/internal/model"
	"github.com/clearml/clearml-server/internal/model/apierr"
)

// Operations invokes task endpoints through the shared registry.
type Operations struct {
	registry model.Registry
}

func New(registry model.Registry) *Operations {
	return &Operations{registry: registry}
}

func (o *Operations) CloneTask(ctx context.Context, companyID, userID, taskID string, hyperparams map[string]any) (port.ClonedTask, error) {
	identity := &model.Identity{UserID: userID, CompanyID: companyID}
	data := map[string]any{"task": taskID}
	if len(hyperparams) > 0 {
		merged := map[string]any{}
		response, err := o.call(ctx, "tasks.get_by_id", identity, map[string]any{"task": taskID})
		if err != nil {
			return port.ClonedTask{}, fmt.Errorf("get task %s for clone: %w", taskID, err)
		}
		if task, ok := response["task"].(map[string]any); ok {
			if existing, ok := task["hyperparams"].(map[string]any); ok {
				merged = mergeHyperparams(existing, hyperparams)
			}
		}
		if len(merged) == 0 {
			merged = hyperparams
		}
		data["new_task_hyperparams"] = merged
	}
	response, err := o.call(ctx, "tasks.clone", identity, data)
	if err != nil {
		return port.ClonedTask{}, err
	}
	id, _ := response["id"].(string)
	if id == "" {
		return port.ClonedTask{}, apierr.InternalError.New("clone response missing task id")
	}
	project := ""
	if created, ok := response["new_project"].(map[string]any); ok {
		project, _ = created["id"].(string)
	}
	if project == "" {
		project = o.taskProject(ctx, companyID, userID, id)
	}
	return port.ClonedTask{ID: id, Project: project}, nil
}

func (o *Operations) EnqueueTask(ctx context.Context, companyID string, identity *model.Identity, taskID, queueID, statusMessage, statusReason string) (bool, map[string]any, error) {
	response, err := o.call(ctx, "tasks.enqueue", identity, map[string]any{
		"task":           taskID,
		"queue":          queueID,
		"status_message": statusMessage,
		"status_reason":  statusReason,
	})
	if err != nil {
		return false, nil, err
	}
	queued := false
	switch v := response["queued"].(type) {
	case bool:
		queued = v
	case int:
		queued = v != 0
	case int64:
		queued = v != 0
	case float64:
		queued = v != 0
	case json.Number:
		queued = v.String() != "" && v.String() != "0"
	}
	fields, _ := response["fields"].(map[string]any)
	return queued, map[string]any{"fields": fields}, nil
}

func mergeHyperparams(existing, overrides map[string]any) map[string]any {
	out := make(map[string]any, len(existing))
	for section, raw := range existing {
		if values, ok := raw.(map[string]any); ok {
			copied := make(map[string]any, len(values))
			maps.Copy(copied, values)
			out[section] = copied
			continue
		}
		out[section] = raw
	}
	for section, raw := range overrides {
		values, ok := raw.(map[string]any)
		if !ok {
			out[section] = raw
			continue
		}
		target, _ := out[section].(map[string]any)
		if target == nil {
			target = map[string]any{}
			out[section] = target
		}
		maps.Copy(target, values)
	}
	return out
}
func (o *Operations) DeleteTask(ctx context.Context, companyID string, identity *model.Identity, taskID string, opts port.DeleteTaskOptions) (port.DeleteOutcome, error) {
	response, err := o.call(ctx, "tasks.delete", identity, map[string]any{
		"task":                   taskID,
		"move_to_trash":          opts.MoveToTrash,
		"force":                  opts.Force,
		"delete_output_models":   opts.DeleteOutputModels,
		"status_message":         opts.StatusMessage,
		"status_reason":          opts.StatusReason,
		"include_pipeline_steps": opts.IncludePipelineSteps,
	})
	if err != nil {
		return port.DeleteOutcome{}, err
	}
	deleted, _ := response["deleted"].(bool)
	return port.DeleteOutcome{
		Deleted: deleted,
		Cleanup: port.CleanupResult{
			UpdatedChildren: intValue(response["updated_children"]),
			UpdatedModels:   intValue(response["updated_models"]),
			DeletedModels:   intValue(response["deleted_models"]),
		},
	}, nil
}

func (o *Operations) DeleteTaskEvents(context.Context, string, string, map[string]port.CleanupResult, bool, bool) error {
	return nil
}

func (o *Operations) taskProject(ctx context.Context, companyID, userID, taskID string) string {
	response, err := o.call(ctx, "tasks.get_by_id", &model.Identity{UserID: userID, CompanyID: companyID}, map[string]any{"task": taskID})
	if err != nil {
		return ""
	}
	task, _ := response["task"].(map[string]any)
	project, _ := task["project"].(string)
	return project
}

func (o *Operations) call(ctx context.Context, name string, identity *model.Identity, data map[string]any) (map[string]any, error) {
	version := model.Version{Major: 2, Minor: 35}
	endpoint, ok := o.registry.Resolve(name, version)
	if !ok {
		return nil, apierr.InternalError.New("endpoint is not registered", "endpoint", name)
	}
	actual := endpoint.MinVersion
	if provider, ok := o.registry.(interface {
		CompatVersion(string, model.Version) (model.Version, bool)
	}); ok {
		if v, ok := provider.CompatVersion(name, version); ok {
			actual = v
		}
	}
	response := endpoint.Handler(ctx, &model.Request{
		EndpointName:     name,
		Method:           http.MethodPost,
		Headers:          make(http.Header),
		Data:             data,
		Identity:         identity,
		RequestedVersion: version,
		ActualVersion:    actual,
	})
	if response == nil {
		return nil, apierr.InternalError.New("empty response", "endpoint", name)
	}
	if response.Code >= 300 {
		return nil, apierr.New(response.Code, response.Subcode, response.Message, "")
	}
	result, _ := response.Data.(map[string]any)
	if result == nil {
		result = map[string]any{}
	}
	return result, nil
}

func intValue(value any) int {
	switch v := value.(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	case fmt.Stringer:
		return 0
	}
	return 0
}
