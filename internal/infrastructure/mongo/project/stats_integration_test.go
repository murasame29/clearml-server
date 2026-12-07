package project

import (
	"context"
	"os"
	"reflect"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/clearml/clearml-server/internal/application/project/domain"
)

// pythonStatsPipeline is the $group of ProjectBLL.get_project_stats in the Python server (one $cond per status).
func pythonStatsPipeline(match bson.D, since time.Time) mongo.Pipeline {
	group := bson.D{
		{Key: "_id", Value: "$project"},
		{Key: "total_runtime", Value: bson.D{{Key: "$sum", Value: bson.D{{Key: "$cond", Value: bson.D{
			{Key: "if", Value: bson.D{{Key: "$and", Value: bson.A{"$started", "$completed", bson.D{{Key: "$gt", Value: bson.A{"$completed", "$started"}}}}}}},
			{Key: "then", Value: bson.D{{Key: "$floor", Value: bson.D{{Key: "$divide", Value: bson.A{bson.D{{Key: "$subtract", Value: bson.A{"$completed", "$started"}}}, 1000.0}}}}}},
			{Key: "else", Value: 0},
		}}}}}},
		{Key: "recently_completed", Value: bson.D{{Key: "$sum", Value: bson.D{{Key: "$cond", Value: bson.D{
			{Key: "if", Value: bson.D{{Key: "$and", Value: bson.A{
				"$completed",
				bson.D{{Key: "$gt", Value: bson.A{"$completed", since}}},
				bson.D{{Key: "$not", Value: bson.D{{Key: "$in", Value: bson.A{"$status", bson.A{"queued", "in_progress", "failed"}}}}}},
			}}}},
			{Key: "then", Value: 1},
			{Key: "else", Value: 0},
		}}}}}},
		{Key: "max_task_started", Value: bson.D{{Key: "$max", Value: "$started"}}},
	}
	for _, status := range taskStatuses {
		cond := bson.D{{Key: "$eq", Value: bson.A{"$status", status}}}
		if status == "unknown" {
			cond = bson.D{{Key: "$eq", Value: bson.A{bson.D{{Key: "$ifNull", Value: bson.A{"$status", status}}}, status}}}
		}
		group = append(group, bson.E{Key: status, Value: bson.D{{Key: "$sum", Value: bson.D{{Key: "$cond", Value: bson.D{
			{Key: "if", Value: cond}, {Key: "then", Value: 1}, {Key: "else", Value: 0},
		}}}}}})
	}
	return mongo.Pipeline{{{Key: "$match", Value: match}}, {{Key: "$group", Value: group}}}
}

// TestTaskStatsByProjectMatchesPythonPipeline needs a throwaway MongoDB addressed by CLEARML_TEST_MONGO_URI.
func TestTaskStatsByProjectMatchesPythonPipeline(t *testing.T) {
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
	db := client.Database("backend_stats_t" + time.Now().Format("150405"))
	defer db.Drop(ctx)

	now := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	since := now.Add(-24 * time.Hour)
	at := func(h float64) time.Time { return now.Add(time.Duration(h * float64(time.Hour))) }
	statuses := []any{"created", "queued", "in_progress", "stopped", "published", "closed", "failed", "completed", "unknown", nil, "odd", 7}
	var docs []any
	for i := range 240 {
		d := bson.D{{Key: "_id", Value: i}, {Key: "company", Value: "c"}, {Key: "project", Value: []string{"p1", "p2", "p3"}[i%3]}}
		if s := statuses[i%len(statuses)]; s != nil || i%2 == 0 {
			d = append(d, bson.E{Key: "status", Value: s})
		}
		switch i % 5 {
		case 0:
			d = append(d, bson.E{Key: "started", Value: at(-30)}, bson.E{Key: "completed", Value: at(-30).Add(time.Duration(i)*time.Second + 999*time.Millisecond)})
		case 1:
			d = append(d, bson.E{Key: "started", Value: at(-2)}, bson.E{Key: "completed", Value: at(-1.5)})
		case 2:
			d = append(d, bson.E{Key: "started", Value: at(-1)})
		case 3:
			d = append(d, bson.E{Key: "completed", Value: at(-1)})
		case 4:
			d = append(d, bson.E{Key: "started", Value: at(-3)}, bson.E{Key: "completed", Value: at(-4)})
		}
		if i%7 == 0 {
			d = append(d, bson.E{Key: "system_tags", Value: bson.A{"archived"}})
		}
		docs = append(docs, d)
	}
	if _, err := db.Collection("task").InsertMany(ctx, docs); err != nil {
		t.Fatal(err)
	}
	match := map[string]any{"company": "c", "project": map[string]any{"$in": []any{"p1", "p2", "p3"}}, "system_tags": map[string]any{"$nin": []any{"archived"}}}

	repo := New(db, nil)
	got, err := repo.TaskStatsByProject(ctx, match, since)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := repo.aggregate(ctx, domain.KindTask, pythonStatsPipeline(rawMatch(match), since))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]domain.StatusStats{}
	for _, row := range rows {
		st := domain.StatusStats{StatusCount: map[string]int64{}, TotalRuntime: num(row["total_runtime"]), RecentlyDone: num(row["recently_completed"])}
		for _, status := range taskStatuses {
			st.StatusCount[status] = num(row[status])
		}
		if tm, ok := asTime(row["max_task_started"]); ok {
			st.MaxTaskStarted, st.HasMaxTaskStarted = tm, true
		}
		want[idString(row["_id"])] = st
	}
	if len(want) != 3 || want["p1"].RecentlyDone == 0 || want["p1"].TotalRuntime == 0 || want["p1"].StatusCount["unknown"] == 0 {
		t.Fatalf("fixture does not exercise every field: %+v", want)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("stats differ:\n got  %+v\n want %+v", got, want)
	}
}
