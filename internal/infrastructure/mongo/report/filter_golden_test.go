package report

import (
	"flag"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// ordered turns maps into key-sorted documents so the output is deterministic.
func ordered(v any) any {
	switch t := v.(type) {
	case bson.M:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := bson.D{}
		for _, k := range keys {
			out = append(out, bson.E{Key: k, Value: ordered(t[k])})
		}
		return out
	case bson.D:
		out := bson.D{}
		for _, e := range t {
			out = append(out, bson.E{Key: e.Key, Value: ordered(e.Value)})
		}
		return out
	case bson.A:
		out := bson.A{}
		for _, e := range t {
			out = append(out, ordered(e))
		}
		return out
	}
	return v
}

func checkGolden(t *testing.T, name string, v any) {
	t.Helper()
	out, err := bson.MarshalExtJSONIndent(ordered(v), true, false, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got := string(out) + "\n"
	path := filepath.Join("testdata", name+".golden.json")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != got {
		t.Fatalf("%s differs from the golden file\ngot:\n%s\nwant:\n%s", name, got, want)
	}
}

func TestFilterGoldens(t *testing.T) {
	checkGolden(t, "tags_filter", tagsFilter("c1", nil))
	checkGolden(t, "task_data_extra_hidden", taskDataExtra(map[string]any{}))
	checkGolden(t, "task_data_extra_search_hidden", bson.M{"extra": taskDataExtra(map[string]any{"search_hidden": true})})
	checkGolden(t, "task_data_extra_by_id", bson.M{"extra": taskDataExtra(map[string]any{"id": []any{"t1"}})})
}
