package organization

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/registry"
	"github.com/clearml/clearml-server/internal/model"
)

type fakeRepo struct {
	mu         sync.Mutex
	tags       map[string]map[string][]string
	tagFilter  map[string][]any
	users      []map[string]any
	counts     map[string]int
	countErr   map[string]error
	countCalls []map[string]any
	selected   []string
	selUsers   []string
	selReq     []string
	pages      [][]map[string]any
	getCalls   []map[string]any
	basenames  map[string]string
	workParams []any
	workRes    map[string]any
	// seen records the Denied received by the latest call of each method.
	seen map[string]Denied
}

func (f *fakeRepo) see(method string, d Denied) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.seen == nil {
		f.seen = map[string]Denied{}
	}
	f.seen[method] = d
}

func (f *fakeRepo) Tags(_ context.Context, _, entity string, includeSystem bool, filter map[string][]any, denied Denied) (map[string][]string, error) {
	f.see("Tags", denied)
	f.tagFilter = filter
	t := f.tags[entity]
	out := map[string][]string{"tags": t["tags"]}
	if includeSystem {
		out["system_tags"] = t["system_tags"]
	}
	return out, nil
}

func (f *fakeRepo) Users(context.Context, string) ([]map[string]any, error) { return f.users, nil }

func (f *fakeRepo) Count(_ context.Context, entity, _ string, data map[string]any, _, hide bool, limit int, denied Denied) (int, error) {
	f.see("Count", denied)
	f.mu.Lock()
	defer f.mu.Unlock()
	d := CopyMap(data)
	d["_entity"], d["_hide"], d["_limit"] = entity, hide, limit
	f.countCalls = append(f.countCalls, d)
	if err := f.countErr[entity+":"+asStr(data["type"])]; err != nil {
		return 0, err
	}
	return f.counts[entity+":"+asStr(data["type"])], nil
}

func asStr(v any) string { s, _ := v.(string); return s }

func (f *fakeRepo) ProjectsWithSelectedChildren(_ context.Context, _ string, users, ids []string, _ bool, denied Denied) ([]string, error) {
	f.see("ProjectsWithSelectedChildren", denied)
	f.selUsers, f.selReq = users, ids
	return f.selected, nil
}

func (f *fakeRepo) GetMany(_ context.Context, _, _ string, params map[string]any, _ bool, denied Denied) ([]map[string]any, error) {
	f.see("GetMany", denied)
	f.getCalls = append(f.getCalls, CopyMap(params))
	page, _ := toInt(params["page"])
	if page < len(f.pages) {
		return f.pages[page], nil
	}
	return nil, nil
}

func toInt(v any) (int, bool) { i, ok := v.(int); return i, ok }

func (f *fakeRepo) ProjectBasename(_ context.Context, id string) (string, bool, error) {
	n, ok := f.basenames[id]
	return n, ok, nil
}

func (f *fakeRepo) Workloads(_ context.Context, _ string, ids []string, from, to string, dev bool, bk, uf []string, denied Denied) (map[string]any, error) {
	f.see("Workloads", denied)
	f.workParams = []any{ids, from, to, dev, bk, uf}
	return f.workRes, nil
}

type fakeKV struct{ data map[string][]byte }

func (k *fakeKV) SetEx(_ context.Context, key string, _ time.Duration, v []byte) error {
	if k.data == nil {
		k.data = map[string][]byte{}
	}
	k.data[key] = v
	return nil
}

func (k *fakeKV) Get(_ context.Context, key string) ([]byte, bool, error) {
	v, ok := k.data[key]
	return v, ok, nil
}

func newService(repo *fakeRepo) (*Service, *fakeKV) {
	kv := &fakeKV{}
	s := NewService(repo, kv, DefaultConfig())
	s.NewID = func() string { return "prep1" }
	return s, kv
}

func call(t *testing.T, h model.Handler, data map[string]any) *model.Response {
	t.Helper()
	return h(context.Background(), &model.Request{
		Data:     data,
		Identity: &model.Identity{CompanyID: "co", UserID: "u", CompanyName: "Acme"},
	})
}

