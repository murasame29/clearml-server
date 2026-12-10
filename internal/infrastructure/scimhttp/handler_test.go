package scimhttp_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/auth"
	authc "github.com/clearml/clearml-server/internal/application/auth/contract"
	"github.com/clearml/clearml-server/internal/application/identity"
	"github.com/clearml/clearml-server/internal/application/identity/identitytest"
	"github.com/clearml/clearml-server/internal/application/scim"
	infra "github.com/clearml/clearml-server/internal/infrastructure/auth"
	"github.com/clearml/clearml-server/internal/infrastructure/scimhttp"
)

const (
	company = "c1"
	secret  = "synthetic-scim-token"
	root    = "/api/scim/v2"
)

type env struct {
	t    *testing.T
	mem  *infra.Memory
	gate *identity.Gate
	srv  *httptest.Server
	now  time.Time
}

func newEnv(t *testing.T, roles identity.RoleMapping) *env {
	t.Helper()
	e := &env{t: t, now: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	clock := func() time.Time { return e.now }
	mem := infra.NewMemory()
	mem.Now = clock
	mem.Companies[company] = &authc.Company{ID: company, Name: "Acme"}
	e.mem = mem
	store := identitytest.New(clock)
	e.gate = &identity.Gate{Store: store, Now: clock}
	creator := &auth.Service{Users: mem, Companies: mem.CompanyStore(), Backend: mem.BackendStore(), Settings: authc.Settings{ServerVersion: "9.9.9-test"}}
	svc := &identity.Service{
		Identities: store, Groups: store.Groups(), Users: mem, Backend: mem.BackendStore(), Creator: creator, Gate: e.gate,
		Settings: identity.Settings{DefaultRole: "user", SCIMRoles: roles},
	}
	h := &scimhttp.Handler{Service: &scim.Service{Identity: svc, MaxResults: 50}, Tokens: []scimhttp.Token{scimhttp.NewToken("okta", secret, company)}}
	mux := http.NewServeMux()
	mux.Handle("/api"+scimhttp.PathPrefix+"/", h)
	e.srv = httptest.NewServer(mux)
	t.Cleanup(e.srv.Close)
	return e
}

type reply struct {
	status int
	header http.Header
	body   map[string]any
}

func (e *env) do(method, path string, body any) reply {
	e.t.Helper()
	var rd *strings.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = strings.NewReader(string(raw))
	} else {
		rd = strings.NewReader("")
	}
	req, err := http.NewRequest(method, e.srv.URL+path, rd)
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set("Content-Type", "application/scim+json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	out := reply{status: resp.StatusCode, header: resp.Header}
	_ = json.NewDecoder(resp.Body).Decode(&out.body)
	return out
}

func (e *env) mustDo(method, path string, body any, want int) reply {
	e.t.Helper()
	r := e.do(method, path, body)
	if r.status != want {
		e.t.Fatalf("%s %s = %d %v, want %d", method, path, r.status, r.body, want)
	}
	return r
}

func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }

// entraUser is the body Microsoft Entra ID sends when it provisions a user.
func entraUser(name string) map[string]any {
	return map[string]any{
		"schemas":     []string{scim.SchemaUser},
		"externalId":  "ext-" + name,
		"userName":    name,
		"active":      true,
		"displayName": "Ada Lovelace",
		"meta":        map[string]any{"resourceType": "User"},
		"name":        map[string]any{"formatted": "Ada Lovelace", "familyName": "Lovelace", "givenName": "Ada"},
		"emails":      []any{map[string]any{"primary": true, "type": "work", "value": name}},
		"roles":       []any{},
	}
}

func filterPath(res, expr string, extra ...string) string {
	q := url.Values{"filter": {expr}}
	for i := 0; i+1 < len(extra); i += 2 {
		q.Set(extra[i], extra[i+1])
	}
	return root + "/" + res + "?" + q.Encode()
}

func total(r reply) int { n, _ := r.body["totalResults"].(float64); return int(n) }

