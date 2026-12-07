package taskread

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/clearml/clearml-server/internal/application/registry"
	"github.com/clearml/clearml-server/internal/application/taskread/contract"
	"github.com/clearml/clearml-server/internal/model"
)

type fakeRepo struct {
	tasks       map[string]contract.Document
	order       []string
	listReq     contract.ListRequest
	listResult  contract.ListResult
	types       []string
	configNames map[string][]string
	children    []string
	findOnly    []string
	typesArgs   []string
	namesSkip   bool
	deniedSeen  [][]string
}

func (f *fakeRepo) FindTasksByID(_ context.Context, _ string, denied []string, ids []string, _ bool, only []string) ([]contract.Document, error) {
	f.findOnly = only
	f.deniedSeen = append(f.deniedSeen, denied)
	var out []contract.Document
	for _, id := range f.order {
		for _, want := range ids {
			if id == want {
				out = append(out, f.tasks[id])
			}
		}
	}
	if len(out) != len(ids) {
		return nil, contract.InvalidTaskID(ids)
	}
	return out, nil
}

func (f *fakeRepo) ListTasks(_ context.Context, req contract.ListRequest) (contract.ListResult, error) {
	f.listReq = req
	return f.listResult, nil
}

func (f *fakeRepo) TaskTypes(_ context.Context, _ string, denied []string, projects []string) ([]string, error) {
	f.typesArgs = projects
	f.deniedSeen = append(f.deniedSeen, denied)
	return f.types, nil
}

func (f *fakeRepo) ConfigurationNames(_ context.Context, _ string, denied []string, _ []string, skipEmpty bool) (map[string][]string, error) {
	f.namesSkip = skipEmpty
	f.deniedSeen = append(f.deniedSeen, denied)
	return f.configNames, nil
}

func (f *fakeRepo) ProjectsWithChildren(_ context.Context, ids []string) ([]string, error) {
	return append(append([]string(nil), ids...), f.children...), nil
}

func newTestRegistry(t *testing.T, repo contract.Repository) *registry.Registry {
	t.Helper()
	reg := registry.New()
	if err := RegisterWithRepository(reg, nil, repo); err != nil {
		t.Fatalf("register: %v", err)
	}
	return reg
}

func call(t *testing.T, reg *registry.Registry, name string, version string, data map[string]any) *model.Response {
	t.Helper()
	ver, err := model.ParseVersion(version)
	if err != nil {
		t.Fatal(err)
	}
	ep, ok := reg.Resolve(name, ver)
	if !ok {
		t.Fatalf("endpoint %s not resolved at %s", name, version)
	}
	return ep.Handler(context.Background(), &model.Request{
		EndpointName:     name,
		Data:             data,
		Identity:         &model.Identity{CompanyID: "c1"},
		RequestedVersion: ver,
		ActualVersion:    ep.MinVersion,
	})
}

func TestRegistrationVersions(t *testing.T) {
	reg := newTestRegistry(t, &fakeRepo{})
	want := map[string][]string{
		"tasks.get_by_id":               {"2.1"},
		"tasks.get_by_id_ex":            {"2.11"},
		"tasks.get_all_ex":              {"2.1", "2.13", "2.14", "2.15", "2.23", "2.27"},
		"tasks.get_all":                 {"2.1", "2.14", "2.15", "2.26"},
		"tasks.get_types":               {"2.8"},
		"tasks.get_hyper_params":        {"2.9"},
		"tasks.get_configurations":      {"2.9"},
		"tasks.get_configuration_names": {"2.9"},
	}
	got := map[string][]string{}
	for _, ep := range reg.List() {
		if !ep.Authorize {
			t.Errorf("%s must require authorization", ep.Name)
		}
		got[ep.Name] = append(got[ep.Name], ep.MinVersion.String())
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("registered endpoints = %v, want %v", got, want)
	}
}

func TestRegistrationWithNilDatabases(t *testing.T) {
	reg := registry.New()
	if err := RegisterWithRepository(reg, nil, nil); err != nil {
		t.Fatalf("Register with nil clients: %v", err)
	}
	resp := call(t, reg, "tasks.get_types", "2.20", nil)
	if resp.Code != 500 || resp.Subcode != 102 {
		t.Fatalf("nil repository response = %d/%d, want 500/102", resp.Code, resp.Subcode)
	}
}

