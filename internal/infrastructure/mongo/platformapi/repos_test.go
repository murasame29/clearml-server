package platformapi

import (
	"encoding/json"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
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
