package mongoqueue

import (
	"context"
	"errors"
	"fmt"

	"github.com/clearml/clearml-server/internal/application/queue/domain"
	"github.com/clearml/clearml-server/internal/infrastructure/clock"
	"github.com/clearml/clearml-server/internal/model"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// QueueRepository implements domain.QueueRepository on the backend "queue" collection.
type QueueRepository struct {
	queues *mongo.Collection
	tasks  *mongo.Collection
	now    clock.NowFunc
}

func NewQueueRepository(db *mongo.Database, now clock.NowFunc) *QueueRepository {
	return &QueueRepository{queues: db.Collection(queueCollection), tasks: db.Collection(taskCollection), now: now}
}

func wrapNotFound(err error) error {
	if errors.Is(err, mongo.ErrNoDocuments) {
		return model.ErrNotFound
	}
	return err
}

func (r *QueueRepository) Insert(ctx context.Context, q domain.Queue) error {
	q.Created = r.now.Now()
	q.LastUpdate = q.Created
	_, err := r.queues.InsertOne(ctx, toDoc(q))
	if mongo.IsDuplicateKeyError(err) {
		return model.ErrDuplicate
	}
	if err != nil {
		return fmt.Errorf("insert: insert one: %w", err)
	}
	return nil
}

func (r *QueueRepository) findOne(ctx context.Context, filter bson.D, projection any) (*domain.Queue, error) {
	opts := options.FindOne()
	if projection != nil {
		opts.SetProjection(projection)
	}
	var doc queueDoc
	if err := r.queues.FindOne(ctx, filter, opts).Decode(&doc); err != nil {
		return nil, wrapNotFound(err)
	}
	q := doc.toDomain()
	return &q, nil
}

func (r *QueueRepository) Get(ctx context.Context, company, id string, opts domain.GetOptions) (*domain.Queue, error) {
	var projection any
	switch {
	case opts.IDOnly:
		projection = bson.D{{Key: "_id", Value: 1}}
	case opts.MaxTaskEntries > 0:
		projection = bson.D{{Key: "entries", Value: bson.D{{Key: "$slice", Value: opts.MaxTaskEntries}}}}
	}
	return r.findOne(ctx, bson.D{{Key: "_id", Value: id}, {Key: "company", Value: company}}, projection)
}

func (r *QueueRepository) GetWithTask(ctx context.Context, company, id, taskID string) (*domain.Queue, error) {
	return r.findOne(ctx, bson.D{{Key: "_id", Value: id}, {Key: "company", Value: company}, {Key: "entries.task", Value: taskID}}, nil)
}

func (r *QueueRepository) ListByIDs(ctx context.Context, company string, ids []string) ([]domain.Queue, error) {
	filter := bson.D{{Key: "company", Value: company}}
	if len(ids) > 0 {
		filter = append(filter, bson.E{Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}})
	}
	cur, err := r.queues.Find(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("list by ids: find: %w", err)
	}
	var docs []queueDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("list by ids: all: %w", err)
	}
	out := make([]domain.Queue, len(docs))
	for i, d := range docs {
		out[i] = d.toDomain()
	}
	return out, nil
}

func (r *QueueRepository) FindDefault(ctx context.Context, company string) ([]domain.QueueRef, error) {
	cur, err := r.queues.Find(ctx, bson.D{{Key: "company", Value: company}, {Key: "system_tags", Value: "default"}},
		options.Find().SetProjection(bson.D{{Key: "_id", Value: 1}, {Key: "name", Value: 1}}))
	if err != nil {
		return nil, fmt.Errorf("find default: find: %w", err)
	}
	var docs []queueDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("find default: all: %w", err)
	}
	refs := make([]domain.QueueRef, len(docs))
	for i, d := range docs {
		refs[i] = domain.QueueRef{ID: d.ID, Name: d.Name}
	}
	return refs, nil
}

