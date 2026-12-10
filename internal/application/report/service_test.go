package report

import (
	"context"
	"encoding/json"
	"maps"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/registry"
	"github.com/clearml/clearml-server/internal/model"
)

var fixedNow = time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)

type fakeRepo struct {
	denied       []string
	tasks        map[string]map[string]any
	projects     map[string]string
	ensured      []string
	ensureID     string
	updates      []map[string]map[string]any
	updateCount  int
	statusCount  int
	statusCalls  []map[string]any
	created      map[string]any
	deleted      []string
	cleaned      []string
	moved        []string
	reportIDs    []string
	reportIDsIn  []any
	children     []string
	getParams    map[string]any
	getDocs      []map[string]any
	getRet       map[string]any
	dataModel    bool
	tags         []string
	getTaskError error
}

func (f *fakeRepo) GetTask(_ context.Context, _, id string, only []string) (map[string]any, error) {
	if f.getTaskError != nil {
		return nil, f.getTaskError
	}
	t, ok := f.tasks[id]
	if !ok {
		return nil, nil
	}
	out := map[string]any{}
	maps.Copy(out, t)
	if len(only) > 0 {
		keep := map[string]bool{"type": true}
		for _, o := range only {
			keep[o] = true
		}
		for k := range out {
			if !keep[k] {
				delete(out, k)
			}
		}
	}
	return out, nil
}

func (f *fakeRepo) UpdateTask(_ context.Context, _ string, ops map[string]map[string]any, now []string) (int, error) {
	set := maps.Clone(ops["$set"])
	for _, k := range now {
		set[k] = fixedNow
	}
	ops["$set"] = set
	f.updates = append(f.updates, ops)
	return f.updateCount, nil
}

func (f *fakeRepo) ChangeTaskStatus(_ context.Context, id, project, current string, set map[string]any, now []string) (int, time.Time, error) {
	set = maps.Clone(set)
	for _, k := range now {
		set[k] = fixedNow
	}
	f.statusCalls = append(f.statusCalls, map[string]any{"id": id, "project": project, "current": current, "set": set})
	return f.statusCount, fixedNow, nil
}

func (f *fakeRepo) CreateTask(_ context.Context, company, user string, fields map[string]any) (string, error) {
	f.created = map[string]any{"company": company, "user": user, "fields": fields}
	return "new-task", nil
}

func (f *fakeRepo) DeleteTask(_ context.Context, id string) error {
	f.deleted = append(f.deleted, id)
	return nil
}

func (f *fakeRepo) ProjectForWrite(_ context.Context, _, id string) (string, bool, error) {
	n, ok := f.projects[id]
	return n, ok, nil
}

func (f *fakeRepo) EnsureReportsProject(_ context.Context, _, _, name string) (string, error) {
	f.ensured = append(f.ensured, name)
	return f.ensureID, nil
}

func (f *fakeRepo) DeleteReportsProjectIfEmpty(_ context.Context, id string) error {
	f.cleaned = append(f.cleaned, id)
	return nil
}

func (f *fakeRepo) MoveTask(_ context.Context, _, _, taskID, projectID string) error {
	f.moved = append(f.moved, taskID+"->"+projectID)
	return nil
}

func (f *fakeRepo) ReportsProjectIDs(_ context.Context, ids []any) ([]string, error) {
	f.reportIDsIn = ids
	return f.reportIDs, nil
}

func (f *fakeRepo) ProjectsWithChildren(_ context.Context, ids []string) ([]string, error) {
	return append(append([]string(nil), ids...), f.children...), nil
}

func (f *fakeRepo) GetReports(_ context.Context, _ string, params map[string]any, _ bool, denied []string) ([]map[string]any, map[string]any, error) {
	f.getParams, f.denied = params, denied
	return f.getDocs, f.getRet, nil
}

