package modelfamily

import (
	"context"
	"errors"
	"fmt"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

var taskStatusTransitions = map[string][]string{
	"created":     {"queued", "in_progress"},
	"queued":      {"created", "in_progress", "stopped"},
	"in_progress": {"stopped", "failed", "created", "completed"},
	"stopped":     {"closed", "created", "failed", "queued", "in_progress", "published", "publishing", "completed"},
	"closed":      {"created", "failed", "published", "publishing", "stopped"},
	"failed":      {"created", "stopped", "published", "queued"},
	"publishing":  {"published"},
	"published":   {},
	"completed":   {"published", "in_progress", "created"},
}

func (s *Store) bsonNow() bson.DateTime { return bson.NewDateTimeFromTime(s.now().UTC()) }

// GetTaskForWriting returns a task visible to the company, including its company field.
func (s *Store) GetTaskForWriting(ctx context.Context, company, id string, only []string) (Doc, error) {
	if len(only) > 0 && !contains(only, "company") {
		only = append(append([]string{}, only...), "company")
	}
	filter := bson.D{{Key: "_id", Value: id}, {Key: "company", Value: bson.D{{Key: "$in", Value: []string{company, ""}}}}}
	return s.findOne(ctx, "task", filter, only)
}

// GetTask returns a task by id and optional company ("" matches any company).
func (s *Store) GetTask(ctx context.Context, company, id string, only []string) (Doc, error) {
	filter := bson.D{{Key: "_id", Value: id}}
	if company != "" {
		filter = append(filter, bson.E{Key: "company", Value: company})
	}
	return s.findOne(ctx, "task", filter, only)
}

// UpdateTaskStats ports TaskBLL.update_statistics for last iteration and output model updates.
func (s *Store) UpdateTaskStats(ctx context.Context, u TaskStatsUpdate) error {
	task, err := s.GetTask(ctx, u.Company, u.TaskID, []string{"status", "started"})
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		return err
	}
	now := s.bsonNow()
	set := bson.D{{Key: "last_update", Value: now}, {Key: "last_change", Value: now}, {Key: "last_changed_by", Value: u.User}}
	if task["status"] == "in_progress" {
		if started, ok := task["started"].(string); ok {
			if t, perr := parseTime(started); perr == nil {
				set = append(set, bson.E{Key: "active_duration", Value: int64(s.now().UTC().Sub(t).Seconds())})
			}
		}
	}
	if u.OutputModel != nil {
		item := toRaw(u.OutputModel)
		set = append(set, bson.E{Key: "models.output", Value: bson.A{item}})
	}
	update := bson.D{{Key: "$set", Value: set}}
	if u.LastIterationMax != nil {
		update = append(update, bson.E{Key: "$max", Value: bson.D{{Key: "last_iteration", Value: *u.LastIterationMax}}})
	}
	_, err = s.coll("task").UpdateOne(ctx, bson.D{{Key: "_id", Value: u.TaskID}, {Key: "company", Value: u.Company}}, update)
	return translateMongoErr(err)
}

// TasksUsingInputModel returns the ids of tasks that have the model as an input model.
func (s *Store) TasksUsingInputModel(ctx context.Context, modelID string) ([]string, error) {
	var ids []string
	if err := s.coll("task").Distinct(ctx, "_id", bson.D{{Key: "models.input.model", Value: modelID}}).Decode(&ids); err != nil {
		return nil, translateMongoErr(err)
	}
	return ids, nil
}

// ReplaceTaskInputModel renames the input model reference in the given tasks.
func (s *Store) ReplaceTaskInputModel(ctx context.Context, taskIDs []string, modelID, newID string) error {
	_, err := s.coll("task").UpdateMany(ctx,
		bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: taskIDs}}}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "models.input.$[elem].model", Value: newID}}}},
		options.UpdateMany().SetArrayFilters([]any{bson.D{{Key: "elem.model", Value: modelID}}}))
	return translateMongoErr(err)
}