func (r *QueueRepository) ListIDs(ctx context.Context, company string, ids, hiddenTags []string) ([]string, error) {
	filter := bson.D{{Key: "company", Value: company}}
	if len(ids) > 0 {
		filter = append(filter, bson.E{Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}})
	}
	if len(hiddenTags) > 0 {
		filter = append(filter, bson.E{Key: "system_tags", Value: bson.D{{Key: "$nin", Value: hiddenTags}}})
	}
	cur, err := r.queues.Find(ctx, filter, options.Find().SetProjection(bson.D{{Key: "_id", Value: 1}}))
	if err != nil {
		return nil, fmt.Errorf("list ids: find: %w", err)
	}
	var docs []queueDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("list ids: all: %w", err)
	}
	out := make([]string, len(docs))
	for i, d := range docs {
		out[i] = d.ID
	}
	return out, nil
}

func (r *QueueRepository) countPipeline(match bson.D) mongo.Pipeline {
	return mongo.Pipeline{
		{{Key: "$match", Value: match}},
		{{Key: "$project", Value: bson.D{{Key: "count", Value: bson.D{{Key: "$size", Value: bson.D{{Key: "$ifNull", Value: bson.A{"$entries", bson.A{}}}}}}}}}},
	}
}

func (r *QueueRepository) EntryCounts(ctx context.Context, ids []string) (map[string]int, error) {
	cur, err := r.queues.Aggregate(ctx, r.countPipeline(bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}}}))
	if err != nil {
		return nil, fmt.Errorf("entry counts: aggregate: %w", err)
	}
	var rows []struct {
		ID    string `bson:"_id"`
		Count int    `bson:"count"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, fmt.Errorf("entry counts: all: %w", err)
	}
	out := make(map[string]int, len(rows))
	for _, row := range rows {
		out[row.ID] = row.Count
	}
	return out, nil
}

func (r *QueueRepository) CountEntries(ctx context.Context, company, id string) (int, error) {
	match := bson.D{{Key: "company", Value: bson.D{{Key: "$in", Value: bson.A{"", company}}}}, {Key: "_id", Value: id}}
	cur, err := r.queues.Aggregate(ctx, r.countPipeline(match))
	if err != nil {
		return 0, fmt.Errorf("count entries: aggregate: %w", err)
	}
	var rows []struct {
		Count int `bson:"count"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return 0, fmt.Errorf("count entries: all: %w", err)
	}
	if len(rows) == 0 {
		return 0, model.ErrNotFound
	}
	return rows[0].Count, nil
}

func idFilter(company, id string) bson.D {
	return bson.D{{Key: "_id", Value: id}, {Key: "company", Value: company}}
}

func (r *QueueRepository) Update(ctx context.Context, company, id string, fields map[string]any) (int, error) {
	res, err := r.queues.UpdateOne(ctx, idFilter(company, id), bson.D{{Key: "$set", Value: bson.M(fields)}})
	if mongo.IsDuplicateKeyError(err) {
		return 0, model.ErrDuplicate
	}
	if err != nil {
		return 0, fmt.Errorf("update: update one: %w", err)
	}
	return int(res.MatchedCount), nil
}

func (r *QueueRepository) Delete(ctx context.Context, company, id string) error {
	_, err := r.queues.DeleteOne(ctx, idFilter(company, id))
	if err != nil {
		return fmt.Errorf("delete: delete one: %w", err)
	}
	return nil
}

func (r *QueueRepository) PushEntry(ctx context.Context, company, id, taskID string) (bool, error) {
	added := r.now.Now()
	filter := append(idFilter(company, id), bson.E{Key: "entries.task", Value: bson.D{{Key: "$ne", Value: taskID}}})
	update := bson.D{
		{Key: "$push", Value: bson.D{{Key: "entries", Value: entryDoc{Task: taskID, Added: added}}}},
		{Key: "$set", Value: bson.D{{Key: "last_update", Value: added}}},
	}
	res, err := r.queues.UpdateOne(ctx, filter, update)
	if err != nil {
		return false, fmt.Errorf("push entry: update one: %w", err)
	}
	return res.MatchedCount > 0, nil
}

