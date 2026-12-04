package queue

import (
	"context"

	"github.com/clearml/clearml-server/internal/application/queue/domain"
	"github.com/clearml/clearml-server/internal/model"
)

type handlerFunc func(ctx context.Context, req *model.Request, company string) (any, error)

// handle wraps a handler with identity checks and error translation.
func (s *Service) handle(fn handlerFunc) model.Handler {
	return func(ctx context.Context, req *model.Request) *model.Response {
		if req.Identity == nil {
			return toResponse(domain.ErrUnauthorized())
		}
		if s.Queues == nil {
			return toResponse(domain.ErrInternal(errNotConfigured))
		}
		data, err := fn(ctx, req, req.Identity.CompanyID)
		if err != nil {
			return toResponse(err)
		}
		if data == nil {
			data = map[string]any{}
		}
		return model.OK(data)
	}
}

func toResponse(err error) *model.Response {
	apiErr := domain.AsAPIError(err)
	return model.Error(apiErr.Code, apiErr.Subcode, apiErr.Msg, apiErr.Data)
}

type notConfigured struct{}

func (notConfigured) Error() string { return "queue repositories are not configured" }

var errNotConfigured = notConfigured{}

func (s *Service) getByID(ctx context.Context, req *model.Request, company string) (any, error) {
	if err := requireFields(req.Data, "queue"); err != nil {
		return nil, err
	}
	id, _, err := optString(req.Data, "queue")
	if err != nil {
		return nil, err
	}
	maxEntries, _, err := optInt(req.Data, "max_task_entries", 0)
	if err != nil {
		return nil, err
	}
	q, err := s.GetByID(ctx, company, id, maxEntries)
	if err != nil {
		return nil, err
	}
	doc := queueDict(q)
	conformQueueDoc(req, doc)
	return map[string]any{"queue": doc}, nil
}

func (s *Service) getDefault(ctx context.Context, _ *model.Request, company string) (any, error) {
	ref, err := s.GetDefault(ctx, company)
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": ref.ID, "name": ref.Name}, nil
}

func (s *Service) listHandler(extended bool) handlerFunc {
	return func(ctx context.Context, req *model.Request, company string) (any, error) {
		maxEntries, _, err := optInt(req.Data, "max_task_entries", 0)
		if err != nil {
			return nil, err
		}
		if _, err := optBool(req.Data, "search_hidden", false); err != nil {
			return nil, err
		}
		count, err := optBool(req.Data, "count_task_entries", false)
		if err != nil {
			return nil, err
		}
		params, err := prepareListParams(req)
		if err != nil {
			return nil, err
		}
		res, err := s.List(ctx, company, ListInput{Params: params, MaxTaskEntries: maxEntries, CountTaskEntries: count, Extended: extended})
		if err != nil {
			return nil, err
		}
		queues := make([]any, 0, len(res.Queues))
		for _, doc := range res.Queues {
			conformQueueDoc(req, doc)
			queues = append(queues, jsonValue(doc))
		}
		out := map[string]any{"queues": queues}
		for k, v := range res.Extra {
			out[k] = v
		}
		return out, nil
	}
}

func (s *Service) create(ctx context.Context, req *model.Request, company string) (any, error) {
	if err := requireFields(req.Data, "name"); err != nil {
		return nil, err
	}
	name, _, err := optString(req.Data, "name")
	if err != nil {
		return nil, err
	}
	display, _, err := optString(req.Data, "display_name")
	if err != nil {
		return nil, err
	}
	tags, _, err := optStringList(req.Data, "tags")
	if err != nil {
		return nil, err
	}
	system, _, err := optStringList(req.Data, "system_tags")
	if err != nil {
		return nil, err
	}
	metadata, _, err := parseMetadataMap(req.Data, "metadata")
	if err != nil {
		return nil, err
	}
	if err := validateTags(tags, system); err != nil {
		return nil, err
	}
	tags, system = conformTags(req, tags, system)
	id, err := s.Create(ctx, company, CreateInput{Name: name, DisplayName: display, Tags: tags, SystemTags: system, Metadata: metadata})
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": id}, nil
}

