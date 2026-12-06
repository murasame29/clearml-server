package taskedit

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/registry"
	"github.com/clearml/clearml-server/internal/application/taskedit/domain"
	"github.com/clearml/clearml-server/internal/model"
)

// memColl is an in-memory document collection with the subset of Mongo update semantics used here.
type memColl struct {
	mu   sync.Mutex
	docs map[string]domain.Doc
	now  func() time.Time
}

func newMemColl() *memColl { return &memColl{docs: map[string]domain.Doc{}} }

func (m *memColl) put(doc domain.Doc) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.docs[doc["_id"].(string)] = normalize(doc).(map[string]any)
}

func (m *memColl) get(id string) domain.Doc {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.docs[id]
}

func pathValues(v any, parts []string) []any {
	if len(parts) == 0 {
		if list, ok := v.([]any); ok {
			return append([]any{v}, list...)
		}
		return []any{v}
	}
	switch t := v.(type) {
	case map[string]any:
		if next, ok := t[parts[0]]; ok {
			return pathValues(next, parts[1:])
		}
	case []any:
		var out []any
		for _, item := range t {
			out = append(out, pathValues(item, parts)...)
		}
		return out
	}
	return nil
}

func (m *memColl) match(doc domain.Doc, f domain.Filter) bool {
	if f.IDs != nil && !containsString(f.IDs, doc["_id"].(string)) {
		return false
	}
	if f.Companies != nil && !containsString(f.Companies, docString(doc, "company")) {
		return false
	}
	for path, want := range f.Equals {
		ok := false
		for _, got := range pathValues(doc, strings.Split(path, ".")) {
			if fmt.Sprint(got) == fmt.Sprint(want) {
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	for path, wants := range f.In {
		ok := false
		for _, got := range pathValues(doc, strings.Split(path, ".")) {
			for _, w := range wants {
				if fmt.Sprint(got) == fmt.Sprint(w) {
					ok = true
				}
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

func (m *memColl) find(f domain.Filter) []domain.Doc {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := make([]string, 0, len(m.docs))
	for id := range m.docs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var out []domain.Doc
	for _, id := range ids {
		if m.match(m.docs[id], f) {
			out = append(out, copyMap(m.docs[id]))
		}
	}
	return out
}

func setPath(doc map[string]any, path string, value any) {
	parts := strings.Split(path, ".")
	nestedSet(doc, parts, normalize(value))
}

func unsetPath(doc map[string]any, path string) {
	nestedDelete(doc, strings.Split(path, ".")...)
}

func getList(doc map[string]any, path string) []any {
	v, _ := nestedGet(doc, strings.Split(path, ".")...)
	l, _ := asList(v)
	return l
}

func (m *memColl) update(f domain.Filter, u domain.Update) (int64, time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	at := m.now()
	var n int64
	for _, doc := range m.docs {
		if !m.match(doc, f) {
			continue
		}
		n++
		for p, v := range u.Set {
			setPath(doc, p, domain.ResolveNow(v, at))
		}
		for _, p := range u.Now {
			setPath(doc, p, at)
		}
		for p, start := range u.ElapsedSince {
			setPath(doc, p, int64(at.Sub(start).Seconds()))
		}
		for _, p := range u.Unset {
			unsetPath(doc, p)
		}
		for p, vals := range u.AddToSet {
			list := getList(doc, p)
			for _, v := range vals {
				found := false
				for _, e := range list {
					found = found || fmt.Sprint(e) == fmt.Sprint(v)
				}
				if !found {
					list = append(list, v)
				}
			}
			setPath(doc, p, list)
		}
		for p, vals := range u.PullAll {
			var kept []any
			for _, e := range getList(doc, p) {
				drop := false
				for _, v := range vals {
					drop = drop || fmt.Sprint(e) == fmt.Sprint(v)
				}
				if !drop {
					kept = append(kept, e)
				}
			}
			setPath(doc, p, append([]any{}, kept...))
		}
		for p, vals := range u.PullIn {
			var kept []any
			for _, e := range getList(doc, p) {
				drop := false
				for _, v := range vals {
					drop = drop || fmt.Sprint(e) == fmt.Sprint(v)
				}
				if !drop {
					kept = append(kept, e)
				}
			}
			setPath(doc, p, append([]any{}, kept...))
		}
		for p, cond := range u.PullWhere {
			var kept []any
			for _, e := range getList(doc, p) {
				item, _ := e.(map[string]any)
				drop := false
				for field, vals := range cond {
					for _, v := range vals {
						drop = drop || fmt.Sprint(item[field]) == fmt.Sprint(v)
					}
				}
				if !drop {
					kept = append(kept, e)
				}
			}
			setPath(doc, p, append([]any{}, kept...))
		}
		for p, v := range u.Push {
			setPath(doc, p, append(getList(doc, p), normalize(domain.ResolveNow(v, at))))
		}
		for p, v := range u.Max {
			cur, ok := nestedGet(doc, strings.Split(p, ".")...)
			ci, _ := toInt(cur)
			vi, _ := toInt(v)
			if !ok || vi > ci {
				setPath(doc, p, v)
			}
		}
	}
	return n, at
}

func (m *memColl) remove(ids []string) int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	var n int64
	for _, id := range ids {
		if _, ok := m.docs[id]; ok {
			delete(m.docs, id)
			n++
		}
	}
	return n
}

type fakeTasks struct {
	*memColl
	trash []string
}

func (f *fakeTasks) Find(_ context.Context, fl domain.Filter) ([]domain.Doc, error) {
	return f.find(fl), nil
}
func (f *fakeTasks) Insert(_ context.Context, doc domain.Doc) error {
	now := f.now()
	doc = domain.ResolveNow(doc, now).(map[string]any)
	doc["created"], doc["last_update"], doc["last_change"] = now, now, now
	f.put(doc)
	return nil
}
func (f *fakeTasks) Update(_ context.Context, fl domain.Filter, u domain.Update) (int64, time.Time, error) {
	n, at := f.update(fl, u)
	return n, at, nil
}
func (f *fakeTasks) UpdateModelItem(_ context.Context, id, kind, name string, item domain.Doc) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	doc := f.docs[id]
	list := getList(doc, "models."+kind)
	for i, e := range list {
		if m, _ := e.(map[string]any); m["name"] == name {
			list[i] = normalize(domain.ResolveNow(item, f.now()))
			return 1, nil
		}
	}
	return 0, nil
}
func (f *fakeTasks) BulkSet(_ context.Context, ops []domain.SetOp) (int64, error) {
	var n int64
	for _, op := range ops {
		updated, _ := f.update(domain.Filter{IDs: []string{op.ID}, Companies: []string{op.Company}}, domain.Update{Set: op.Set, Now: op.Now})
		n += updated
	}
	return n, nil
}
func (f *fakeTasks) Delete(_ context.Context, ids []string) (int64, error) { return f.remove(ids), nil }
func (f *fakeTasks) MoveToTrash(_ context.Context, ids []string) (int64, error) {
	f.trash = append(f.trash, ids...)
	return f.remove(ids), nil
}
func (f *fakeTasks) DistinctProjects(_ context.Context, company string, ids []string) ([]string, error) {
	set := map[string]bool{}
	for _, d := range f.find(domain.Filter{IDs: ids, Companies: []string{company}}) {
		if p := docString(d, "project"); p != "" {
			set[p] = true
		}
	}
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Strings(out)
	return out, nil
}

type fakeModels struct {
	*memColl
	updateErr error
}

func (f *fakeModels) Find(_ context.Context, fl domain.Filter) ([]domain.Doc, error) {
	return f.find(fl), nil
}
func (f *fakeModels) Update(_ context.Context, fl domain.Filter, u domain.Update) (int64, time.Time, error) {
	if f.updateErr != nil {
		return 0, time.Time{}, f.updateErr
	}
	n, at := f.update(fl, u)
	return n, at, nil
}
func (f *fakeModels) Delete(_ context.Context, ids []string) (int64, error) {
	return f.remove(ids), nil
}

type fakeProjects struct {
	*memColl
	touched []string
	created []string
}

func (f *fakeProjects) Find(_ context.Context, fl domain.Filter) ([]domain.Doc, error) {
	return f.find(fl), nil
}
func (f *fakeProjects) Touch(_ context.Context, ids []string) error {
	f.touched = append(f.touched, ids...)
	return nil
}
func (f *fakeProjects) FindOrCreate(_ context.Context, _, company, id, name string) (string, error) {
	if id != "" {
		if len(f.find(domain.Filter{IDs: []string{id}, Companies: []string{company}})) == 0 {
			return "", domain.InvalidProjectID("", domain.A("id", id))
		}
		return id, nil
	}
	for _, d := range f.find(domain.Filter{Companies: []string{company}, Equals: map[string]any{"name": name}}) {
		return docString(d, "_id"), nil
	}
	newID := "proj-" + name
	f.put(domain.Doc{"_id": newID, "company": company, "name": name})
	f.created = append(f.created, newID)
	return newID, nil
}

type fakeQueues struct {
	entries map[string][]string
	removed []string
}

func (f *fakeQueues) RemoveTask(_ context.Context, company, queueID, taskID string) (int, error) {
	for i, t := range f.entries[queueID] {
		if t == taskID {
			f.entries[queueID] = append(f.entries[queueID][:i:i], f.entries[queueID][i+1:]...)
			f.removed = append(f.removed, queueID)
			return 1, nil
		}
	}
	return 0, domain.InvalidQueueOrTaskNotQueued("", domain.A("task", taskID), domain.A("id", queueID), domain.A("company", company))
}
func (f *fakeQueues) RemoveTaskFromAll(_ context.Context, _, taskID, _ string) (int64, error) {
	var n int64
	for q, list := range f.entries {
		var kept []string
		for _, t := range list {
			if t == taskID {
				n++
				continue
			}
			kept = append(kept, t)
		}
		f.entries[q] = kept
	}
	return n, nil
}

type fakeTags struct{ updates, resets []string }

func (f *fakeTags) UpdateTags(_ context.Context, _ string, projects []string, tags, system bool) error {
	f.updates = append(f.updates, fmt.Sprintf("%v/%v/%v", projects, tags, system))
	return nil
}
func (f *fakeTags) ResetTags(_ context.Context, _ string, projects []string) error {
	sorted := append([]string(nil), projects...)
	sort.Strings(sorted)
	f.resets = append(f.resets, strings.Join(sorted, ","))
	return nil
}

type fakeEvents struct {
	deleted   [][]string
	scheduled map[string][]string
}

func (f *fakeEvents) DeleteEvents(_ context.Context, _ string, ids []string, _, _ bool) error {
	f.deleted = append(f.deleted, ids)
	return nil
}
func (f *fakeEvents) DeleteEventsAndCollectURLs(_ context.Context, _ string, ids []string, _, _ bool) ([]string, error) {
	f.deleted = append(f.deleted, ids)
	return []string{"s3://bucket/event.png"}, nil
}
func (f *fakeEvents) ScheduleForDelete(_ context.Context, _, _, taskID string, urls []string) error {
	if f.scheduled == nil {
		f.scheduled = map[string][]string{}
	}
	sort.Strings(urls)
	f.scheduled[taskID] = urls
	return nil
}

type env struct {
	t        *testing.T
	svc      *Service
	reg      *registry.Registry
	tasks    *fakeTasks
	models   *fakeModels
	projects *fakeProjects
	queues   *fakeQueues
	tags     *fakeTags
	events   *fakeEvents
	now      time.Time
	seq      int
}

const testCompany = "comp1"

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{
		t:        t,
		tasks:    &fakeTasks{memColl: newMemColl()},
		models:   &fakeModels{memColl: newMemColl()},
		projects: &fakeProjects{memColl: newMemColl()},
		queues:   &fakeQueues{entries: map[string][]string{}},
		tags:     &fakeTags{},
		events:   &fakeEvents{},
		now:      time.Date(2024, 5, 1, 12, 0, 0, 0, time.UTC),
	}
	e.tasks.now = func() time.Time { return e.now }
	e.models.now = e.tasks.now
	e.svc = &Service{
		Tasks: e.tasks, Models: e.models, Projects: e.projects, Queues: e.queues, Tags: e.tags, Events: e.events,
		NewID: func() string {
			e.seq++
			return fmt.Sprintf("id%03d", e.seq)
		},
	}
	e.reg = registry.New()
	if err := RegisterService(e.reg, e.svc); err != nil {
		t.Fatal(err)
	}
	return e
}

func jsonData(t *testing.T, body string) map[string]any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(body))
	dec.UseNumber()
	var data map[string]any
	if err := dec.Decode(&data); err != nil {
		t.Fatalf("bad test json %q: %v", body, err)
	}
	return data
}

// call invokes an endpoint at API version 2.35.
func (e *env) call(name, body string) *model.Response {
	return e.callVersion(name, model.Version{Major: 2, Minor: 35}, body)
}

func (e *env) callVersion(name string, version model.Version, body string) *model.Response {
	e.t.Helper()
	ep, ok := e.reg.Resolve(name, version)
	if !ok {
		e.t.Fatalf("endpoint %s not found for %s", name, version)
	}
	req := &model.Request{
		EndpointName:     name,
		Data:             jsonData(e.t, body),
		Identity:         &model.Identity{CompanyID: testCompany, UserID: "user1"},
		RequestedVersion: version,
	}
	req.BatchedData = []map[string]any{req.Data}
	return ep.Handler(context.Background(), req)
}

func (e *env) ok(name, body string) map[string]any {
	e.t.Helper()
	resp := e.call(name, body)
	if resp.Code != 200 {
		e.t.Fatalf("%s: code %d/%d %s", name, resp.Code, resp.Subcode, resp.Message)
	}
	data, _ := resp.Data.(map[string]any)
	return data
}

func (e *env) fail(name, body string, code, subcode int) *model.Response {
	e.t.Helper()
	resp := e.call(name, body)
	if resp.Code != code || resp.Subcode != subcode {
		e.t.Fatalf("%s: want %d/%d got %d/%d %s", name, code, subcode, resp.Code, resp.Subcode, resp.Message)
	}
	return resp
}

func (e *env) addTask(id string, fields map[string]any) domain.Doc {
	doc := domain.Doc{
		"_id": id, "company": testCompany, "user": "user1", "name": "task " + id, "type": "training",
		"status": "created", "created": e.now, "tags": []any{}, "system_tags": []any{},
	}
	maps.Copy(doc, fields)
	e.tasks.put(doc)
	return doc
}

func assertEqual(t *testing.T, name string, got, want any) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("%s: got %v, want %v", name, got, want)
	}
}

func dig(t *testing.T, doc map[string]any, path string) any {
	t.Helper()
	v, ok := nestedGet(doc, strings.Split(path, ".")...)
	if !ok {
		t.Fatalf("path %s not found in %v", path, doc)
	}
	return v
}

func filterAll() domain.Filter { return domain.Filter{} }

func filterIDs(ids ...string) domain.Filter { return domain.Filter{IDs: ids} }

func setOnly(path string, value any) domain.Update {
	return domain.Update{Set: map[string]any{path: value}}
}