func TestGetByIDConformsOldClients(t *testing.T) {
	task := contract.Document{
		"id":          "t1",
		"tags":        []any{"b", "a"},
		"system_tags": []any{"z"},
		"models": map[string]any{
			"input":  []any{map[string]any{"name": "in", "model": "m1"}, map[string]any{"name": "in2", "model": "m2"}},
			"output": []any{map[string]any{"name": "o1", "model": "m3"}, map[string]any{"name": "o2", "model": "m4"}},
		},
		"container": map[string]any{"image": "img", "arguments": "--x"},
		"hyperparams": map[string]any{
			"Args": map[string]any{
				"p":     map[string]any{"section": "Args", "name": "p", "value": "1", "type": "legacy"},
				"q%2Ex": map[string]any{"section": "Args", "name": "q.x", "value": "2"},
			},
			"TF_DEFINE": map[string]any{
				"tf": map[string]any{"section": "TF_DEFINE", "name": "tf", "value": "3", "type": "legacy"},
			},
		},
		"configuration": map[string]any{
			"cfg": map[string]any{"name": "cfg", "value": "v", "type": "legacy"},
		},
		"execution": map[string]any{
			"artifacts": map[string]any{
				"h2": map[string]any{"key": "b"},
				"h1": map[string]any{"key": "a"},
			},
		},
	}
	repo := &fakeRepo{tasks: map[string]contract.Document{"t1": task}, order: []string{"t1"}}
	reg := newTestRegistry(t, repo)

	resp := call(t, reg, "tasks.get_by_id", "2.1", map[string]any{"task": "t1"})
	if resp.Code != 200 {
		t.Fatalf("response: %+v", resp)
	}
	got := resp.Data.(map[string]any)["task"].(map[string]any)

	if !reflect.DeepEqual(got["tags"], []any{"a", "b", "z"}) {
		t.Errorf("tags merged and sorted for <2.3: %v", got["tags"])
	}
	if !reflect.DeepEqual(got["system_tags"], []any{"z"}) {
		t.Errorf("system_tags: %v", got["system_tags"])
	}
	exec := got["execution"].(map[string]any)
	if exec["model"] != "m1" {
		t.Errorf("execution.model = %v, want first input model", exec["model"])
	}
	if got["output"].(map[string]any)["model"] != "m4" {
		t.Errorf("output.model = %v, want last output model", got["output"])
	}
	if exec["docker_cmd"] != "img --x" {
		t.Errorf("docker_cmd = %v", exec["docker_cmd"])
	}
	params := exec["parameters"].(map[string]any)
	if params["p"] != "1" || params["TF_DEFINE/tf"] != "3" || len(params) != 2 {
		t.Errorf("legacy parameters = %v", params)
	}
	if exec["model_desc"].(map[string]any)["cfg"] != "v" {
		t.Errorf("legacy model_desc = %v", exec["model_desc"])
	}
	hp := got["hyperparams"].(map[string]any)["Args"].(map[string]any)
	if _, ok := hp["q.x"]; !ok {
		t.Errorf("hyperparams keys not unescaped: %v", hp)
	}
	arts := exec["artifacts"].([]any)
	if arts[0].(map[string]any)["key"] != "a" || arts[1].(map[string]any)["key"] != "b" {
		t.Errorf("artifacts not sorted by key: %v", arts)
	}
}

func TestGetByIDModernClientKeepsLayout(t *testing.T) {
	task := contract.Document{
		"id":        "t1",
		"tags":      []any{"b", "a"},
		"models":    map[string]any{"input": []any{map[string]any{"model": "m1"}}},
		"container": map[string]any{"image": "img"},
		"hyperparams": map[string]any{"Args": map[string]any{"p": map[string]any{
			"section": "Args", "name": "p", "value": "1", "type": "legacy"}}},
	}
	repo := &fakeRepo{tasks: map[string]contract.Document{"t1": task}, order: []string{"t1"}}
	reg := newTestRegistry(t, repo)
	resp := call(t, reg, "tasks.get_by_id", "2.20", map[string]any{"task": "t1"})
	got := resp.Data.(map[string]any)["task"].(map[string]any)
	if _, ok := got["execution"]; ok {
		t.Errorf("no legacy execution fields expected for 2.20: %v", got["execution"])
	}
	if !reflect.DeepEqual(got["tags"], []any{"a", "b"}) {
		t.Errorf("tags: %v", got["tags"])
	}
}

