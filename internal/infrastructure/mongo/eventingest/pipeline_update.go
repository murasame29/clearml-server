package eventingest

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"

	"github.com/clearml/clearml-server/internal/infrastructure/mongo/dialect"
)

// casAttempts bounds the retries when a concurrent writer changes last_update between the read and the write.
const casAttempts = 5

var errCASExhausted = errors.New("documents kept changing during the update")

// beforeWrite lets tests interleave a concurrent write between the read and the guarded write.
var beforeWrite = func() {}

// updateSet applies the aggregation expressions in set as a pipeline update and returns the matched count.
func updateSet(ctx context.Context, coll *mongo.Collection, filter, set bson.D, many bool) (int64, error) {
	if !dialect.DocumentDB() {
		update := mongo.Pipeline{bson.D{{Key: "$set", Value: set}}}
		if many {
			res, err := coll.UpdateMany(ctx, filter, update)
			if err != nil {
				return 0, fmt.Errorf("update many: %w", err)
			}
			return res.MatchedCount, nil
		}
		res, err := coll.UpdateOne(ctx, filter, update)
		if err != nil {
			return 0, fmt.Errorf("update one: %w", err)
		}
		return res.MatchedCount, nil
	}
	return updateSetEvaluated(ctx, coll, filter, set)
}

// updateSetEvaluated is the DocumentDB form: DocumentDB rejects pipeline updates, so the same $set stage
// runs in an aggregate and the results are written back as plain $set/$unset. Every set includes
// last_update, which makes it the compare-and-swap guard against concurrent writers.
//
// ponytail: last_update has millisecond precision, so two writers that stamp the same millisecond both
// pass the guard and the later write wins. A version counter would close this if it shows up in practice.
func updateSetEvaluated(ctx context.Context, coll *mongo.Collection, filter, set bson.D) (int64, error) {
	// A secondary can return a stale last_update, which would make every guarded write miss.
	primary := coll.Clone(options.Collection().SetReadPreference(readpref.Primary()))
	project := bson.D{{Key: "__prev_last_update", Value: 1}}
	for _, e := range set {
		project = append(project, bson.E{Key: e.Key, Value: 1})
	}
	var matched int64
	pending := filter
	for range casAttempts {
		cursor, err := primary.Aggregate(ctx, mongo.Pipeline{
			{{Key: "$match", Value: pending}},
			{{Key: "$addFields", Value: bson.D{{Key: "__prev_last_update", Value: "$last_update"}}}},
			{{Key: "$addFields", Value: set}},
			{{Key: "$project", Value: project}},
		})
		if err != nil {
			return matched, fmt.Errorf("evaluate update: %w", err)
		}
		var docs []bson.Raw
		if err := cursor.All(ctx, &docs); err != nil {
			return matched, fmt.Errorf("evaluate update: %w", err)
		}
		var conflicts bson.A
		for _, doc := range docs {
			id := doc.Lookup("_id")
			guard := bson.D{{Key: "_id", Value: id}, {Key: "last_update", Value: lookupOrNil(doc, "__prev_last_update")}}
			beforeWrite()
			res, err := coll.UpdateOne(ctx, guard, writeBack(doc, set))
			if err != nil {
				return matched, fmt.Errorf("write evaluated update: %w", err)
			}
			if res.MatchedCount == 0 {
				conflicts = append(conflicts, id)
				continue
			}
			matched++
		}
		if len(conflicts) == 0 {
			return matched, nil
		}
		pending = bson.D{{Key: "$and", Value: bson.A{filter, bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: conflicts}}}}}}}
	}
	return matched, errCASExhausted
}

// writeBack sets each path of set to its evaluated value and unsets the paths that evaluated to missing,
// as a pipeline $set does.
func writeBack(doc bson.Raw, set bson.D) bson.D {
	var values, unset bson.D
	for _, e := range set {
		if v, err := doc.LookupErr(strings.Split(e.Key, ".")...); err == nil {
			values = append(values, bson.E{Key: e.Key, Value: v})
		} else {
			unset = append(unset, bson.E{Key: e.Key, Value: ""})
		}
	}
	update := bson.D{{Key: "$set", Value: values}}
	if len(unset) > 0 {
		update = append(update, bson.E{Key: "$unset", Value: unset})
	}
	return update
}

// lookupOrNil returns nil for a missing field, so the guard matches documents whose last_update is missing or null.
func lookupOrNil(doc bson.Raw, key string) any {
	v, err := doc.LookupErr(key)
	if err != nil {
		return nil
	}
	return v
}
