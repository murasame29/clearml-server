// Package pipelines implements the pipelines.delete_runs and pipelines.start_pipeline endpoints.
package pipelines

import (
	"context"
	"fmt"

	"github.com/clearml/clearml-server/internal/application/platformapi/apierr"
	"github.com/clearml/clearml-server/internal/application/platformapi/httpx"
	"github.com/clearml/clearml-server/internal/application/platformapi/port"
	mongostore "github.com/clearml/clearml-server/internal/infrastructure/mongo/platformapi"
	redisstore "github.com/clearml/clearml-server/internal/infrastructure/redis/platformapi"
	"github.com/clearml/clearml-server/internal/model"
)

// NewRegistration registers the endpoints without task operations; they then report a not-implemented error.
func NewRegistration() model.Registration { return NewRegistrationWith(nil) }

// NewRegistrationWith registers the endpoints using the given task business logic.
func NewRegistrationWith(tasks port.TaskOperations) model.Registration {
	return model.Registration{Register: func(registry model.Registry, deps model.Dependencies) error {
		svc := &Service{Tasks: tasks}
		if deps.Mongo != nil {
			db := deps.Mongo.Database(mongostore.DatabaseName(deps.Config.Mongo.BackendURI, "backend"))
			svc.Repo = mongostore.NewPipelineRepository(db)
		}
		if deps.WorkersRedis != nil {
			svc.Workers = redisstore.NewWorkerStore(deps.WorkersRedis, deps.Now)
		}
		return svc.Register(registry)
	}}
}

func Register(registry model.Registry, deps model.Dependencies) error {
	return NewRegistration().Register(registry, deps)
}

// Service holds the pipeline use cases.
type Service struct {
	Repo    port.PipelineRepository
	Tasks   port.TaskOperations
	Workers port.QueueWorkerChecker
}