func TestGetByIDErrors(t *testing.T) {
	repo := &fakeRepo{tasks: map[string]contract.Document{}, order: nil}
	reg := newTestRegistry(t, repo)

	tests := []struct {
		name    string
		data    map[string]any
		code    int
		subcode int
		msg     string
	}{
		{"missing field", map[string]any{}, 400, 12, "validation error (data must contain ['task'] properties)"},
		{"wrong type", map[string]any{"task": 5.0}, 400, 12, "validation error (data.task must be string)"},
		{"unknown task", map[string]any{"task": "nope"}, 400, 101, "invalid task id: ids=(nope)"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp := call(t, reg, "tasks.get_by_id", "2.1", tc.data)
			if resp.Code != tc.code || resp.Subcode != tc.subcode || resp.Message != tc.msg {
				t.Fatalf("got %d/%d %q, want %d/%d %q", resp.Code, resp.Subcode, resp.Message, tc.code, tc.subcode, tc.msg)
			}
		})
	}
}

func TestGetAllExBuildsListRequest(t *testing.T) {
	repo := &fakeRepo{
		children: []string{"child"},
		listResult: contract.ListResult{
			Tasks:    []contract.Document{{"id": "t1", "tags": []any{"b", "a"}}},
			ScrollID: "scroll1",
		},
	}
	reg := newTestRegistry(t, repo)
	resp := call(t, reg, "tasks.get_all_ex", "2.27", map[string]any{
		"project":             []any{"p1"},
		"include_subprojects": true,
		"only_fields":         []any{"id", "execution.parameters.lr"},
		"order_by":            []any{"-execution.parameters.lr"},
		"allow_public":        false,
		"page":                1.0,
		"page_size":           10.0,
	})
	if resp.Code != 200 {
		t.Fatalf("response: %+v", resp)
	}
	req := repo.listReq
	if req.Company != "c1" || req.AllowPublic || !req.Join || !req.ExcludeHidden {
		t.Errorf("list request flags: %+v", req)
	}
	if !reflect.DeepEqual(req.Params["project"], []any{"p1", "child"}) {
		t.Errorf("project not expanded with children: %v", req.Params["project"])
	}
	if _, ok := req.Params["include_subprojects"]; ok {
		t.Errorf("include_subprojects must be consumed")
	}
	if !reflect.DeepEqual(req.Params["projection"], []any{"id", "hyperparams.Args.lr"}) {
		t.Errorf("projection: %v", req.Params["projection"])
	}
	if _, ok := req.Params["only_fields"]; ok {
		t.Errorf("only_fields must be replaced by projection")
	}
	if !reflect.DeepEqual(req.Params["order_by"], []any{"-hyperparams.Args.lr.value"}) {
		t.Errorf("order_by: %v", req.Params["order_by"])
	}
	data := resp.Data.(map[string]any)
	if data["scroll_id"] != "scroll1" {
		t.Errorf("scroll_id = %v", data["scroll_id"])
	}
	tasks := data["tasks"].([]contract.Document)
	if !reflect.DeepEqual(tasks[0]["tags"], []any{"a", "b"}) {
		t.Errorf("tags not sorted: %v", tasks[0]["tags"])
	}
}

func TestHiddenFilter(t *testing.T) {
	tests := []struct {
		name       string
		endpoint   string
		data       map[string]any
		wantHidden bool
		wantJoin   bool
	}{
		{"default excludes hidden", "tasks.get_all", map[string]any{}, true, false},
		{"search_hidden", "tasks.get_all", map[string]any{"search_hidden": true}, false, false},
		{"id filter", "tasks.get_all_ex", map[string]any{"id": []any{"t1"}}, false, true},
		{"empty id list", "tasks.get_all_ex", map[string]any{"id": []any{}}, true, true},
		{"by_id_ex never hides", "tasks.get_by_id_ex", map[string]any{"id": []any{"t1"}}, false, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepo{}
			reg := newTestRegistry(t, repo)
			resp := call(t, reg, tc.endpoint, "2.27", tc.data)
			if resp.Code != 200 {
				t.Fatalf("response: %+v", resp)
			}
			if repo.listReq.ExcludeHidden != tc.wantHidden || repo.listReq.Join != tc.wantJoin {
				t.Fatalf("ExcludeHidden=%v Join=%v, want %v %v", repo.listReq.ExcludeHidden, repo.listReq.Join, tc.wantHidden, tc.wantJoin)
			}
			if !repo.listReq.AllowPublic {
				t.Errorf("public tasks must be allowed")
			}
			if tasks, ok := resp.Data.(map[string]any)["tasks"].([]contract.Document); !ok || tasks == nil {
				t.Errorf("tasks must be an empty list, got %#v", resp.Data)
			}
		})
	}
}

