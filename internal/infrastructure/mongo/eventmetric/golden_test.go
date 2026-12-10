package eventmetric

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

var update = flag.Bool("update", false, "rewrite the golden files")

func canonicalJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := bson.MarshalExtJSON(bson.M{"v": v}, true, false)
	if err != nil {
		t.Fatal(err)
	}
	var generic map[string]any
	if err := json.Unmarshal(raw, &generic); err != nil {
		t.Fatal(err)
	}
	out, err := json.MarshalIndent(generic["v"], "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestFilterGoldens(t *testing.T) {
	got := map[string]json.RawMessage{
		"find/company": canonicalJSON(t, entityFilter("c1", []string{"a", "b"}, nil)),
		"find/empty":   canonicalJSON(t, entityFilter("", nil, nil)),
	}
	raw, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, '\n')
	path := filepath.Join("testdata", "entities_filters.golden.json")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden (run with -update to create): %v", err)
	}
	if !bytes.Equal(want, raw) {
		t.Fatalf("filters differ from %s\ngot:\n%s", path, raw)
	}
}

func TestEntityFilterDenied(t *testing.T) {
	got := entityFilter("c1", []string{"a"}, []string{"p-denied"})
	clauses, _ := got["$and"].([]bson.M)
	want := []bson.M{
		{"_id": bson.M{"$in": []string{"a"}}},
		{"company": bson.M{"$in": []string{"c1", ""}}},
		{"project": bson.M{"$nin": []string{"p-denied"}}},
	}
	if !reflect.DeepEqual(clauses, want) {
		t.Fatalf("got %#v", got)
	}
}
