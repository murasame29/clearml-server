package modelfamily

import (
	"context"
	"fmt"
	"maps"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/model"
)

var fixedNow = time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)

type tagCall struct {
	projects []string
	fields   []string
}

// fakeStore is an in-memory implementation of every port used by the Service.
type fakeStore struct {
	models   map[string]Doc
	tasks    map[string]Doc
	projects map[string]string

	listCalls        []ListParams
	listResult       ListResult
	listErr          error
	stats            map[string]Doc
	frameworks       []string
	frameworksDenied []string
	tagCalls         []tagCall
	taskStats        []TaskStatsUpdate
	published        []string
	publishErr       error
	touched          []string
	scheduled        [][]string
	eventsDel        [][]string
	eventURLs        []string
	replaceCall      []string
	pulled           []string
	marked           []string
	moved            string
}

func newFake() *fakeStore {
	return &fakeStore{models: map[string]Doc{}, tasks: map[string]Doc{}, projects: map[string]string{}}
}

func (f *fakeStore) List(_ context.Context, p ListParams) (ListResult, error) {
	f.listCalls = append(f.listCalls, p)
	if f.listErr != nil {
		return ListResult{}, f.listErr
	}
	if f.listResult.Docs != nil {
		return f.listResult, nil
	}
	var docs []Doc
	for _, id := range p.IDs {
		if m, ok := f.models[id]; ok {
			docs = append(docs, cloneDoc(m))
		}
	}
	return ListResult{Docs: docs}, nil
}

func cloneDoc(d Doc) Doc {
	out := Doc{}
	maps.Copy(out, d)
	return out
}

func (f *fakeStore) Get(_ context.Context, company, id string, _ []string) (Doc, error) {
	m, ok := f.models[id]
	if !ok || m["company"] != company {
		return nil, ErrNotFound
	}
	return cloneDoc(m), nil
}

func (f *fakeStore) Insert(_ context.Context, doc Doc) error {
	stamped := cloneDoc(doc)
	stamped["created"], stamped["last_update"], stamped["last_change"] = fixedNow, fixedNow, fixedNow
	f.models[doc["id"].(string)] = stamped
	return nil
}

