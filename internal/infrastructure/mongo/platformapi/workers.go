package platformapi

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/clearml/clearml-server/internal/application/platformapi/port"
	"github.com/clearml/clearml-server/internal/infrastructure/clock"
)

// WorkerDirectory reads users, companies, queues, projects and tasks referenced by workers.
type WorkerDirectory struct {
	backend *mongo.Database
	auth    *mongo.Database
	now     clock.NowFunc
}

func NewWorkerDirectory(backend, auth *mongo.Database, now clock.NowFunc) *WorkerDirectory {
	return &WorkerDirectory{backend: backend, auth: auth, now: now}
}

type idName struct {
	ID   string `bson:"_id"`
	Name string `bson:"name"`
}

func findIDName(ctx context.Context, coll *mongo.Collection, filter bson.M) (*port.IDName, error) {
	var doc idName
	err := coll.FindOne(ctx, filter, options.FindOne().SetProjection(bson.M{"name": 1})).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find %s: %w", coll.Name(), err)
	}
	return &port.IDName{ID: doc.ID, Name: doc.Name}, nil
}

func (d *WorkerDirectory) User(ctx context.Context, companyID, userID string) (*port.IDName, error) {
	return findIDName(ctx, d.auth.Collection("user"), bson.M{"_id": userID, "company": companyID})
}

func (d *WorkerDirectory) Company(ctx context.Context, companyID string) (*port.IDName, error) {
	return findIDName(ctx, d.backend.Collection("company"), bson.M{"_id": companyID})
}

func (d *WorkerDirectory) ProjectName(ctx context.Context, projectID string) (*port.IDName, error) {
	return findIDName(ctx, d.backend.Collection("project"), bson.M{"_id": projectID})
}

func (d *WorkerDirectory) ExistingQueueIDs(ctx context.Context, companyID string, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	cursor, err := d.backend.Collection("queue").Find(ctx,
		bson.M{"company": companyID, "_id": bson.M{"$in": ids}},
		options.Find().SetProjection(bson.M{"_id": 1}))
	if err != nil {
		return nil, fmt.Errorf("find queues: %w", err)
	}
	var docs []struct {
		ID string `bson:"_id"`
	}
	if err := cursor.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("read queues: %w", err)
	}
	found := make([]string, len(docs))
	for i, doc := range docs {
		found[i] = doc.ID
	}
	return found, nil
}

func (d *WorkerDirectory) SetQueueResources(ctx context.Context, companyID string, ids []string, res port.WorkerResources) error {
	resources := bson.M{}
	if res.CPUUsage != nil {
		resources["cpu_usage"] = *res.CPUUsage
	}
	if res.GPUUsage != nil {
		resources["gpu_usage"] = *res.GPUUsage
	}
	_, err := d.backend.Collection("queue").UpdateMany(ctx,
		bson.M{"company": companyID, "_id": bson.M{"$in": ids}},
		bson.M{"$set": bson.M{"resources": resources}})
	if err != nil {
		return fmt.Errorf("update queue resources: %w", err)
	}
	return nil
}

func (d *WorkerDirectory) TouchTask(ctx context.Context, companyID, taskID, workerID, userID string, now time.Time) (*port.TaskBrief, error) {
	stamp := d.now.Now()
	update := bson.M{"$set": bson.M{
		"last_worker":        workerID,
		"last_worker_report": now,
		"last_update":        stamp,
		"last_change":        stamp,
		"last_changed_by":    userID,
	}}
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After).
		SetProjection(bson.M{"name": 1, "project": 1, "active_duration": 1, "last_iteration": 1})
	var doc taskDoc
	err := d.backend.Collection("task").FindOneAndUpdate(ctx, bson.M{"_id": taskID, "company": companyID}, update, opts).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("update task worker report: %w", err)
	}
	brief := doc.brief()
	return &brief, nil
}

type taskDoc struct {
	ID             string `bson:"_id"`
	Name           string `bson:"name"`
	Project        string `bson:"project"`
	ActiveDuration *int64 `bson:"active_duration"`
	LastIteration  *int64 `bson:"last_iteration"`
}

func (t taskDoc) brief() port.TaskBrief {
	brief := port.TaskBrief{ID: t.ID, Name: t.Name, Project: t.Project}
	if t.ActiveDuration != nil {
		brief.ActiveDuration = int(*t.ActiveDuration)
	}
	if t.LastIteration != nil {
		brief.LastIteration = int(*t.LastIteration)
	}
	return brief
}

func (d *WorkerDirectory) Tasks(ctx context.Context, ids []string) (map[string]port.TaskBrief, error) {
	result := map[string]port.TaskBrief{}
	if len(ids) == 0 {
		return result, nil
	}
	cursor, err := d.backend.Collection("task").Find(ctx, bson.M{"_id": bson.M{"$in": ids}},
		options.Find().SetProjection(bson.M{"name": 1, "started": 1, "last_iteration": 1, "active_duration": 1}))
	if err != nil {
		return nil, fmt.Errorf("find tasks: %w", err)
	}
	var docs []taskDoc
	if err := cursor.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("read tasks: %w", err)
	}
	for _, doc := range docs {
		result[doc.ID] = doc.brief()
	}
	return result, nil
}

func (d *WorkerDirectory) Queues(ctx context.Context, ids []string) (map[string]port.QueueInfo, error) {
	result := map[string]port.QueueInfo{}
	if len(ids) == 0 {
		return result, nil
	}
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"_id": bson.M{"$in": ids}}}},
		{{Key: "$project", Value: bson.M{
			"name":         1,
			"display_name": 1,
			"next_entry":   bson.M{"$arrayElemAt": bson.A{bson.M{"$ifNull": bson.A{"$entries", bson.A{}}}, 0}},
			"num_entries":  bson.M{"$size": bson.M{"$ifNull": bson.A{"$entries", bson.A{}}}},
		}}},
	}
	cursor, err := d.backend.Collection("queue").Aggregate(ctx, pipeline)
	if err != nil {
		return nil, fmt.Errorf("aggregate queues: %w", err)
	}
	var docs []struct {
		ID          string `bson:"_id"`
		Name        string `bson:"name"`
		DisplayName string `bson:"display_name"`
		NumEntries  int    `bson:"num_entries"`
		NextEntry   *struct {
			Task string `bson:"task"`
		} `bson:"next_entry"`
	}
	if err := cursor.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("read queues: %w", err)
	}
	for _, doc := range docs {
		info := port.QueueInfo{ID: doc.ID, Name: doc.Name, DisplayName: doc.DisplayName, NumTasks: doc.NumEntries}
		if doc.NextEntry != nil {
			info.NextTaskID = doc.NextEntry.Task
		}
		result[doc.ID] = info
	}
	return result, nil
}