func jsonRoundTrip(t *testing.T, v any) map[string]any {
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

func TestGetTagsMergesAndSorts(t *testing.T) {
	repo := &fakeRepo{tags: map[string]map[string][]string{
		"model": {"tags": {"b", "a"}, "system_tags": {"s2"}},
		"task":  {"tags": {"c", "a"}, "system_tags": {"s1", "s2"}},
	}}
	s, _ := newService(repo)
	resp := call(t, s.handle(s.GetTags), map[string]any{
		"include_system": true,
		"filter":         map[string]any{"tags": []any{"a", nil}},
	})
	if resp.Code != 200 {
		t.Fatalf("resp = %+v", resp)
	}
	want := map[string]any{"tags": []string{"a", "b", "c"}, "system_tags": []string{"s1", "s2"}}
	if !reflect.DeepEqual(resp.Data, want) {
		t.Fatalf("data = %#v", resp.Data)
	}
	if !reflect.DeepEqual(repo.tagFilter, map[string][]any{"tags": {"a", nil}}) {
		t.Fatalf("filter = %#v", repo.tagFilter)
	}
	resp = call(t, s.handle(s.GetTags), map[string]any{"filter": map[string]any{"tags": []any{1.0}}})
	if resp.Code != 400 || resp.Subcode != 12 {
		t.Fatalf("expected validation error, got %+v", resp)
	}
}

func TestGetUserCompanies(t *testing.T) {
	repo := &fakeRepo{users: []map[string]any{
		{"id": "2", "name": "zed", "avatar": nil}, {"id": "1", "name": "amy", "avatar": "a.png"},
	}}
	s, _ := newService(repo)
	resp := call(t, s.handle(s.GetUserCompanies), map[string]any{})
	company := resp.Data.(map[string]any)["companies"].([]any)[0].(map[string]any)
	if company["id"] != "co" || company["name"] != "Acme" || company["allocated"] != 2 {
		t.Fatalf("company = %#v", company)
	}
	owners := company["owners"].([]map[string]any)
	if owners[0]["name"] != "amy" || owners[1]["name"] != "zed" {
		t.Fatalf("owners not sorted: %#v", owners)
	}
}

func TestHandlersRequireIdentityAndRepo(t *testing.T) {
	s, _ := newService(&fakeRepo{})
	resp := s.handle(s.GetTags)(context.Background(), &model.Request{})
	if resp.Code != 401 {
		t.Fatalf("expected 401, got %+v", resp)
	}
	empty := NewService(nil, nil, DefaultConfig())
	resp = call(t, empty.handle(empty.GetTags), nil)
	if resp.Code != 500 || resp.Subcode != 100 {
		t.Fatalf("expected data error, got %+v", resp)
	}
}

func TestGetEntitiesCount(t *testing.T) {
	for _, workers := range []int{0, 4} {
		repo := &fakeRepo{
			counts:   map[string]int{"project:": 3, "task:": 5, "task:report": 2, "model:": 7},
			countErr: map[string]error{"task:controller": errors.New("boom")},
		}
		s, _ := newService(repo)
		s.Config.MaxEntitiesCountConcurrency = workers
		resp := call(t, s.handle(s.GetEntitiesCount), map[string]any{
			"projects": map[string]any{}, "tasks": map[string]any{"name": "x"}, "models": map[string]any{},
			"reports": map[string]any{}, "pipeline_runs": map[string]any{}, "limit": 10.0,
		})
		got := resp.Data.(map[string]any)
		if got["projects"] != 3 || got["tasks"] != 5 || got["models"] != 7 || got["reports"] != 2 {
			t.Fatalf("workers=%d counts = %#v", workers, got)
		}
		errs := got["errors"].(map[string]any)
		if errs["pipeline_runs"] != "boom" || len(errs) != 1 {
			t.Fatalf("errors = %#v", errs)
		}
		hidden := map[string]bool{}
		for _, c := range repo.countCalls {
			hidden[asStr(c["_entity"])+":"+asStr(c["type"])] = c["_hide"].(bool)
			if c["_limit"] != 10 {
				t.Fatalf("limit not passed: %#v", c)
			}
		}
		if !hidden["project:"] || !hidden["task:"] || hidden["task:report"] || hidden["model:"] {
			t.Fatalf("hidden flags = %v", hidden)
		}
	}
}

func TestGetEntitiesCountActiveUsers(t *testing.T) {
	repo := &fakeRepo{counts: map[string]int{"task:": 1}, selected: []string{"p1", "p2"}}
	s, _ := newService(repo)
	call(t, s.handle(s.GetEntitiesCount), map[string]any{
		"tasks": map[string]any{}, "active_users": []any{"u1"}, "projects": map[string]any{"id": "p1"},
	})
	if !reflect.DeepEqual(repo.selUsers, []string{"u1"}) || !reflect.DeepEqual(repo.selReq, []string{"p1"}) {
		t.Fatalf("selection args = %v %v", repo.selUsers, repo.selReq)
	}
	var taskCall, projCall map[string]any
	for _, c := range repo.countCalls {
		if c["_entity"] == "task" {
			taskCall = c
		} else {
			projCall = c
		}
	}
	if !reflect.DeepEqual(taskCall["user"], []any{"u1"}) {
		t.Fatalf("task user filter = %#v", taskCall["user"])
	}
	if !reflect.DeepEqual(projCall["id"], []any{"p1", "p2"}) {
		t.Fatalf("project id filter = %#v", projCall["id"])
	}

	repo = &fakeRepo{selected: nil}
	s, _ = newService(repo)
	resp := call(t, s.handle(s.GetEntitiesCount), map[string]any{"active_users": []any{"u1"}, "projects": map[string]any{}})
	if resp.Data.(map[string]any)["projects"] != 0 || len(repo.countCalls) != 0 {
		t.Fatalf("no projects must give 0 without counting: %+v %v", resp.Data, repo.countCalls)
	}

	resp = call(t, s.handle(s.GetEntitiesCount), map[string]any{"tasks": "bad"})
	if resp.Code != 400 {
		t.Fatalf("expected validation error, got %+v", resp)
	}
}

func prepareBody() map[string]any {
	return map[string]any{
		"entity_type": "task",
		"only_fields": []any{"name", "status"},
		"project":     []any{"p1"},
		"field_mappings": []any{
			map[string]any{"field": "name", "name": "Name"},
			map[string]any{"field": "status", "values": []any{map[string]any{"key": "created", "value": "New"}}},
			map[string]any{"field": "hyperparams.Args.lr%2E1.value", "name": "LR"},
			map[string]any{"field": "project"},
		},
	}
}

func TestPrepareDownloadValidation(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(m map[string]any)
		msg    string
	}{
		{"duplicate names", func(m map[string]any) {
			m["field_mappings"] = []any{map[string]any{"field": "a"}, map[string]any{"field": "b", "name": "a"}}
		}, "Field_name appears more than once in field_mappings: a"},
		{"duplicate value keys", func(m map[string]any) {
			m["field_mappings"] = []any{map[string]any{"field": "a", "values": []any{
				map[string]any{"key": 1.0, "value": "x"}, map[string]any{"key": 1.0, "value": "y"}}}}
		}, "Value key appears more than once in field_mappings: 1.0"},
		{"bad entity", func(m map[string]any) { m["entity_type"] = "queue" }, "is not one of task, model"},
		{"missing entity", func(m map[string]any) { delete(m, "entity_type") }, "Unsupported entity type: None"},
		{"empty only fields", func(m map[string]any) { m["only_fields"] = []any{} }, "only_fields"},
		{"no mappings", func(m map[string]any) { m["field_mappings"] = []any{} }, "field_mappings"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := newService(&fakeRepo{})
			body := prepareBody()
			tt.mutate(body)
			resp := call(t, s.handle(s.PrepareDownloadForGetAll), body)
			if resp.Code != 400 || resp.Subcode != 12 || !strings.Contains(resp.Message, tt.msg) {
				t.Fatalf("resp = %+v", resp)
			}
		})
	}
}

