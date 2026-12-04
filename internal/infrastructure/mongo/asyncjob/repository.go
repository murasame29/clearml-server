// Package asyncjob provides the Mongo-backed storage for the async URL deletion job.
package asyncjob

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/clearml/clearml-server/internal/application/asyncjob"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const collectionName = "url_to_delete"

// Repository implements asyncjob.Repository on the backend database.
type Repository struct {
	coll *mongo.Collection
}

func NewRepository(backend *mongo.Database) *Repository {
	return &Repository{coll: backend.Collection(collectionName)}
}

var numericCollation = &options.Collation{Locale: "en_US", NumericOrdering: true}

type document struct {
	ID              string     `bson:"_id"`
	Company         string     `bson:"company"`
	User            string     `bson:"user"`
	URL             string     `bson:"url"`
	StorageType     string     `bson:"storage_type"`
	Status          string     `bson:"status"`
	RetryCount      int        `bson:"retry_count"`
	LastFailureTime *time.Time `bson:"last_failure_time"`
}

func (d document) toURL() asyncjob.URL {
	return asyncjob.URL{
		ID: d.ID, Company: d.Company, User: d.User, URL: d.URL, StorageType: d.StorageType,
		Status: d.Status, RetryCount: d.RetryCount, LastFailureTime: d.LastFailureTime,
	}
}

// Filter builds the eligibility filter shared with the Python job.
func Filter(q asyncjob.Query) bson.M {
	filter := bson.M{
		"status":      bson.M{"$ne": asyncjob.StatusFailed},
		"retry_count": bson.M{"$lt": q.MaxRetries},
		"$or": bson.A{
			bson.M{"last_failure_time": bson.M{"$exists": false}},
			bson.M{"last_failure_time": bson.M{"$lt": q.Now.Add(-q.RetryTimeout)}},
		},
	}
	if q.StorageType != "" {
		filter["storage_type"] = q.StorageType
		filter["company"] = q.Company
	} else {
		filter["storage_type"] = bson.M{"$in": q.StorageTypes}
	}
	return filter
}

func (r *Repository) Next(ctx context.Context, q asyncjob.Query) (*asyncjob.URL, error) {
	var doc document
	err := r.coll.FindOne(ctx, Filter(q), options.FindOne().SetSort(bson.D{{Key: "retry_count", Value: 1}})).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find next url: %w", err)
	}
	u := doc.toURL()
	return &u, nil
}

func (r *Repository) List(ctx context.Context, q asyncjob.Query, limit int) ([]asyncjob.URL, error) {
	cur, err := r.coll.Find(ctx, Filter(q), options.Find().
		SetSort(bson.D{{Key: "url", Value: 1}}).
		SetLimit(int64(limit)).
		SetCollation(numericCollation))
	if err != nil {
		return nil, fmt.Errorf("find urls: %w", err)
	}
	var docs []document
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("read urls: %w", err)
	}
	res := make([]asyncjob.URL, len(docs))
	for i, d := range docs {
		res[i] = d.toURL()
	}
	return res, nil
}

func (r *Repository) MarkRetryFailed(ctx context.Context, ids []string, reason string, maxRetries int) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := r.coll.UpdateMany(ctx, bson.M{"_id": bson.M{"$in": ids}}, bson.M{
		"$set": bson.M{"last_failure_time": time.Now().UTC(), "last_failure_reason": reason},
		"$inc": bson.M{"retry_count": 1},
	})
	if err != nil {
		return fmt.Errorf("mark retry failed: %w", err)
	}
	_, err = r.coll.UpdateMany(ctx,
		bson.M{"_id": bson.M{"$in": ids}, "retry_count": bson.M{"$gte": maxRetries}},
		bson.M{"$set": bson.M{"status": asyncjob.StatusFailed}})
	if err != nil {
		return fmt.Errorf("mark exhausted failed: %w", err)
	}
	return nil
}

func (r *Repository) MarkFailed(ctx context.Context, ids []string, reason string) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := r.coll.UpdateMany(ctx, bson.M{"_id": bson.M{"$in": ids}}, bson.M{
		"$set": bson.M{"status": asyncjob.StatusFailed, "last_failure_time": time.Now().UTC(), "last_failure_reason": reason},
	})
	if err != nil {
		return fmt.Errorf("mark failed: %w", err)
	}
	return nil
}

func (r *Repository) Delete(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	if _, err := r.coll.DeleteMany(ctx, bson.M{"_id": bson.M{"$in": ids}}); err != nil {
		return fmt.Errorf("delete urls: %w", err)
	}
	return nil
}
