package taskread

import (
	"flag"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// canonical turns maps into key-sorted documents so the extended JSON is deterministic.
func canonical(v any) any {
	switch t := v.(type) {
	case bson.M:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		d := make(bson.D, 0, len(keys))
		for _, k := range keys {
			d = append(d, bson.E{Key: k, Value: canonical(t[k])})
		}
		return d
	case []bson.M:
		out := make(bson.A, len(t))
		for i, e := range t {
			out[i] = canonical(e)
		}
		return out
	case bson.A:
		out := make(bson.A, len(t))
		for i, e := range t {
			out[i] = canonical(e)
		}
		return out
	case []any:
		out := make(bson.A, len(t))
		for i, e := range t {
			out[i] = canonical(e)
		}
		return out
	case bson.D:
		out := make(bson.D, len(t))
		for i, e := range t {
			out[i] = bson.E{Key: e.Key, Value: canonical(e.Value)}
		}
		return out
	}
	return v
}

func assertGolden(t *testing.T, name string, v any) {
	t.Helper()
	got, err := bson.MarshalExtJSONIndent(bson.D{{Key: "v", Value: canonical(v)}}, true, false, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	path := filepath.Join("testdata", name+".golden.json")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != string(got) {
		t.Fatalf("%s differs from the golden file:\n%s", name, got)
	}
}

func TestFilterGoldens(t *testing.T) {
	listFilter := func(t *testing.T, params map[string]any, company string, allowPublic, hidden bool) bson.M {
		t.Helper()
		f, err := buildTaskFilter(params)
		if err != nil {
			t.Fatal(err)
		}
		return listScopeFilter(f, company, nil, allowPublic, hidden)
	}
	t.Run("list_plain", func(t *testing.T) {
		assertGolden(t, "list_plain", listFilter(t, map[string]any{}, "c1", true, false))
	})
	t.Run("list_filtered", func(t *testing.T) {
		params := map[string]any{
			"project": []any{"p1", "p2"},
			"status":  []any{"created"},
			"name":    "abc",
			"tags":    []any{"a", "-b"},
		}
		assertGolden(t, "list_filtered", listFilter(t, params, "c1", false, true))
	})
	t.Run("list_no_company_public", func(t *testing.T) {
		assertGolden(t, "list_no_company_public", listFilter(t, map[string]any{"type": "training"}, "", true, true))
	})
	t.Run("find_by_ids", func(t *testing.T) {
		assertGolden(t, "find_by_ids", findByIDsFilter([]any{"t1", "t2"}, "c1", true, nil))
	})
	t.Run("task_types", func(t *testing.T) {
		assertGolden(t, "task_types", taskTypesFilter("c1", nil, false, nil))
	})
	t.Run("task_types_projects", func(t *testing.T) {
		assertGolden(t, "task_types_projects", taskTypesFilter("c1", nil, true, []string{"p1", "p2"}))
	})
	t.Run("configuration_names", func(t *testing.T) {
		assertGolden(t, "configuration_names", configurationNamesPipeline("c1", nil, []string{"t1"}, false))
	})
	t.Run("configuration_names_skip_empty", func(t *testing.T) {
		assertGolden(t, "configuration_names_skip_empty", configurationNamesPipeline("c1", nil, []string{"t1"}, true))
	})
	t.Run("fetch_task", func(t *testing.T) {
		assertGolden(t, "fetch_task", fetchByIDsFilter(taskClass, "c1", nil, true, []string{"t1"}))
	})
	t.Run("fetch_model", func(t *testing.T) {
		assertGolden(t, "fetch_model", fetchByIDsFilter(modelClass, "c1", nil, true, []string{"m1"}))
	})
	t.Run("fetch_project", func(t *testing.T) {
		assertGolden(t, "fetch_project", fetchByIDsFilter(projectClass, "c1", nil, false, []string{"p1"}))
	})
}
