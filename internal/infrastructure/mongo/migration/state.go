package migration

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"slices"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Database is the Mongo database handle passed to migration steps.
type Database = *mongo.Database

const versionsCollection = "versions"

// MongoState keeps the applied versions in the backend "versions" collection.
type MongoState struct {
	Auth    Database
	Backend Database
}

func (s *MongoState) IsEmpty(ctx context.Context) (bool, error) {
	for _, db := range []Database{s.Auth, s.Backend} {
		names, err := db.ListCollectionNames(ctx, bson.D{})
		if err != nil {
			return false, fmt.Errorf("list collections: %w", err)
		}
		for _, n := range []string{"company", "user", versionsCollection} {
			if slices.Contains(names, n) {
				return false, nil
			}
		}
	}
	return true, nil
}

func (s *MongoState) LastVersion(ctx context.Context) (Version, error) {
	cur, err := s.Backend.Collection(versionsCollection).Find(ctx, bson.D{}, options.Find().SetProjection(bson.M{"num": 1}))
	if err != nil {
		return Version{}, fmt.Errorf("read versions: %w", err)
	}
	var docs []struct {
		Num string `bson:"num"`
	}
	if err := cur.All(ctx, &docs); err != nil {
		return Version{}, fmt.Errorf("read versions: %w", err)
	}
	var last Version
	for _, d := range docs {
		v, err := ParseVersion(d.Num)
		if err != nil {
			return Version{}, fmt.Errorf("invalid database version number encountered: %w", err)
		}
		if v.Compare(last) > 0 {
			last = v
		}
	}
	return last, nil
}

func (s *MongoState) Record(ctx context.Context, v Version, at time.Time) error {
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return fmt.Errorf("generate id: %w", err)
	}
	_, err := s.Backend.Collection(versionsCollection).InsertOne(ctx, bson.M{
		"_id": hex.EncodeToString(id), "num": v.String(), "created": at, "desc": "Applied on server startup",
	})
	if err != nil {
		return fmt.Errorf("record version %s: %w", v, err)
	}
	return nil
}
