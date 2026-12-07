package eventingest

import (
	"context"
	"os"
	"reflect"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/clearml/clearml-server/internal/application/eventingest"
	"github.com/clearml/clearml-server/internal/infrastructure/mongo/dialect"
)

// TestDocumentDBUpdateMatchesPipelineUpdate needs a throwaway MongoDB addressed by CLEARML_TEST_MONGO_URI.
func TestDocumentDBUpdateMatchesPipelineUpdate(t *testing.T) {
	uri := os.Getenv("CLEARML_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("CLEARML_TEST_MONGO_URI is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(ctx)
	db := client.Database("eventingest_t" + time.Now().Format("150405"))
	defer db.Drop(ctx)
	defer dialect.UseDocumentDB(false)

	started := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	seed := func(id, status string) bson.D {
		return bson.D{
			{Key: "_id", Value: id}, {Key: "company", Value: "c"}, {Key: "status", Value: status},
			{Key: "started", Value: started}, {Key: "last_iteration", Value: int64(3)}, {Key: "last_update", Value: started},
			{Key: "last_metrics", Value: bson.D{{Key: "m", Value: bson.D{{Key: "v", Value: bson.D{
				{Key: "min_value", Value: 0.5}, {Key: "min_value_iteration", Value: int64(1)},
				{Key: "max_value", Value: 0.9}, {Key: "max_value_iteration", Value: int64(2)},
				{Key: "mean_value", Value: 0.7}, {Key: "count", Value: int64(2)},
			}}}}}},
			{Key: "unique_metrics", Value: bson.A{"old"}},
		}
	}
	update := eventingest.StatisticsUpdate{
		IterMax: new(int64(7)),
		LastScalarEvents: map[string]map[string]map[string]any{
			"m": {"v": {
				"metric": "loss", "variant": "train", "value": 0.2,
				"min_value": 0.2, "min_value_iter": int64(7), "max_value": 0.8, "max_value_iter": int64(6),
				"count": int64(2), "total": 1.0,
			}},
			"m2": {"w": {"metric": "acc", "variant": "val", "value": 0.4, "first_value": 0.4, "first_value_iter": int64(7)}},
		},
	}
	now := started.Add(90 * time.Second)
	repo := NewRepository(db, func() time.Time { return now })

	// "created" has no active_duration, so the pipeline $set leaves it missing and the DocumentDB path must $unset it.
	for _, status := range []string{"in_progress", "created"} {
		pipelineID, documentDBID := "pipeline-"+status, "documentdb-"+status
		if _, err := db.Collection("task").InsertMany(ctx, []any{seed(pipelineID, status), seed(documentDBID, status)}); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{pipelineID, documentDBID} {
			dialect.UseDocumentDB(id == documentDBID)
			update.EntityID = id
			matched, err := repo.UpdateStatistics(ctx, eventingest.KindTask, "c", "u", update)
			if err != nil || !matched {
				t.Fatalf("%s: matched=%v err=%v", id, matched, err)
			}
		}

		var want, got bson.M
		if err := db.Collection("task").FindOne(ctx, bson.D{{Key: "_id", Value: pipelineID}}).Decode(&want); err != nil {
			t.Fatal(err)
		}
		if err := db.Collection("task").FindOne(ctx, bson.D{{Key: "_id", Value: documentDBID}}).Decode(&got); err != nil {
			t.Fatal(err)
		}
		delete(want, "_id")
		delete(got, "_id")
		// Field order inside subdocuments may differ between the two paths; ClearML reads them as maps.
		if !reflect.DeepEqual(unordered(want), unordered(got)) {
			t.Fatalf("%s: documents differ\npipeline:   %v\ndocumentdb: %v", status, want, got)
		}
	}
}

func TestDocumentDBUpdateRetriesOnConcurrentWrite(t *testing.T) {
	uri := os.Getenv("CLEARML_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("CLEARML_TEST_MONGO_URI is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(ctx)
	db := client.Database("eventingest_cas" + time.Now().Format("150405"))
	defer db.Drop(ctx)
	coll := db.Collection("task")
	if _, err := coll.InsertOne(ctx, bson.D{{Key: "_id", Value: "t"}, {Key: "n", Value: int64(1)}}); err != nil {
		t.Fatal(err)
	}
	// The first evaluation reads last_update missing; the concurrent write sets it, so the guarded write misses once.
	set := bson.D{{Key: "last_update", Value: time.Now().UTC().Truncate(time.Millisecond)}, {Key: "n", Value: bson.D{{Key: "$add", Value: bson.A{"$n", 1}}}}}
	concurrent := false
	hook := func() {
		if !concurrent {
			concurrent = true
			if _, err := coll.UpdateOne(ctx, bson.D{{Key: "_id", Value: "t"}}, bson.D{{Key: "$set", Value: bson.D{{Key: "last_update", Value: time.Unix(1, 0)}, {Key: "n", Value: int64(10)}}}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	beforeWrite = hook
	defer func() { beforeWrite = func() {} }()

	matched, err := updateSetEvaluated(ctx, coll, bson.D{{Key: "_id", Value: "t"}}, set)

	if err != nil || matched != 1 {
		t.Fatalf("matched=%d err=%v", matched, err)
	}
	var doc struct{ N int64 }
	if err := coll.FindOne(ctx, bson.D{{Key: "_id", Value: "t"}}).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if doc.N != 11 {
		t.Fatalf("n = %d, want 11 (the update must apply on top of the concurrent write)", doc.N)
	}
}

func unordered(v any) any {
	switch t := v.(type) {
	case bson.M:
		m := map[string]any{}
		for k, x := range t {
			m[k] = unordered(x)
		}
		return m
	case bson.D:
		m := map[string]any{}
		for _, e := range t {
			m[e.Key] = unordered(e.Value)
		}
		return m
	case bson.A:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = unordered(x)
		}
		return out
	}
	return v
}
