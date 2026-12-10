package accessmongo

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/clearml/clearml-server/internal/application/access"
	"github.com/clearml/clearml-server/internal/model"
)

// Entities implements access.EntityResolver on the task and model collections of the backend database.
type Entities struct {
	tasks    *mongo.Collection
	models   *mongo.Collection
	projects *mongo.Collection
}

var _ access.EntityResolver = (*Entities)(nil)

// NewEntities returns the resolver on the backend database.
func NewEntities(db *mongo.Database) *Entities {
	return &Entities{tasks: db.Collection("task"), models: db.Collection("model"), projects: db.Collection(projectCollection)}
}

type entityDoc struct {
	ID      string `bson:"_id"`
	Project string `bson:"project"`
}

// Projects returns the project of each task or model of the company; other IDs are left out.
func (e *Entities) Projects(ctx context.Context, company, kind string, ids []string) (map[string]string, error) {
	if kind == model.AccessProjectName || kind == model.AccessParentName {
		return e.nearest(ctx, company, kind == model.AccessParentName, ids)
	}
	coll := e.tasks
	if kind == model.AccessModel {
		coll = e.models
	}
	filter := bson.D{{Key: "company", Value: company}, {Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}}}
	cur, err := coll.Find(ctx, filter, options.Find().SetProjection(bson.D{{Key: "project", Value: 1}}))
	if err != nil {
		return nil, fmt.Errorf("find %s projects: %w", kind, err)
	}
	var docs []entityDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("find %s projects: %w", kind, err)
	}
	out := make(map[string]string, len(docs))
	for _, d := range docs {
		out[d.ID] = d.Project
	}
	return out, nil
}

// ProjectName returns the path of the project, or "" when it does not exist in the company.
func (e *Entities) ProjectName(ctx context.Context, company, id string) (string, error) {
	var doc struct {
		Name string `bson:"name"`
	}
	err := e.projects.FindOne(ctx, bson.D{{Key: "company", Value: company}, {Key: "_id", Value: id}},
		options.FindOne().SetProjection(bson.D{{Key: "name", Value: 1}})).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("find project name: %w", err)
	}
	return doc.Name, nil
}

// prefixes returns the path and every ancestor path, longest first ("a/b/c" -> "a/b/c", "a/b", "a").
func prefixes(name string, parent bool) []string {
	parts := strings.Split(strings.Trim(name, "/"), "/")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	if parent {
		parts = parts[:len(parts)-1]
	}
	out := make([]string, 0, len(parts))
	for n := len(parts); n > 0; n-- {
		out = append(out, strings.Join(parts[:n], "/"))
	}
	return out
}

// nearest maps each path to the deepest existing project among the path and its ancestors.
func (e *Entities) nearest(ctx context.Context, company string, parent bool, names []string) (map[string]string, error) {
	want := map[string][]string{}
	var all []string
	for _, n := range names {
		p := prefixes(n, parent)
		want[n] = p
		all = append(all, p...)
	}
	out := map[string]string{}
	if len(all) == 0 {
		return out, nil
	}
	cur, err := e.projects.Find(ctx, bson.D{{Key: "company", Value: company}, {Key: "name", Value: bson.D{{Key: "$in", Value: all}}}},
		options.Find().SetProjection(bson.D{{Key: "name", Value: 1}}))
	if err != nil {
		return nil, fmt.Errorf("find projects by name: %w", err)
	}
	var docs []struct {
		ID   string `bson:"_id"`
		Name string `bson:"name"`
	}
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("find projects by name: %w", err)
	}
	byName := make(map[string]string, len(docs))
	for _, d := range docs {
		byName[d.Name] = d.ID
	}
	for n, candidates := range want {
		for _, c := range candidates {
			if id, ok := byName[c]; ok {
				out[n] = id
				break
			}
		}
	}
	return out, nil
}