// MarkTaskOutputModelDeleted renames the output model of a published task and records the deletion.
func (s *Store) MarkTaskOutputModelDeleted(ctx context.Context, taskID, modelID, newID, user string) error {
	now := s.now().UTC()
	_, err := s.coll("task").UpdateOne(ctx,
		bson.D{{Key: "_id", Value: taskID}, {Key: "models.output.model", Value: modelID}},
		bson.D{{Key: "$set", Value: bson.D{
			{Key: "models.output.$[elem].model", Value: newID},
			{Key: "output.error", Value: "model deleted on " + now.Format("2006-01-02T15:04:05.000000")},
			{Key: "last_change", Value: bson.NewDateTimeFromTime(now)},
			{Key: "last_changed_by", Value: user},
		}}},
		options.UpdateOne().SetArrayFilters([]any{bson.D{{Key: "elem.model", Value: modelID}}}))
	return translateMongoErr(err)
}

// PullTaskOutputModel removes the model from the task output models.
func (s *Store) PullTaskOutputModel(ctx context.Context, taskID, modelID, user string) error {
	_, err := s.coll("task").UpdateOne(ctx, bson.D{{Key: "_id", Value: taskID}}, bson.D{
		{Key: "$pull", Value: bson.D{{Key: "models.output", Value: bson.D{{Key: "model", Value: modelID}}}}},
		{Key: "$set", Value: bson.D{{Key: "last_change", Value: s.bsonNow()}, {Key: "last_changed_by", Value: user}}},
	})
	return translateMongoErr(err)
}

// PublishTask ports publish_task without publishing the task models.
func (s *Store) PublishTask(ctx context.Context, taskID, company, user string, force bool) (Doc, error) {
	task, err := s.GetTaskForWriting(ctx, company, taskID, nil)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, InvalidTaskID("", "id", taskID, "company", company)
		}
		return nil, err
	}
	if c, _ := task["company"].(string); c == "" {
		return nil, NoWritePermission(fmt.Sprintf("cannot modify public task(s), ids=(%s,)", taskID))
	}
	current, _ := task["status"].(string)
	if !force {
		allowed, known := taskStatusTransitions[current]
		if !known {
			return nil, InternalError(fmt.Sprintf("Current status %s not supported by state machine", current))
		}
		if !contains(allowed, "published") {
			return nil, InvalidTaskStatus("Invalid status change", "current_status", current, "new_status", "published")
		}
	}
	now := s.now().UTC()
	nowDT := bson.NewDateTimeFromTime(now)
	set := bson.D{
		{Key: "status", Value: "published"}, {Key: "status_reason", Value: ""}, {Key: "status_message", Value: ""},
		{Key: "status_changed", Value: nowDT}, {Key: "last_update", Value: nowDT}, {Key: "last_change", Value: nowDT},
		{Key: "last_changed_by", Value: user}, {Key: "published", Value: nowDT},
	}
	if _, ok := task["output"]; !ok {
		set = append(set, bson.E{Key: "output", Value: bson.D{}})
	}
	res, err := s.coll("task").UpdateOne(ctx, bson.D{{Key: "_id", Value: taskID}, {Key: "status", Value: current}}, bson.D{{Key: "$set", Value: set}})
	if err != nil {
		return nil, translateMongoErr(err)
	}
	if res.MatchedCount == 0 {
		return nil, NewAPIError(400, 121, "failed changing task status. probably someone changed it before you", "",
			"task_id", taskID, "current_status", current, "new_status", "published")
	}
	if project, _ := task["project"].(string); project != "" {
		if err := s.TouchProjects(ctx, []string{project}); err != nil {
			return nil, fmt.Errorf("update project last_update: %w", err)
		}
	}
	stamp := FormatTime(now)
	return Doc{"updated": int64(res.MatchedCount), "fields": Doc{
		"status": "published", "status_reason": "", "status_message": "", "status_changed": stamp,
		"last_update": stamp, "last_change": stamp, "last_changed_by": user, "published": stamp,
	}}, nil
}