func TestListValidation(t *testing.T) {
	reg := newTestRegistry(t, &fakeRepo{})
	tests := []struct {
		name     string
		endpoint string
		version  string
		data     map[string]any
		msg      string
	}{
		{"negative page", "tasks.get_all", "2.1", map[string]any{"page": -1.0}, "validation error (data.page must be bigger than or equal to 0)"},
		{"bad page_size", "tasks.get_all", "2.1", map[string]any{"page_size": 0.0}, "validation error (data.page_size must be bigger than or equal to 1)"},
		{"fractional page", "tasks.get_all", "2.1", map[string]any{"page": 1.5}, "validation error (data.page must be integer)"},
		{"bad status", "tasks.get_all", "2.1", map[string]any{"status": []any{"nope"}}, "validation error (data.status[0] must be one of ['created', 'queued', 'in_progress', 'stopped', 'publishing', 'published', 'closed', 'failed', 'completed', 'unknown'])"},
		{"order_by not array", "tasks.get_all_ex", "2.1", map[string]any{"order_by": "name"}, "validation error (data.order_by must be array)"},
		{"scroll size too small", "tasks.get_all", "2.15", map[string]any{"size": 0.0}, "validation error (data.size must be bigger than or equal to 1)"},
		{"allow_public not bool", "tasks.get_all_ex", "2.27", map[string]any{"allow_public": "yes"}, "validation error (data.allow_public must be boolean)"},
		{"missing id", "tasks.get_by_id_ex", "2.27", map[string]any{}, "missing required fields: missing=(id)"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp := call(t, reg, tc.endpoint, tc.version, tc.data)
			if resp.Code != 400 || resp.Message != tc.msg {
				t.Fatalf("got %d %q, want 400 %q", resp.Code, resp.Message, tc.msg)
			}
		})
	}
}

func TestVersionGatedProperties(t *testing.T) {
	reg := newTestRegistry(t, &fakeRepo{})
	// size is only part of the schema from 2.15, so 2.1 accepts any value.
	if resp := call(t, reg, "tasks.get_all", "2.1", map[string]any{"size": "x"}); resp.Code != 200 {
		t.Fatalf("2.1 must ignore the unknown size property: %+v", resp)
	}
	if resp := call(t, reg, "tasks.get_all", "2.15", map[string]any{"size": "x"}); resp.Code != 400 {
		t.Fatalf("2.15 must validate size: %+v", resp)
	}
}

func TestInvalidProjectionPath(t *testing.T) {
	reg := newTestRegistry(t, &fakeRepo{})
	resp := call(t, reg, "tasks.get_all", "2.20", map[string]any{"only_fields": []any{"hyperparams.a.b.c.d"}})
	want := "validation error (invalid task field): path=hyperparams.a.b.c.d"
	if resp.Code != 400 || resp.Message != want {
		t.Fatalf("got %d %q, want 400 %q", resp.Code, resp.Message, want)
	}
}

func TestGetTypes(t *testing.T) {
	repo := &fakeRepo{types: []string{"service", "training"}}
	reg := newTestRegistry(t, repo)
	resp := call(t, reg, "tasks.get_types", "2.8", map[string]any{"projects": []any{"p1", "p2"}})
	if resp.Code != 200 {
		t.Fatalf("response: %+v", resp)
	}
	if !reflect.DeepEqual(resp.Data.(map[string]any)["types"], []string{"service", "training"}) {
		t.Errorf("types: %v", resp.Data)
	}
	if !reflect.DeepEqual(repo.typesArgs, []string{"p1", "p2"}) {
		t.Errorf("projects: %v", repo.typesArgs)
	}
	if resp := call(t, reg, "tasks.get_types", "2.8", map[string]any{"projects": "p"}); resp.Code != 200 {
		t.Errorf("scalar projects must be accepted: %+v", resp)
	}
}

