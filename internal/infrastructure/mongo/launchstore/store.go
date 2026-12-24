// Package launchstore keeps the LocalQueue catalog and the launch requests in Mongo.
// The apiserver writes requests, the launcher claims them, and both read the catalog.
package launchstore

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/clearml/clearml-server/internal/application/launcher/domain"
	"github.com/clearml/clearml-server/internal/infrastructure/clock"
)

// Collection names. They are new, so the legacy queue collection is neither read nor written.
const (
	QueueCollection   = "kueue_queue"
	RequestCollection = "launch_request"
)

// ErrUnknownQueue reports a queue ID missing from the catalog.
var ErrUnknownQueue = errors.New("unknown queue")

// Store implements the catalog and request ports on one Mongo database.
type Store struct {
	queues   *mongo.Collection
	requests *mongo.Collection
	now      clock.NowFunc
}

// New builds a Store on the backend database.
func New(db *mongo.Database, now clock.NowFunc) *Store {
	return &Store{queues: db.Collection(QueueCollection), requests: db.Collection(RequestCollection), now: now}
}

var _ domain.Catalog = (*Store)(nil)
var _ domain.Requests = (*Store)(nil)

type queueDoc struct {
	ID         string    `bson:"_id"`
	Name       string    `bson:"name"`
	Namespace  string    `bson:"namespace"`
	LocalQueue string    `bson:"local_queue"`
	Default    bool      `bson:"default"`
	Updated    time.Time `bson:"updated"`
}

func (d queueDoc) toDomain() domain.Queue {
	return domain.Queue{ID: d.ID, Name: d.Name, Namespace: d.Namespace, LocalQueue: d.LocalQueue, Default: d.Default}
}

func (s *Store) findQueue(ctx context.Context, filter bson.M) (*domain.Queue, error) {
	var doc queueDoc
	err := s.queues.FindOne(ctx, filter).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find queue: %w", err)
	}
	q := doc.toDomain()
	return &q, nil
}

// Get returns the queue or nil.
func (s *Store) Get(ctx context.Context, id string) (*domain.Queue, error) {
	return s.findQueue(ctx, bson.M{"_id": id})
}

// GetByName returns the queue or nil.
func (s *Store) GetByName(ctx context.Context, name string) (*domain.Queue, error) {
	return s.findQueue(ctx, bson.M{"name": name})
}

// List returns all queues ordered by name.
func (s *Store) List(ctx context.Context) ([]domain.Queue, error) {
	cur, err := s.queues.Find(ctx, bson.M{}, options.Find().SetSort(bson.D{{Key: "name", Value: 1}}))
	if err != nil {
		return nil, fmt.Errorf("list queues: find: %w", err)
	}
	var docs []queueDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("list queues: all: %w", err)
	}
	out := make([]domain.Queue, len(docs))
	for i, d := range docs {
		out[i] = d.toDomain()
	}
	return out, nil
}

// Replace upserts the queues and removes the ones that no longer exist.
func (s *Store) Replace(ctx context.Context, queues []domain.Queue) error {
	at := s.now.Now()
	ids := make([]string, 0, len(queues))
	var models []mongo.WriteModel
	for _, q := range queues {
		ids = append(ids, q.ID)
		models = append(models, mongo.NewReplaceOneModel().SetFilter(bson.M{"_id": q.ID}).SetUpsert(true).SetReplacement(queueDoc{
			ID: q.ID, Name: q.Name, Namespace: q.Namespace, LocalQueue: q.LocalQueue, Default: q.Default, Updated: at,
		}))
	}
	if len(models) > 0 {
		if _, err := s.queues.BulkWrite(ctx, models); err != nil {
			return fmt.Errorf("replace queues: upsert: %w", err)
		}
	}
	if _, err := s.queues.DeleteMany(ctx, bson.M{"_id": bson.M{"$nin": ids}}); err != nil {
		return fmt.Errorf("replace queues: prune: %w", err)
	}
	return nil
}

type requestDoc struct {
	TaskID     string    `bson:"_id"`
	Company    string    `bson:"company"`
	QueueID    string    `bson:"queue_id"`
	Namespace  string    `bson:"namespace"`
	LocalQueue string    `bson:"local_queue"`
	Seq        int64     `bson:"seq"`
	Desired    string    `bson:"desired"`
	State      string    `bson:"state"`
	JobName    string    `bson:"job_name"`
	Attempts   int       `bson:"attempts"`
	LaunchedAt time.Time `bson:"launched_at"`
}

func (d requestDoc) toDomain() domain.Request {
	return domain.Request{
		TaskID: d.TaskID, Company: d.Company, QueueID: d.QueueID, Namespace: d.Namespace, LocalQueue: d.LocalQueue,
		Seq: d.Seq, Desired: d.Desired, State: d.State, JobName: d.JobName, Attempts: d.Attempts, LaunchedAt: d.LaunchedAt,
	}
}

var epoch = time.Unix(0, 0).UTC()

// QueueHasWorkers reports whether the queue exists. Kueue admits the work, so no worker has to watch a queue.
func (s *Store) QueueHasWorkers(ctx context.Context, _, queueID string) (bool, error) {
	q, err := s.Get(ctx, queueID)
	return q != nil, err
}