func (s *Service) update(ctx context.Context, req *model.Request, company string) (any, error) {
	if err := requireFields(req.Data, "queue"); err != nil {
		return nil, err
	}
	id, _, err := optString(req.Data, "queue")
	if err != nil {
		return nil, err
	}
	fields := map[string]any{}
	for _, key := range []string{"name", "display_name"} {
		v, ok, err := optString(req.Data, key)
		if err != nil {
			return nil, err
		}
		if ok {
			fields[key] = v
		}
	}
	tags, hasTags, err := optStringList(req.Data, "tags")
	if err != nil {
		return nil, err
	}
	system, hasSystem, err := optStringList(req.Data, "system_tags")
	if err != nil {
		return nil, err
	}
	metadata, hasMetadata, err := parseMetadataMap(req.Data, "metadata")
	if err != nil {
		return nil, err
	}
	if hasTags {
		fields["tags"] = tags
	}
	if hasSystem {
		fields["system_tags"] = system
	}
	if hasTags {
		if err := validateTags(tags, system); err != nil {
			return nil, err
		}
		ct, cs := conformTags(req, tags, system)
		fields["tags"] = ct
		if cs != nil || hasSystem {
			fields["system_tags"] = cs
		}
	} else if hasSystem {
		if err := validateTags(nil, system); err != nil {
			return nil, err
		}
	}
	if hasMetadata {
		escaped, err := escapeMetadataItems(metadata)
		if err != nil {
			return nil, err
		}
		md := make(map[string]any, len(escaped))
		for k, v := range escaped {
			md[k] = metadataItemDict(v)
		}
		fields["metadata"] = md
	}
	updated, applied, err := s.Update(ctx, company, id, fields)
	if err != nil {
		return nil, err
	}
	out := make(map[string]any, len(applied))
	for k, v := range applied {
		out[k] = v
	}
	conformQueueDoc(req, out)
	return map[string]any{"updated": updated, "fields": out}, nil
}

func (s *Service) deleteQueue(ctx context.Context, req *model.Request, company string) (any, error) {
	if err := requireFields(req.Data, "queue"); err != nil {
		return nil, err
	}
	id, _, err := optString(req.Data, "queue")
	if err != nil {
		return nil, err
	}
	force, err := optBool(req.Data, "force", false)
	if err != nil {
		return nil, err
	}
	if err := s.Delete(ctx, company, req.Identity.UserID, id, force); err != nil {
		return nil, err
	}
	return map[string]any{"deleted": 1}, nil
}

// queueTask reads the required queue and task ids.
func queueTask(req *model.Request) (queueID, taskID string, err error) {
	if err = requireFields(req.Data, "queue", "task"); err != nil {
		return
	}
	if queueID, _, err = optString(req.Data, "queue"); err != nil {
		return
	}
	taskID, _, err = optString(req.Data, "task")
	return
}

func (s *Service) moveTaskToQueue(ctx context.Context, req *model.Request, company string) (any, error) {
	if err := requireFields(req.Data, "queue", "task", "target_queue"); err != nil {
		return nil, err
	}
	queueID, taskID, err := queueTask(req)
	if err != nil {
		return nil, err
	}
	target, _, err := optString(req.Data, "target_queue")
	if err != nil {
		return nil, err
	}
	update, err := optBool(req.Data, "update_execution_queue", true)
	if err != nil {
		return nil, err
	}
	moved, err := s.MoveTaskToQueue(ctx, company, req.Identity.UserID, queueID, target, taskID, update)
	if err != nil {
		return nil, err
	}
	if moved {
		return map[string]any{"moved": 1}, nil
	}
	return map[string]any{"moved": 0}, nil
}

func (s *Service) addTask(ctx context.Context, req *model.Request, company string) (any, error) {
	queueID, taskID, err := queueTask(req)
	if err != nil {
		return nil, err
	}
	update, err := optBool(req.Data, "update_execution_queue", true)
	if err != nil {
		return nil, err
	}
	if err := s.AddTask(ctx, company, queueID, taskID); err != nil {
		return nil, err
	}
	if update {
		if err := s.SetExecutionQueue(ctx, taskID, queueID); err != nil {
			return nil, err
		}
	}
	return map[string]any{"added": 1}, nil
}

func (s *Service) getNextTask(ctx context.Context, req *model.Request, company string) (any, error) {
	if err := requireFields(req.Data, "queue"); err != nil {
		return nil, err
	}
	queueID, _, err := optString(req.Data, "queue")
	if err != nil {
		return nil, err
	}
	taskID, _, err := optString(req.Data, "task")
	if err != nil {
		return nil, err
	}
	withInfo, err := optBool(req.Data, "get_task_info", false)
	if err != nil {
		return nil, err
	}
	next, err := s.GetNextTask(ctx, company, queueID, taskID, withInfo)
	if err != nil || next == nil {
		return nil, err
	}
	entry := map[string]any{"task": next.Entry.Task}
	if !next.Entry.Added.IsZero() {
		entry["added"] = formatTime(next.Entry.Added)
	}
	data := map[string]any{"entry": entry}
	if withInfo && next.Task != nil {
		data["task_info"] = map[string]any{"company": next.Task.Company, "user": next.Task.User}
	}
	return data, nil
}

