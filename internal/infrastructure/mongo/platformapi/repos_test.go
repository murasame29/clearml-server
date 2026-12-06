package platformapi

import (
	"encoding/json"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/clearml/clearml-server/internal/application/platformapi/port"
)

var now = time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)

func asJSON(t *testing.T, doc bson.M) map[string]any {
	t.Helper()
	raw, err := bson.MarshalExtJSON(doc, false, false)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	return out
}

func db(client *mongo.Client, name string) *mongo.Database { return client.Database(name) }

func TestDatabaseName(t *testing.T) {
	tests := []struct {
		uri, fallback, want string
	}{
		{"mongodb://host:27017/backend", "x", "backend"},
		{"mongodb://user:pw@host:27017/auth?authSource=admin", "x", "auth"},
		{"mongodb://host:27017", "backend", "backend"},
		{"mongodb://host:27017/", "backend", "backend"},
		{"://bad", "fallback", "fallback"},
	}
	for _, tt := range tests {
		if got := DatabaseName(tt.uri, tt.fallback); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.uri, got, tt.want)
		}
	}
}

func TestStorageRepositoryGet(t *testing.T) {
	fake, client := newFakeMongo(t)
	updated := now
	fake.on("find", func(cmd bson.M) bson.M {
		return batch("backend.storage_settings", bson.M{
			"_id": "s1", "company": "c1", "last_update": updated,
			"aws":    bson.M{"key": "k", "use_credentials_chain": false, "buckets": bson.A{bson.M{"bucket": "b", "multipart": true}}},
			"google": bson.M{"project": "p"}, "azure": bson.M{"containers": bson.A{bson.M{"account_name": "a"}}},
		})
	})
	repo := NewStorageRepository(db(client, "backend"), nil)
	got, err := repo.Get(t.Context(), "c1")
	if err != nil || got == nil {
		t.Fatalf("got %v, %v", got, err)
	}
	if got.ID != "s1" || got.LastUpdate == nil || !got.LastUpdate.Equal(now) || got.AWS.Key != "k" || *got.AWS.UseCredentialsChain {
		t.Fatalf("settings %+v", got)
	}
	if got.AWS.Buckets[0].Multipart == nil || !*got.AWS.Buckets[0].Multipart || got.Google.Project != "p" || got.Azure.Containers[0].AccountName != "a" {
		t.Fatalf("settings %+v", got)
	}
	filter := asJSON(t, fake.last(t, "find"))["filter"].(map[string]any)
	if filter["company"] != "c1" {
		t.Fatalf("filter %v", filter)
	}
}