// Register adds the pipelines endpoints to the registry.
func (s *Service) Register(registry model.Registry) error {
	for name, handler := range map[string]httpx.Func{
		"pipelines.delete_runs":    s.deleteRuns,
		"pipelines.start_pipeline": s.startPipeline,
	} {
		err := registry.Register(model.Endpoint{Name: name, MinVersion: model.Version{Major: 1}, Authorize: true, Handler: httpx.Handle(handler)})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) deps() error {
	if s.Repo == nil {
		return apierr.Internal("pipeline repository is not configured")
	}
	if s.Tasks == nil {
		return apierr.NotImplemented("task operations are not configured")
	}
	return nil
}

func (s *Service) deleteRuns(ctx context.Context, req *model.Request) (any, error) {
	identity, err := httpx.RequireIdentity(req)
	if err != nil {
		return nil, err
	}
	var request struct {
		Project string   `json:"project"`
		IDs     []string `json:"ids"`
	}
	if err := httpx.Decode(req, &request); err != nil {
		return nil, err
	}
	if request.Project == "" || len(request.IDs) == 0 {
		return nil, apierr.Validation("field is required!")
	}
	if err := s.deps(); err != nil {
		return nil, err
	}
	existing, err := s.Repo.ControllerRunIDs(ctx, request.Project)
	if err != nil {
		return nil, apierr.DataError(err.Error())
	}
	requested := toSet(request.IDs)
	if len(difference(existing, requested)) == 0 {
		return nil, apierr.CannotRemoveAllRuns("project", request.Project)
	}
	existingSet := toSet(existing)
	var ids []string
	seen := map[string]struct{}{}
	for _, id := range request.IDs {
		if _, ok := existingSet[id]; !ok {
			continue
		}
		if _, dup := seen[id]; !dup {
			seen[id] = struct{}{}
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return map[string]any{"succeeded": []any{}, "failed": []any{}}, nil
	}

	opts := port.DeleteTaskOptions{
		Force: true, DeleteOutputModels: true, StatusReason: "Pipeline run deleted", IncludePipelineSteps: true,
	}
	succeeded := []map[string]any{}
	failed := []map[string]any{}
	cleanups := map[string]port.CleanupResult{}
	for _, id := range ids {
		outcome, err := s.Tasks.DeleteTask(ctx, identity.CompanyID, identity, id, opts)
		if err != nil {
			apiErr, ok := apierr.As(err)
			if !ok {
				return nil, err
			}
			data := apiErr.Data
			if data == nil {
				data = map[string]any{}
			}
			failed = append(failed, map[string]any{
				"id": id, "error": map[string]any{"codes": []int{apiErr.Code, apiErr.Subcode}, "msg": apiErr.Msg, "data": data},
			})
			continue
		}
		if outcome.Deleted {
			cleanups[id] = outcome.Cleanup
		}
		succeeded = append(succeeded, map[string]any{
			"id": id, "deleted": outcome.Deleted, "updated_children": outcome.Cleanup.UpdatedChildren,
			"updated_models": outcome.Cleanup.UpdatedModels, "deleted_models": outcome.Cleanup.DeletedModels, "urls": nil,
		})
	}
	if len(cleanups) > 0 {
		if err := s.Tasks.DeleteTaskEvents(ctx, identity.CompanyID, identity.UserID, cleanups, true, true); err != nil {
			return nil, err
		}
	}
	return map[string]any{"succeeded": succeeded, "failed": failed}, nil
}

func toSet(values []string) map[string]struct{} {
	set := make(map[string]struct{}, len(values))
	for _, v := range values {
		set[v] = struct{}{}
	}
	return set
}

func difference(values []string, exclude map[string]struct{}) []string {
	var out []string
	for _, v := range values {
		if _, ok := exclude[v]; !ok {
			out = append(out, v)
		}
	}
	return out
}

func (s *Service) startPipeline(ctx context.Context, req *model.Request) (any, error) {
	identity, err := httpx.RequireIdentity(req)
	if err != nil {
		return nil, err
	}
	var request struct {
		Task  string `json:"task"`
		Queue string `json:"queue"`
		Args  []struct {
			Name  string `json:"name"`
			Value any    `json:"value"`
		} `json:"args"`
		VerifyWatchedQueue bool `json:"verify_watched_queue"`
	}
	if err := httpx.Decode(req, &request); err != nil {
		return nil, err
	}
	if request.Task == "" || request.Queue == "" {
		return nil, apierr.Validation("field is required!")
	}
	for _, arg := range request.Args {
		if arg.Name == "" || arg.Value == nil {
			return nil, apierr.Validation("field is required!")
		}
	}
	if err := s.deps(); err != nil {
		return nil, err
	}

	var hyperparams map[string]any
	if len(request.Args) > 0 {
		args := map[string]any{}
		for _, arg := range request.Args {
			args[arg.Name] = map[string]any{"section": "Args", "name": arg.Name, "value": fmt.Sprint(arg.Value)}
		}
		hyperparams = map[string]any{"Args": args}
	}
	task, err := s.Tasks.CloneTask(ctx, identity.CompanyID, identity.UserID, request.Task, hyperparams)
	if err != nil {
		return nil, err
	}
	if err := s.Repo.RenamePipelineTask(ctx, task.ID, task.Project); err != nil {
		return nil, apierr.DataError(err.Error())
	}
	queued, res, err := s.Tasks.EnqueueTask(ctx, identity.CompanyID, identity, task.ID, request.Queue, "Starting pipeline", "")
	if err != nil {
		return nil, err
	}
	data := map[string]any{"pipeline": task.ID, "enqueued": queued}
	if request.VerifyWatchedQueue && queued {
		fields, _ := res["fields"].(map[string]any)
		if queue, _ := fields["execution.queue"].(string); queue != "" {
			if s.Workers == nil {
				return nil, apierr.Internal("worker store is not configured")
			}
			watched, err := s.Workers.QueueHasWorkers(ctx, identity.CompanyID, queue)
			if err != nil {
				return nil, apierr.General(err.Error())
			}
			data["queue_watched"] = watched
		}
	}
	return data, nil
}
