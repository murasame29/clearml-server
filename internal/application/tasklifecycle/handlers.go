package tasklifecycle

import (
	"context"

	"github.com/clearml/clearml-server/internal/model"
)

func actorOf(req *model.Request) (Actor, error) {
	if req == nil || req.Identity == nil {
		return Actor{}, errUnauthorized()
	}
	id := req.Identity
	return Actor{Company: id.CompanyID, UserID: id.UserID, UserName: id.UserName}, nil
}

type endpointFunc func(ctx context.Context, a Actor, data map[string]any) (any, error)

func (s *Service) handler(fn endpointFunc) model.Handler {
	return func(ctx context.Context, req *model.Request) *model.Response {
		a, err := actorOf(req)
		if err != nil {
			return toResponse(err)
		}
		if s.tasks == nil || s.queues == nil || s.models == nil || s.projects == nil {
			return toResponse(errNotConfigured("task repositories"))
		}
		data := req.Data
		if data == nil {
			data = map[string]any{}
		}
		body, err := fn(ctx, a, data)
		if err != nil {
			return toResponse(err)
		}
		return model.OK(body)
	}
}

type batchOutcome[T any] struct {
	id  string
	val T
}

// runBatch mirrors bll.util.run_batch_operation: API errors become per-item failures.
func runBatch[T any](ids []string, fn func(id string) (T, error)) ([]batchOutcome[T], []map[string]any, error) {
	results := []batchOutcome[T]{}
	failures := []map[string]any{}
	for _, id := range ids {
		v, err := fn(id)
		if err != nil {
			var apiErr *APIError
			if !asAPIError(err, &apiErr) {
				return nil, nil, err
			}
			data := apiErr.Data
			if data == nil {
				data = map[string]any{}
			}
			failures = append(failures, map[string]any{
				"id": id,
				"error": map[string]any{
					"codes": []int{apiErr.Code, apiErr.Subcode},
					"msg":   apiErr.Msg,
					"data":  data,
				},
			})
			continue
		}
		results = append(results, batchOutcome[T]{id: id, val: v})
	}
	return results, failures, nil
}

func (s *Service) stopHandler(ctx context.Context, a Actor, data map[string]any) (any, error) {
	req, err := parseStop(data)
	if err != nil {
		return nil, err
	}
	res, err := s.Stop(ctx, a, req)
	if err != nil {
		return nil, err
	}
	return updateBody(res), nil
}

func (s *Service) stopManyHandler(ctx context.Context, a Actor, data map[string]any) (any, error) {
	req, err := parseStopMany(data)
	if err != nil {
		return nil, err
	}
	results, failures, err := runBatch(req.IDs, func(id string) (*statusResult, error) {
		return s.stopTask(ctx, a, id, req.StatusReason, req.Force, req.IncludePipelineSteps)
	})
	if err != nil {
		return nil, err
	}
	succeeded := make([]map[string]any, 0, len(results))
	for _, r := range results {
		item := updateBody(r.val)
		item["id"] = r.id
		succeeded = append(succeeded, item)
	}
	return map[string]any{"succeeded": succeeded, "failed": failures}, nil
}

func (s *Service) simpleHandler(op func(context.Context, Actor, updateRequest) (*statusResult, error)) endpointFunc {
	return func(ctx context.Context, a Actor, data map[string]any) (any, error) {
		req, err := parseUpdate(data)
		if err != nil {
			return nil, err
		}
		res, err := op(ctx, a, req)
		if err != nil {
			return nil, err
		}
		return updateBody(res), nil
	}
}

func (s *Service) startedHandler(ctx context.Context, a Actor, data map[string]any) (any, error) {
	req, err := parseUpdate(data)
	if err != nil {
		return nil, err
	}
	res, err := s.Started(ctx, a, req)
	if err != nil {
		return nil, err
	}
	body := updateBody(res)
	body["started"] = res.Updated
	return body, nil
}

func (s *Service) completedHandler(ctx context.Context, a Actor, data map[string]any) (any, error) {
	req, err := parseCompleted(data)
	if err != nil {
		return nil, err
	}
	res, published, err := s.Completed(ctx, a, req)
	if err != nil {
		return nil, err
	}
	body := updateBody(res)
	body["published"] = published
	return body, nil
}

func (s *Service) pingHandler(ctx context.Context, a Actor, data map[string]any) (any, error) {
	task, err := parsePing(data)
	if err != nil {
		return nil, err
	}
	if err := s.Ping(ctx, a, task); err != nil {
		return nil, err
	}
	return map[string]any{}, nil
}

func (s *Service) queueWatched(ctx context.Context, company string, fields map[string]any) (*bool, error) {
	queueID, _ := fields["execution.queue"].(string)
	if queueID == "" {
		return nil, nil
	}
	if s.workers == nil {
		return nil, errNotConfigured("workers service")
	}
	watched, err := s.workers.QueueHasWorkers(ctx, company, queueID)
	if err != nil {
		return nil, err
	}
	return &watched, nil
}

func (s *Service) enqueueHandler(ctx context.Context, a Actor, data map[string]any) (any, error) {
	req, err := parseEnqueue(data)
	if err != nil {
		return nil, err
	}
	if req.VerifyWatchedQueue && !req.UpdateExecutionQueue {
		return nil, errValidation("verify_watched_queue cannot be used with update_execution_queue=False")
	}
	res, err := s.enqueueTask(ctx, a, req.Task, enqueueParams{
		QueueID: req.Queue, QueueName: req.QueueName, Message: req.StatusMessage,
		Reason: req.StatusReason, Force: req.Force, UpdateExecutionQueue: req.UpdateExecutionQueue,
	})
	if err != nil {
		return nil, err
	}
	body := updateBody(&res.Res)
	body["queued"] = res.Queued
	if req.VerifyWatchedQueue {
		watched, err := s.queueWatched(ctx, a.Company, res.Res.Fields)
		if err != nil {
			return nil, err
		}
		if watched != nil {
			body["queue_watched"] = *watched
		}
	}
	return body, nil
}