func TestPrepareAndDownload(t *testing.T) {
	repo := &fakeRepo{
		basenames: map[string]string{"p1": "My Project"},
		pages: [][]map[string]any{{
			{"id": "t1", "name": "=evil", "status": "created", "project": map[string]any{"id": "p1"},
				"hyperparams": map[string]any{"Args": map[string]any{"lr.1": map[string]any{"value": 0.5}}}},
			{"id": "t2", "name": `say "hi", ok`, "status": "published", "project": map[string]any{}},
		}},
	}
	s, kv := newService(repo)
	resp := call(t, s.handle(s.PrepareDownloadForGetAll), prepareBody())
	if resp.Code != 200 || resp.Data.(map[string]any)["prepare_id"] != "prep1" {
		t.Fatalf("prepare resp = %+v", resp)
	}
	if len(repo.getCalls) != 1 || repo.getCalls[0]["page"] != 0 || repo.getCalls[0]["page_size"] != 1 {
		t.Fatalf("validation fetch = %#v", repo.getCalls)
	}
	if _, ok := kv.data[downloadKeyPrefix+"prep1"]; !ok {
		t.Fatal("request not stored")
	}
	repo.getCalls = nil

	resp = call(t, s.handle(s.DownloadForGetAll), map[string]any{"prepare_id": "prep1"})
	if resp.Code != 200 || resp.ContentType != "text/csv" {
		t.Fatalf("download resp = %+v", resp)
	}
	if got := resp.Headers.Get("Content-Disposition"); got != `attachment; filename="clearml-My Project-tasks.csv"` {
		t.Fatalf("disposition = %q", got)
	}
	want := "\ufeff" + `"Name","status","LR","project"` + "\r\n" +
		`"'=evil","New","0.5","p1"` + "\r\n" +
		`"say ""hi"", ok","published","",""` + "\r\n"
	if string(resp.RawData) != want {
		t.Fatalf("csv =\n%q\nwant\n%q", resp.RawData, want)
	}
	if len(repo.getCalls) != 2 || repo.getCalls[1]["page"] != 1 {
		t.Fatalf("expected second empty page fetch, got %#v", repo.getCalls)
	}
}

