package project

import (
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/project/domain"
	"go.mongodb.org/mongo-driver/v2/bson"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// checkGolden compares the extended JSON of v with testdata/<name>.golden.json.
func checkGolden(t *testing.T, name string, v any) {
	t.Helper()
	b, err := bson.MarshalExtJSONIndent(bson.D{{Key: "value", Value: v}}, false, false, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, '\n')
	path := filepath.Join("testdata", name+".golden.json")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != string(b) {
		t.Fatalf("%s differs from the golden file %s\ngot:\n%s", name, path, b)
	}
}

func goldenScopes() map[string]domain.Scope {
	return map[string]domain.Scope{
		"public_no_project_filter": {Company: "c", AllowPublic: true, NoProjectFilter: true},
		"projects":                 {Company: "c", AllowPublic: true, Projects: []string{"p1", "p2"}},
		"null_project":             {Company: "c", NullProject: true},
		"projects_and_null":        {Company: "c", Projects: []string{"p1"}, NullProject: true},
		"company_only":             {Company: "c"},
	}
}

func TestGoldenScopeMatch(t *testing.T) {
	out := bson.D{}
	for _, name := range sortedScopeNames() {
		out = append(out, bson.E{Key: name, Value: ScopeMatch(goldenScopes()[name])})
	}
	checkGolden(t, "scope_match", out)
}

func sortedScopeNames() []string {
	names := []string{}
	for n := range goldenScopes() {
		names = append(names, n)
	}
	sortStrings(names)
	return names
}

func TestGoldenFilters(t *testing.T) {
	company := domain.Field{Name: "company", Op: domain.OpIn, Value: []any{"", "c"}}
	conds := map[string]domain.Cond{
		"company_and_tags": domain.AndOf(company, domain.Field{Name: "tags", Op: domain.OpAll, Value: []string{"a"}}),
		"company_only":     domain.AndOf(company),
		"with_project_in": domain.AndOf(company,
			domain.Field{Name: "project", Op: domain.OpIn, Value: []any{"p1", nil}},
			domain.Field{Name: "system_tags", Op: domain.OpNe, Value: "archived"}),
		"id_in": domain.AndOf(domain.Field{Name: "id", Op: domain.OpIn, Value: []string{"a", "b"}}, company),
		"or_exists": domain.AndOf(company, domain.Or{
			domain.Field{Name: "parent", Op: domain.OpEq, Value: nil},
			domain.Field{Name: "parent", Op: domain.OpExists, Value: false},
		}),
	}
	out := bson.D{}
	for _, name := range []string{"company_and_tags", "company_only", "id_in", "or_exists", "with_project_in"} {
		f, err := ToFilter(conds[name])
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, bson.E{Key: name, Value: f})
	}
	checkGolden(t, "to_filter", out)
}

func TestGoldenPipelines(t *testing.T) {
	match := map[string]any{
		"company": map[string]any{"$in": []any{"", "c"}},
		"project": map[string]any{"$in": []any{"p1", "p2"}},
		"user":    map[string]any{"$in": []any{"u"}},
	}
	childMatch := map[string]any{
		"company": map[string]any{"$in": []any{"", "c"}},
		"parent":  map[string]any{"$in": []any{"p1"}},
	}
	since := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	scope := domain.Scope{Company: "c", AllowPublic: true, Projects: []string{"p1", "p2"}}
	out := bson.D{
		{Key: "task_stats", Value: taskStatsPipeline(match, since)},
		{Key: "count_by_project", Value: countByFieldPipeline(match, "project")},
		{Key: "child_project_stats", Value: childProjectStatsPipeline(childMatch, "parent")},
		{Key: "hyperparam_keys", Value: hyperparamKeysPipeline(scope, 0, 50)},
		{Key: "model_metadata_keys", Value: modelMetadataKeysPipeline(scope, 10, 50)},
		{Key: "metric_variants", Value: metricVariantsPipeline(scope, nil)},
		{Key: "metric_variants_ids", Value: metricVariantsPipeline(scope, []string{"t1"})},
		{Key: "last_update", Value: lastUpdateMatch(scope, "hyperparams.a.b")},
		{Key: "distinct_values", Value: distinctValuesPipeline(scope, "hyperparams.a.b", "", 0, 20)},
		{Key: "distinct_values_pattern", Value: distinctValuesPipeline(domain.Scope{Company: "c", NoProjectFilter: true}, "metadata.k", "x.*", 20, 20)},
	}
	checkGolden(t, "pipelines", out)
}
