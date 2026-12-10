package user

import (
	"context"
	"encoding/json"
	contract "github.com/clearml/clearml-server/internal/application/auth/contract"
	"reflect"
	"testing"

	"github.com/clearml/clearml-server/internal/application/registry"
	infra "github.com/clearml/clearml-server/internal/infrastructure/auth"
	"github.com/clearml/clearml-server/internal/model"
)

var latest = model.Version{Major: 2, Minor: 35}

type env struct {
	mem *infra.Memory
	reg *registry.Registry
}

func newEnv(t *testing.T) *env {
	t.Helper()
	mem := infra.NewMemory()
	mem.Companies["c1"] = &contract.Company{ID: "c1", Name: "Acme"}
	mem.Companies["c2"] = &contract.Company{ID: "c2", Name: "Other"}
	mem.Users["u1"] = &contract.User{ID: "u1", Name: "Bob", Company: "c1", Role: contract.RoleUser}
	mem.Backend["u1"] = &contract.BackendUser{ID: "u1", Company: "c1", Name: "Bob", GivenName: "Robert"}
	mem.Backend["u2"] = &contract.BackendUser{ID: "u2", Company: "c1", Name: "Alice"}
	mem.Backend["u3"] = &contract.BackendUser{ID: "u3", Company: "c2", Name: "Carol"}
	svc := &Service{
		Backend: mem.BackendStore(), Auth: mem, Companies: mem.CompanyStore(), ServerVersion: "9.9.9-test",
		MaxDownloadRows: 123,
	}
	reg := registry.New()
	if err := registerWith(reg, svc); err != nil {
		t.Fatal(err)
	}
	return &env{mem: mem, reg: reg}
}

func (e *env) call(t *testing.T, name string, v model.Version, id *model.Identity, data map[string]any) *model.Response {
	t.Helper()
	ep, ok := e.reg.Resolve(name, v)
	if !ok {
		t.Fatalf("endpoint %s not found", name)
	}
	return ep.Handler(context.Background(), &model.Request{EndpointName: name, Identity: id, Data: data})
}

func me() *model.Identity {
	return &model.Identity{UserID: "u1", CompanyID: "c1", Role: contract.RoleUser}
}

func asMap(t *testing.T, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("data is %T, want map", v)
	}
	return m
}

func TestRegisterWithNilClients(t *testing.T) {
	reg := registry.New()
	if err := RegisterWithService(reg, &Service{}); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, ep := range reg.List() {
		counts[ep.Name]++
	}
	want := map[string]int{
		"users.get_by_id": 1, "users.get_all_ex": 2, "users.get_all": 1, "users.get_current_user": 4,
		"users.create": 1, "users.delete": 1, "users.update": 1, "users.get_preferences": 1, "users.set_preferences": 2,
	}
	if !reflect.DeepEqual(counts, want) {
		t.Fatalf("registered %v, want %v", counts, want)
	}
}

func TestGetByID(t *testing.T) {
	e := newEnv(t)
	resp := e.call(t, "users.get_by_id", latest, me(), map[string]any{"user": "u2"})
	user := asMap(t, asMap(t, resp.Data)["user"])
	if resp.Code != 200 || user["name"] != "Alice" || user["id"] != "u2" {
		t.Fatalf("resp = %+v", resp)
	}
	if resp := e.call(t, "users.get_by_id", latest, me(), map[string]any{"user": "u3"}); resp.Code != 400 || resp.Subcode != 301 {
		t.Fatalf("other company resp = %+v", resp)
	}
	sys := &model.Identity{UserID: "s", CompanyID: "c1", Role: contract.RoleSystem}
	if resp := e.call(t, "users.get_by_id", latest, sys, map[string]any{"user": "u3"}); resp.Code != 200 {
		t.Fatalf("system resp = %+v", resp)
	}
}