func (s *Service) removeTask(ctx context.Context, req *model.Request, company string) (any, error) {
	queueID, taskID, err := queueTask(req)
	if err != nil {
		return nil, err
	}
	update, err := optBool(req.Data, "update_task_status", false)
	if err != nil {
		return nil, err
	}
	n, err := s.RemoveTask(ctx, company, req.Identity.UserID, queueID, taskID, update)
	if err != nil {
		return nil, err
	}
	return map[string]any{"removed": n}, nil
}

func (s *Service) clearQueue(ctx context.Context, req *model.Request, company string) (any, error) {
	if err := requireFields(req.Data, "queue"); err != nil {
		return nil, err
	}
	queueID, _, err := optString(req.Data, "queue")
	if err != nil {
		return nil, err
	}
	tasks, err := s.ClearQueue(ctx, company, req.Identity.UserID, queueID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"removed_tasks": tasks}, nil
}

func (s *Service) moveHandler(kind domain.MoveKind, sign int, counted bool) handlerFunc {
	return func(ctx context.Context, req *model.Request, company string) (any, error) {
		queueID, taskID, err := queueTask(req)
		if err != nil {
			return nil, err
		}
		count := 1
		if counted {
			if count, _, err = optInt(req.Data, "count", 1); err != nil {
				return nil, err
			}
		}
		pos, err := s.Reposition(ctx, company, queueID, taskID, domain.Move{Kind: kind, Count: sign * count})
		if err != nil {
			return nil, err
		}
		return map[string]any{"position": pos}, nil
	}
}

func (s *Service) getQueueMetrics(ctx context.Context, req *model.Request, company string) (any, error) {
	if err := requireFields(req.Data, "from_date", "to_date", "interval"); err != nil {
		return nil, err
	}
	from, _, err := optFloat(req.Data, "from_date")
	if err != nil {
		return nil, err
	}
	to, _, err := optFloat(req.Data, "to_date")
	if err != nil {
		return nil, err
	}
	if from < 0 {
		return nil, domain.ErrValidation("data.from_date must be bigger than or equal to 0")
	}
	if to < 0 {
		return nil, domain.ErrValidation("data.to_date must be bigger than or equal to 0")
	}
	interval, _, err := optInt(req.Data, "interval", 0)
	if err != nil {
		return nil, err
	}
	if interval < 1 {
		return nil, domain.ErrValidation("data.interval must be bigger than or equal to 1")
	}
	ids, _, err := optStringList(req.Data, "queue_ids")
	if err != nil {
		return nil, err
	}
	refresh, err := optBool(req.Data, "refresh", false)
	if err != nil {
		return nil, err
	}
	if s.Metrics == nil {
		return nil, domain.ErrInternal(errNotConfigured)
	}
	series, err := s.GetQueueMetrics(ctx, company, MetricsInput{
		QueueIDs: ids, From: from, To: to, Interval: interval, Refresh: refresh, HiddenTags: s.hiddenFor(req.Data),
	})
	if err != nil {
		return nil, err
	}
	queues := make([]any, 0, len(series))
	for _, ser := range series {
		item := map[string]any{"queue": ser.Queue}
		if len(ser.Points) > 0 {
			dates := make([]any, len(ser.Points))
			waits := make([]any, len(ser.Points))
			lengths := make([]any, len(ser.Points))
			for i, p := range ser.Points {
				dates[i], waits[i], lengths[i] = p.Date, p.AvgWaitingTime, p.QueueLength
			}
			item["dates"], item["avg_waiting_times"], item["queue_lengths"] = dates, waits, lengths
		}
		queues = append(queues, item)
	}
	return map[string]any{"queues": queues}, nil
}