func (r *QueueRepository) PullTask(ctx context.Context, company, id, taskID string) (bool, error) {
	filter := append(idFilter(company, id), bson.E{Key: "entries.task", Value: taskID})
	update := bson.D{
		{Key: "$pull", Value: bson.D{{Key: "entries", Value: bson.D{{Key: "task", Value: taskID}}}}},
		{Key: "$set", Value: bson.D{{Key: "last_update", Value: r.now.Now()}}},
	}
	res, err := r.queues.UpdateOne(ctx, filter, update)
	if err != nil {
		return false, fmt.Errorf("pull task: update one: %w", err)
	}
	return res.MatchedCount > 0, nil
}

func (r *QueueRepository) PopFirst(ctx context.Context, company, id, taskID string) (*domain.Queue, error) {
	filter := idFilter(company, id)
	if taskID != "" {
		filter = append(filter, bson.E{Key: "entries.0.task", Value: taskID})
	}
	var doc queueDoc
	err := r.queues.FindOneAndUpdate(ctx, filter,
		bson.D{{Key: "$pop", Value: bson.D{{Key: "entries", Value: -1}}}},
		options.FindOneAndUpdate().SetReturnDocument(options.Before)).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("pop first: decode: %w", err)
	}
	q := doc.toDomain()
	return &q, nil
}

func (r *QueueRepository) ClearEntries(ctx context.Context, company, id string) error {
	_, err := r.queues.UpdateOne(ctx, idFilter(company, id), bson.D{{Key: "$set", Value: bson.D{{Key: "entries", Value: bson.A{}}}}})
	if err != nil {
		return fmt.Errorf("clear entries: update one: %w", err)
	}
	return nil
}

func (r *QueueRepository) TouchLastUpdate(ctx context.Context, company, id string) error {
	_, err := r.queues.UpdateOne(ctx, idFilter(company, id), bson.D{{Key: "$set", Value: bson.D{{Key: "last_update", Value: r.now.Now()}}}})
	if err != nil {
		return fmt.Errorf("touch last update: update one: %w", err)
	}
	return nil
}

func metadataValue(item domain.MetadataItem) bson.D {
	return bson.D{{Key: "key", Value: item.Key}, {Key: "type", Value: item.Type}, {Key: "value", Value: item.Value}}
}

func (r *QueueRepository) SetMetadata(ctx context.Context, id string, items map[string]domain.MetadataItem, replace bool) (int, error) {
	set := bson.D{}
	if replace {
		md := bson.D{}
		for k, v := range items {
			md = append(md, bson.E{Key: k, Value: metadataValue(v)})
		}
		set = bson.D{{Key: "metadata", Value: md}}
	} else {
		for k, v := range items {
			set = append(set, bson.E{Key: "metadata." + k, Value: metadataValue(v)})
		}
	}
	if len(set) == 0 {
		return 0, nil
	}
	res, err := r.queues.UpdateOne(ctx, bson.D{{Key: "_id", Value: id}}, bson.D{{Key: "$set", Value: set}})
	if err != nil {
		return 0, fmt.Errorf("set metadata: update one: %w", err)
	}
	return int(res.MatchedCount), nil
}

func (r *QueueRepository) DeleteMetadata(ctx context.Context, id string, escapedKeys []string) (int, error) {
	unset := bson.D{}
	for _, k := range escapedKeys {
		unset = append(unset, bson.E{Key: "metadata." + k, Value: 1})
	}
	if len(unset) == 0 {
		return 0, nil
	}
	res, err := r.queues.UpdateOne(ctx, bson.D{{Key: "_id", Value: id}}, bson.D{{Key: "$unset", Value: unset}})
	if err != nil {
		return 0, fmt.Errorf("delete metadata: update one: %w", err)
	}
	return int(res.MatchedCount), nil
}