func TestAuthentication(t *testing.T) {
	e := newEnv(t, nil)
	req, _ := http.NewRequest(http.MethodGet, e.srv.URL+root+"/Users", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("WWW-Authenticate") == "" {
		t.Fatalf("status = %d, want 401 with WWW-Authenticate", resp.StatusCode)
	}
	req.Header.Set("Authorization", "Bearer wrong")
	resp2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a wrong token got %d", resp2.StatusCode)
	}
}

func TestDiscovery(t *testing.T) {
	e := newEnv(t, nil)
	cfg := e.mustDo(http.MethodGet, root+"/ServiceProviderConfig", nil, 200)
	if cfg.body["patch"].(map[string]any)["supported"] != true || cfg.body["etag"].(map[string]any)["supported"] != false {
		t.Fatalf("unexpected config %v", cfg.body)
	}
	if got := e.mustDo(http.MethodGet, root+"/ResourceTypes", nil, 200); total(got) != 2 {
		t.Fatalf("resource types = %v", got.body)
	}
	if got := e.mustDo(http.MethodGet, root+"/Schemas/"+scim.SchemaUser, nil, 200); str(got.body, "name") != "User" {
		t.Fatalf("schema = %v", got.body)
	}
	if ct := cfg.header.Get("Content-Type"); ct != "application/scim+json" {
		t.Fatalf("content type = %q", ct)
	}
}

func TestEntraUserLifecycle(t *testing.T) {
	e := newEnv(t, nil)
	ctx := context.Background()
	// Entra first probes for an existing user with a filter.
	probe := filterPath("Users", `userName eq "ada@example.com"`)
	if got := e.mustDo(http.MethodGet, probe, nil, 200); total(got) != 0 {
		t.Fatalf("probe = %v", got.body)
	}
	created := e.mustDo(http.MethodPost, root+"/Users", entraUser("ada@example.com"), 201)
	id := str(created.body, "id")
	if id == "" || created.header.Get("Location") != e.srv.URL+root+"/Users/"+id {
		t.Fatalf("created = %v, location %q", created.body, created.header.Get("Location"))
	}
	if created.body["active"] != true || str(created.body, "externalId") != "ext-ada@example.com" {
		t.Fatalf("created = %v", created.body)
	}
	if got := e.mustDo(http.MethodGet, probe, nil, 200); total(got) != 1 {
		t.Fatalf("lookup after create = %v", got.body)
	}
	if got := e.mustDo(http.MethodGet, filterPath("Users", `externalId eq "ext-ada@example.com"`), nil, 200); total(got) != 1 {
		t.Fatalf("externalId lookup = %v", got.body)
	}
	e.mustDo(http.MethodPost, root+"/Users", entraUser("ADA@example.com"), 409)

	// Entra changes attributes with replace operations and sends booleans as strings.
	patch := map[string]any{"schemas": []string{scim.SchemaPatchOp}, "Operations": []any{
		map[string]any{"op": "Replace", "path": "displayName", "value": "Ada King"},
		map[string]any{"op": "Replace", "path": "name.givenName", "value": "Augusta"},
		map[string]any{"op": "Replace", "path": `emails[type eq "work"].value`, "value": "ada.king@example.com"},
	}}
	got := e.mustDo(http.MethodPatch, root+"/Users/"+id, patch, 200)
	if str(got.body, "displayName") != "Ada King" || str(got.body["name"].(map[string]any), "givenName") != "Augusta" ||
		got.body["emails"].([]any)[0].(map[string]any)["value"] != "ada.king@example.com" {
		t.Fatalf("patched = %v", got.body)
	}

	if _, _, err := e.mem.AddCredential(ctx, id, company, authc.Credential{Key: "K", Secret: "S"}); err != nil {
		t.Fatal(err)
	}
	deactivate := map[string]any{"schemas": []string{scim.SchemaPatchOp}, "Operations": []any{
		map[string]any{"op": "Replace", "path": "active", "value": "False"},
	}}
	got = e.mustDo(http.MethodPatch, root+"/Users/"+id, deactivate, 200)
	if got.body["active"] != false {
		t.Fatalf("deactivated = %v", got.body)
	}
	if access, _ := e.gate.Check(ctx, id); access.Active || access.NotBefore.IsZero() {
		t.Fatalf("the gate must block the user: %+v", access)
	}
	if au, _ := e.mem.Get(ctx, id, company); len(au.Credentials) != 1 {
		t.Fatal("API keys must survive deactivation")
	}
	if got := e.mustDo(http.MethodGet, filterPath("Users", "active eq false"), nil, 200); total(got) != 1 {
		t.Fatalf("active filter = %v", got.body)
	}

	e.mustDo(http.MethodDelete, root+"/Users/"+id, nil, 204)
	e.mustDo(http.MethodGet, root+"/Users/"+id, nil, 404)
	e.mustDo(http.MethodDelete, root+"/Users/"+id, nil, 404)
	if got := e.mustDo(http.MethodGet, root+"/Users", nil, 200); total(got) != 0 {
		t.Fatalf("deleted users must not be listed: %v", got.body)
	}
}

