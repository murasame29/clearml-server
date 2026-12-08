// Package taskedit implements the task editing storage ports on MongoDB and Elasticsearch.
package taskedit

import (
	"context"
	"fmt"
	"maps"
	"time"

	"github.com/clearml/clearml-server/internal/application/taskedit/domain"
	"github.com/clearml/clearml-server/internal/infrastructure/clock"
	"github.com/clearml/clearml-server/internal/infrastructure/mongo/launchstore"
	elasticsearch "github.com/elastic/go-elasticsearch/v8"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// Repositories groups the adapters used by the task editing service.
type Repositories struct {
	Tasks    domain.TaskRepository
	Models   domain.ModelRepository
	Projects domain.ProjectRepository
	Launches domain.LaunchRequests
	Tags     domain.TagsCache
	Events   domain.EventStore
}

// TagsCache is the process-local tags cache that task edits invalidate.
type TagsCache interface {
	DeleteByPattern(ctx context.Context, pattern string) error
}

// URLs are the collaborators that collect and schedule the external urls of deleted events.
type URLs struct {
	Collector URLCollector
	Scheduler URLScheduler
}

// New builds the adapters; it returns nil when no backend database is available.
func New(db *mongo.Database, tags TagsCache, es *elasticsearch.Client, urls URLs, now clock.NowFunc) *Repositories {
	if db == nil {
		return nil
	}
	repos := &Repositories{
		Tasks:    &tasks{coll: db.Collection("task"), trash: "task__trash", now: now},
		Models:   &models{coll: db.Collection("model"), now: now},
		Projects: &projects{coll: db.Collection("project"), now: now},
		Launches: launchstore.New(db, now),
		Tags:     noopTags{},
	}
	if tags != nil {
		repos.Tags = &tagsCache{cache: tags}
	}
	if es != nil {
		repos.Events = &events{es: es, collector: urls.Collector, scheduler: urls.Scheduler}
	}
	return repos
}

func normalizeBSON(v any) any {
	switch t := v.(type) {
	case bson.D:
		out := make(map[string]any, len(t))
		for _, e := range t {
			out[e.Key] = normalizeBSON(e.Value)
		}
		return out
	case bson.M:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = normalizeBSON(val)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = normalizeBSON(val)
		}
		return out
	case bson.A:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = normalizeBSON(val)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = normalizeBSON(val)
		}
		return out
	case bson.DateTime:
		return t.Time().UTC()
	case time.Time:
		return t.UTC()
	case int32:
		return int64(t)
	}
	return v
}

func decodeDocs(ctx context.Context, cur *mongo.Cursor) ([]domain.Doc, error) {
	defer cur.Close(ctx)
	var raw []bson.M
	if err := cur.All(ctx, &raw); err != nil {
		return nil, fmt.Errorf("decode docs: all: %w", err)
	}
	docs := make([]domain.Doc, len(raw))
	for i, r := range raw {
		docs[i], _ = normalizeBSON(r).(map[string]any)
	}
	return docs, nil
}

func buildFilter(f domain.Filter) (bson.M, error) {
	m := bson.M{}
	if f.IDs != nil {
		m["_id"] = bson.M{"$in": f.IDs}
	}
	if f.Companies != nil {
		m["company"] = bson.M{"$in": f.Companies}
	}
	maps.Copy(m, f.Equals)
	for k, v := range f.In {
		m[k] = bson.M{"$in": v}
	}
	return m, nil
}

func buildUpdate(u domain.Update) (bson.D, error) {
	var out bson.D
	if len(u.Set) > 0 {
		out = append(out, bson.E{Key: "$set", Value: orderedUpdateSet(u.Set)})
	}
	if len(u.Unset) > 0 {
		unset := bson.M{}
		for _, path := range u.Unset {
			unset[path] = ""
		}
		out = append(out, bson.E{Key: "$unset", Value: unset})
	}
	if len(u.AddToSet) > 0 {
		add := bson.M{}
		for path, vals := range u.AddToSet {
			add[path] = bson.M{"$each": vals}
		}
		out = append(out, bson.E{Key: "$addToSet", Value: add})
	}
	if len(u.PullAll) > 0 {
		out = append(out, bson.E{Key: "$pullAll", Value: u.PullAll})
	}
	if len(u.PullIn) > 0 || len(u.PullWhere) > 0 {
		pull := bson.M{}
		for path, vals := range u.PullIn {
			pull[path] = bson.M{"$in": vals}
		}
		for path, cond := range u.PullWhere {
			match := bson.M{}
			for field, vals := range cond {
				match[field] = bson.M{"$in": vals}
			}
			pull[path] = match
		}
		out = append(out, bson.E{Key: "$pull", Value: pull})
	}
	if len(u.Push) > 0 {
		out = append(out, bson.E{Key: "$push", Value: u.Push})
	}
	if len(u.Max) > 0 {
		out = append(out, bson.E{Key: "$max", Value: u.Max})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("empty update")
	}
	return out, nil
}

func updateMany(ctx context.Context, coll *mongo.Collection, now clock.NowFunc, f domain.Filter, u domain.Update) (int64, time.Time, error) {
	at := now.Now()
	filter, err := buildFilter(f)
	if err != nil {
		return 0, at, err
	}
	if len(filter) == 0 {
		return 0, at, fmt.Errorf("refusing to update without a filter")
	}
	update, err := buildUpdate(stampUpdate(u, at))
	if err != nil {
		return 0, at, err
	}
	res, err := coll.UpdateMany(ctx, filter, update)
	if err != nil {
		return 0, at, fmt.Errorf("update many: %w", err)
	}
	return res.MatchedCount, at, nil
}

// stampUpdate fills the Now, ElapsedSince and NowStamp parts of the update with the time at.
func stampUpdate(u domain.Update, at time.Time) domain.Update {
	set := make(map[string]any, len(u.Set)+len(u.Now)+len(u.ElapsedSince))
	for k, v := range u.Set {
		set[k] = domain.ResolveNow(v, at)
	}
	for _, k := range u.Now {
		set[k] = at
	}
	for k, start := range u.ElapsedSince {
		set[k] = int64(at.Sub(start).Seconds())
	}
	u.Set = set
	if len(u.Push) > 0 {
		push := make(map[string]any, len(u.Push))
		for k, v := range u.Push {
			push[k] = domain.ResolveNow(v, at)
		}
		u.Push = push
	}
	return u
}

func findDocs(ctx context.Context, coll *mongo.Collection, f domain.Filter) ([]domain.Doc, error) {
	filter, err := buildFilter(f)
	if err != nil {
		return nil, err
	}
	cur, err := coll.Find(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("find docs: find: %w", err)
	}
	return decodeDocs(ctx, cur)
}

func deleteByIDs(ctx context.Context, coll *mongo.Collection, ids []string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	res, err := coll.DeleteMany(ctx, bson.M{"_id": bson.M{"$in": ids}})
	if err != nil {
		return 0, fmt.Errorf("delete by ids: delete many: %w", err)
	}
	return res.DeletedCount, nil
}
