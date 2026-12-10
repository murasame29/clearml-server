// Package sharedstate keeps short-lived state that replicas must share (scroll positions, event iterator
// states, revoked sessions, prepared downloads, the startup lock) in MongoDB.
//
// The collections are prefixed so that they never collide with those of the Python server in the same database.
// Expired documents are removed by a TTL index, but that monitor runs about once a minute, so every read also
// compares the expiry itself.
package sharedstate

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const (
	// Collection holds the TTL key/value documents.
	Collection = "goserver_state"
	// LockCollection holds the distributed lock documents.
	LockCollection = "goserver_lock"
	// ExpiresField is the date field the TTL indexes are built on.
	ExpiresField = "expires_at"

	opTimeout = 10 * time.Second
)

type document struct {
	Key       string    `bson:"_id"`
	Value     string    `bson:"value"`
	ExpiresAt time.Time `bson:"expires_at"`
}

// Store is a key/value store whose entries expire.
type Store struct {
	coll *mongo.Collection
	now  func() time.Time
}

var errNoDatabase = errors.New("shared state needs a MongoDB database")

// New returns a Store over db. now defaults to time.Now. A nil db yields a Store whose calls fail.
func New(db *mongo.Database, now func() time.Time) *Store {
	if now == nil {
		now = time.Now
	}
	s := &Store{now: now}
	if db != nil {
		s.coll = db.Collection(Collection)
	}
	return s
}

// Set stores value under key for ttl, replacing any previous entry.
func (s *Store) Set(ctx context.Context, key, value string, ttl time.Duration) error {
	if s.coll == nil {
		return errNoDatabase
	}
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	doc := document{Key: key, Value: value, ExpiresAt: s.now().Add(ttl)}
	if _, err := s.coll.ReplaceOne(ctx, bson.M{"_id": key}, doc, options.Replace().SetUpsert(true)); err != nil {
		return fmt.Errorf("set state %q: %w", key, err)
	}
	return nil
}

// Get returns the value of key; found is false when it is missing or expired.
func (s *Store) Get(ctx context.Context, key string) (value string, found bool, err error) {
	if s.coll == nil {
		return "", false, errNoDatabase
	}
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	var doc document
	err = s.coll.FindOne(ctx, bson.M{"_id": key, ExpiresField: bson.M{"$gt": s.now()}}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("get state %q: %w", key, err)
	}
	return doc.Value, true, nil
}

// Take atomically returns and removes an unexpired value.
func (s *Store) Take(ctx context.Context, key string) (value string, found bool, err error) {
	if s.coll == nil {
		return "", false, errNoDatabase
	}
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	var doc document
	err = s.coll.FindOneAndDelete(ctx, bson.M{"_id": key, ExpiresField: bson.M{"$gt": s.now()}}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("take state %q: %w", key, err)
	}
	return doc.Value, true, nil
}

// SetIfAbsent stores a value only when no unexpired value exists.
func (s *Store) SetIfAbsent(ctx context.Context, key, value string, ttl time.Duration) (bool, error) {
	if s.coll == nil {
		return false, errNoDatabase
	}
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	now := s.now()
	filter := bson.M{"_id": key, ExpiresField: bson.M{"$lte": now}}
	update := bson.M{"$set": bson.M{"value": value, ExpiresField: now.Add(ttl)}}
	_, err := s.coll.UpdateOne(ctx, filter, update, options.UpdateOne().SetUpsert(true))
	switch {
	case err == nil:
		return true, nil
	case mongo.IsDuplicateKeyError(err):
		return false, nil
	default:
		return false, fmt.Errorf("set state if absent %q: %w", key, err)
	}
}