func TestGetHyperParamsSorted(t *testing.T) {
	repo := &fakeRepo{
		tasks: map[string]contract.Document{
			"t1": {"id": "t1", "hyperparams": map[string]any{
				"b": map[string]any{"z": map[string]any{"section": "b", "name": "z", "value": "1", "extra": "dropped"}},
				"a": map[string]any{
					"y": map[string]any{"section": "a", "name": "y", "value": "2", "type": "int"},
					"x": map[string]any{"section": "a", "name": "x", "value": "3", "description": "d"},
				},
			}},
			"t2": {"id": "t2"},
		},
		order: []string{"t1", "t2"},
	}
	reg := newTestRegistry(t, repo)
	resp := call(t, reg, "tasks.get_hyper_params", "2.9", map[string]any{"tasks": []any{"t1", "t2"}})
	if resp.Code != 200 {
		t.Fatalf("response: %+v", resp)
	}
	if !reflect.DeepEqual(repo.findOnly, []string{"id", "hyperparams"}) {
		t.Errorf("projection: %v", repo.findOnly)
	}
	params := resp.Data.(map[string]any)["params"].([]any)
	first := params[0].(map[string]any)
	if first["task"] != "t1" {
		t.Fatalf("first task: %v", first)
	}
	var names []string
	for _, p := range first["hyperparams"].([]any) {
		m := p.(map[string]any)
		names = append(names, m["section"].(string)+"/"+m["name"].(string))
		if _, ok := m["extra"]; ok {
			t.Errorf("unknown key leaked: %v", m)
		}
	}
	if !reflect.DeepEqual(names, []string{"a/x", "a/y", "b/z"}) {
		t.Errorf("order: %v", names)
	}
	if got := params[1].(map[string]any)["hyperparams"].([]any); len(got) != 0 {
		t.Errorf("task without hyperparams: %v", got)
	}
}

func TestGetHyperParamsValidation(t *testing.T) {
	reg := newTestRegistry(t, &fakeRepo{tasks: map[string]contract.Document{}})
	tests := []struct {
		name string
		data map[string]any
		msg  string
	}{
		{"missing", map[string]any{}, "validation error (data must contain ['tasks'] properties)"},
		{"not array", map[string]any{"tasks": "t"}, "validation error (value '[]' length is lower than allowed minimum '1'.)"},
		{"empty", map[string]any{"tasks": []any{}}, "validation error (value '[]' length is lower than allowed minimum '1'.)"},
		{"unknown task", map[string]any{"tasks": []any{"zz"}}, "invalid task id: ids=(zz)"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp := call(t, reg, "tasks.get_hyper_params", "2.9", tc.data)
			if resp.Code != 400 || resp.Message != tc.msg {
				t.Fatalf("got %d %q, want %q", resp.Code, resp.Message, tc.msg)
			}
		})
	}
}

func TestGetConfigurations(t *testing.T) {
	repo := &fakeRepo{
		tasks: map[string]contract.Document{
			"t1": {"id": "t1", "configuration": map[string]any{
				"b": map[string]any{"name": "b", "value": "2"},
				"a": map[string]any{"name": "a", "value": "1", "type": "yaml"},
			}},
		},
		order: []string{"t1"},
	}
	reg := newTestRegistry(t, repo)

	resp := call(t, reg, "tasks.get_configurations", "2.9", map[string]any{"tasks": []any{"t1"}, "names": []any{"a.b", "_x"}})
	if resp.Code != 200 {
		t.Fatalf("response: %+v", resp)
	}
	if !reflect.DeepEqual(repo.findOnly, []string{"id", "configuration.a%2Eb", "configuration.%_x"}) {
		t.Errorf("projection with escaped names: %v", repo.findOnly)
	}
	items := resp.Data.(map[string]any)["configurations"].([]any)[0].(map[string]any)["configuration"].([]any)
	if items[0].(map[string]any)["name"] != "a" || items[1].(map[string]any)["name"] != "b" {
		t.Errorf("not sorted by name: %v", items)
	}

	call(t, reg, "tasks.get_configurations", "2.9", map[string]any{"tasks": []any{"t1"}})
	if !reflect.DeepEqual(repo.findOnly, []string{"id", "configuration"}) {
		t.Errorf("projection without names: %v", repo.findOnly)
	}
	if resp := call(t, reg, "tasks.get_configurations", "2.9", map[string]any{"tasks": []any{"t1"}, "names": []any{" "}}); resp.Code != 400 || resp.Message != "validation error (Empty key is not allowed)" {
		t.Errorf("empty name: %+v", resp)
	}
}

