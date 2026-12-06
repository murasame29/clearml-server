package taskedit

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/clearml/clearml-server/internal/application/taskedit/domain"
	"github.com/clearml/clearml-server/internal/infrastructure/clock"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type tasks struct {
	coll  *mongo.Collection
	trash string
	now   clock.NowFunc
}

func (r *tasks) Find(ctx context.Context, f domain.Filter) ([]domain.Doc, error) {
	return findDocs(ctx, r.coll, f)
}

func (r *tasks) Insert(ctx context.Context, doc domain.Doc) error {
	now := r.now.Now()
	resolved, _ := domain.ResolveNow(doc, now).(map[string]any)
	doc = resolved
	for _, key := range []string{"created", "last_update", "last_change"} {
		if _, ok := doc[key]; !ok {
			doc[key] = now
		}
	}
	_, err := r.coll.InsertOne(ctx, orderedTaskDoc(doc))
	if err != nil {
		return fmt.Errorf("insert: insert one: %w", err)
	}
	return nil
}

func (r *tasks) Update(ctx context.Context, f domain.Filter, u domain.Update) (int64, time.Time, error) {
	return updateMany(ctx, r.coll, r.now, f, u)
}

func (r *tasks) UpdateModelItem(ctx context.Context, id, kind, name string, item domain.Doc) (int64, error) {
	res, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": id, "models." + kind + ".name": name},
		bson.M{"$set": bson.M{"models." + kind + ".$": domain.ResolveNow(item, r.now.Now())}})
	if err != nil {
		return 0, fmt.Errorf("update model item: update one: %w", err)
	}
	return res.MatchedCount, nil
}

func (r *tasks) BulkSet(ctx context.Context, ops []domain.SetOp) (int64, error) {
	models := make([]mongo.WriteModel, 0, len(ops))
	at := r.now.Now()
	for _, op := range ops {
		set := make(map[string]any, len(op.Set)+len(op.Now))
		for k, v := range op.Set {
			set[k] = domain.ResolveNow(v, at)
		}
		for _, k := range op.Now {
			set[k] = at
		}
		models = append(models, mongo.NewUpdateOneModel().
			SetFilter(bson.M{"_id": op.ID, "company": op.Company}).
			SetUpdate(bson.M{"$set": orderedUpdateSet(set)}))
	}
	if len(models) == 0 {
		return 0, nil
	}
	res, err := r.coll.BulkWrite(ctx, models)
	if err != nil {
		return 0, fmt.Errorf("bulk set: bulk write: %w", err)
	}
	return res.ModifiedCount, nil
}

func (r *tasks) Delete(ctx context.Context, ids []string) (int64, error) {
	return deleteByIDs(ctx, r.coll, ids)
}

// MoveToTrash copies the tasks to the trash collection (best effort) and deletes them.
func (r *tasks) MoveToTrash(ctx context.Context, ids []string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"_id": bson.M{"$in": ids}}}},
		{{Key: "$merge", Value: bson.M{
			"into": r.trash, "on": "_id", "whenMatched": "replace", "whenNotMatched": "insert",
		}}},
	}
	// Python move_tasks_to_trash logs and ignores a failed copy, then still deletes.
	cur, err := r.coll.Aggregate(ctx, pipeline)
	if err != nil {
		slog.ErrorContext(ctx, "copying tasks to trash failed", "error", err)
	} else if err := cur.Close(ctx); err != nil {
		slog.ErrorContext(ctx, "closing trash copy cursor failed", "error", err)
	}
	return deleteByIDs(ctx, r.coll, ids)
}

func (r *tasks) DistinctProjects(ctx context.Context, company string, ids []string) ([]string, error) {
	var values []any
	res := r.coll.Distinct(ctx, "project", bson.M{"company": company, "_id": bson.M{"$in": ids}})
	if err := res.Decode(&values); err != nil {
		return nil, fmt.Errorf("distinct projects: decode: %w", err)
	}
	out := make([]string, 0, len(values))
	for _, v := range values {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out, nil
}

type models struct {
	coll *mongo.Collection
	now  clock.NowFunc
}

func (r *models) Find(ctx context.Context, f domain.Filter) ([]domain.Doc, error) {
	return findDocs(ctx, r.coll, f)
}

func (r *models) Update(ctx context.Context, f domain.Filter, u domain.Update) (int64, time.Time, error) {
	return updateMany(ctx, r.coll, r.now, f, u)
}

func (r *models) Delete(ctx context.Context, ids []string) (int64, error) {
	return deleteByIDs(ctx, r.coll, ids)
}