func (s *Service) enqueueManyHandler(ctx context.Context, a Actor, data map[string]any) (any, error) {
	req, err := parseEnqueueMany(data)
	if err != nil {
		return nil, err
	}
	results, failures, err := runBatch(req.IDs, func(id string) (*EnqueueResult, error) {
		return s.enqueueTask(ctx, a, id, enqueueParams{
			QueueID: req.Queue, QueueName: req.QueueName, Message: req.StatusMessage,
			Reason: req.StatusReason, Validate: req.ValidateTasks, UpdateExecutionQueue: true,
		})
	})
	if err != nil {
		return nil, err
	}
	body := map[string]any{"failed": failures}
	if req.VerifyWatchedQueue && len(results) > 0 {
		watched, err := s.queueWatched(ctx, a.Company, results[0].val.Res.Fields)
		if err != nil {
			return nil, err
		}
		if watched != nil {
			body["queue_watched"] = *watched
		}
	}
	succeeded := make([]map[string]any, 0, len(results))
	for _, r := range results {
		item := updateBody(&r.val.Res)
		item["id"] = r.id
		item["queued"] = r.val.Queued != 0
		succeeded = append(succeeded, item)
	}
	body["succeeded"] = succeeded
	return body, nil
}

func (s *Service) dequeueHandler(ctx context.Context, a Actor, data map[string]any) (any, error) {
	req, err := parseDequeue(data)
	if err != nil {
		return nil, err
	}
	res, err := s.dequeueTask(ctx, a, req.Task, req.StatusMessage, req.StatusReason, req.RemoveFromAllQueues, req.NewStatus)
	if err != nil {
		return nil, err
	}
	body := updateBody(&res.Res)
	body["dequeued"] = res.Dequeued
	return body, nil
}

func (s *Service) dequeueManyHandler(ctx context.Context, a Actor, data map[string]any) (any, error) {
	req, err := parseDequeueMany(data)
	if err != nil {
		return nil, err
	}
	results, failures, err := runBatch(req.IDs, func(id string) (*DequeueResult, error) {
		return s.dequeueTask(ctx, a, id, req.StatusMessage, req.StatusReason, req.RemoveFromAllQueues, req.NewStatus)
	})
	if err != nil {
		return nil, err
	}
	succeeded := make([]map[string]any, 0, len(results))
	for _, r := range results {
		item := updateBody(&r.val.Res)
		item["id"] = r.id
		item["dequeued"] = r.val.Dequeued != 0
		succeeded = append(succeeded, item)
	}
	return map[string]any{"succeeded": succeeded, "failed": failures}, nil
}

func (s *Service) resetHandler(ctx context.Context, a Actor, data map[string]any) (any, error) {
	req, err := parseReset(data)
	if err != nil {
		return nil, err
	}
	out, err := s.resetTask(ctx, a, req.Task, req.Force, req.DeleteOutputModels, req.ClearAll)
	if err != nil {
		return nil, err
	}
	err = s.deleteTaskEvents(ctx, a, []resetTarget{{taskID: req.Task, cleanup: out.Cleanup}}, req.DeleteExternalArtifacts, true)
	if err != nil {
		return nil, err
	}
	dequeued := map[string]any{}
	if out.Dequeued != nil {
		dequeued["removed"] = *out.Dequeued
	}
	body := updateBody(out.Res)
	body["dequeued"] = dequeued
	body["events"] = map[string]any{}
	body["deleted_models"] = out.Cleanup.DeletedModels
	// Python's reset response schema renders the omitted urls as an empty object.
	body["urls"] = map[string]any{}
	if req.ReturnFileURLs {
		body["urls"] = out.Cleanup.urls()
	}
	return body, nil
}

func (s *Service) resetManyHandler(ctx context.Context, a Actor, data map[string]any) (any, error) {
	req, err := parseResetMany(data)
	if err != nil {
		return nil, err
	}
	results, failures, err := runBatch(req.IDs, func(id string) (*ResetOutcome, error) {
		return s.resetTask(ctx, a, id, req.Force, req.DeleteOutputModels, req.ClearAll)
	})
	if err != nil {
		return nil, err
	}

	succeeded := make([]map[string]any, 0, len(results))
	targets := make([]resetTarget, 0, len(results))
	for _, r := range results {
		targets = append(targets, resetTarget{taskID: r.id, cleanup: r.val.Cleanup})
		item := updateBody(r.val.Res)
		item["id"] = r.id
		item["dequeued"] = r.val.Dequeued != nil && *r.val.Dequeued != 0
		item["deleted_models"] = r.val.Cleanup.DeletedModels
		item["urls"] = map[string]any{}
		if req.ReturnFileURLs {
			item["urls"] = r.val.Cleanup.urls()
		}
		succeeded = append(succeeded, item)
	}
	if err := s.deleteTaskEvents(ctx, a, targets, req.DeleteExternalArtifacts, false); err != nil {
		return nil, err
	}
	return map[string]any{"succeeded": succeeded, "failed": failures}, nil
}