func (f *fakeRepo) GetTaskData(_ context.Context, _ string, params map[string]any, _, modelEvents bool, denied []string) ([]map[string]any, map[string]any, error) {
	f.getParams, f.dataModel, f.denied = params, modelEvents, denied
	return f.getDocs, f.getRet, nil
}

func (f *fakeRepo) Tags(_ context.Context, _ string, denied []string) ([]string, error) {
	f.denied = denied
	return f.tags, nil
}

type fakeEvents struct {
	ids     []string
	request map[string]any
}

func (e *fakeEvents) TaskEvents(_ context.Context, _ string, ids []string, req map[string]any) (map[string]any, error) {
	e.ids, e.request = ids, req
	return map[string]any{"plots": []any{"p"}}, nil
}

func reportTask(status string) map[string]any {
	return map[string]any{"id": "r1", "type": "report", "status": status, "project": "proj", "company": "co"}
}

func newSvc(repo *fakeRepo) *Service {
	return &Service{Repo: repo}
}

func call(t *testing.T, s *Service, fn handlerFunc, data map[string]any) *model.Response {
	t.Helper()
	return s.handle(fn)(context.Background(), &model.Request{
		Data: data, Identity: &model.Identity{CompanyID: "co", UserID: "user1"},
	})
}

func asJSON(t *testing.T, v any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func wantErr(t *testing.T, resp *model.Response, code, sub int, contains string) {
	t.Helper()
	if resp.Code != code || resp.Subcode != sub || !strings.Contains(resp.Message, contains) {
		t.Fatalf("want %d/%d containing %q, got %d/%d %q", code, sub, contains, resp.Code, resp.Subcode, resp.Message)
	}
}

func TestAssertReportErrors(t *testing.T) {
	repo := &fakeRepo{tasks: map[string]map[string]any{
		"t1": {"id": "t1", "type": "training", "status": "created"},
	}}
	s := newSvc(repo)
	wantErr(t, call(t, s, s.Archive, map[string]any{"task": "missing"}), 400, 101, "invalid task id: id=missing, company=co")
	wantErr(t, call(t, s, s.Archive, map[string]any{"task": "t1"}), 400, 150, "passed task is not report: id=t1")
	wantErr(t, call(t, s, s.Archive, map[string]any{}), 400, 12, "task")
	resp := call(t, s, s.Archive, map[string]any{"task": "t1"})
	if resp.ErrorData["id"] != "t1" {
		t.Fatalf("error data = %#v", resp.ErrorData)
	}
}

func TestUpdate(t *testing.T) {
	repo := &fakeRepo{tasks: map[string]map[string]any{"r1": reportTask("created")}, updateCount: 1}
	s := newSvc(repo)
	long := strings.Repeat("word ", 40)
	resp := call(t, s, s.Update, map[string]any{
		"task": "r1", "name": "new name", "tags": []any{"b", "a"}, "report": long, "ignored": 1.0,
	})
	if resp.Code != 200 {
		t.Fatalf("resp = %+v", resp)
	}
	data := resp.Data.(map[string]any)
	fields := data["fields"].(map[string]any)
	if data["updated"] != 1 || !reflect.DeepEqual(fields["tags"], []any{"a", "b"}) || fields["name"] != "new name" {
		t.Fatalf("data = %#v", data)
	}
	if rep := fields["report"].(string); !strings.HasSuffix(rep, " [...]") || len(rep) > 100 {
		t.Fatalf("report not shortened: %q (%d)", rep, len(rep))
	}
	if _, ok := fields["ignored"]; ok {
		t.Fatal("unknown field leaked into response")
	}
	set := repo.updates[0]["$set"]
	if set["last_changed_by"] != "user1" || set["last_update"] != fixedNow || set["name"] != "new name" {
		t.Fatalf("set = %#v", set)
	}
}

func TestUpdateStatusRules(t *testing.T) {
	repo := &fakeRepo{tasks: map[string]map[string]any{"r1": reportTask("published")}, updateCount: 1}
	s := newSvc(repo)
	wantErr(t, call(t, s, s.Update, map[string]any{"task": "r1", "report": "x"}), 400, 110,
		"invalid task status: expected=created, status=published")
	if resp := call(t, s, s.Update, map[string]any{"task": "r1", "comment": "ok", "name": "abc"}); resp.Code != 200 {
		t.Fatalf("published reports may change tags, name and comment: %+v", resp)
	}
	resp := call(t, s, s.Update, map[string]any{"task": "r1"})
	if !reflect.DeepEqual(resp.Data, map[string]any{"updated": 0}) {
		t.Fatalf("empty update = %#v", resp.Data)
	}
	repo.updateCount = 0
	resp = call(t, s, s.Update, map[string]any{"task": "r1", "tags": []any{"x"}})
	if !reflect.DeepEqual(resp.Data, map[string]any{"updated": 0}) {
		t.Fatalf("no match = %#v", resp.Data)
	}
	wantErr(t, call(t, s, s.Update, map[string]any{"task": "r1", "name": "ab"}), 400, 12, "name")
	wantErr(t, call(t, s, s.Update, map[string]any{"task": "r1", "tags": "x"}), 400, 12, "tags")
}

func TestUpdateNullUnsets(t *testing.T) {
	repo := &fakeRepo{tasks: map[string]map[string]any{"r1": reportTask("created")}, updateCount: 1}
	s := newSvc(repo)
	call(t, s, s.Update, map[string]any{"task": "r1", "comment": nil})
	if repo.updates[0]["$unset"]["comment"] != 1 {
		t.Fatalf("ops = %#v", repo.updates[0])
	}
}

func TestShorten(t *testing.T) {
	if got := shorten("  a   b \n c "); got != "a b c" {
		t.Fatalf("got %q", got)
	}
	long := strings.Repeat("abcdefghi ", 20)
	got := shorten(long)
	if len(got) > 100 || !strings.HasSuffix(got, " [...]") || strings.HasSuffix(strings.TrimSuffix(got, " [...]"), " ") {
		t.Fatalf("got %q", got)
	}
	if got := shorten(strings.Repeat("x", 200)); got != "[...]" {
		t.Fatalf("single huge word = %q", got)
	}
}

func TestCreate(t *testing.T) {
	repo := &fakeRepo{projects: map[string]string{"p1": "Parent/Sub"}, ensureID: "reports-proj"}
	s := newSvc(repo)
	resp := call(t, s, s.Create, map[string]any{
		"name": "my report", "tags": []any{"t"}, "comment": "c", "project": "p1", "report": "ignored", "report_assets": []any{"a"},
	})
	if resp.Code != 200 || !reflect.DeepEqual(resp.Data, map[string]any{"id": "new-task", "project_id": "reports-proj"}) {
		t.Fatalf("resp = %+v", resp)
	}
	if !reflect.DeepEqual(repo.ensured, []string{"Parent/Sub"}) {
		t.Fatalf("ensured = %v", repo.ensured)
	}
	fields := repo.created["fields"].(map[string]any)
	want := map[string]any{
		"project": "reports-proj", "name": "my report", "tags": []string{"t"}, "type": "report",
		"system_tags": []string{"reports", "hidden"}, "comment": "c",
	}
	if !reflect.DeepEqual(fields, want) {
		t.Fatalf("fields = %#v", fields)
	}
	if repo.created["user"] != "user1" || repo.created["company"] != "co" {
		t.Fatalf("created = %#v", repo.created)
	}

	repo.ensured = nil
	call(t, s, s.Create, map[string]any{"name": "root report"})
	if !reflect.DeepEqual(repo.ensured, []string{""}) {
		t.Fatalf("root report must use the empty project name: %v", repo.ensured)
	}
	wantErr(t, call(t, s, s.Create, map[string]any{"name": "x"}), 400, 12, "name")
	wantErr(t, call(t, s, s.Create, map[string]any{}), 400, 12, "name")
	wantErr(t, call(t, s, s.Create, map[string]any{"name": "abc", "project": "nope"}), 400, 401, "invalid project id: id=nope")
}

func TestMove(t *testing.T) {
	repo := &fakeRepo{
		tasks:    map[string]map[string]any{"r1": reportTask("created")},
		projects: map[string]string{"p2": "Other"}, ensureID: "new-reports",
	}
	s := newSvc(repo)
	wantErr(t, call(t, s, s.Move, map[string]any{"task": "r1"}), 400, 11, "project or project_name is required")

	resp := call(t, s, s.Move, map[string]any{"task": "r1", "project": "p2"})
	if !reflect.DeepEqual(resp.Data, map[string]any{"project_id": "new-reports"}) {
		t.Fatalf("resp = %+v", resp)
	}
	if !reflect.DeepEqual(repo.ensured, []string{"Other"}) || !reflect.DeepEqual(repo.moved, []string{"r1->new-reports"}) ||
		!reflect.DeepEqual(repo.cleaned, []string{"proj"}) {
		t.Fatalf("ensured=%v moved=%v cleaned=%v", repo.ensured, repo.moved, repo.cleaned)
	}

	repo.ensured = nil
	call(t, s, s.Move, map[string]any{"task": "r1", "project": nil})
	call(t, s, s.Move, map[string]any{"task": "r1", "project_name": "Named/Path"})
	if !reflect.DeepEqual(repo.ensured, []string{"", "Named/Path"}) {
		t.Fatalf("ensured = %v", repo.ensured)
	}
	wantErr(t, call(t, s, s.Move, map[string]any{"task": "r1", "project": "nope"}), 400, 401, "nope")
}

func TestPublish(t *testing.T) {
	repo := &fakeRepo{tasks: map[string]map[string]any{"r1": reportTask("created")}, statusCount: 1}
	s := newSvc(repo)
	resp := call(t, s, s.Publish, map[string]any{"task": "r1", "message": "done"})
	if resp.Code != 200 {
		t.Fatalf("resp = %+v", resp)
	}
	data := asJSON(t, resp.Data)
	fields := data["fields"].(map[string]any)
	if data["updated"] != 1.0 || fields["status"] != "published" || fields["status_message"] != "done" ||
		fields["status_reason"] != "" || fields["last_changed_by"] != "user1" {
		t.Fatalf("data = %#v", data)
	}
	if fields["published"] != "2024-05-06T07:08:09+00:00" {
		t.Fatalf("published = %v", fields["published"])
	}
	sc := repo.statusCalls[0]
	if sc["current"] != "created" || sc["project"] != "proj" {
		t.Fatalf("status call = %#v", sc)
	}

	repo.statusCount = 0
	wantErr(t, callPublish(t, s), 400, 121, "failed changing task status")
}

func callPublish(t *testing.T, s *Service) *model.Response {
	t.Helper()
	return call(t, s, s.Publish, map[string]any{"task": "r1"})
}

func TestArchiveUnarchive(t *testing.T) {
	repo := &fakeRepo{tasks: map[string]map[string]any{"r1": reportTask("published")}, updateCount: 1}
	s := newSvc(repo)
	resp := call(t, s, s.Archive, map[string]any{"task": "r1", "message": "old"})
	if !reflect.DeepEqual(resp.Data, map[string]any{"archived": 1}) {
		t.Fatalf("archive = %#v", resp.Data)
	}
	ops := repo.updates[0]
	if ops["$addToSet"]["system_tags"] != "archived" || ops["$set"]["status_message"] != "old" || ops["$set"]["status_reason"] != "" {
		t.Fatalf("ops = %#v", ops)
	}
	resp = call(t, s, s.Unarchive, map[string]any{"task": "r1"})
	if !reflect.DeepEqual(resp.Data, map[string]any{"unarchived": 1}) {
		t.Fatalf("unarchive = %#v", resp.Data)
	}
	if repo.updates[1]["$pull"]["system_tags"] != "archived" {
		t.Fatalf("ops = %#v", repo.updates[1])
	}
}

func TestDelete(t *testing.T) {
	repo := &fakeRepo{tasks: map[string]map[string]any{"r1": reportTask("published")}}
	s := newSvc(repo)
	resp := call(t, s, s.Delete, map[string]any{"task": "r1"})
	if !reflect.DeepEqual(resp.Data, map[string]any{"deleted": 1}) {
		t.Fatalf("resp = %#v", resp)
	}
	if !reflect.DeepEqual(repo.deleted, []string{"r1"}) || !reflect.DeepEqual(repo.cleaned, []string{"proj"}) {
		t.Fatalf("deleted=%v cleaned=%v", repo.deleted, repo.cleaned)
	}
	wantErr(t, call(t, s, s.Delete, map[string]any{"task": "r1", "force": "yes"}), 400, 12, "force")
}

func TestGetTags(t *testing.T) {
	repo := &fakeRepo{tags: []string{"b", "a"}}
	s := newSvc(repo)
	resp := call(t, s, s.GetTags, nil)
	if !reflect.DeepEqual(resp.Data, map[string]any{"tags": []string{"a", "b"}}) {
		t.Fatalf("resp = %#v", resp.Data)
	}
	repo.tags = nil
	resp = call(t, s, s.GetTags, nil)
	if !reflect.DeepEqual(resp.Data, map[string]any{"tags": []string{}}) {
		t.Fatalf("empty tags must be an empty list: %#v", resp.Data)
	}
}

func TestGetAllEx(t *testing.T) {
	repo := &fakeRepo{
		reportIDs: []string{"rp1"},
		getDocs:   []map[string]any{{"id": "r1"}},
		getRet:    map[string]any{"scroll_id": "sc"},
		children:  []string{"child"},
	}
	s := newSvc(repo)
	data := map[string]any{"project": "p1", "include_subprojects": true, "name": "x"}
	resp := call(t, s, s.GetAllEx, data)
	if resp.Code != 200 {
		t.Fatalf("resp = %+v", resp)
	}
	out := resp.Data.(map[string]any)
	if out["scroll_id"] != "sc" || len(out["tasks"].([]map[string]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}
	if !reflect.DeepEqual(repo.reportIDsIn, []any{"p1", "child"}) {
		t.Fatalf("project ids = %#v", repo.reportIDsIn)
	}
	if repo.getParams["type"] != "report" || !reflect.DeepEqual(repo.getParams["project"], []any{"rp1"}) {
		t.Fatalf("params = %#v", repo.getParams)
	}
	if _, ok := repo.getParams["include_subprojects"]; ok {
		t.Fatal("include_subprojects must be consumed")
	}
	if _, ok := data["type"]; ok {
		t.Fatal("request data must not be mutated")
	}

	repo.reportIDs = nil
	resp = call(t, s, s.GetAllEx, map[string]any{"project": []any{"p9"}})
	if !reflect.DeepEqual(resp.Data, map[string]any{"tasks": []any{}}) {
		t.Fatalf("no reports projects = %#v", resp.Data)
	}

	repo.getParams = nil
	call(t, s, s.GetAllEx, map[string]any{})
	if repo.getParams["type"] != "report" || repo.reportIDsIn == nil {
		t.Fatalf("params = %#v", repo.getParams)
	}
}

func TestGetTaskData(t *testing.T) {
	repo := &fakeRepo{getDocs: []map[string]any{{"id": "t1"}, {"id": "t2"}}, getRet: map[string]any{}}
	events := &fakeEvents{}
	s := newSvc(repo)
	s.Events = events

	resp := call(t, s, s.GetTaskData, map[string]any{"model_events": true, "only_fields": []any{"name"}})
	if resp.Code != 200 || !repo.dataModel || events.ids != nil {
		t.Fatalf("resp=%+v model=%v events=%v", resp, repo.dataModel, events.ids)
	}
	if _, ok := resp.Data.(map[string]any)["plots"]; ok {
		t.Fatal("events must not be fetched when not requested")
	}

	resp = call(t, s, s.GetTaskData, map[string]any{"plots": map[string]any{"iters": 2.0, "metrics": []any{map[string]any{"metric": "m"}}}})
	out := resp.Data.(map[string]any)
	if !reflect.DeepEqual(events.ids, []string{"t1", "t2"}) || !reflect.DeepEqual(out["plots"], []any{"p"}) || len(out["tasks"].([]map[string]any)) != 2 {
		t.Fatalf("ids=%v out=%#v", events.ids, out)
	}

	bad := []map[string]any{
		{"debug_images": map[string]any{"iters": 0.0}},
		{"plots": map[string]any{"metrics": []any{map[string]any{"variants": []any{"v"}}}}},
		{"scalar_metrics_iter_histogram": map[string]any{"samples": 7000.0}},
		{"single_value_metrics": "x"},
	}
	for i, b := range bad {
		if resp := call(t, s, s.GetTaskData, b); resp.Code != 400 || resp.Subcode != 12 {
			t.Fatalf("case %d: expected validation error, got %+v", i, resp)
		}
	}

	s.Events = nil
	wantErr(t, call(t, s, s.GetTaskData, map[string]any{"single_value_metrics": map[string]any{}}), 500, 100, "events backend")
}

func TestHandlerGuards(t *testing.T) {
	s := newSvc(&fakeRepo{})
	if resp := s.handle(s.GetTags)(context.Background(), &model.Request{}); resp.Code != 401 {
		t.Fatalf("expected 401, got %+v", resp)
	}
	empty := &Service{}
	wantErr(t, call(t, empty, empty.GetTags, nil), 500, 100, "database is not available")
}

func TestRegistration(t *testing.T) {
	reg := registry.New()
	if err := RegisterService(reg, &Service{}); err != nil {
		t.Fatal(err)
	}
	v := func(minor int) model.Version { return model.Version{Major: 2, Minor: minor} }
	tests := []struct {
		name      string
		requested model.Version
		want      model.Version
	}{
		{"reports.create", v(23), v(23)}, {"reports.create", v(30), v(24)},
		{"reports.update", v(23), v(23)}, {"reports.update", v(24), v(24)},
		{"reports.move", v(23), v(23)}, {"reports.publish", v(30), v(23)},
		{"reports.archive", v(23), v(23)}, {"reports.unarchive", v(23), v(23)}, {"reports.delete", v(23), v(23)},
		{"reports.get_task_data", v(24), v(23)}, {"reports.get_task_data", v(25), v(25)}, {"reports.get_task_data", v(34), v(26)},
		{"reports.get_all_ex", v(25), v(23)}, {"reports.get_all_ex", v(26), v(26)}, {"reports.get_all_ex", v(34), v(27)},
		{"reports.get_tags", v(23), v(23)},
	}
	for _, tt := range tests {
		ep, ok := reg.Resolve(tt.name, tt.requested)
		if !ok || ep.MinVersion != tt.want || !ep.Authorize {
			t.Errorf("%s@%s: got %s ok=%v", tt.name, tt.requested, ep.MinVersion, ok)
		}
	}
	if _, ok := reg.Resolve("reports.create", v(22)); !ok {
		t.Error("reports must resolve below 2.23 like the Python reference")
	}
	if _, ok := reg.Resolve("reports.share", v(34)); ok {
		t.Error("reports.share is disabled in the reference implementation")
	}
	ep, _ := reg.Resolve("reports.get_tags", v(30))
	wantErr(t, ep.Handler(context.Background(), &model.Request{Identity: &model.Identity{CompanyID: "co"}}), 500, 100, "database")

	withEvents := registry.New()
	if err := RegisterService(withEvents, &Service{Events: &fakeEvents{}}); err != nil {
		t.Fatal(err)
	}
	if len(withEvents.List()) != len(reg.List()) {
		t.Fatal("event aware registration must register the same endpoints")
	}
}