func TestGetConfigurationNames(t *testing.T) {
	repo := &fakeRepo{configNames: map[string][]string{
		"t2": {"z"},
		"t1": {"%_b", "a%2Ec", "a"},
	}}
	reg := newTestRegistry(t, repo)
	resp := call(t, reg, "tasks.get_configuration_names", "2.9", map[string]any{"tasks": []any{"t1", "t2"}})
	if resp.Code != 200 {
		t.Fatalf("response: %+v", resp)
	}
	if !repo.namesSkip {
		t.Errorf("skip_empty must default to true")
	}
	want := []any{
		map[string]any{"task": "t1", "names": []string{"_b", "a", "a.c"}},
		map[string]any{"task": "t2", "names": []string{"z"}},
	}
	if got := resp.Data.(map[string]any)["configurations"]; !reflect.DeepEqual(got, want) {
		t.Errorf("configurations = %v, want %v", got, want)
	}
	call(t, reg, "tasks.get_configuration_names", "2.9", map[string]any{"tasks": []any{"t1"}, "skip_empty": false})
	if repo.namesSkip {
		t.Errorf("skip_empty=false must be forwarded")
	}
}

func TestKeyEscaping(t *testing.T) {
	tests := []struct{ in, escaped string }{
		{"plain", "plain"},
		{"a.b", "a%2Eb"},
		{"a$b", "a%24b"},
		{"a__b", "a%_%_b"},
		{"_lead", "%_lead"},
		{"100%", "100%%"},
		{"  trimmed ", "trimmed"},
	}
	for _, tc := range tests {
		got, err := escapeKey(tc.in)
		if err != nil || got != tc.escaped {
			t.Errorf("escapeKey(%q) = %q, %v; want %q", tc.in, got, err, tc.escaped)
		}
	}
	for _, in := range []string{"a.b", "x$y", "p__q", "_z", "50%", "%2E"} {
		e, err := escapeKey(in)
		if err != nil {
			t.Fatal(err)
		}
		if got := unescapeKey(e); got != in {
			t.Errorf("round trip %q -> %q -> %q", in, e, got)
		}
	}
	if _, err := escapeKey("   "); err == nil {
		t.Error("blank keys must be rejected")
	}
}

func TestEscapePaths(t *testing.T) {
	got, err := escapePaths([]string{
		"execution.parameters.lr", "-execution.parameters.x", "execution.model_desc.cfg",
		"execution.docker_cmd", "hyperparams.Args.a.b", "name",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"hyperparams.Args.lr", "-hyperparams.Args.x", "configuration.cfg",
		"container", "hyperparams.Args.a.b", "name",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("escapePaths = %v", got)
	}
	if _, err := escapePaths([]string{"hyperparams.a.b.c.d"}); err == nil {
		t.Error("five-part hyperparams paths must be rejected")
	}
	if _, err := escapePaths([]string{"configuration."}); err == nil {
		t.Error("empty key part must be rejected")
	}
}

func TestConformTagFieldsOldClients(t *testing.T) {
	d := map[string]any{"tags": []any{"archived", "mine", "Annotator"}}
	conformTagFields(model.Version{Major: 2, Minor: 1}, d)
	if !reflect.DeepEqual(d["system_tags"], []any{"archived", "Annotator"}) || !reflect.DeepEqual(d["tags"], []any{"mine"}) {
		t.Errorf("partitioned tags: %v", d)
	}
	d = map[string]any{"tags": []any{"archived"}}
	conformTagFields(model.Version{Major: 2, Minor: 3}, d)
	if _, ok := d["system_tags"]; ok {
		t.Errorf("2.3 clients are not upgraded: %v", d)
	}
}

func TestInternalErrorMapping(t *testing.T) {
	resp := toResponse(context.DeadlineExceeded)
	if resp.Code != 500 || resp.Subcode != 1 || !strings.Contains(resp.Message, "context deadline exceeded") {
		t.Fatalf("response: %+v", resp)
	}
}