func (f *fakeStore) matching(flt UpdateFilter) []string {
	var ids []string
	for id, m := range f.models {
		if len(flt.IDs) > 0 && !containsStr(flt.IDs, id) {
			continue
		}
		if flt.Company != nil && m["company"] != *flt.Company {
			continue
		}
		ok := true
		for k, v := range flt.Eq {
			ok = ok && m[k] == v
		}
		if ok {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

func (f *fakeStore) Update(_ context.Context, flt UpdateFilter, ops UpdateOps) (int64, time.Time, error) {
	ids := f.matching(flt)
	for _, id := range ids {
		m := f.models[id]
		maps.Copy(m, ops.Set)
		for _, k := range ops.Now {
			m[k] = fixedNow
		}
		for _, k := range ops.Unset {
			delete(m, k)
		}
		for k, v := range ops.AddToSet {
			list := asStrings(m[k])
			if each, ok := v.(map[string]any); ok {
				list = append(list, asStrings(each["$each"])...)
			} else if s, ok := v.(string); ok && !containsStr(list, s) {
				list = append(list, s)
			}
			m[k] = anyList(list)
		}
		for k, v := range ops.Pull {
			var keep []string
			for _, s := range asStrings(m[k]) {
				if s != v {
					keep = append(keep, s)
				}
			}
			m[k] = anyList(keep)
		}
		for k, v := range ops.PullAll {
			var keep []string
			for _, s := range asStrings(m[k]) {
				if !containsStr(asStrings(v), s) {
					keep = append(keep, s)
				}
			}
			m[k] = anyList(keep)
		}
	}
	return int64(len(ids)), fixedNow, nil
}

func (f *fakeStore) FindIDs(_ context.Context, flt UpdateFilter) ([]string, error) {
	return f.matching(flt), nil
}

func (f *fakeStore) DistinctProjects(_ context.Context, company string, ids []string) ([]string, error) {
	set := map[string]bool{}
	for _, id := range ids {
		if m, ok := f.models[id]; ok && m["company"] == company {
			if p, _ := m["project"].(string); p != "" {
				set[p] = true
			}
		}
	}
	return sortedSet(set), nil
}

func (f *fakeStore) Delete(_ context.Context, company, id string) (int64, error) {
	if m, ok := f.models[id]; ok && m["company"] == company {
		delete(f.models, id)
		return 1, nil
	}
	return 0, nil
}

func (f *fakeStore) Frameworks(_ context.Context, _ string, _, denied []string) ([]string, error) {
	f.frameworksDenied = denied
	return f.frameworks, nil
}

func (f *fakeStore) Stats(context.Context, string, []string) (map[string]Doc, error) {
	return f.stats, nil
}

func (f *fakeStore) GetTaskForWriting(_ context.Context, company, id string, _ []string) (Doc, error) {
	t, ok := f.tasks[id]
	if !ok || (t["company"] != company && t["company"] != "") {
		return nil, ErrNotFound
	}
	return cloneDoc(t), nil
}

func (f *fakeStore) GetTask(_ context.Context, company, id string, _ []string) (Doc, error) {
	t, ok := f.tasks[id]
	if !ok || (company != "" && t["company"] != company) {
		return nil, ErrNotFound
	}
	return cloneDoc(t), nil
}

func (f *fakeStore) UpdateTaskStats(_ context.Context, u TaskStatsUpdate) error {
	f.taskStats = append(f.taskStats, u)
	return nil
}

func (f *fakeStore) TasksUsingInputModel(_ context.Context, modelID string) ([]string, error) {
	var ids []string
	for id, t := range f.tasks {
		for _, item := range taskModelItems(t, "input") {
			if item["model"] == modelID {
				ids = append(ids, id)
			}
		}
	}
	sort.Strings(ids)
	return ids, nil
}

func (f *fakeStore) ReplaceTaskInputModel(_ context.Context, ids []string, modelID, newID string) error {
	f.replaceCall = append(f.replaceCall, strings.Join(ids, ",")+":"+modelID+"->"+newID)
	return nil
}

func (f *fakeStore) MarkTaskOutputModelDeleted(_ context.Context, taskID, modelID, newID, _ string) error {
	f.marked = append(f.marked, taskID+":"+modelID+"->"+newID)
	return nil
}

func (f *fakeStore) PullTaskOutputModel(_ context.Context, taskID, modelID, _ string) error {
	f.pulled = append(f.pulled, taskID+":"+modelID)
	return nil
}

func (f *fakeStore) PublishTask(_ context.Context, taskID, _, _ string, force bool) (Doc, error) {
	if f.publishErr != nil {
		return nil, f.publishErr
	}
	f.published = append(f.published, fmt.Sprintf("%s:%v", taskID, force))
	return Doc{"updated": 1, "fields": Doc{"status": "published"}}, nil
}

func (f *fakeStore) MissingProjects(_ context.Context, company string, ids []string) ([]string, error) {
	var missing []string
	for _, id := range ids {
		if c, ok := f.projects[id]; !ok || c != company {
			missing = append(missing, id)
		}
	}
	return missing, nil
}

func (f *fakeStore) ProjectsWithChildren(_ context.Context, ids []string) ([]string, error) {
	return append(append([]string{}, ids...), ids[0]+"-child"), nil
}

func (f *fakeStore) TouchProjects(_ context.Context, ids []string) error {
	f.touched = append(f.touched, ids...)
	return nil
}

func (f *fakeStore) FindOrCreateProject(_ context.Context, _, company, id, name string) (string, error) {
	if id != "" {
		if f.projects[id] != company {
			return "", InvalidProjectID("", "id", id)
		}
		return id, nil
	}
	f.projects["new-"+name] = company
	return "new-" + name, nil
}

func (f *fakeStore) InvalidateTags(_ context.Context, _ string, projects []string, fields []string) error {
	f.tagCalls = append(f.tagCalls, tagCall{projects: projects, fields: fields})
	return nil
}

func (f *fakeStore) DeleteModelEvents(_ context.Context, _ string, ids []string, _ bool) error {
	f.eventsDel = append(f.eventsDel, ids)
	return nil
}

func (f *fakeStore) CollectEventURLs(context.Context, string, []string, bool) ([]string, error) {
	return f.eventURLs, nil
}

func (f *fakeStore) ScheduleURLDelete(_ context.Context, _, _, _ string, urls []string) error {
	f.scheduled = append(f.scheduled, urls)
	return nil
}

func (f *fakeStore) ReferenceExists(_ context.Context, kind, id string) (bool, error) {
	switch kind {
	case "task":
		_, ok := f.tasks[id]
		return ok, nil
	case "project":
		_, ok := f.projects[id]
		return ok, nil
	}
	_, ok := f.models[id]
	return ok, nil
}

type harness struct {
	t   *testing.T
	f   *fakeStore
	svc *Service
	ids int
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	f := newFake()
	h := &harness{t: t, f: f}
	h.svc = NewService(Stores{Models: f, Tasks: f, Projects: f, Tags: f, Events: f}, f, Options{
		NewID: func() string { h.ids++; return fmt.Sprintf("new%d", h.ids) },
	})
	return h
}

// call invokes an endpoint at the given API version as user u1 of company c1.
func (h *harness) call(name, version string, data map[string]any) *model.Response {
	h.t.Helper()
	ver, err := model.ParseVersion(version)
	if err != nil {
		h.t.Fatalf("version %q: %v", version, err)
	}
	for _, e := range h.svc.Endpoints() {
		if e.Name == name {
			req := &model.Request{EndpointName: name, Data: data, RequestedVersion: ver,
				Identity: &model.Identity{UserID: "u1", CompanyID: "c1"}}
			return e.Handler(context.Background(), req)
		}
	}
	h.t.Fatalf("endpoint %s not registered", name)
	return nil
}

func (h *harness) ok(name, version string, data map[string]any) map[string]any {
	h.t.Helper()
	resp := h.call(name, version, data)
	if resp.Code != 200 {
		h.t.Fatalf("%s: code=%d subcode=%d msg=%q", name, resp.Code, resp.Subcode, resp.Message)
	}
	out, ok := resp.Data.(map[string]any)
	if !ok {
		h.t.Fatalf("%s: unexpected data type %T", name, resp.Data)
	}
	return out
}

func (h *harness) fail(name, version string, data map[string]any, code, subcode int) *model.Response {
	h.t.Helper()
	resp := h.call(name, version, data)
	if resp.Code != code || resp.Subcode != subcode {
		h.t.Fatalf("%s: got %d/%d %q, want %d/%d", name, resp.Code, resp.Subcode, resp.Message, code, subcode)
	}
	return resp
}

func (h *harness) addModel(id string, extra Doc) Doc {
	doc := Doc{"id": id, "company": "c1", "name": "model " + id, "ready": false, "uri": "s3://bucket/" + id}
	maps.Copy(doc, extra)
	h.f.models[id] = doc
	return doc
}

func (h *harness) addTask(id string, extra Doc) Doc {
	doc := Doc{"id": id, "company": "c1", "name": "task " + id, "status": "created"}
	maps.Copy(doc, extra)
	h.f.tasks[id] = doc
	return doc
}
