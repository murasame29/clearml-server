// Package tasklifecycle implements the MongoDB repositories of the task lifecycle endpoints.
package tasklifecycle

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/clearml/clearml-server/internal/application/tasklifecycle/domain"
	"github.com/clearml/clearml-server/internal/infrastructure/clock"
	"github.com/clearml/clearml-server/internal/infrastructure/mongo/launchstore"
)

// Repositories groups the repository implementations backed by one client.
type Repositories struct {
	Tasks    *TaskRepository
	Queues   *QueueRepository
	Launches *launchstore.Store
	Models   *ModelRepository
	Projects *ProjectRepository
	URLs     *URLScheduler
}

// NewRepositories builds the repositories on the backend database db.
// fileserverPrefixes are the services.async_urls_delete.fileserver.url_prefixes; nil selects the defaults.
func NewRepositories(db *mongo.Database, fileserverPrefixes []string, now clock.NowFunc) Repositories {
	store := launchstore.New(db, now)
	return Repositories{
		Tasks:    &TaskRepository{coll: db.Collection("task"), now: now},
		Queues:   &QueueRepository{store: store},
		Launches: store,
		Models:   &ModelRepository{coll: db.Collection("model"), now: now},
		Projects: &ProjectRepository{coll: db.Collection("project"), now: now},
		URLs:     NewURLScheduler(db.Collection("url_to_delete"), fileserverPrefixes, now),
	}
}

func companyOrPublic(company string) bson.M {
	return bson.M{"$in": []string{company, ""}}
}

// BuildUpdate converts an Update into a Mongo update document.
func BuildUpdate(u domain.Update) bson.D {
	doc := bson.D{}
	if len(u.Set) > 0 {
		doc = append(doc, bson.E{Key: "$set", Value: bson.M(u.Set)})
	}
	if len(u.Unset) > 0 {
		unset := bson.M{}
		for _, f := range u.Unset {
			unset[f] = 1
		}
		doc = append(doc, bson.E{Key: "$unset", Value: unset})
	}
	if len(u.Pull) > 0 {
		doc = append(doc, bson.E{Key: "$pull", Value: bson.M(u.Pull)})
	}
	if len(u.Min) > 0 {
		doc = append(doc, bson.E{Key: "$min", Value: bson.M(u.Min)})
	}
	return doc
}

type taskDoc struct {
	ID            string     `bson:"_id"`
	Company       string     `bson:"company"`
	Status        string     `bson:"status"`
	Project       string     `bson:"project"`
	Parent        string     `bson:"parent"`
	Type          string     `bson:"type"`
	SystemTags    []string   `bson:"system_tags"`
	Started       *time.Time `bson:"started"`
	LastWorker    string     `bson:"last_worker"`
	LastUpdate    *time.Time `bson:"last_update"`
	EnqueueStatus string     `bson:"enqueue_status"`
	Output        bson.M     `bson:"output"`
	Execution     *struct {
		Queue     string            `bson:"queue"`
		Artifacts map[string]bson.M `bson:"artifacts"`
	} `bson:"execution"`
	Models *struct {
		Input  []modelItem `bson:"input"`
		Output []modelItem `bson:"output"`
	} `bson:"models"`
}

type modelItem struct {
	Model string `bson:"model"`
}

func (d taskDoc) toDomain() domain.Task {
	t := domain.Task{
		ID: d.ID, Company: d.Company, Status: d.Status, Project: d.Project, Parent: d.Parent,
		Type: d.Type, SystemTags: d.SystemTags, Started: d.Started, LastWorker: d.LastWorker,
		LastUpdate: d.LastUpdate, EnqueueStatus: d.EnqueueStatus, Output: map[string]any(d.Output),
	}
	if d.Execution != nil {
		t.Queue = d.Execution.Queue
		if len(d.Execution.Artifacts) > 0 {
			t.Artifacts = make(map[string]domain.Artifact, len(d.Execution.Artifacts))
			for key, raw := range d.Execution.Artifacts {
				mode, _ := raw["mode"].(string)
				uri, _ := raw["uri"].(string)
				if mode == "" {
					mode = "output"
				}
				t.Artifacts[key] = domain.Artifact{Mode: mode, URI: uri, Raw: raw}
			}
		}
	}
	if d.Models != nil {
		for _, m := range d.Models.Output {
			t.OutputModels = append(t.OutputModels, m.Model)
		}
		for _, m := range d.Models.Input {
			t.InputModels = append(t.InputModels, m.Model)
		}
	}
	return t
}

// TaskRepository implements domain.TaskRepository.
type TaskRepository struct {
	coll *mongo.Collection
	now  clock.NowFunc
}