func TestStorageRepositoryGetMissing(t *testing.T) {
	_, client := newFakeMongo(t)
	got, err := NewStorageRepository(db(client, "backend"), nil).Get(t.Context(), "c1")
	if err != nil || got != nil {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestStorageRepositorySet(t *testing.T) {
	yes := true
	for name, existing := range map[string]bool{"existing id": true, "new id": false} {
		t.Run(name, func(t *testing.T) {
			fake, client := newFakeMongo(t)
			if existing {
				fake.on("find", func(bson.M) bson.M { return batch("backend.storage_settings", bson.M{"_id": "s1"}) })
			}
			fake.on("update", func(bson.M) bson.M { return bson.M{"ok": 1.0, "n": int32(1), "nModified": int32(1)} })
			repo := NewStorageRepository(db(client, "backend"), func() time.Time { return now })
			n, err := repo.Set(t.Context(), "c1", port.StorageUpdate{
				AWS: &port.AWSSettings{Key: "k", UseCredentialsChain: &yes, Buckets: []port.AWSBucket{{Bucket: "b", Verify: &yes}}},
			})
			if err != nil || n != 1 {
				t.Fatalf("n=%d err=%v", n, err)
			}
			cmd := asJSON(t, fake.last(t, "update"))
			update := cmd["updates"].([]any)[0].(map[string]any)
			set := update["u"].(map[string]any)["$set"].(map[string]any)
			aws := set["aws"].(map[string]any)
			if update["upsert"] != true || set["company"] != "c1" || set["last_update"] == nil || aws["key"] != "k" || aws["use_credentials_chain"] != true {
				t.Fatalf("update %v", update)
			}
			if _, ok := set["google"]; ok {
				t.Fatalf("untouched sections must not be set: %v", set)
			}
			if buckets := aws["buckets"].([]any); buckets[0].(map[string]any)["verify"] != true {
				t.Fatalf("buckets %v", buckets)
			}
			id := update["q"].(map[string]any)["_id"].(string)
			if existing && id != "s1" || !existing && len(id) != 32 {
				t.Fatalf("id %q", id)
			}
		})
	}
}

func TestStorageRepositoryReset(t *testing.T) {
	fake, client := newFakeMongo(t)
	fake.on("update", func(bson.M) bson.M { return bson.M{"ok": 1.0, "n": int32(1), "nModified": int32(1)} })
	repo := NewStorageRepository(db(client, "backend"), func() time.Time { return now })
	if n, err := repo.Reset(t.Context(), "c1", []string{"aws", "azure"}); err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	u := asJSON(t, fake.last(t, "update"))["updates"].([]any)[0].(map[string]any)["u"].(map[string]any)
	unset := u["$unset"].(map[string]any)
	if len(unset) != 2 || unset["aws"] == nil || u["$set"].(map[string]any)["last_update"] == nil {
		t.Fatalf("update %v", u)
	}
	if _, err := repo.Reset(t.Context(), "c1", nil); err != nil {
		t.Fatal(err)
	}
	u = asJSON(t, fake.last(t, "update"))["updates"].([]any)[0].(map[string]any)["u"].(map[string]any)
	if _, ok := u["$unset"]; ok {
		t.Fatalf("empty reset must not unset anything: %v", u)
	}
}

func TestServerRepository(t *testing.T) {
	fake, client := newFakeMongo(t)
	fake.on("find", func(bson.M) bson.M { return batch("backend.settings", bson.M{"_id": "server.uuid", "value": "uuid-1"}) })
	fake.on("aggregate", func(cmd bson.M) bson.M {
		return batch("backend.queue", bson.M{"_id": int32(1), "n": int32(7)})
	})
	repo := NewServerRepository(db(client, "backend"), db(client, "auth"))
	if uuid, err := repo.ServerUUID(t.Context()); err != nil || uuid != "uuid-1" {
		t.Fatalf("uuid %q, %v", uuid, err)
	}
	if n, err := repo.QueueCount(t.Context(), "c1"); err != nil || n != 7 {
		t.Fatalf("queues %d, %v", n, err)
	}
	if n, err := repo.UserCount(t.Context(), "c1"); err != nil || n != 7 {
		t.Fatalf("users %d, %v", n, err)
	}
	agg := fake.last(t, "aggregate")
	if agg["$db"] != "auth" {
		t.Fatalf("users must be counted in the auth database: %v", agg["$db"])
	}
}

func TestServerRepositoryServerUUIDMissing(t *testing.T) {
	_, client := newFakeMongo(t)
	uuid, err := NewServerRepository(db(client, "backend"), db(client, "auth")).ServerUUID(t.Context())
	if err != nil || uuid != "" {
		t.Fatalf("uuid %q, %v", uuid, err)
	}
}

func TestServerRepositoryExperimentStats(t *testing.T) {
	fake, client := newFakeMongo(t)
	fake.on("aggregate", func(bson.M) bson.M {
		return batch("backend.task",
			bson.M{"_id": "w1", "count": int32(4), "avg_run_time_sec": 120.0, "avg_iterations": nil},
			bson.M{"_id": "w2", "count": int32(1), "avg_run_time_sec": 5.0, "avg_iterations": 3.0},
		)
	})
	repo := NewServerRepository(db(client, "backend"), db(client, "auth"))
	stats, order, err := repo.ExperimentStats(t.Context(), "c1", []string{"w1", "w2"})
	if err != nil {
		t.Fatal(err)
	}
	if len(order) != 2 || order[0] != "w1" || stats["w1"].Count != 4 || *stats["w1"].AvgRunTimeSec != 120 || stats["w1"].AvgIterations != nil || *stats["w2"].AvgIterations != 3 {
		t.Fatalf("stats %+v order %v", stats, order)
	}
	pipeline := asJSON(t, fake.last(t, "aggregate"))["pipeline"].([]any)
	match := pipeline[0].(map[string]any)["$match"].(map[string]any)
	if match["company"] != "c1" || match["last_worker"] == nil {
		t.Fatalf("match %v", match)
	}
	if group := pipeline[2].(map[string]any)["$group"].(map[string]any); group["_id"] != "$last_worker" {
		t.Fatalf("group %v", group)
	}

	fake.on("aggregate", func(bson.M) bson.M {
		return batch("backend.task", bson.M{"_id": nil, "count": int32(9), "avg_run_time_sec": 1.0, "avg_iterations": 2.0})
	})
	overall, order, err := repo.ExperimentStats(t.Context(), "c1", nil)
	if err != nil || len(order) != 1 || order[0] != "" || overall[""].Count != 9 {
		t.Fatalf("overall %+v %v %v", overall, order, err)
	}
}

func TestWorkerDirectory(t *testing.T) {
	fake, client := newFakeMongo(t)
	dir := NewWorkerDirectory(db(client, "backend"), db(client, "auth"), nil)

	fake.on("find", func(cmd bson.M) bson.M {
		switch cmd["find"] {
		case "user":
			return batch("auth.user", bson.M{"_id": "u1", "name": "User"})
		case "queue":
			return batch("backend.queue", bson.M{"_id": "q1"}, bson.M{"_id": "q2"})
		case "task":
			return batch("backend.task",
				bson.M{"_id": "t1", "name": "train", "active_duration": int32(12), "last_iteration": int64(7)},
				bson.M{"_id": "t2", "name": "idle"})
		}
		return batch("backend.company", bson.M{"_id": "c1", "name": "Company"})
	})
	user, err := dir.User(t.Context(), "c1", "u1")
	if err != nil || user == nil || user.Name != "User" {
		t.Fatalf("user %v, %v", user, err)
	}
	if cmd := fake.last(t, "find"); cmd["$db"] != "auth" || asJSON(t, cmd)["filter"].(map[string]any)["company"] != "c1" {
		t.Fatalf("user query %v", cmd)
	}
	if company, err := dir.Company(t.Context(), "c1"); err != nil || company == nil || company.Name != "Company" {
		t.Fatalf("company %v, %v", company, err)
	}
	if ids, err := dir.ExistingQueueIDs(t.Context(), "c1", []string{"q1", "q2", "q3"}); err != nil || len(ids) != 2 {
		t.Fatalf("queues %v, %v", ids, err)
	}
	if ids, err := dir.ExistingQueueIDs(t.Context(), "c1", nil); err != nil || ids != nil {
		t.Fatalf("empty ids %v, %v", ids, err)
	}
	tasks, err := dir.Tasks(t.Context(), []string{"t1", "t2"})
	if err != nil || tasks["t1"].ActiveDuration != 12 || tasks["t1"].LastIteration != 7 || tasks["t2"].Name != "idle" {
		t.Fatalf("tasks %+v, %v", tasks, err)
	}
}

func TestWorkerDirectoryMissingDocuments(t *testing.T) {
	_, client := newFakeMongo(t)
	dir := NewWorkerDirectory(db(client, "backend"), db(client, "auth"), nil)
	if user, err := dir.User(t.Context(), "c1", "nope"); err != nil || user != nil {
		t.Fatalf("user %v, %v", user, err)
	}
	if project, err := dir.ProjectName(t.Context(), "nope"); err != nil || project != nil {
		t.Fatalf("project %v, %v", project, err)
	}
	if tasks, err := dir.Tasks(t.Context(), nil); err != nil || len(tasks) != 0 {
		t.Fatalf("tasks %v, %v", tasks, err)
	}
}

func TestWorkerDirectoryTouchTask(t *testing.T) {
	fake, client := newFakeMongo(t)
	dir := NewWorkerDirectory(db(client, "backend"), db(client, "auth"), nil)
	fake.on("findAndModify", func(bson.M) bson.M {
		return bson.M{"ok": 1.0, "value": bson.M{"_id": "t1", "name": "train", "project": "p1", "active_duration": int32(3)}}
	})
	brief, err := dir.TouchTask(t.Context(), "c1", "t1", "w1", "u1", now)
	if err != nil || brief == nil || brief.Project != "p1" || brief.Name != "train" || brief.ActiveDuration != 3 {
		t.Fatalf("brief %+v, %v", brief, err)
	}
	cmd := asJSON(t, fake.last(t, "findAndModify"))
	set := cmd["update"].(map[string]any)["$set"].(map[string]any)
	query := cmd["query"].(map[string]any)
	if query["_id"] != "t1" || query["company"] != "c1" || set["last_worker"] != "w1" || set["last_changed_by"] != "u1" || cmd["new"] != true {
		t.Fatalf("command %v", cmd)
	}
	for _, field := range []string{"last_worker_report", "last_update", "last_change"} {
		if set[field] == nil {
			t.Errorf("%s not updated", field)
		}
	}

	fake.on("findAndModify", func(bson.M) bson.M { return bson.M{"ok": 1.0, "value": nil} })
	if brief, err := dir.TouchTask(t.Context(), "c1", "gone", "w1", "u1", now); err != nil || brief != nil {
		t.Fatalf("missing task: %v, %v", brief, err)
	}
}

func TestWorkerDirectorySetQueueResources(t *testing.T) {
	fake, client := newFakeMongo(t)
	fake.on("update", func(bson.M) bson.M { return bson.M{"ok": 1.0, "n": int32(2), "nModified": int32(2)} })
	dir := NewWorkerDirectory(db(client, "backend"), db(client, "auth"), nil)
	cpu := 2.5
	if err := dir.SetQueueResources(t.Context(), "c1", []string{"q1"}, port.WorkerResources{CPUUsage: &cpu}); err != nil {
		t.Fatal(err)
	}
	update := asJSON(t, fake.last(t, "update"))["updates"].([]any)[0].(map[string]any)
	resources := update["u"].(map[string]any)["$set"].(map[string]any)["resources"].(map[string]any)
	if resources["cpu_usage"] != 2.5 || len(resources) != 1 || update["multi"] != true {
		t.Fatalf("update %v", update)
	}
}

func TestWorkerDirectoryQueues(t *testing.T) {
	fake, client := newFakeMongo(t)
	fake.on("aggregate", func(bson.M) bson.M {
		return batch("backend.queue",
			bson.M{"_id": "q1", "name": "default", "display_name": "Default", "num_entries": int32(2), "next_entry": bson.M{"task": "t9"}},
			bson.M{"_id": "q2", "name": "empty", "num_entries": int32(0)})
	})
	dir := NewWorkerDirectory(db(client, "backend"), db(client, "auth"), nil)
	queues, err := dir.Queues(t.Context(), []string{"q1", "q2"})
	if err != nil {
		t.Fatal(err)
	}
	if q := queues["q1"]; q.Name != "default" || q.DisplayName != "Default" || q.NumTasks != 2 || q.NextTaskID != "t9" {
		t.Fatalf("q1 %+v", q)
	}
	if q := queues["q2"]; q.NextTaskID != "" || q.NumTasks != 0 {
		t.Fatalf("q2 %+v", q)
	}
	if empty, err := dir.Queues(t.Context(), nil); err != nil || len(empty) != 0 {
		t.Fatalf("empty %v, %v", empty, err)
	}
}

func TestPipelineRepository(t *testing.T) {
	fake, client := newFakeMongo(t)
	fake.on("find", func(cmd bson.M) bson.M {
		if cmd["find"] == "project" {
			return batch("backend.project", bson.M{"_id": "p1", "name": "team/My Pipeline"})
		}
		return batch("backend.task", bson.M{"_id": "r1"}, bson.M{"_id": "r2"})
	})
	repo := NewPipelineRepository(db(client, "backend"))
	ids, err := repo.ControllerRunIDs(t.Context(), "p1")
	if err != nil || len(ids) != 2 || ids[1] != "r2" {
		t.Fatalf("ids %v, %v", ids, err)
	}
	if filter := asJSON(t, fake.last(t, "find"))["filter"].(map[string]any); filter["type"] != "controller" || filter["project"] != "p1" {
		t.Fatalf("filter %v", filter)
	}

	fake.on("aggregate", func(bson.M) bson.M { return batch("backend.task", bson.M{"_id": int32(1), "n": int32(2)}) })
	fake.on("update", func(bson.M) bson.M { return bson.M{"ok": 1.0, "n": int32(1), "nModified": int32(1)} })
	if err := repo.RenamePipelineTask(t.Context(), "r9", "p1"); err != nil {
		t.Fatal(err)
	}
	update := asJSON(t, fake.last(t, "update"))["updates"].([]any)[0].(map[string]any)
	if name := update["u"].(map[string]any)["$set"].(map[string]any)["name"]; name != "My Pipeline #2" {
		t.Fatalf("name %v", name)
	}
	pipeline := asJSON(t, fake.last(t, "aggregate"))["pipeline"].([]any)
	match := pipeline[0].(map[string]any)["$match"].(map[string]any)
	if regex := match["name"].(map[string]any)["$regex"]; regex != `My Pipeline( #\d+)?$` {
		t.Fatalf("regex %v", regex)
	}
}

func TestPipelineRepositoryRenameKeepsPlainNameWhenFirst(t *testing.T) {
	fake, client := newFakeMongo(t)
	fake.on("find", func(bson.M) bson.M { return batch("backend.project", bson.M{"_id": "p1", "name": "Plain"}) })
	fake.on("aggregate", func(bson.M) bson.M { return batch("backend.task") })
	fake.on("update", func(bson.M) bson.M { return bson.M{"ok": 1.0, "n": int32(1), "nModified": int32(1)} })
	repo := NewPipelineRepository(db(client, "backend"))
	if err := repo.RenamePipelineTask(t.Context(), "r1", "p1"); err != nil {
		t.Fatal(err)
	}
	update := asJSON(t, fake.last(t, "update"))["updates"].([]any)[0].(map[string]any)
	if name := update["u"].(map[string]any)["$set"].(map[string]any)["name"]; name != "Plain" {
		t.Fatalf("name %v", name)
	}
	if err := repo.RenamePipelineTask(t.Context(), "r1", ""); err != nil {
		t.Fatalf("no project must be a no-op: %v", err)
	}
}