func TestDownloadEmptyResultAndErrors(t *testing.T) {
	repo := &fakeRepo{}
	s, kv := newService(repo)
	call(t, s.handle(s.PrepareDownloadForGetAll), prepareBody())
	resp := call(t, s.handle(s.DownloadForGetAll), map[string]any{"prepare_id": "prep1"})
	if string(resp.RawData) != `Name,status,LR,project`+"\r\n" {
		t.Fatalf("empty csv = %q", resp.RawData)
	}

	resp = call(t, s.handle(s.DownloadForGetAll), map[string]any{"prepare_id": "nope"})
	if resp.Code != 400 || resp.Subcode != 10 || !strings.Contains(resp.Message, "prepare ID not found") {
		t.Fatalf("resp = %+v", resp)
	}

	kv.data[downloadKeyPrefix+"bad"] = []byte(`{"entity_type":"task"}`)
	resp = call(t, s.handle(s.DownloadForGetAll), map[string]any{"prepare_id": "bad"})
	if resp.Code != 500 || resp.Subcode != 100 || !strings.Contains(resp.Message, "failed parsing prepared data") {
		t.Fatalf("resp = %+v", resp)
	}
}

func TestDownloadPagesAndLimits(t *testing.T) {
	var page0, page1 []map[string]any
	for range 2 {
		page0 = append(page0, map[string]any{"name": "a"})
	}
	page1 = append(page1, map[string]any{"name": "b"})
	repo := &fakeRepo{pages: [][]map[string]any{page0, page1}}
	s, _ := newService(repo)
	s.Config.DownloadBatchSize = 2
	s.Config.MaxDownloadItems = 3
	body := map[string]any{
		"entity_type": "model", "only_fields": []any{"name"},
		"field_mappings": []any{map[string]any{"field": "name"}},
		"scroll_id":      "x", "start": 1.0,
	}
	call(t, s.handle(s.PrepareDownloadForGetAll), body)
	repo.getCalls = nil
	resp := call(t, s.handle(s.DownloadForGetAll), map[string]any{"prepare_id": "prep1"})
	if got := strings.Count(string(resp.RawData), "\r\n"); got != 4 {
		t.Fatalf("expected header and 3 rows, got %q", resp.RawData)
	}
	if len(repo.getCalls) != 2 || repo.getCalls[1]["page_size"] != 1 {
		t.Fatalf("second page must be capped by remaining items: %#v", repo.getCalls)
	}
	for _, c := range repo.getCalls {
		if _, ok := c["scroll_id"]; ok {
			t.Fatalf("scroll params must be removed: %#v", c)
		}
	}
	if !strings.HasSuffix(resp.Headers.Get("Content-Disposition"), `clearml-models.csv"`) {
		t.Fatalf("disposition = %q", resp.Headers.Get("Content-Disposition"))
	}
}

