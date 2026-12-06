package tasklifecycle

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/clearml/clearml-server/internal/application/tasklifecycle/domain"
	"github.com/clearml/clearml-server/internal/infrastructure/clock"
)

// QueueRepository implements domain.QueueRepository.
type QueueRepository struct {
	coll *mongo.Collection
	now  clock.NowFunc
}

type queueDoc struct {
	ID      string `bson:"_id"`
	Name    string `bson:"name"`
	Entries []struct {
		Task  string    `bson:"task"`
		Added time.Time `bson:"added"`
	} `bson:"entries"`
}

func (d queueDoc) toDomain() domain.Queue {
	q := domain.Queue{ID: d.ID, Name: d.Name}
	for _, e := range d.Entries {
		q.Entries = append(q.Entries, domain.QueueEntry{Task: e.Task, Added: e.Added})
	}
	return q
}

func (r *QueueRepository) findOne(ctx context.Context, filter bson.M) (*domain.Queue, error) {
	var doc queueDoc
	err := r.coll.FindOne(ctx, filter).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find one: decode: %w", err)
	}
	q := doc.toDomain()
	return &q, nil
}

func (r *QueueRepository) GetByID(ctx context.Context, company, id string) (*domain.Queue, error) {
	return r.findOne(ctx, bson.M{"_id": id, "company": company})
}

func (r *QueueRepository) GetByName(ctx context.Context, company, name string) (*domain.Queue, error) {
	return r.findOne(ctx, bson.M{"name": name, "company": company})
}

func (r *QueueRepository) GetWithTask(ctx context.Context, company, queueID, taskID string) (*domain.Queue, error) {
	return r.findOne(ctx, bson.M{"_id": queueID, "company": company, "entries.task": taskID})
}

func (r *QueueRepository) FindDefaults(ctx context.Context, company string) ([]domain.Queue, error) {
	cur, err := r.coll.Find(ctx, bson.M{"company": company, "system_tags": "default"})
	if err != nil {
		return nil, fmt.Errorf("find defaults: find: %w", err)
	}
	var docs []queueDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("find defaults: all: %w", err)
	}
	out := make([]domain.Queue, len(docs))
	for i, d := range docs {
		out[i] = d.toDomain()
	}
	return out, nil
}

// NewID returns a UUID4 hex string without dashes, like database.utils.id.
func NewID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("new id: read: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return hex.EncodeToString(b[:]), nil
}

func (r *QueueRepository) Create(ctx context.Context, company, name string) (*domain.Queue, error) {
	at := r.now.Now()
	id, err := NewID()
	if err != nil {
		return nil, err
	}
	doc := bson.D{
		{Key: "_id", Value: id},
		{Key: "name", Value: name},
		{Key: "company", Value: company},
		{Key: "created", Value: at},
		{Key: "tags", Value: bson.A{}},
		{Key: "system_tags", Value: bson.A{}},
		{Key: "entries", Value: bson.A{}},
		{Key: "last_update", Value: at},
	}
	if _, err := r.coll.InsertOne(ctx, doc); err != nil {
		return nil, fmt.Errorf("create: insert one: %w", err)
	}
	return &domain.Queue{ID: id, Name: name}, nil
}

func (r *QueueRepository) PushEntry(ctx context.Context, company, queueID, taskID string) (int64, error) {
	at := r.now.Now()
	res, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": queueID, "company": company, "entries.task": bson.M{"$ne": taskID}},
		bson.M{
			"$push": bson.M{"entries": bson.D{{Key: "task", Value: taskID}, {Key: "added", Value: at}}},
			"$set":  bson.M{"last_update": at},
		})
	if err != nil {
		return 0, fmt.Errorf("push entry: update one: %w", err)
	}
	return res.MatchedCount, nil
}

func (r *QueueRepository) PullEntries(ctx context.Context, company, queueID, taskID string) (int64, error) {
	at := r.now.Now()
	res, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": queueID, "company": company, "entries.task": taskID},
		bson.M{
			"$pull": bson.M{"entries": bson.M{"task": taskID}},
			"$set":  bson.M{"last_update": at},
		})
	if err != nil {
		return 0, fmt.Errorf("pull entries: update one: %w", err)
	}
	return res.MatchedCount, nil
}

func (r *QueueRepository) PullFromAll(ctx context.Context, company, taskID, excludeQueueID string) (int64, error) {
	at := r.now.Now()
	filter := bson.M{"company": company, "entries.task": taskID}
	if excludeQueueID != "" {
		filter["_id"] = bson.M{"$ne": excludeQueueID}
	}
	res, err := r.coll.UpdateMany(ctx, filter, bson.M{
		"$pull": bson.M{"entries": bson.M{"task": taskID}},
		"$set":  bson.M{"last_update": at},
	})
	if err != nil {
		return 0, fmt.Errorf("pull from all: update many: %w", err)
	}
	return res.MatchedCount, nil
}