// Request records that the task has to run on the queue. Every call bumps Seq, which is the idempotency key
// of the Job the launcher creates: a retried call before the launcher acts only replaces the pending request.
func (s *Store) Request(ctx context.Context, company, taskID, queueID string) error {
	q, err := s.Get(ctx, queueID)
	if err != nil {
		return err
	}
	if q == nil {
		return fmt.Errorf("request %s: %w: %s", taskID, ErrUnknownQueue, queueID)
	}
	at := s.now.Now()
	_, err = s.requests.UpdateOne(ctx, bson.M{"_id": taskID}, bson.M{
		"$set": bson.M{
			"company": company, "queue_id": q.ID, "namespace": q.Namespace, "local_queue": q.LocalQueue,
			"desired": domain.DesiredRun, "state": domain.StatePending, "attempts": 0,
			"lease_owner": "", "lease_until": epoch, "job_name": "", "launched_at": epoch, "updated": at,
		},
		"$inc":         bson.M{"seq": 1},
		"$setOnInsert": bson.M{"created": at},
	}, options.UpdateOne().SetUpsert(true))
	if err != nil {
		return fmt.Errorf("request %s: %w", taskID, err)
	}
	return nil
}

// Cancel asks the launcher to remove the Job of the company task and reports whether a request was still active.
func (s *Store) Cancel(ctx context.Context, company, taskID string) (bool, error) {
	res, err := s.requests.UpdateOne(ctx,
		bson.M{"_id": taskID, "company": company, "state": bson.M{"$ne": domain.StateDone}},
		bson.M{"$set": bson.M{"desired": domain.DesiredCancel, "updated": s.now.Now()}})
	if err != nil {
		return false, fmt.Errorf("cancel %s: %w", taskID, err)
	}
	return res.MatchedCount > 0, nil
}

// CountActive counts the tasks of a queue that wait for or occupy a Job.
func (s *Store) CountActive(ctx context.Context, queueID string) (int64, error) {
	n, err := s.requests.CountDocuments(ctx, bson.M{
		"queue_id": queueID, "desired": domain.DesiredRun, "state": bson.M{"$in": []string{domain.StatePending, domain.StateLaunched}},
	})
	if err != nil {
		return 0, fmt.Errorf("count active: %w", err)
	}
	return n, nil
}

// Claim leases the oldest request that needs work. The lease keeps other replicas away until it expires.
func (s *Store) Claim(ctx context.Context, owner string, lease time.Duration) (*domain.Request, error) {
	at := s.now.Now()
	filter := bson.M{
		"lease_until": bson.M{"$lt": at},
		"$or": bson.A{
			bson.M{"state": domain.StatePending},
			bson.M{"state": domain.StateLaunched, "desired": domain.DesiredCancel},
		},
	}
	var doc requestDoc
	err := s.requests.FindOneAndUpdate(ctx, filter, bson.M{
		"$set": bson.M{"lease_owner": owner, "lease_until": at.Add(lease)},
		"$inc": bson.M{"attempts": 1},
	}, options.FindOneAndUpdate().SetSort(bson.D{{Key: "updated", Value: 1}}).SetReturnDocument(options.After)).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("claim: %w", err)
	}
	r := doc.toDomain()
	return &r, nil
}

// MarkLaunched records the created Job.
func (s *Store) MarkLaunched(ctx context.Context, r domain.Request, jobName string) error {
	at := s.now.Now()
	_, err := s.requests.UpdateOne(ctx,
		bson.M{"_id": r.TaskID, "seq": r.Seq, "state": domain.StatePending},
		bson.M{"$set": bson.M{"state": domain.StateLaunched, "job_name": jobName, "launched_at": at, "lease_until": epoch, "updated": at}})
	if err != nil {
		return fmt.Errorf("mark launched %s: %w", r.TaskID, err)
	}
	return nil
}

// MarkDone ends the request of the given Seq.
func (s *Store) MarkDone(ctx context.Context, taskID string, seq int64) error {
	_, err := s.requests.UpdateOne(ctx,
		bson.M{"_id": taskID, "seq": seq},
		bson.M{"$set": bson.M{"state": domain.StateDone, "lease_until": epoch, "updated": s.now.Now()}})
	if err != nil {
		return fmt.Errorf("mark done %s: %w", taskID, err)
	}
	return nil
}

// Launched lists the requests whose Job should be running.
func (s *Store) Launched(ctx context.Context) ([]domain.Request, error) {
	cur, err := s.requests.Find(ctx, bson.M{"state": domain.StateLaunched, "desired": domain.DesiredRun})
	if err != nil {
		return nil, fmt.Errorf("launched: find: %w", err)
	}
	var docs []requestDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("launched: all: %w", err)
	}
	out := make([]domain.Request, len(docs))
	for i, d := range docs {
		out[i] = d.toDomain()
	}
	return out, nil
}

// EnsureIndexes creates the index the claim query uses.
func EnsureIndexes(ctx context.Context, db *mongo.Database) error {
	_, err := db.Collection(RequestCollection).Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "state", Value: 1}, {Key: "lease_until", Value: 1}}, Options: options.Index().SetName("state_1_lease_until_1")},
		{Keys: bson.D{{Key: "queue_id", Value: 1}, {Key: "state", Value: 1}}, Options: options.Index().SetName("queue_id_1_state_1")},
	})
	if err != nil {
		return fmt.Errorf("ensure launch_request indexes: %w", err)
	}
	return nil
}
