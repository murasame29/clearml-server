package organization

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"sort"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/clearml/clearml-server/internal/infrastructure/mongo/dialect"
)

// TestWorkloadsPipelineResultsMatchAcrossDialects needs a throwaway MongoDB addressed by CLEARML_TEST_MONGO_URI.
func TestWorkloadsPipelineResultsMatchAcrossDialects(t *testing.T) {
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
	defer func() { _ = client.Disconnect(ctx) }()
	db := client.Database(fmt.Sprintf("workloads_t%d", time.Now().UnixNano()))
	defer func() { _ = db.Drop(ctx) }()

	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	if _, err := db.Collection("queue").InsertOne(ctx, bson.M{"_id": "q1", "resources": bson.M{"cpu_usage": 2.0, "gpu_usage": 1.0}}); err != nil {
		t.Fatal(err)
	}
	for i, started := range []time.Duration{50 * time.Hour, 5 * time.Hour} {
		if _, err := db.Collection("task").InsertOne(ctx, bson.M{
			"_id": fmt.Sprintf("t%d", i), "company": "c", "project": "p1", "user": "u1", "type": "training", "status": "in_progress",
			"started": now.Add(-started), "execution": bson.M{"queue": "q1"}, "system_tags": bson.A{},
		}); err != nil {
			t.Fatal(err)
		}
	}
	params := WorkloadsParams{Company: "c", Now: now, BreakdownKeys: []string{"project", "user", "queue"}}
	run := func(documentDB bool) []bson.M {
		dialect.UseDocumentDB(documentDB)
		defer dialect.UseDocumentDB(false)
		cur, err := db.Collection("task").Aggregate(ctx, DefaultWorkloadsConfig().pipeline(params, []string{"p1"}, now.Add(-72*time.Hour), now, "+0000"))
		if err != nil {
			t.Fatalf("documentDB=%v: %v", documentDB, err)
		}
		var out []bson.M
		if err := cur.All(ctx, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	mongoRes, docdbRes := run(false), run(true)
	if len(mongoRes) == 0 || len(mongoRes[0]["projects"].(bson.A)) == 0 {
		t.Fatalf("the test data produced no rows: %v", mongoRes)
	}
	if want, got := normalize(t, mongoRes), normalize(t, docdbRes); !reflect.DeepEqual(want, got) {
		t.Fatalf("DocumentDB pipeline differs:\nmongodb:    %v\ndocumentdb: %v", want, got)
	}
}

// normalize renders every facet row as sorted-key JSON and orders the rows, since $group output order is unspecified.
func normalize(t *testing.T, res []bson.M) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for facet, rows := range res[0] {
		for _, row := range rows.(bson.A) {
			raw, err := bson.MarshalExtJSON(row, true, false)
			if err != nil {
				t.Fatal(err)
			}
			var m map[string]any
			if err := json.Unmarshal(raw, &m); err != nil {
				t.Fatal(err)
			}
			out[facet] = append(out[facet], fmt.Sprint(m))
		}
		sort.Strings(out[facet])
	}
	return out
}
