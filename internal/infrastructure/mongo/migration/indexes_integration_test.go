package migration

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const mongoURIEnv = "CLEARML_TEST_MONGO_URI"

type pythonIndex struct {
	DB         string         `json:"db"`
	Collection string         `json:"collection"`
	Index      map[string]any `json:"index"`
}

// TestEnsureIndexesOnPythonDatabase needs a throwaway MongoDB addressed by CLEARML_TEST_MONGO_URI.
func TestEnsureIndexesOnPythonDatabase(t *testing.T) {
	uri := os.Getenv(mongoURIEnv)
	if uri == "" {
		t.Skipf("%s is not set", mongoURIEnv)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(ctx)
	suffix := time.Now().Format("150405")
	backend, auth := client.Database("backend_t"+suffix), client.Database("auth_t"+suffix)
	defer backend.Drop(ctx)
	defer auth.Drop(ctx)

	raw, err := os.ReadFile("testdata/python_indexes.json")
	if err != nil {
		t.Fatal(err)
	}
	var python []pythonIndex
	if err := json.Unmarshal(raw, &python); err != nil {
		t.Fatal(err)
	}
	for _, p := range python {
		db := backend
		if p.DB == "auth" {
			db = auth
		}
		spec := bson.M{}
		for k, v := range p.Index {
			spec[k] = v
		}
		key := bson.D{}
		for _, pair := range p.Index["key"].([]any) {
			kv := pair.([]any)
			if n, ok := kv[1].(float64); ok {
				key = append(key, bson.E{Key: kv[0].(string), Value: int32(n)})
			} else {
				key = append(key, bson.E{Key: kv[0].(string), Value: kv[1]})
			}
		}
		spec["key"] = key
		cmd := bson.D{{Key: "createIndexes", Value: p.Collection}, {Key: "indexes", Value: bson.A{spec}}}
		if err := db.RunCommand(ctx, cmd).Err(); err != nil {
			t.Fatalf("create python index %s.%s %v: %v", p.DB, p.Collection, p.Index["name"], err)
		}
	}

	if err := EnsureIndexes(ctx, backend, auth); err != nil {
		t.Fatalf("EnsureIndexes on a Python database: %v", err)
	}
	if err := EnsureIndexes(ctx, backend, auth); err != nil {
		t.Fatalf("second EnsureIndexes: %v", err)
	}
	for _, p := range python {
		db := backend
		if p.DB == "auth" {
			db = auth
		}
		cur, err := db.Collection(p.Collection).Indexes().List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var have []bson.M
		if err := cur.All(ctx, &have); err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, idx := range have {
			if idx["name"] == p.Index["name"] {
				count++
			}
		}
		if count != 1 {
			t.Errorf("%s.%s index %v: found %d", p.DB, p.Collection, p.Index["name"], count)
		}
		if len(have) != countPython(python, p.DB, p.Collection)+1 {
			t.Errorf("%s.%s has %d indexes, Python defines %d (+_id)", p.DB, p.Collection, len(have), countPython(python, p.DB, p.Collection))
		}
	}
}

func countPython(all []pythonIndex, db, collection string) int {
	n := 0
	for _, p := range all {
		if p.DB == db && p.Collection == collection {
			n++
		}
	}
	return n
}
