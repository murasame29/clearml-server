package modelfamily

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	app "github.com/clearml/clearml-server/internal/application/modelfamily"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// goldenJSON renders v as ordered canonical extended JSON.
func goldenJSON(t *testing.T, v any) string {
	t.Helper()
	out, err := bson.MarshalExtJSONIndent(v, true, false, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(out) + "\n"
}

func checkGolden(t *testing.T, name string, v any) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden.json")
	got := goldenJSON(t, v)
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
	cases := map[string]app.ListParams{
		"private":        {Company: "c1"},
		"public":         {Company: "c1", AllowPublic: true},
		"public_no_comp": {AllowPublic: true},
		"ids":            {Company: "c1", AllowPublic: true, IDs: []string{"m1", "m2"}},
		"projects": {Company: "c1", AllowPublic: true, Params: map[string]any{
			"project": []any{"p1", "p2"}, "tags": []any{"a", "-b"}, "ready": true,
		}},
		"filters_project": {Company: "c1", Params: map[string]any{
			"filters": map[string]any{"project": map[string]any{"any": map[string]any{"include": []any{"p1"}}}},
			"name":    "res",
		}},
		"range_and_ids": {Company: "c1", AllowPublic: true, IDs: []string{"m1"}, Params: map[string]any{
			"created": []any{"2024-01-01", nil}, "framework": []any{"PyTorch"},
		}},
	}
	for name, p := range cases {
		t.Run(name, func(t *testing.T) {
			filter, err := buildFilter(p, "")
			if err != nil {
				t.Fatal(err)
			}
			checkGolden(t, "buildfilter_"+name, filter)
		})
	}

	text, err := buildFilter(app.ListParams{Company: "c1", AllowPublic: true}, "hello")
	if err != nil {
		t.Fatal(err)
	}
	checkGolden(t, "buildfilter_text", text)
}

func TestJoinAndFrameworksGoldens(t *testing.T) {
	checkGolden(t, "joinfilter_private", joinFilter(app.ListParams{Company: "c1"}, []string{"a", "b"}))
	checkGolden(t, "joinfilter_public", joinFilter(app.ListParams{Company: "c1", AllowPublic: true}, []string{"a"}))
	checkGolden(t, "frameworks_all", frameworksFilter("c1", nil))
	checkGolden(t, "frameworks_projects", frameworksFilter("c1", []string{"p1", "p2"}))
}
