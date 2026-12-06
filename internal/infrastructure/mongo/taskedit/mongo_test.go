package taskedit

import (
	"reflect"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/taskedit/domain"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestNewWithoutMongoReturnsNil(t *testing.T) {
	if New(nil, nil, nil, nil) != nil {
		t.Fatal("expected nil repositories without a mongo client")
	}
}

func TestBuildFilter(t *testing.T) {
	got, err := buildFilter(domain.Filter{
		IDs:       []string{"a", "b"},
		Companies: []string{"c", ""},
		Equals:    map[string]any{"parent": "p"},
		In:        map[string][]any{"models.input.model": {"m"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := bson.M{
		"_id":                bson.M{"$in": []string{"a", "b"}},
		"company":            bson.M{"$in": []string{"c", ""}},
		"parent":             "p",
		"models.input.model": bson.M{"$in": []any{"m"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("filter = %v, want %v", got, want)
	}
	empty, _ := buildFilter(domain.Filter{IDs: []string{}})
	if !reflect.DeepEqual(empty["_id"], bson.M{"$in": []string{}}) {
		t.Fatalf("empty id list must match nothing: %v", empty)
	}
}

func TestBuildUpdate(t *testing.T) {
	got, err := buildUpdate(domain.Update{
		Set:       map[string]any{"a.b": 1},
		Unset:     []string{"c"},
		AddToSet:  map[string][]any{"tags": {"x"}},
		PullIn:    map[string][]any{"system_tags": {"archived"}},
		PullWhere: map[string]map[string][]any{"models.output": {"name": {"n"}}},
		Push:      map[string]any{"models.input": "m"},
		Max:       map[string]any{"last_iteration": 3},
	})
	if err != nil {
		t.Fatal(err)
	}
	ops := map[string]any{}
	for _, e := range got {
		ops[e.Key] = e.Value
	}
	for _, key := range []string{"$set", "$unset", "$addToSet", "$pull", "$push", "$max"} {
		if _, ok := ops[key]; !ok {
			t.Errorf("missing operator %s in %v", key, got)
		}
	}
	pull := ops["$pull"].(bson.M)
	if !reflect.DeepEqual(pull["models.output"], bson.M{"name": bson.M{"$in": []any{"n"}}}) {
		t.Errorf("pull where = %v", pull["models.output"])
	}
	if !reflect.DeepEqual(ops["$addToSet"], bson.M{"tags": bson.M{"$each": []any{"x"}}}) {
		t.Errorf("addToSet = %v", ops["$addToSet"])
	}
	if _, err := buildUpdate(domain.Update{}); err == nil {
		t.Fatal("empty update must fail")
	}
}

func TestValidateProjectName(t *testing.T) {
	cases := []struct {
		in, name, location string
		wantErr            bool
	}{
		{"a/b/c", "a/b/c", "a/b", false},
		{"/a//b/", "a/b", "a", false},
		{" a / b ", "a/b", "a", false},
		{"single", "single", "", false},
		{"///", "", "", true},
	}
	for _, tc := range cases {
		name, location, err := validateProjectName(tc.in, true)
		if (err != nil) != tc.wantErr || name != tc.name || location != tc.location {
			t.Errorf("validateProjectName(%q) = %q, %q, %v", tc.in, name, location, err)
		}
	}
	if name, _, err := validateProjectName("//", false); err != nil || name != "" {
		t.Errorf("lenient empty name: %q %v", name, err)
	}
	if projectDepth("a//b/c") != 3 {
		t.Error("project depth must ignore empty parts")
	}
}

func TestNormalizeBSON(t *testing.T) {
	ts := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	got := normalizeBSON(bson.D{
		{Key: "nested", Value: bson.D{{Key: "n", Value: int32(5)}}},
		{Key: "list", Value: bson.A{bson.M{"x": "y"}}},
		{Key: "when", Value: bson.NewDateTimeFromTime(ts)},
	}).(map[string]any)
	if got["nested"].(map[string]any)["n"] != int64(5) {
		t.Errorf("int32 not widened: %v", got["nested"])
	}
	if got["list"].([]any)[0].(map[string]any)["x"] != "y" {
		t.Errorf("list not normalized: %v", got["list"])
	}
	if !got["when"].(time.Time).Equal(ts) {
		t.Errorf("date = %v", got["when"])
	}
}

func TestTagCacheKeysAndStorageTypes(t *testing.T) {
	if got := escapeGlob("tags_c[1]_Task*"); got != `tags_c\[1\]_Task*` {
		t.Errorf("escapeGlob = %q", got)
	}
	if joinKey([]string{"tags", "comp", "p1", "Task"}) != "tags_comp_p1_Task" {
		t.Error("unexpected cache key")
	}
	cases := map[string]string{
		"s3://b/k": "s3", "gs://b/k": "gs", "azure://b/k": "azure",
		"https://files/x": "fileserver", "http://files/x": "fileserver", "ftp://x": "", "/local": "",
	}
	for url, want := range cases {
		if got := storageType(url); got != want {
			t.Errorf("storageType(%q) = %q, want %q", url, got, want)
		}
	}
	if eventsIndex("MyCo", "*") != "events-*-myco" {
		t.Errorf("index = %s", eventsIndex("MyCo", "*"))
	}
}
