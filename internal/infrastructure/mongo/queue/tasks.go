package mongoqueue

import (
	"context"
	"fmt"

	"github.com/clearml/clearml-server/internal/application/queue/domain"
	"github.com/clearml/clearml-server/internal/infrastructure/clock"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// TaskRepository implements domain.TaskRepository on the "task" collection.
type TaskRepository struct {
	tasks    *mongo.Collection
	projects *mongo.Collection
	now      clock.NowFunc
}

func NewTaskRepository(db *mongo.Database, now clock.NowFunc) *TaskRepository {
	return &TaskRepository{tasks: db.Collection(taskCollection), projects: db.Collection(projectCollection), now: now}
}

type taskDoc struct {
	ID            string `bson:"_id"`
	Company       string `bson:"company"`
	User          string `bson:"user"`
	Status        string `bson:"status"`
	EnqueueStatus string `bson:"enqueue_status"`
	Project       string `bson:"project"`
}

func (d taskDoc) ref() *domain.TaskRef {
	return &domain.TaskRef{ID: d.ID, Company: d.Company, User: d.User, Status: d.Status, EnqueueStatus: d.EnqueueStatus, Project: d.Project}
}

var taskProjection = bson.D{
	{Key: "company", Value: 1}, {Key: "user", Value: 1}, {Key: "status", Value: 1},
	{Key: "enqueue_status", Value: 1}, {Key: "project", Value: 1},
}

func (r *TaskRepository) find(ctx context.Context, filter bson.D) (*domain.TaskRef, error) {
	var doc taskDoc
	if err := r.tasks.FindOne(ctx, filter, options.FindOne().SetProjection(taskProjection)).Decode(&doc); err != nil {
		return nil, wrapNotFound(err)
	}
	return doc.ref(), nil
}

func (r *TaskRepository) GetInQueue(ctx context.Context, company, taskID, queueID string) (*domain.TaskRef, error) {
	return r.find(ctx, bson.D{{Key: "_id", Value: taskID}, {Key: "company", Value: company}, {Key: "execution.queue", Value: queueID}})
}

func (r *TaskRepository) Get(ctx context.Context, taskID string) (*domain.TaskRef, error) {
	return r.find(ctx, bson.D{{Key: "_id", Value: taskID}})
}

func (r *TaskRepository) SetExecutionQueue(ctx context.Context, taskID, queueID string) error {
	_, err := r.tasks.UpdateOne(ctx, bson.D{{Key: "_id", Value: taskID}}, bson.D{{Key: "$set", Value: bson.D{{Key: "execution.queue", Value: queueID}}}})
	if err != nil {
		return fmt.Errorf("set execution queue: update one: %w", err)
	}
	return nil
}

func (r *TaskRepository) ResetFromQueue(ctx context.Context, task domain.TaskRef, newStatus, reason, userID string) error {
	now := r.now.Now()
	update := bson.D{
		{Key: "$set", Value: bson.D{
			{Key: "status", Value: newStatus},
			{Key: "status_reason", Value: reason},
			{Key: "status_message", Value: ""},
			{Key: "status_changed", Value: now},
			{Key: "last_update", Value: now},
			{Key: "last_change", Value: now},
			{Key: "last_changed_by", Value: userID},
		}},
		{Key: "$unset", Value: bson.D{{Key: "enqueue_status", Value: 1}, {Key: "execution.queue", Value: 1}}},
	}
	if newStatus == "queued" {
		update = append(update, bson.E{Key: "$pull", Value: bson.D{{Key: "system_tags", Value: "development"}}})
	}
	res, err := r.tasks.UpdateOne(ctx, bson.D{{Key: "_id", Value: task.ID}, {Key: "status", Value: task.Status}}, update)
	if err != nil {
		return fmt.Errorf("reset from queue: update one: %w", err)
	}
	if res.MatchedCount == 0 {
		return domain.ErrStatusChanged
	}
	if task.Project != "" {
		_, err = r.projects.UpdateOne(ctx, bson.D{{Key: "_id", Value: task.Project}}, bson.D{{Key: "$set", Value: bson.D{{Key: "last_update", Value: now}}}})
	}
	if err != nil {
		return fmt.Errorf("reset from queue: update one: %w", err)
	}
	return nil
}

func (r *TaskRepository) MarkQueued(ctx context.Context, taskID string) error {
	_, err := r.tasks.UpdateOne(ctx, bson.D{{Key: "_id", Value: taskID}}, bson.D{{Key: "$set", Value: bson.D{{Key: "status", Value: "queued"}}}})
	if err != nil {
		return fmt.Errorf("mark queued: update one: %w", err)
	}
	return nil
}