func (s *Service) addOrUpdateMetadata(ctx context.Context, req *model.Request, company string) (any, error) {
	if err := requireFields(req.Data, "queue", "metadata"); err != nil {
		return nil, err
	}
	queueID, _, err := optString(req.Data, "queue")
	if err != nil {
		return nil, err
	}
	items, err := parseMetadataList(req.Data, "metadata")
	if err != nil {
		return nil, err
	}
	replace, err := optBool(req.Data, "replace_metadata", false)
	if err != nil {
		return nil, err
	}
	n, err := s.AddOrUpdateMetadata(ctx, company, queueID, items, replace)
	if err != nil {
		return nil, err
	}
	return map[string]any{"updated": n}, nil
}

func (s *Service) deleteMetadata(ctx context.Context, req *model.Request, company string) (any, error) {
	if err := requireFields(req.Data, "queue", "keys"); err != nil {
		return nil, err
	}
	queueID, _, err := optString(req.Data, "queue")
	if err != nil {
		return nil, err
	}
	keys, _, err := optStringList(req.Data, "keys")
	if err != nil {
		return nil, err
	}
	if len(keys) < 1 {
		return nil, domain.ErrValidation("data.keys must contain at least 1 items")
	}
	n, err := s.DeleteMetadata(ctx, company, queueID, keys)
	if err != nil {
		return nil, err
	}
	return map[string]any{"updated": n}, nil
}

func (s *Service) peekTask(ctx context.Context, req *model.Request, company string) (any, error) {
	if err := requireFields(req.Data, "queue"); err != nil {
		return nil, err
	}
	queueID, _, err := optString(req.Data, "queue")
	if err != nil {
		return nil, err
	}
	q, err := s.GetByID(ctx, company, queueID, 1)
	if err != nil {
		return nil, err
	}
	if len(q.Entries) == 0 {
		return map[string]any{"task": nil}, nil
	}
	return map[string]any{"task": q.Entries[0].Task}, nil
}

func (s *Service) getNumEntries(ctx context.Context, req *model.Request, company string) (any, error) {
	if err := requireFields(req.Data, "queue"); err != nil {
		return nil, err
	}
	queueID, _, err := optString(req.Data, "queue")
	if err != nil {
		return nil, err
	}
	n, err := s.CountEntries(ctx, company, queueID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"num": n}, nil
}

// Endpoints returns every queues.* endpoint with the minimum version of the reference implementation.
func (s *Service) Endpoints() []model.Endpoint {
	v := func(major, minor int) model.Version { return model.Version{Major: major, Minor: minor} }
	defs := []struct {
		name     string
		min      model.Version
		fn       handlerFunc
		internal bool
	}{
		{"queues.get_by_id", v(2, 4), s.getByID, false},
		{"queues.get_default", v(2, 4), s.getDefault, false},
		{"queues.get_all_ex", v(2, 4), s.listHandler(true), true},
		{"queues.get_all", v(2, 4), s.listHandler(false), false},
		{"queues.create", v(2, 4), s.create, false},
		{"queues.update", v(2, 4), s.update, false},
		{"queues.delete", v(2, 4), s.deleteQueue, false},
		{"queues.move_task_to_queue", v(1, 0), s.moveTaskToQueue, false},
		{"queues.add_task", v(2, 4), s.addTask, false},
		{"queues.get_next_task", v(1, 0), s.getNextTask, false},
		{"queues.remove_task", v(2, 4), s.removeTask, false},
		{"queues.clear_queue", v(1, 0), s.clearQueue, false},
		{"queues.move_task_forward", v(2, 4), s.moveHandler(domain.MoveRelative, -1, true), false},
		{"queues.move_task_backward", v(2, 4), s.moveHandler(domain.MoveRelative, 1, true), false},
		{"queues.move_task_to_front", v(2, 4), s.moveHandler(domain.MoveFirst, 1, false), false},
		{"queues.move_task_to_back", v(2, 4), s.moveHandler(domain.MoveLast, 1, false), false},
		{"queues.get_queue_metrics", v(2, 4), s.getQueueMetrics, false},
		{"queues.add_or_update_metadata", v(2, 13), s.addOrUpdateMetadata, false},
		{"queues.delete_metadata", v(2, 13), s.deleteMetadata, false},
		{"queues.peek_task", v(2, 15), s.peekTask, false},
		{"queues.get_num_entries", v(2, 15), s.getNumEntries, false},
	}
	out := make([]model.Endpoint, 0, len(defs))
	for _, d := range defs {
		out = append(out, model.Endpoint{Name: d.name, MinVersion: d.min, Handler: s.handle(d.fn), Authorize: true, Internal: d.internal})
	}
	return out
}