func TestPyStr(t *testing.T) {
	tests := []struct {
		in   any
		want string
	}{
		{nil, "None"}, {true, "True"}, {1.0, "1.0"}, {0.25, "0.25"}, {int32(3), "3"}, {int64(4), "4"},
		{[]any{"a", 1.0, nil}, "['a', 1.0, None]"}, {map[string]any{"k": true}, "{'k': True}"}, {"txt", "txt"},
	}
	for _, tt := range tests {
		if got := pyStr(tt.in); got != tt.want {
			t.Errorf("pyStr(%#v) = %q, want %q", tt.in, got, tt.want)
		}
	}
	if canonKey(1.0) != canonKey(int64(1)) || canonKey(true) != canonKey(1.0) || canonKey("1") == canonKey(1.0) {
		t.Error("canonKey must follow Python equality")
	}
}

func TestSanitizeCSV(t *testing.T) {
	for in, want := range map[string]string{"=1": "'=1", "+x": "'+x", "-x": "'-x", "@x": "'@x", "\tx": "'\tx", "ok": "ok", "": ""} {
		if got := sanitizeCSV(in); got != want {
			t.Errorf("sanitizeCSV(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGetProjectWorkloads(t *testing.T) {
	repo := &fakeRepo{workRes: map[string]any{"projects": map[string]any{}}}
	s, _ := newService(repo)
	resp := call(t, s.handle(s.GetProjectWorkloads), map[string]any{
		"projects": []any{"p"}, "from_date": "2024-01-01", "to_date": "2024-01-02",
		"include_development": true, "breakdown_keys": []any{"user"}, "usage_fields": []any{"cpu_usage"},
	})
	if resp.Code != 200 || !reflect.DeepEqual(resp.Data, repo.workRes) {
		t.Fatalf("resp = %+v", resp)
	}
	want := []any{[]string{"p"}, "2024-01-01", "2024-01-02", true, []string{"user"}, []string{"cpu_usage"}}
	if !reflect.DeepEqual(repo.workParams, want) {
		t.Fatalf("params = %#v", repo.workParams)
	}
	bad := []map[string]any{
		{"projects": []any{}, "from_date": "a", "to_date": "b"},
		{"projects": []any{"p"}, "to_date": "b"},
		{"projects": []any{"p"}, "from_date": "a", "to_date": "b", "breakdown_keys": []any{"zzz"}},
		{"projects": []any{"p"}, "from_date": "a", "to_date": "b", "usage_fields": []any{"zzz"}},
	}
	for i, b := range bad {
		if resp := call(t, s.handle(s.GetProjectWorkloads), b); resp.Code != 400 {
			t.Fatalf("case %d: expected 400, got %+v", i, resp)
		}
	}
}

func TestRegistration(t *testing.T) {
	reg := registry.New()
	if err := RegisterService(reg, NewService(nil, nil, DefaultConfig())); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name      string
		requested model.Version
		want      model.Version
	}{
		{"organization.get_tags", model.Version{Major: 2, Minor: 30}, model.Version{Major: 2, Minor: 8}},
		{"organization.get_user_companies", model.Version{Major: 2, Minor: 12}, model.Version{Major: 2, Minor: 12}},
		{"organization.get_entities_count", model.Version{Major: 2, Minor: 21}, model.Version{Major: 2, Minor: 20}},
		{"organization.get_entities_count", model.Version{Major: 2, Minor: 33}, model.Version{Major: 2, Minor: 33}},
		{"organization.get_entities_count", model.Version{Major: 2, Minor: 35}, model.Version{Major: 2, Minor: 34}},
		{"organization.prepare_download_for_get_all", model.Version{Major: 2, Minor: 26}, model.Version{Major: 2, Minor: 26}},
		{"organization.download_for_get_all", model.Version{Major: 2, Minor: 26}, model.Version{Major: 2, Minor: 26}},
		{"organization.get_project_workloads", model.Version{Major: 2, Minor: 34}, model.Version{Major: 2, Minor: 34}},
	}
	for _, tt := range tests {
		ep, ok := reg.Resolve(tt.name, tt.requested)
		if !ok || ep.MinVersion != tt.want || !ep.Authorize {
			t.Errorf("%s@%s: got %+v ok=%v", tt.name, tt.requested, ep.MinVersion, ok)
		}
	}
	if _, ok := reg.Resolve("organization.get_tags", model.Version{Major: 2, Minor: 7}); !ok {
		t.Error("get_tags must resolve below 2.8 like the Python reference")
	}
	if _, ok := reg.Resolve("organization.get_project_workloads", model.Version{Major: 2, Minor: 33}); !ok {
		t.Error("workloads must resolve below 2.34 like the Python reference")
	}

	ep, _ := reg.Resolve("organization.get_tags", model.Version{Major: 2, Minor: 30})
	resp := ep.Handler(context.Background(), &model.Request{Identity: &model.Identity{CompanyID: "co"}})
	if resp.Code != 500 || resp.Subcode != 100 {
		t.Fatalf("handler without database must fail at call time, got %+v", resp)
	}
}

type fakeMemberships struct {
	list []Membership
	err  error
}

func (f fakeMemberships) Memberships(context.Context, string) ([]Membership, error) {
	return f.list, f.err
}

func TestGetUserCompaniesListsAllCompanies(t *testing.T) {
	repo := &fakeRepo{users: []map[string]any{{"id": "1", "name": "amy"}}}
	s, _ := newService(repo)
	s.Memberships = fakeMemberships{list: []Membership{
		{CompanyID: "co", Name: "stale", UserID: "u", Role: "user"},
		{CompanyID: "co2", Name: "Beta", UserID: "u2", Role: "admin"},
	}}
	resp := call(t, s.handle(s.GetUserCompanies), map[string]any{})
	list := resp.Data.(map[string]any)["companies"].([]any)
	if len(list) != 2 {
		t.Fatalf("companies = %#v", list)
	}
	cur, other := list[0].(map[string]any), list[1].(map[string]any)
	if cur["id"] != "co" || cur["name"] != "Acme" || cur["current"] != true || cur["user_id"] != "u" || cur["role"] != "user" {
		t.Fatalf("current = %#v: the caller's own company name comes from the token", cur)
	}
	if other["id"] != "co2" || other["name"] != "Beta" || other["current"] != false || other["user_id"] != "u2" || other["role"] != "admin" {
		t.Fatalf("other = %#v", other)
	}
}

func TestGetUserCompaniesWithoutMembershipsIsUnchanged(t *testing.T) {
	s, _ := newService(&fakeRepo{})
	s.Memberships = fakeMemberships{}
	resp := call(t, s.handle(s.GetUserCompanies), map[string]any{})
	company := resp.Data.(map[string]any)["companies"].([]any)[0].(map[string]any)
	for _, key := range []string{"user_id", "role", "current"} {
		if _, ok := company[key]; ok {
			t.Fatalf("%s must not appear for a user without a multi-company identity: %#v", key, company)
		}
	}
}