func (r *TaskRepository) findOne(ctx context.Context, filter bson.M) (*domain.Task, error) {
	var doc taskDoc
	err := r.coll.FindOne(ctx, filter).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find one: decode: %w", err)
	}
	t := doc.toDomain()
	return &t, nil
}

func (r *TaskRepository) GetByID(ctx context.Context, id string) (*domain.Task, error) {
	return r.findOne(ctx, bson.M{"_id": id})
}

func (r *TaskRepository) GetForWriting(ctx context.Context, company, id string) (*domain.Task, error) {
	return r.findOne(ctx, bson.M{"_id": id, "company": companyOrPublic(company)})
}

func (r *TaskRepository) ChangeStatus(ctx context.Context, id, expectedStatus string, update domain.Update) (int64, time.Time, error) {
	at := r.now.Now()
	update.Set = maps.Clone(update.Set)
	if update.Set == nil {
		update.Set = map[string]any{}
	}
	for _, f := range update.Now {
		update.Set[f] = at
	}
	update.Min = maps.Clone(update.Min)
	if update.Min == nil {
		update.Min = map[string]any{}
	}
	for _, f := range update.MinNow {
		update.Min[f] = at
	}
	res, err := r.coll.UpdateOne(ctx, bson.M{"_id": id, "status": expectedStatus}, BuildUpdate(update))
	if err != nil {
		return 0, at, fmt.Errorf("change status: update one: %w", err)
	}
	return res.MatchedCount, at, nil
}

func (r *TaskRepository) Update(ctx context.Context, id string, update domain.Update) (int64, error) {
	res, err := r.coll.UpdateOne(ctx, bson.M{"_id": id}, BuildUpdate(update))
	if err != nil {
		return 0, fmt.Errorf("update: update one: %w", err)
	}
	return res.MatchedCount, nil
}

func (r *TaskRepository) SetStatus(ctx context.Context, id, status string) error {
	_, err := r.coll.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": bson.M{"status": status}})
	if err != nil {
		return fmt.Errorf("set status: update one: %w", err)
	}
	return nil
}

func (r *TaskRepository) Touch(ctx context.Context, company string, ids []string, userID string) (int64, error) {
	at := r.now.Now()
	cur, err := r.coll.Find(ctx, bson.M{"_id": bson.M{"$in": ids}, "company": company})
	if err != nil {
		return 0, fmt.Errorf("touch: find: %w", err)
	}
	var docs []taskDoc
	if err := cur.All(ctx, &docs); err != nil {
		return 0, fmt.Errorf("touch: all: %w", err)
	}
	var count int64
	for _, d := range docs {
		set := bson.M{"last_update": at, "last_change": at, "last_changed_by": userID}
		if d.Status == domain.StatusInProgress && d.Started != nil {
			set["active_duration"] = int64(at.Sub(*d.Started).Seconds())
		}
		res, err := r.coll.UpdateOne(ctx, bson.M{"_id": d.ID, "company": company}, bson.M{"$set": set})
		if err != nil {
			return count, fmt.Errorf("touch: update one: %w", err)
		}
		count += res.MatchedCount
	}
	return count, nil
}

func (r *TaskRepository) ListPipelineSteps(ctx context.Context, company, controllerID string) ([]domain.Task, error) {
	cur, err := r.coll.Find(ctx, bson.M{"company": company, "parent": controllerID})
	if err != nil {
		return nil, fmt.Errorf("list pipeline steps: find: %w", err)
	}
	var docs []taskDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("list pipeline steps: all: %w", err)
	}
	out := make([]domain.Task, len(docs))
	for i, d := range docs {
		out[i] = d.toDomain()
	}
	return out, nil
}

func (r *TaskRepository) ExistsIncludingPublic(ctx context.Context, company, id string) (bool, error) {
	n, err := r.coll.CountDocuments(ctx, bson.M{"_id": id, "company": companyOrPublic(company)})
	if err != nil {
		return n > 0, fmt.Errorf("exists including public: count documents: %w", err)
	}
	return n > 0, nil
}

func (r *TaskRepository) CountPublishedChildren(ctx context.Context, parentID string) (int64, error) {
	n, err := r.coll.CountDocuments(ctx, bson.M{"parent": parentID, "status": domain.StatusPublished})
	if err != nil {
		return 0, fmt.Errorf("count published children: %w", err)
	}
	return n, nil
}