func TestGetAllAndEx(t *testing.T) {
	e := newEnv(t)
	resp := e.call(t, "users.get_all", latest, me(), map[string]any{})
	users := asMap(t, resp.Data)["users"].([]map[string]any)
	if len(users) != 2 || users[0]["company"] != "c1" {
		t.Fatalf("get_all = %+v", users)
	}
	resp = e.call(t, "users.get_all_ex", model.Version{Major: 2, Minor: 1}, me(), map[string]any{"id": []any{"u2"}})
	users = asMap(t, resp.Data)["users"].([]map[string]any)
	if len(users) != 1 || !reflect.DeepEqual(users[0]["company"], map[string]any{"id": "c1"}) {
		t.Fatalf("get_all_ex = %+v", users)
	}
	resp = e.call(t, "users.get_all_ex", latest, me(), map[string]any{"only_fields": []any{"name", "company.name"}})
	users = asMap(t, resp.Data)["users"].([]map[string]any)
	if !reflect.DeepEqual(users[0]["company"], map[string]any{"id": "c1", "name": "Acme"}) {
		t.Fatalf("joined company = %+v", users[0])
	}
	if resp := e.call(t, "users.get_all", latest, me(), map[string]any{"page": json.Number("0"), "page_size": json.Number("0")}); resp.Code != 400 {
		t.Fatalf("bad page_size resp = %+v", resp)
	}
}

func TestGetAllExActiveInProjects(t *testing.T) {
	e := newEnv(t)
	e.mem.ActiveUsers = []string{"u2"}
	resp := e.call(t, "users.get_all_ex", latest, me(), map[string]any{"active_in_projects": []any{"p1"}})
	users := asMap(t, resp.Data)["users"].([]map[string]any)
	if len(users) != 1 || users[0]["id"] != "u2" {
		t.Fatalf("users = %+v", users)
	}
	e.mem.ActiveUsers = nil
	resp = e.call(t, "users.get_all_ex", latest, me(), map[string]any{"active_in_projects": []any{"p1"}})
	if got := asMap(t, resp.Data)["users"].([]any); len(got) != 0 {
		t.Fatalf("users = %+v", got)
	}
}

func TestGetCurrentUser(t *testing.T) {
	e := newEnv(t)
	resp := e.call(t, "users.get_current_user", latest, me(), nil)
	data := asMap(t, resp.Data)
	user := asMap(t, data["user"])
	if user["role"] != contract.RoleUser || user["name"] != "Bob" || !reflect.DeepEqual(user["company"], map[string]any{"id": "c1", "name": "Acme"}) {
		t.Fatalf("user = %+v", user)
	}
	if asMap(t, data["settings"])["max_download_items"] != int64(123) || data["getting_started"] == nil {
		t.Fatalf("data = %+v", data)
	}
	if _, ok := data["rbac"]; ok {
		t.Fatalf("rbac must be absent while RBAC is off: %+v", data)
	}
	ghost := &model.Identity{UserID: "ghost", CompanyID: "c1", Role: contract.RoleUser}
	if resp := e.call(t, "users.get_current_user", latest, ghost, nil); resp.Code != 400 || resp.Subcode != 300 {
		t.Fatalf("ghost resp = %+v", resp)
	}
}

func TestGetCurrentUserReportsRBAC(t *testing.T) {
	mem := infra.NewMemory()
	mem.Companies["c1"] = &contract.Company{ID: "c1", Name: "Acme"}
	mem.Users["u1"] = &contract.User{ID: "u1", Name: "Bob", Company: "c1", Role: contract.RoleUser}
	mem.Backend["u1"] = &contract.BackendUser{ID: "u1", Company: "c1", Name: "Bob"}
	svc := &Service{Backend: mem.BackendStore(), Auth: mem, Companies: mem.CompanyStore(), RBACEnabled: true}
	out, err := svc.Current(context.Background(), me())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out["rbac"], map[string]any{"enabled": true}) {
		t.Fatalf("rbac = %+v", out["rbac"])
	}
}

func TestCreateAndDelete(t *testing.T) {
	e := newEnv(t)
	sys := &model.Identity{UserID: "s", CompanyID: "c1", Role: contract.RoleSystem}
	data := map[string]any{"id": "n1", "name": "New", "company": "c1", "avatar": "a.png"}
	if resp := e.call(t, "users.create", latest, sys, data); resp.Code != 200 {
		t.Fatalf("create resp = %+v", resp)
	}
	b := e.mem.Backend["n1"]
	if b == nil || b.Avatar != "a.png" || b.CreatedInVersion != "9.9.9-test" || b.Created == nil {
		t.Fatalf("backend user = %+v", b)
	}
	if resp := e.call(t, "users.create", latest, sys, data); resp.Code != 400 || resp.Subcode != 302 {
		t.Fatalf("duplicate resp = %+v", resp)
	}
	if resp := e.call(t, "users.delete", latest, sys, map[string]any{"user": "n1"}); resp.Code != 200 {
		t.Fatalf("delete resp = %+v", resp)
	}
	if resp := e.call(t, "users.delete", latest, sys, map[string]any{"user": "n1"}); resp.Code != 400 || resp.Subcode != 301 {
		t.Fatalf("delete again resp = %+v", resp)
	}
	for _, ep := range e.reg.List() {
		if (ep.Name == "users.create" || ep.Name == "users.delete") && len(ep.AllowedRoles) != 2 {
			t.Errorf("%s roles = %v", ep.Name, ep.AllowedRoles)
		}
	}
}

