package compat

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const (
	urlMarker   = "compat-{{run}}"
	esRefresh   = 2 * time.Second
	filesPrefix = "{{files}}/" + urlMarker
)

// URLRow is the comparable part of a url_to_delete document.
type URLRow struct {
	URL         string `bson:"url"`
	Type        string `bson:"type"`
	StorageType string `bson:"storage_type"`
}

// DeletionCases returns scenarios whose side effects are the url_to_delete rows
// they leave behind; compare the rows with ReadURLRows and DiffURLRows.
// Set the {{files}} variable per target to the fileserver base URL in url_prefixes.
func DeletionCases() []Case {
	debug := func(task, name string) Case {
		return Case{Name: "add debug image " + name, Path: "/events.add", Wait: esRefresh, Body: map[string]any{
			"task": task, "type": "training_debug_image", "metric": "m", "variant": name, "iter": 1,
			"url": filesPrefix + "/" + name, "key": name,
		}}
	}
	plot := func(task, name string) Case {
		return Case{Name: "add plot " + name, Path: "/events.add", Body: map[string]any{
			"task": task, "type": "plot", "metric": "p", "variant": name, "iter": 1,
			"plot_str": "{}", "source_urls": []any{filesPrefix + "/" + name},
		}}
	}
	scenario := func(name, op string, body map[string]any, extra ...Case) Case {
		project := Case{
			Name: name + " project", Path: "/projects.create",
			Body:    map[string]any{"name": "compat-del-" + name + "-{{run}}", "description": ""},
			Capture: map[string]string{"pid": "data.id"},
		}
		task := Case{
			Name: name + " task", Path: "/tasks.create",
			Body:    map[string]any{"name": "compat-del-task-{{run}}", "type": "training", "project": "{{pid}}"},
			Capture: map[string]string{"tid": "data.id"},
		}
		steps := append([]Case{task}, extra...)
		// The reset response shape is not under test here; only the rows it leaves behind.
		steps = append(steps, Case{Name: name + " " + op, Path: "/" + op, Body: body, Wait: esRefresh,
			IgnorePaths: []string{"data.urls", "data.succeeded[0].urls"}})
		project.After = steps
		return project
	}
	force := func(extra map[string]any) map[string]any {
		extra["force"] = true
		return extra
	}
	cases := []Case{
		scenario("task_delete", "tasks.delete", force(map[string]any{"task": "{{tid}}"}),
			debug("{{tid}}", "task_delete/d1.png"), debug("{{tid}}", "task_delete/d2.png"), plot("{{tid}}", "task_delete/pl.json")),
		scenario("task_reset", "tasks.reset", force(map[string]any{"task": "{{tid}}"}),
			debug("{{tid}}", "task_reset/d1.png"), plot("{{tid}}", "task_reset/pl.json")),
		scenario("task_reset_many", "tasks.reset_many", force(map[string]any{"ids": []any{"{{tid}}"}}),
			debug("{{tid}}", "task_reset_many/d1.png"), plot("{{tid}}", "task_reset_many/pl.json")),
		scenario("project_delete", "projects.delete", force(map[string]any{"project": "{{pid}}", "delete_contents": true}),
			debug("{{tid}}", "project_delete/d1.png"), debug("{{tid}}", "project_delete/d2.png")),
		scenario("foreign_host", "tasks.reset", force(map[string]any{"task": "{{tid}}"}),
			Case{Name: "add foreign debug image", Path: "/events.add", Body: map[string]any{
				"task": "{{tid}}", "type": "training_debug_image", "metric": "m", "variant": "f", "iter": 1,
				"url": "http://foreign.invalid/" + urlMarker + "/foreign_host/f.png", "key": "f",
			}}),
		{
			Name: "model_delete", Path: "/models.create",
			Body:    map[string]any{"name": "compat-del-model-{{run}}", "uri": filesPrefix + "/model_delete/model.bin", "ready": false},
			Capture: map[string]string{"mid": "data.id"},
			After: []Case{
				{Name: "add model debug image", Path: "/events.add", Body: map[string]any{
					"task": "{{mid}}", "type": "training_debug_image", "metric": "m", "variant": "m", "iter": 1,
					"url": filesPrefix + "/model_delete/md.png", "key": "m", "model_event": true,
				}},
				{Name: "model delete", Path: "/models.delete", Body: map[string]any{"model": "{{mid}}"}, Wait: esRefresh,
					IgnorePaths: []string{"data.url"}},
			},
		},
		scenario("shared_url", "tasks.delete", force(map[string]any{"task": "{{tid}}"}),
			debug("{{tid}}", "shared_url/s.png"),
			Case{Name: "second task", Path: "/tasks.create", Body: map[string]any{"name": "compat-del-task2-{{run}}", "type": "training", "project": "{{pid}}"},
				Capture: map[string]string{"tid2": "data.id"}},
			debug("{{tid2}}", "shared_url/s.png"),
			Case{Name: "delete second task", Path: "/tasks.delete", Body: map[string]any{"task": "{{tid2}}", "force": true}, Wait: esRefresh}),
	}
	return withDefaultStatus(cases, 200)
}

// ReadURLRows returns the url_to_delete rows of the run, with filesBase replaced by "{files}".
func ReadURLRows(ctx context.Context, mongoURI, run, filesBase string) ([]URLRow, error) {
	client, err := mongo.Connect(options.Client().ApplyURI(mongoURI))
	if err != nil {
		return nil, fmt.Errorf("connect %s: %w", mongoURI, err)
	}
	defer func() { _ = client.Disconnect(context.WithoutCancel(ctx)) }()
	filter := bson.M{"url": bson.M{"$regex": regexp.QuoteMeta("compat-" + run + "/")}}
	cur, err := client.Database("backend").Collection("url_to_delete").Find(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("find url_to_delete: %w", err)
	}
	var rows []URLRow
	if err := cur.All(ctx, &rows); err != nil {
		return nil, fmt.Errorf("decode url_to_delete: %w", err)
	}
	for i := range rows {
		rows[i].URL = strings.Replace(rows[i].URL, filesBase, "{files}", 1)
	}
	return rows, nil
}

// DiffURLRows lists the differences between the reference and candidate rows (count, urls, type, storage_type).
func DiffURLRows(ref, cand []URLRow) []string {
	index := func(rows []URLRow) map[URLRow]int {
		m := map[URLRow]int{}
		for _, r := range rows {
			m[r]++
		}
		return m
	}
	a, b := index(ref), index(cand)
	var out []string
	for row, n := range a {
		if b[row] != n {
			out = append(out, fmt.Sprintf("%+v: reference=%d candidate=%d", row, n, b[row]))
		}
	}
	for row, n := range b {
		if _, ok := a[row]; !ok {
			out = append(out, fmt.Sprintf("%+v: reference=0 candidate=%d", row, n))
		}
	}
	sort.Strings(out)
	if len(ref) != len(cand) {
		out = append([]string{fmt.Sprintf("row count: reference=%d candidate=%d", len(ref), len(cand))}, out...)
	}
	return out
}