func (r *TaskRepository) TasksUsingInputModels(ctx context.Context, modelIDs []string) ([]string, error) {
	cur, err := r.coll.Find(ctx, bson.M{"models.input.model": bson.M{"$in": modelIDs}})
	if err != nil {
		return nil, fmt.Errorf("tasks using input models: find: %w", err)
	}
	var docs []taskDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("tasks using input models: all: %w", err)
	}
	want := make(map[string]bool, len(modelIDs))
	for _, id := range modelIDs {
		want[id] = true
	}
	seen := map[string]bool{}
	var out []string
	for _, d := range docs {
		if d.Models == nil {
			continue
		}
		for _, m := range d.Models.Input {
			if want[m.Model] && !seen[m.Model] {
				seen[m.Model] = true
				out = append(out, m.Model)
			}
		}
	}
	return out, nil
}

// ProjectRepository implements domain.ProjectRepository.
type ProjectRepository struct {
	coll *mongo.Collection
	now  clock.NowFunc
}

func (r *ProjectRepository) Get(ctx context.Context, company, id string) (*domain.ProjectRef, error) {
	var doc struct {
		ID      string `bson:"_id"`
		Company string `bson:"company"`
	}
	err := r.coll.FindOne(ctx, bson.M{"_id": id, "company": companyOrPublic(company)}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get: decode: %w", err)
	}
	return &domain.ProjectRef{ID: doc.ID, Company: doc.Company}, nil
}

func (r *ProjectRepository) Touch(ctx context.Context, ids []string) error {
	at := r.now.Now()
	_, err := r.coll.UpdateMany(ctx, bson.M{"_id": bson.M{"$in": ids}}, bson.M{"$set": bson.M{"last_update": at}})
	if err != nil {
		return fmt.Errorf("touch: update many: %w", err)
	}
	return nil
}

// ModelRepository implements domain.ModelRepository.
type ModelRepository struct {
	coll *mongo.Collection
	now  clock.NowFunc
}

type modelDoc struct {
	ID    string `bson:"_id"`
	Ready bool   `bson:"ready"`
	URI   string `bson:"uri"`
}

func (r *ModelRepository) find(ctx context.Context, filter bson.M) ([]domain.ModelRef, error) {
	cur, err := r.coll.Find(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("find: %w", err)
	}
	var docs []modelDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("find: all: %w", err)
	}
	out := make([]domain.ModelRef, len(docs))
	for i, d := range docs {
		out[i] = domain.ModelRef{ID: d.ID, Ready: d.Ready, URI: d.URI}
	}
	return out, nil
}

func (r *ModelRepository) ListByTask(ctx context.Context, taskID string) ([]domain.ModelRef, error) {
	return r.find(ctx, bson.M{"task": taskID})
}

func (r *ModelRepository) ListByIDs(ctx context.Context, ids []string) ([]domain.ModelRef, error) {
	return r.find(ctx, bson.M{"_id": bson.M{"$in": ids}})
}

func (r *ModelRepository) ExistingIDs(ctx context.Context, company string, ids []string) ([]string, error) {
	models, err := r.find(ctx, bson.M{"_id": bson.M{"$in": ids}, "company": companyOrPublic(company)})
	if err != nil {
		return nil, err
	}
	out := make([]string, len(models))
	for i, m := range models {
		out[i] = m.ID
	}
	return out, nil
}

func (r *ModelRepository) GetOwned(ctx context.Context, company, id string) (*domain.ModelRef, error) {
	models, err := r.find(ctx, bson.M{"_id": id, "company": company})
	if err != nil || len(models) == 0 {
		return nil, err
	}
	return &models[0], nil
}

func (r *ModelRepository) MarkReady(ctx context.Context, id, userID string) error {
	at := r.now.Now()
	_, err := r.coll.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": bson.M{
		"ready": true, "last_update": at, "last_change": at, "last_changed_by": userID,
	}})
	if err != nil {
		return fmt.Errorf("mark ready: update one: %w", err)
	}
	return nil
}

func (r *ModelRepository) Delete(ctx context.Context, ids []string) (int64, error) {
	res, err := r.coll.DeleteMany(ctx, bson.M{"_id": bson.M{"$in": ids}})
	if err != nil {
		return 0, fmt.Errorf("delete: delete many: %w", err)
	}
	return res.DeletedCount, nil
}

func (r *ModelRepository) UnsetTask(ctx context.Context, ids []string, userID string) error {
	at := r.now.Now()
	_, err := r.coll.UpdateMany(ctx, bson.M{"_id": bson.M{"$in": ids}}, bson.M{
		"$unset": bson.M{"task": 1},
		"$set":   bson.M{"last_change": at, "last_changed_by": userID},
	})
	if err != nil {
		return fmt.Errorf("unset task: update many: %w", err)
	}
	return nil
}