func TestOktaPatchWithoutPath(t *testing.T) {
	e := newEnv(t, nil)
	created := e.mustDo(http.MethodPost, root+"/Users", map[string]any{
		"schemas": []string{scim.SchemaUser}, "userName": "grace@example.com", "active": true,
		"name":   map[string]any{"givenName": "Grace", "familyName": "Hopper"},
		"emails": []any{map[string]any{"primary": true, "value": "grace@example.com", "type": "work"}},
	}, 201)
	id := str(created.body, "id")
	off := map[string]any{"schemas": []string{scim.SchemaPatchOp}, "Operations": []any{
		map[string]any{"op": "replace", "value": map[string]any{"active": false}},
	}}
	if got := e.mustDo(http.MethodPatch, root+"/Users/"+id, off, 200); got.body["active"] != false {
		t.Fatalf("got %v", got.body)
	}
	on := map[string]any{"schemas": []string{scim.SchemaPatchOp}, "Operations": []any{
		map[string]any{"op": "replace", "value": map[string]any{"active": true, "name": map[string]any{"givenName": "Amazing"}}},
	}}
	got := e.mustDo(http.MethodPatch, root+"/Users/"+id, on, 200)
	if got.body["active"] != true || str(got.body["name"].(map[string]any), "givenName") != "Amazing" {
		t.Fatalf("got %v", got.body)
	}
}

func TestPatchValidation(t *testing.T) {
	e := newEnv(t, nil)
	created := e.mustDo(http.MethodPost, root+"/Users", entraUser("ada@example.com"), 201)
	id := str(created.body, "id")
	bad := map[string]any{"schemas": []string{scim.SchemaPatchOp}, "Operations": []any{
		map[string]any{"op": "replace", "path": "displayName", "value": "Changed"},
		map[string]any{"op": "remove", "path": "userName"},
	}}
	r := e.mustDo(http.MethodPatch, root+"/Users/"+id, bad, 400)
	if str(r.body, "scimType") != "mutability" || r.body["status"] != "400" {
		t.Fatalf("error = %v", r.body)
	}
	if got := e.mustDo(http.MethodGet, root+"/Users/"+id, nil, 200); str(got.body, "displayName") != "Ada Lovelace" {
		t.Fatal("a failing PATCH must change nothing")
	}
	e.mustDo(http.MethodPatch, root+"/Users/"+id, map[string]any{"Operations": []any{}}, 400)
	e.mustDo(http.MethodPatch, root+"/Users/"+id, map[string]any{"Operations": []any{map[string]any{"op": "move"}}}, 400)
	e.mustDo(http.MethodPatch, root+"/Users/"+id, map[string]any{"Operations": []any{map[string]any{"op": "add", "path": "emails[", "value": "x"}}}, 400)
	// Attributes that ClearML does not support are ignored, as IdPs send many of them.
	ok := map[string]any{"Operations": []any{map[string]any{"op": "add", "path": "title", "value": "Countess"}}}
	e.mustDo(http.MethodPatch, root+"/Users/"+id, ok, 200)
}

