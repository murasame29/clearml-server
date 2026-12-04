// Package platformapi implements the Mongo repositories of the platform API.
package platformapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/clearml/clearml-server/internal/application/platformapi/port"
)

// DatabaseName returns the database named in a Mongo URI path, or fallback when absent.
func DatabaseName(uri, fallback string) string {
	parsed, err := url.Parse(uri)
	if err != nil {
		return fallback
	}
	if name := strings.Trim(parsed.Path, "/"); name != "" {
		return name
	}
	return fallback
}

func newID() string {
	var data [16]byte
	if _, err := rand.Read(data[:]); err != nil {
		return fmt.Sprintf("%032x", time.Now().UnixNano())
	}
	return hex.EncodeToString(data[:])
}

type storageDoc struct {
	ID         string               `bson:"_id"`
	Company    string               `bson:"company"`
	LastUpdate *time.Time           `bson:"last_update"`
	AWS        *port.AWSSettings    `bson:"aws"`
	Google     *port.GoogleSettings `bson:"google"`
	Azure      *port.AzureSettings  `bson:"azure"`
}

// StorageRepository stores company storage settings in the storage_settings collection.
type StorageRepository struct {
	coll *mongo.Collection
	now  func() time.Time
}

func NewStorageRepository(db *mongo.Database, now func() time.Time) *StorageRepository {
	if now == nil {
		now = time.Now
	}
	return &StorageRepository{coll: db.Collection("storage_settings"), now: now}
}

func (r *StorageRepository) Get(ctx context.Context, companyID string) (*port.StorageSettings, error) {
	var doc storageDoc
	err := r.coll.FindOne(ctx, bson.M{"company": companyID}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find storage settings: %w", err)
	}
	return &port.StorageSettings{
		ID: doc.ID, Company: doc.Company, LastUpdate: doc.LastUpdate,
		AWS: doc.AWS, Google: doc.Google, Azure: doc.Azure,
	}, nil
}

func (r *StorageRepository) Set(ctx context.Context, companyID string, update port.StorageUpdate) (int, error) {
	id := newID()
	var existing storageDoc
	err := r.coll.FindOne(ctx, bson.M{"company": companyID}, options.FindOne().SetProjection(bson.M{"_id": 1})).Decode(&existing)
	switch {
	case err == nil:
		id = existing.ID
	case !errors.Is(err, mongo.ErrNoDocuments):
		return 0, fmt.Errorf("find storage settings id: %w", err)
	}

	set := bson.M{"company": companyID, "last_update": r.now().UTC()}
	if update.AWS != nil {
		set["aws"] = update.AWS
	}
	if update.Google != nil {
		set["google"] = update.Google
	}
	if update.Azure != nil {
		set["azure"] = update.Azure
	}
	res, err := r.coll.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": set}, options.UpdateOne().SetUpsert(true))
	if err != nil {
		return 0, fmt.Errorf("update storage settings: %w", err)
	}
	return int(res.MatchedCount + res.UpsertedCount), nil
}

func (r *StorageRepository) Reset(ctx context.Context, companyID string, keys []string) (int, error) {
	update := bson.M{"$set": bson.M{"last_update": r.now().UTC()}}
	if len(keys) > 0 {
		unset := bson.M{}
		for _, key := range keys {
			unset[key] = 1
		}
		update["$unset"] = unset
	}
	res, err := r.coll.UpdateMany(ctx, bson.M{"company": companyID}, update)
	if err != nil {
		return 0, fmt.Errorf("reset storage settings: %w", err)
	}
	return int(res.MatchedCount), nil
}
