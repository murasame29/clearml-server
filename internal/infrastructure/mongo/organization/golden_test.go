package organization

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	app "github.com/clearml/clearml-server/internal/application/organization"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// canonicalJSON renders BSON values as extended JSON with sorted keys so the golden files are stable.
func canonicalJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := bson.MarshalExtJSON(bson.M{"v": v}, true, false)
	if err != nil {
		t.Fatalf("marshal extended json: %v", err)
	}
	var generic any
	if err := json.Unmarshal(raw, &generic); err != nil {
		t.Fatal(err)
	}
	out, err := json.MarshalIndent(generic.(map[string]any)["v"], "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(out, '\n')
}

func checkGolden(t *testing.T, name string, got map[string]any) {
	t.Helper()
	cases := map[string]json.RawMessage{}
	for k, v := range got {
		cases[k] = canonicalJSON(t, v)
	}
	raw, err := json.MarshalIndent(cases, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, '\n')
	path := filepath.Join("testdata", name+".golden.json")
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
		t.Fatalf("filters differ from %s; run with -update only for an intended change\ngot:\n%s", path, raw)
	}
}

func mustQuery(t *testing.T, q bson.M, err error) bson.M {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func TestFilterGoldens(t *testing.T) {
	got := map[string]any{}

	q, _, err := tagsQuery("c1", nil, nil)
	got["tags/plain"] = mustQuery(t, q, err)
	q, _, err = tagsQuery("c1", map[string][]any{"tags": {"a", "-b"}, "system_tags": {"x"}}, nil)
	got["tags/filtered"] = mustQuery(t, q, err)

	for _, entity := range []string{"project", "task", "model"} {
		q, err = countQuery(entity, "c1", map[string]any{}, true, false, app.Denied{})
		got["count/"+entity+"/public"] = mustQuery(t, q, err)
		q, err = countQuery(entity, "c1", map[string]any{}, false, true, app.Denied{})
		got["count/"+entity+"/private_hidden"] = mustQuery(t, q, err)
		q, err = countQuery(entity, "c1", map[string]any{"user": []any{"u1"}}, true, true, app.Denied{})
		got["count/"+entity+"/user"] = mustQuery(t, q, err)
		q, err = countQuery(entity, "c1", map[string]any{"tags": []any{"t"}}, true, false, app.Denied{})
		got["count/"+entity+"/tags"] = mustQuery(t, q, err)
	}

	pq, tq, mq := selectedChildrenQueries("c1", []string{"u1", "u2"}, nil, true, app.Denied{})
	got["selected_children/all"] = bson.M{"project": pq, "task": tq, "model": mq}
	pq, tq, mq = selectedChildrenQueries("c1", []string{"u1"}, []string{"p1", "p2"}, false, app.Denied{})
	got["selected_children/with_ids"] = bson.M{"project": pq, "task": tq, "model": mq}

	for _, entity := range []string{"task", "model"} {
		for name, params := range map[string]map[string]any{
			"plain":   {},
			"tags":    {"tags": []any{"a"}},
			"project": {"project": []any{"p1"}},
			"id":      {"id": []any{"i1"}},
		} {
			e, p, err := entityFind(entity, "c1", params, name != "plain")
			if err != nil {
				t.Fatal(err)
			}
			q, err := entityQuery(e, p)
			got["entity/"+entity+"/"+name] = mustQuery(t, q, err)
		}
	}

	got["join/task"] = joinFilter("task", []string{"a", "b"}, FindParams{})
	got["join/project"] = joinFilter("project", []string{"a", "b"}, FindParams{})

	cfg := DefaultWorkloadsConfig()
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2024, 1, 2, 23, 59, 59, 0, time.UTC)
	wp := WorkloadsParams{Company: "c1", BreakdownKeys: []string{"project"}, UsageFields: []string{"duration"},
		Now: time.Date(2024, 1, 3, 0, 0, 0, 0, time.UTC)}
	got["workloads/select"] = cfg.selectTasks(wp, []string{"p1", "p2"}, start, end)
	wp.IncludeDevelopment = true
	got["workloads/select_dev"] = cfg.selectTasks(wp, []string{"p1"}, start, end)
	got["workloads/pipeline"] = cfg.pipeline(wp, []string{"p1", "p2"}, start, end, "+0000")

	checkGolden(t, "organization_filters", got)
}