func TestPutReplacesAttributes(t *testing.T) {
	e := newEnv(t, nil)
	created := e.mustDo(http.MethodPost, root+"/Users", entraUser("ada@example.com"), 201)
	id := str(created.body, "id")
	body := map[string]any{"userName": "ada@example.com", "displayName": "Only Name", "active": true}
	got := e.mustDo(http.MethodPut, root+"/Users/"+id, body, 200)
	if str(got.body, "displayName") != "Only Name" || got.body["externalId"] != nil {
		t.Fatalf("got %v", got.body)
	}
	if _, has := got.body["name"]; has {
		t.Fatalf("a PUT must clear the omitted name: %v", got.body)
	}
	e.mustDo(http.MethodPut, root+"/Users/"+id, map[string]any{"displayName": "no userName"}, 400)
	e.mustDo(http.MethodPut, root+"/Users/missing", body, 404)
}

func TestListPagingAndFilters(t *testing.T) {
	e := newEnv(t, nil)
	for _, n := range []string{"carol@example.com", "alice@example.com", "bob@example.org"} {
		e.mustDo(http.MethodPost, root+"/Users", map[string]any{"userName": n, "emails": []any{map[string]any{"value": n, "type": "work"}}}, 201)
	}
	page := e.mustDo(http.MethodGet, root+"/Users?startIndex=2&count=1", nil, 200)
	res := page.body["Resources"].([]any)
	if total(page) != 3 || len(res) != 1 || str(res[0].(map[string]any), "userName") != "bob@example.org" || page.body["startIndex"].(float64) != 2 {
		t.Fatalf("page = %v", page.body)
	}
	if got := e.mustDo(http.MethodGet, root+"/Users?count=0", nil, 200); total(got) != 3 || len(got.body["Resources"].([]any)) != 0 {
		t.Fatalf("count=0 = %v", got.body)
	}
	for expr, want := range map[string]int{
		`userName sw "a"`:                                                  1,
		`userName ew "example.com"`:                                        2,
		`userName co "OB"`:                                                 1,
		`emails.value eq "bob@example.org"`:                                1,
		`emails[type eq "work" and value co "carol"]`:                      1,
		`userName eq "alice@example.com" or userName eq "bob@example.org"`: 2,
		`not (userName co "example.com")`:                                  1,
		`userName pr`:                                                      3,
		`active eq true and userName ne "carol@example.com"`:               2,
		`meta.lastModified gt "2000-01-01T00:00:00Z"`:                      3,
		`id eq "does-not-exist"`:                                           0,
	} {
		if got := e.mustDo(http.MethodGet, filterPath("Users", expr), nil, 200); total(got) != want {
			t.Errorf("filter %q matched %d, want %d", expr, total(got), want)
		}
	}
	e.mustDo(http.MethodGet, filterPath("Users", `userName eq `), nil, 400)
	r := e.mustDo(http.MethodGet, filterPath("Users", `userName bogus "x"`), nil, 400)
	if str(r.body, "scimType") != "invalidFilter" {
		t.Fatalf("error = %v", r.body)
	}
	e.mustDo(http.MethodGet, root+"/Users?count=abc", nil, 400)
}

