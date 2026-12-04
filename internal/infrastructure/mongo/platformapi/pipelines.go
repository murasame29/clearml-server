package platformapi

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// PipelineRepository reads and renames pipeline tasks.
type PipelineRepository struct {
	backend *mongo.Database
}

func NewPipelineRepository(backend *mongo.Database) *PipelineRepository {
	return &PipelineRepository{backend: backend}
}

func (r *PipelineRepository) ControllerRunIDs(ctx context.Context, projectID string) ([]string, error) {
	cursor, err := r.backend.Collection("task").Find(ctx,
		bson.M{"project": projectID, "type": "controller"},
		options.Find().SetProjection(bson.M{"_id": 1}))
	if err != nil {
		return nil, fmt.Errorf("find pipeline runs: %w", err)
	}
	var docs []struct {
		ID string `bson:"_id"`
	}
	if err := cursor.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("read pipeline runs: %w", err)
	}
	ids := make([]string, len(docs))
	for i, doc := range docs {
		ids[i] = doc.ID
	}
	return ids, nil
}

func (r *PipelineRepository) RenamePipelineTask(ctx context.Context, taskID, projectID string) error {
	if projectID == "" {
		return nil
	}
	var project struct {
		Name string `bson:"name"`
	}
	err := r.backend.Collection("project").FindOne(ctx, bson.M{"_id": projectID},
		options.FindOne().SetProjection(bson.M{"name": 1})).Decode(&project)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find project: %w", err)
	}
	prefix := project.Name[strings.LastIndex(project.Name, "/")+1:]
	mask := regexp.QuoteMeta(prefix) + `( #\d+)?$`
	tasks := r.backend.Collection("task")
	count, err := tasks.CountDocuments(ctx, bson.M{
		"project":     projectID,
		"system_tags": bson.M{"$in": bson.A{"pipeline"}},
		"name":        bson.M{"$regex": mask},
	})
	if err != nil {
		return fmt.Errorf("count pipeline tasks: %w", err)
	}
	name := prefix
	if count > 0 {
		name = fmt.Sprintf("%s #%d", prefix, count)
	}
	if _, err := tasks.UpdateOne(ctx, bson.M{"_id": taskID}, bson.M{"$set": bson.M{"name": name}}); err != nil {
		return fmt.Errorf("rename pipeline task: %w", err)
	}
	return nil
}
