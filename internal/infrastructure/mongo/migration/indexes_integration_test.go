package migration

import (
	"context"
	"encoding/json"
	"os"
	"slices"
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
			if idx["name"] != p.Index["name"] {
				continue
			}
			count++
			// EnsureIndexes replaces conflicting indexes, so the Python spec must survive unchanged.
			if got, want := indexSpec(t, idx), indexSpec(t, p.Index); got != want {
				t.Errorf("%s.%s index %v changed:\n got %s\nwant %s", p.DB, p.Collection, p.Index["name"], got, want)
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

// indexSpec renders the options that define an index (keys, uniqueness, collation, text weights).
func indexSpec(t *testing.T, raw any) string {
	t.Helper()
	data, err := bson.MarshalExtJSON(bson.M{"v": raw}, false, false)
	if err != nil {
		data, err = json.Marshal(map[string]any{"v": raw})
		if err != nil {
			t.Fatal(err)
		}
	}
	var doc struct {
		V map[string]any `json:"v"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	spec := map[string]any{"unique": doc.V["unique"] == true, "sparse": doc.V["sparse"] == true, "weights": doc.V["weights"]}
	if key, ok := doc.V["key"].(map[string]any); ok {
		spec["key"] = key
	} else if pairs, ok := doc.V["key"].([]any); ok {
		key := map[string]any{}
		for _, pair := range pairs {
			kv := pair.([]any)
			key[kv[0].(string)] = kv[1]
		}
		spec["key"] = key
	}
	if collation, ok := doc.V["collation"].(map[string]any); ok {
		spec["collation"] = map[string]any{"locale": collation["locale"], "numericOrdering": collation["numericOrdering"]}
	}
	out, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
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

// TestEnsureIndexesUpgradesLegacyGoIndex covers databases initialized by earlier Go builds,
// which created company_1_project_1 without the Python collation.
func TestEnsureIndexesUpgradesLegacyGoIndex(t *testing.T) {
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
	backend, auth := client.Database("backend_l"+suffix), client.Database("auth_l"+suffix)
	defer backend.Drop(ctx)
	defer auth.Drop(ctx)

	legacy := mongo.IndexModel{Keys: bson.D{{Key: "company", Value: 1}, {Key: "project", Value: 1}}, Options: options.Index().SetName("company_1_project_1")}
	if _, err := backend.Collection("task").Indexes().CreateOne(ctx, legacy); err != nil {
		t.Fatal(err)
	}
	if err := EnsureIndexes(ctx, backend, auth); err != nil {
		t.Fatalf("EnsureIndexes on a legacy Go database: %v", err)
	}
	cur, err := backend.Collection("task").Indexes().List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var have []struct {
		Name      string `bson:"name"`
		Collation *struct {
			Locale          string `bson:"locale"`
			NumericOrdering bool   `bson:"numericOrdering"`
		} `bson:"collation"`
	}
	if err := cur.All(ctx, &have); err != nil {
		t.Fatal(err)
	}
	for _, idx := range have {
		if idx.Name != "company_1_project_1" {
			continue
		}
		if idx.Collation == nil || idx.Collation.Locale != "en_US" || !idx.Collation.NumericOrdering {
			t.Fatalf("company_1_project_1 was not upgraded: %+v", idx)
		}
		return
	}
	t.Fatal("company_1_project_1 is missing")
}

// TestEnsureIndexesDedupesURLsToDelete covers databases where earlier Go builds inserted
// duplicate (url, company) rows because the unique index was missing.
func TestEnsureIndexesDedupesURLsToDelete(t *testing.T) {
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
	backend, auth := client.Database("backend_d"+suffix), client.Database("auth_d"+suffix)
	defer backend.Drop(ctx)
	defer auth.Drop(ctx)

	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	rows := []any{
		bson.M{"_id": "old", "company": "c", "url": "s3://b/a", "task": "t1", "created": base},
		bson.M{"_id": "new", "company": "c", "url": "s3://b/a", "task": "t2", "created": base.Add(time.Hour)},
		bson.M{"_id": "other-company", "company": "d", "url": "s3://b/a", "task": "t3", "created": base},
		bson.M{"_id": "single", "company": "c", "url": "s3://b/b", "task": "t4", "created": base},
	}
	if _, err := backend.Collection("url_to_delete").InsertMany(ctx, rows); err != nil {
		t.Fatal(err)
	}
	if err := EnsureIndexes(ctx, backend, auth); err != nil {
		t.Fatalf("EnsureIndexes with duplicate url_to_delete rows: %v", err)
	}
	cur, err := backend.Collection("url_to_delete").Find(ctx, bson.M{}, options.Find().SetSort(bson.D{{Key: "_id", Value: 1}}))
	if err != nil {
		t.Fatal(err)
	}
	var left []struct {
		ID string `bson:"_id"`
	}
	if err := cur.All(ctx, &left); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, row := range left {
		ids = append(ids, row.ID)
	}
	if want := []string{"new", "other-company", "single"}; !slices.Equal(ids, want) {
		t.Fatalf("remaining rows = %v, want %v", ids, want)
	}
}