func TestGroupsAndRoleMapping(t *testing.T) {
	mapping, err := identity.NewRoleMapping(map[string]string{"ClearML-Admins": "admin"})
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, mapping)
	ctx := context.Background()
	a := str(e.mustDo(http.MethodPost, root+"/Users", entraUser("a@example.com"), 201).body, "id")
	b := str(e.mustDo(http.MethodPost, root+"/Users", entraUser("b@example.com"), 201).body, "id")
	role := func(id string) string { u, _ := e.mem.Get(ctx, id, company); return u.Role }

	group := e.mustDo(http.MethodPost, root+"/Groups", map[string]any{
		"schemas": []string{scim.SchemaGroup}, "displayName": "ClearML-Admins", "externalId": "g1",
		"members": []any{map[string]any{"value": a}},
	}, 201)
	gid := str(group.body, "id")
	if role(a) != "admin" || role(b) != "user" {
		t.Fatalf("roles after create = %s, %s", role(a), role(b))
	}
	e.mustDo(http.MethodPost, root+"/Groups", map[string]any{"displayName": "clearml-admins"}, 409)
	e.mustDo(http.MethodPost, root+"/Groups", map[string]any{"displayName": "ghost", "members": []any{map[string]any{"value": "nobody"}}}, 400)

	// Entra adds and removes members with these three shapes.
	add := map[string]any{"schemas": []string{scim.SchemaPatchOp}, "Operations": []any{
		map[string]any{"op": "Add", "path": "members", "value": []any{map[string]any{"value": b}}},
	}}
	got := e.mustDo(http.MethodPatch, root+"/Groups/"+gid, add, 200)
	if len(got.body["members"].([]any)) != 2 || role(b) != "admin" {
		t.Fatalf("after add: %v, role %s", got.body, role(b))
	}
	if u := e.mustDo(http.MethodGet, root+"/Users/"+b, nil, 200); len(u.body["groups"].([]any)) != 1 {
		t.Fatalf("a user lists its groups: %v", u.body)
	}
	rm := map[string]any{"Operations": []any{map[string]any{"op": "Remove", "path": `members[value eq "` + a + `"]`}}}
	e.mustDo(http.MethodPatch, root+"/Groups/"+gid, rm, 200)
	if role(a) != "user" || role(b) != "admin" {
		t.Fatalf("roles after remove = %s, %s", role(a), role(b))
	}
	rm2 := map[string]any{"Operations": []any{map[string]any{"op": "Remove", "path": "members", "value": []any{map[string]any{"value": b}}}}}
	e.mustDo(http.MethodPatch, root+"/Groups/"+gid, rm2, 200)
	if role(b) != "user" {
		t.Fatalf("role after the second remove = %s", role(b))
	}
	repl := map[string]any{"Operations": []any{map[string]any{"op": "Replace", "path": "members", "value": []any{map[string]any{"value": a}, map[string]any{"value": b}}}}}
	e.mustDo(http.MethodPatch, root+"/Groups/"+gid, repl, 200)
	if role(a) != "admin" || role(b) != "admin" {
		t.Fatal("replace must grant the role to every member")
	}
	if got := e.mustDo(http.MethodGet, filterPath("Groups", `displayName eq "CLEARML-admins"`), nil, 200); total(got) != 1 {
		t.Fatalf("group filter = %v", got.body)
	}
	if got := e.mustDo(http.MethodGet, filterPath("Groups", `members.value eq "`+b+`"`), nil, 200); total(got) != 1 {
		t.Fatalf("members filter = %v", got.body)
	}
	e.mustDo(http.MethodDelete, root+"/Groups/"+gid, nil, 204)
	if role(a) != "user" || role(b) != "user" {
		t.Fatal("deleting the group must drop the granted role")
	}
	e.mustDo(http.MethodGet, root+"/Groups/"+gid, nil, 404)
}

