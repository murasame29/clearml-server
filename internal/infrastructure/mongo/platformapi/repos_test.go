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
	repo := NewServerRepository(db(client, "backend"), db(client, "auth"), nil)
	if uuid, err := repo.ServerUUID(t.Context()); err != nil || uuid != "uuid-1" {
		t.Fatalf("uuid %q, %v", uuid, err)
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
	uuid, err := NewServerRepository(db(client, "backend"), db(client, "auth"), nil).ServerUUID(t.Context())
	if err != nil || uuid != "" {
		t.Fatalf("uuid %q, %v", uuid, err)
	}
}

func TestServerRepositoryExperimentStats(t *testing.T) {
	fake, client := newFakeMongo(t)
	fake.on("aggregate", func(bson.M) bson.M {
		return batch("backend.task", bson.M{"_id": nil, "count": int32(9), "avg_run_time_sec": 1.0, "avg_iterations": nil})
	})
	repo := NewServerRepository(db(client, "backend"), db(client, "auth"), nil)
	stats, found, err := repo.ExperimentStats(t.Context(), "c1")
	if err != nil || !found || stats.Count != 9 || *stats.AvgRunTimeSec != 1 || stats.AvgIterations != nil {
		t.Fatalf("stats %+v %v %v", stats, found, err)
	}
	pipeline := asJSON(t, fake.last(t, "aggregate"))["pipeline"].([]any)
	if match := pipeline[0].(map[string]any)["$match"].(map[string]any); match["company"] != "c1" {
		t.Fatalf("match %v", match)
	}

	fake.on("aggregate", func(bson.M) bson.M { return batch("backend.task") })
	if _, found, err := repo.ExperimentStats(t.Context(), "c1"); err != nil || found {
		t.Fatalf("empty stats found=%v err=%v", found, err)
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