func TestUpdate(t *testing.T) {
	e := newEnv(t)
	resp := e.call(t, "users.update", latest, me(), map[string]any{"user": "u1", "name": "Bobby", "avatar": "ignored"})
	data := asMap(t, resp.Data)
	if data["updated"] != int64(1) || !reflect.DeepEqual(data["fields"], map[string]any{"name": "Bobby"}) {
		t.Fatalf("resp = %+v", resp)
	}
	if e.mem.Backend["u1"].Name != "Bobby" || e.mem.Users["u1"].Name != "Bobby" || e.mem.Backend["u1"].Avatar != "" {
		t.Fatal("update not applied to both databases")
	}
	resp = e.call(t, "users.update", latest, me(), map[string]any{"user": "u1", "avatar": "x"})
	if asMap(t, resp.Data)["updated"] != int64(0) {
		t.Fatalf("no-op resp = %+v", resp)
	}
	if resp := e.call(t, "users.update", latest, me(), map[string]any{"name": "x"}); resp.Code != 400 {
		t.Fatalf("missing user resp = %+v", resp)
	}
}

func TestPreferences(t *testing.T) {
	e := newEnv(t)
	set := func(prefs map[string]any, extra ...bool) *model.Response {
		data := map[string]any{"preferences": prefs}
		if len(extra) > 0 {
			data["return_updated"] = extra[0]
		}
		return e.call(t, "users.set_preferences", latest, me(), data)
	}

	resp := set(map[string]any{"a.b": json.Number("1"), "c": map[string]any{"d": "x"}})
	data := asMap(t, resp.Data)
	want := map[string]any{"a": map[string]any{"b": json.Number("1")}, "c": map[string]any{"d": "x"}}
	if data["updated"] != int64(1) || !reflect.DeepEqual(asMap(t, data["fields"])["preferences"], want) {
		t.Fatalf("resp = %+v", resp)
	}

	got := asMap(t, e.call(t, "users.get_preferences", latest, me(), nil).Data)["preferences"]
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("preferences = %#v", got)
	}

	if data := asMap(t, set(map[string]any{"a.b": json.Number("1")}).Data); data["updated"] != int64(0) {
		t.Fatalf("unchanged update = %+v", data)
	}
	if data := asMap(t, set(map[string]any{"a.b": json.Number("2")}, false).Data); data["updated"] != int64(1) || len(asMap(t, data["fields"])) != 0 {
		t.Fatalf("return_updated=false = %+v", data)
	}
}

func TestPreferencesInvalid(t *testing.T) {
	e := newEnv(t)
	tests := []struct {
		name     string
		prefs    map[string]any
		wantCode int
		wantSub  int
	}{
		{"dollar key", map[string]any{"$bad": "x"}, 400, 16},
		{"nested dot", map[string]any{"a": map[string]any{"b.c": "x"}}, 400, 16},
		{"nested dollar", map[string]any{"a": map[string]any{"$x": "x"}}, 400, 16},
		{"empty segment", map[string]any{"a..b": "x"}, 400, 305},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := e.call(t, "users.set_preferences", latest, me(), map[string]any{"preferences": tt.prefs})
			if resp.Code != tt.wantCode || resp.Subcode != tt.wantSub {
				t.Fatalf("resp = %+v", resp)
			}
		})
	}
	e.call(t, "users.set_preferences", latest, me(), map[string]any{"preferences": map[string]any{"leaf": "v"}})
	if resp := e.call(t, "users.set_preferences", latest, me(), map[string]any{"preferences": map[string]any{"leaf.child": "v"}}); resp.Subcode != 305 {
		t.Fatalf("conflicting path resp = %+v", resp)
	}
	if resp := e.call(t, "users.set_preferences", latest, me(), map[string]any{}); resp.Code != 400 || resp.Subcode != 12 {
		t.Fatalf("missing preferences resp = %+v", resp)
	}
}