// Request shapes follow https://developer.okta.com/docs/api/openapi/okta-scim/guides/scim-20 (Group Push and AIW apps).
func TestOktaGroupPush(t *testing.T) {
	mapping, err := identity.NewRoleMapping(map[string]string{"ClearML Admins": "admin"})
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, mapping)
	ctx := context.Background()
	role := func(id string) string { u, _ := e.mem.Get(ctx, id, company); return u.Role }
	a := str(e.mustDo(http.MethodPost, root+"/Users", entraUser("a@example.com"), 201).body, "id")
	b := str(e.mustDo(http.MethodPost, root+"/Users", entraUser("b@example.com"), 201).body, "id")

	e.mustDo(http.MethodGet, root+"/Groups?startIndex=1&count=100", nil, 200)
	gid := str(e.mustDo(http.MethodPost, root+"/Groups", map[string]any{
		"schemas": []string{scim.SchemaGroup}, "displayName": "Test SCIMv2", "members": []any{},
	}, 201).body, "id")
	if got := e.mustDo(http.MethodGet, filterPath("Groups", `displayName eq "Test SCIMv2"`, "startIndex", "1", "count", "100"), nil, 200); total(got) != 1 {
		t.Fatalf("lookup by name = %v", got.body)
	}

	// Okta renames with a path-less replace that repeats the id.
	rename := map[string]any{"schemas": []string{scim.SchemaPatchOp}, "Operations": []any{
		map[string]any{"op": "replace", "value": map[string]any{"id": gid, "displayName": "ClearML Admins"}},
	}}
	if got := e.mustDo(http.MethodPatch, root+"/Groups/"+gid, rename, 200); str(got.body, "displayName") != "ClearML Admins" {
		t.Fatalf("renamed = %v", got.body)
	}
	members := func(ids ...string) []any {
		out := make([]any, 0, len(ids))
		for _, id := range ids {
			out = append(out, map[string]any{"value": id, "display": id + "@example.com"})
		}
		return out
	}
	addA := map[string]any{"schemas": []string{scim.SchemaPatchOp}, "Operations": []any{
		map[string]any{"op": "add", "path": "members", "value": members(a)},
	}}
	e.mustDo(http.MethodPatch, root+"/Groups/"+gid, addA, 200)
	if role(a) != "admin" {
		t.Fatalf("role after add = %s", role(a))
	}
	// One request removes a member and adds another.
	swap := map[string]any{"schemas": []string{scim.SchemaPatchOp}, "Operations": []any{
		map[string]any{"op": "remove", "path": `members[value eq "` + a + `"]`},
		map[string]any{"op": "add", "path": "members", "value": members(b)},
	}}
	e.mustDo(http.MethodPatch, root+"/Groups/"+gid, swap, 200)
	if role(a) != "user" || role(b) != "admin" {
		t.Fatalf("roles after swap = %s, %s", role(a), role(b))
	}
	// AIW apps send the whole group with PUT.
	put := map[string]any{"schemas": []string{scim.SchemaGroup}, "displayName": "ClearML Admins", "members": members(a, b)}
	if got := e.mustDo(http.MethodPut, root+"/Groups/"+gid, put, 200); len(got.body["members"].([]any)) != 2 {
		t.Fatalf("put = %v", got.body)
	}
	if role(a) != "admin" || role(b) != "admin" {
		t.Fatal("put must grant the role to every member")
	}
	e.mustDo(http.MethodDelete, root+"/Groups/"+gid, nil, 204)
	if role(a) != "user" || role(b) != "user" {
		t.Fatal("deleting the group must drop the role")
	}
}

func TestOktaAIWDeactivatesWithPut(t *testing.T) {
	e := newEnv(t, nil)
	body := map[string]any{
		"schemas": []string{scim.SchemaUser}, "userName": "test.user@okta.local", "active": true,
		"name":   map[string]any{"givenName": "Test", "familyName": "User"},
		"emails": []any{map[string]any{"primary": true, "value": "test.user@okta.local", "type": "work", "display": "test.user@okta.local"}},
		"groups": []any{}, "meta": map[string]any{"resourceType": "User"},
	}
	id := str(e.mustDo(http.MethodPost, root+"/Users", body, 201).body, "id")
	body["id"], body["active"] = id, false
	if got := e.mustDo(http.MethodPut, root+"/Users/"+id, body, 200); got.body["active"] != false {
		t.Fatalf("put = %v", got.body)
	}
	if access, _ := e.gate.Check(context.Background(), id); access.Active {
		t.Fatal("a PUT with active=false must block the user")
	}
}

func TestUnknownRoutes(t *testing.T) {
	e := newEnv(t, nil)
	e.mustDo(http.MethodGet, root+"/Bulk", nil, 404)
	e.mustDo(http.MethodDelete, root+"/Users", nil, 405)
	e.mustDo(http.MethodPost, root+"/ServiceProviderConfig", nil, 405)
}

func TestForwardedHeadersAreIgnoredByDefault(t *testing.T) {
	e := newEnv(t, nil)
	req, _ := http.NewRequest(http.MethodGet, e.srv.URL+"/api"+scimhttp.PathPrefix+"/ServiceProviderConfig", nil)
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set("X-Forwarded-Host", "evil.example")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if strings.Contains(string(raw), "evil.example") {
		t.Fatalf("X-Forwarded-Host leaked into links: %s", raw)
	}
}
