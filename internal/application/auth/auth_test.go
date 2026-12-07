package auth

import (
	"context"
	"encoding/json"
	contract "github.com/clearml/clearml-server/internal/application/auth/contract"
	"net/http"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/registry"
	infra "github.com/clearml/clearml-server/internal/infrastructure/auth"
	"github.com/clearml/clearml-server/internal/model"
)

var now = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

type env struct {
	mem *infra.Memory
	reg *registry.Registry
	svc *Service
}

func newEnv(t *testing.T) *env {
	t.Helper()
	mem := infra.NewMemory()
	mem.Companies["c1"] = &contract.Company{ID: "c1", Name: "Acme"}
	mem.Companies["c2"] = &contract.Company{ID: "c2", Name: "Other"}
	mem.Users["u1"] = &contract.User{ID: "u1", Name: "Bob", Company: "c1", Role: contract.RoleUser,
		Credentials: []contract.Credential{{Key: "K1", Secret: "S1", Label: "first"}}}
	mem.Users["a1"] = &contract.User{ID: "a1", Name: "Admin", Company: "c1", Role: contract.RoleAdmin}
	settings := contract.Settings{
		TokenSecret: "secret", DefaultExpirationSec: 3600, MaxExpirationSec: 7200, ServerVersion: "9.9.9-test",
		ProtectedCredentials: "apiserver,webserver", CookieSameSite: "Lax", CookieHTTPOnly: true,
	}
	clock := func() time.Time { return now }
	svc := &Service{
		Users: mem, Companies: mem.CompanyStore(), Backend: mem.BackendStore(), Settings: settings,
		Tokens:     &infra.Tokens{Settings: settings, Revocations: mem.RevocationStore(), APIVersion: "2.35", Now: clock},
		CookieName: "sess",
	}
	reg := registry.New()
	if err := registerWith(reg, svc); err != nil {
		t.Fatal(err)
	}
	return &env{mem: mem, reg: reg, svc: svc}
}

func (e *env) call(t *testing.T, name string, version model.Version, id *model.Identity, data map[string]any) *model.Response {
	t.Helper()
	ep, ok := e.reg.Resolve(name, version)
	if !ok {
		t.Fatalf("endpoint %s not found for %s", name, version)
	}
	return ep.Handler(context.Background(), &model.Request{EndpointName: name, Identity: id, Data: data, Headers: http.Header{}})
}

func ident(user, company, role string) *model.Identity {
	return &model.Identity{UserID: user, CompanyID: company, Role: role}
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
	want := map[string]int{
		"auth.login": 1, "auth.logout": 1, "auth.get_token_for_user": 1, "auth.validate_token": 1,
		"auth.create_user": 1, "auth.create_credentials": 2, "auth.get_credentials": 1,
		"auth.edit_credentials": 1, "auth.revoke_credentials": 1, "auth.edit_user": 1, "auth.fixed_users_mode": 1,
	}
	got := map[string]int{}
	for _, ep := range reg.List() {
		got[ep.Name]++
	}
	for name, n := range want {
		if got[name] != n {
			t.Errorf("%s registered %d times, want %d", name, got[name], n)
		}
	}
}

func TestLoginSetsCookie(t *testing.T) {
	e := newEnv(t)
	resp := e.call(t, "auth.login", model.Version{Major: 2, Minor: 35}, ident("u1", "c1", contract.RoleUser), map[string]any{"expiration_sec": json.Number("60")})
	if resp.Code != 200 || len(resp.Cookies) != 1 {
		t.Fatalf("resp = %+v", resp)
	}
	token := asMap(t, resp.Data)["token"].(string)
	if resp.Cookies[0].Name != "sess" || resp.Cookies[0].Value != token || !resp.Cookies[0].HttpOnly {
		t.Fatalf("cookie = %+v", resp.Cookies[0])
	}
	tok, err := e.svc.Tokens.Decode(token)
	if err != nil || tok.Identity.CompanyName != "Acme" || tok.Exp != now.Unix()+60 {
		t.Fatalf("tok=%+v err=%v", tok, err)
	}
}

func TestLoginExpirationAboveMax(t *testing.T) {
	e := newEnv(t)
	resp := e.call(t, "auth.login", model.Version{Major: 2, Minor: 35}, ident("u1", "c1", contract.RoleUser), map[string]any{"expiration_sec": json.Number("99999")})
	if resp.Code != 400 || resp.Subcode != 12 {
		t.Fatalf("resp = %+v", resp)
	}
}

func TestLogoutRevokesToken(t *testing.T) {
	e := newEnv(t)
	token, _ := e.svc.Tokens.Create(contract.TokenIdentity{User: "u1", Company: "c1", Role: contract.RoleUser}, 0, nil)
	ep, _ := e.reg.Resolve("auth.logout", model.Version{Major: 2, Minor: 35})
	req := &model.Request{Identity: ident("u1", "c1", contract.RoleUser), Headers: http.Header{"Authorization": {"Bearer " + token}}}
	resp := ep.Handler(context.Background(), req)
	if resp.Code != 200 || resp.Cookies[0].MaxAge >= 0 || resp.Cookies[0].Value != "" {
		t.Fatalf("resp = %+v cookie=%+v", resp, resp.Cookies)
	}
	if _, err := e.svc.Tokens.Authorize(context.Background(), token); err == nil {
		t.Fatal("token still valid after logout")
	}
	if _, ok := e.reg.Resolve("auth.logout", model.Version{Major: 2, Minor: 1}); ok {
		t.Fatal("logout must require version 2.2")
	}
}

func TestGetTokenForUser(t *testing.T) {
	e := newEnv(t)
	v := model.Version{Major: 2, Minor: 35}
	tests := []struct {
		name     string
		identity *model.Identity
		data     map[string]any
		wantCode int
	}{
		{"system any user", ident("s", "x", contract.RoleSystem), map[string]any{"user": "u1"}, 200},
		{"self", ident("u1", "c1", contract.RoleUser), map[string]any{"user": "u1", "company": "c1"}, 200},
		{"other user", ident("u1", "c1", contract.RoleUser), map[string]any{"user": "a1", "company": "c1"}, 400},
		{"admin other user", ident("a1", "c1", contract.RoleAdmin), map[string]any{"user": "u1", "company": "c1"}, 200},
		{"other company", ident("a1", "c1", contract.RoleAdmin), map[string]any{"user": "u1", "company": "c2"}, 400},
		{"unknown user", ident("s", "x", contract.RoleSystem), map[string]any{"user": "nope"}, 400},
		{"missing user", ident("s", "x", contract.RoleSystem), map[string]any{}, 400},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if resp := e.call(t, "auth.get_token_for_user", v, tt.identity, tt.data); resp.Code != tt.wantCode {
				t.Fatalf("code = %d, want %d (%s)", resp.Code, tt.wantCode, resp.Message)
			}
		})
	}
}

func TestValidateToken(t *testing.T) {
	e := newEnv(t)
	v := model.Version{Major: 2, Minor: 35}
	sys := ident("s", "x", contract.RoleSystem)
	token, _ := e.svc.TokenForUser(context.Background(), "u1", "c1", 0)

	data := asMap(t, e.call(t, "auth.validate_token", v, sys, map[string]any{"token": token}).Data)
	if data["valid"] != true || data["user"] != "u1" || data["company"] != "c1" {
		t.Fatalf("data = %+v", data)
	}
	data = asMap(t, e.call(t, "auth.validate_token", v, sys, map[string]any{"token": "garbage"}).Data)
	if data["valid"] != false || data["msg"] == "" {
		t.Fatalf("data = %+v", data)
	}
	tok, _ := e.svc.Tokens.Decode(token)
	_ = e.svc.Tokens.Revoke(context.Background(), tok)
	data = asMap(t, e.call(t, "auth.validate_token", v, sys, map[string]any{"token": token}).Data)
	if data["valid"] != false {
		t.Fatalf("revoked token reported valid: %+v", data)
	}
}

func TestCreateUser(t *testing.T) {
	e := newEnv(t)
	v := model.Version{Major: 2, Minor: 35}
	base := func() map[string]any {
		return map[string]any{"name": "New", "company": "c1", "email": "new@example.com", "given_name": "N"}
	}
	resp := e.call(t, "auth.create_user", v, ident("a1", "c1", contract.RoleAdmin), base())
	if resp.Code != 200 {
		t.Fatalf("resp = %+v", resp)
	}
	id := asMap(t, resp.Data)["id"].(string)
	if u := e.mem.Users[id]; u == nil || u.Role != contract.RoleUser || u.Email != "new@example.com" {
		t.Fatalf("auth user = %+v", u)
	}
	if b := e.mem.Backend[id]; b == nil || b.GivenName != "N" || b.CreatedInVersion != "9.9.9-test" {
		t.Fatalf("backend user = %+v", b)
	}

	if resp := e.call(t, "auth.create_user", v, ident("a1", "c1", contract.RoleAdmin), base()); resp.Code != 400 || resp.Subcode != 801 {
		t.Fatalf("duplicate email resp = %+v", resp)
	}
	other := base()
	other["company"], other["email"] = "c2", "x@example.com"
	if resp := e.call(t, "auth.create_user", v, ident("a1", "c1", contract.RoleAdmin), other); resp.Code != 400 {
		t.Fatalf("cross company resp = %+v", resp)
	}
	if resp := e.call(t, "auth.create_user", v, ident("s", "x", contract.RoleSystem), other); resp.Code != 200 {
		t.Fatalf("system cross company resp = %+v", resp)
	}
	bad := base()
	bad["email"], bad["role"] = "r@example.com", "wizard"
	if resp := e.call(t, "auth.create_user", v, ident("s", "x", contract.RoleSystem), bad); resp.Code != 400 {
		t.Fatalf("bad role resp = %+v", resp)
	}
	bad = base()
	bad["email"], bad["company"] = "q@example.com", "missing"
	if resp := e.call(t, "auth.create_user", v, ident("s", "x", contract.RoleSystem), bad); resp.Code != 400 || resp.Subcode != 10 {
		t.Fatalf("missing company resp = %+v", resp)
	}
}

func TestCredentialsLifecycle(t *testing.T) {
	e := newEnv(t)
	v := model.Version{Major: 2, Minor: 35}
	me := ident("u1", "c1", contract.RoleUser)

	resp := e.call(t, "auth.create_credentials", v, me, map[string]any{"label": "ci"})
	creds := asMap(t, asMap(t, resp.Data)["credentials"])
	key := creds["access_key"].(string)
	if len(key) != 30 || creds["secret_key"] == "" || creds["label"] != "ci" {
		t.Fatalf("creds = %+v", creds)
	}

	list := asMap(t, e.call(t, "auth.get_credentials", v, me, nil).Data)["credentials"].([]map[string]any)
	if len(list) != 2 {
		t.Fatalf("credentials = %+v", list)
	}
	for _, c := range list {
		if _, leaked := c["secret_key"]; leaked {
			t.Fatalf("secret leaked: %+v", c)
		}
	}

	if resp := e.call(t, "auth.edit_credentials", v, me, map[string]any{"access_key": key, "label": "renamed"}); asMap(t, resp.Data)["updated"] != int64(1) {
		t.Fatalf("edit resp = %+v", resp)
	}
	if e.mem.Users["u1"].Credentials[1].Label != "renamed" {
		t.Fatal("label not updated")
	}
	if resp := e.call(t, "auth.edit_credentials", v, me, map[string]any{"access_key": "none"}); resp.Code != 400 || resp.Subcode != 75 {
		t.Fatalf("edit unknown resp = %+v", resp)
	}

	if resp := e.call(t, "auth.revoke_credentials", v, me, map[string]any{"access_key": key}); asMap(t, resp.Data)["revoked"] != int64(1) {
		t.Fatalf("revoke resp = %+v", resp)
	}
	if resp := e.call(t, "auth.revoke_credentials", v, me, map[string]any{"access_key": key}); resp.Code != 400 || resp.Subcode != 300 {
		t.Fatalf("revoke again resp = %+v", resp)
	}
	if len(e.mem.Users["u1"].Credentials) != 1 {
		t.Fatal("credential not removed")
	}
}

func TestProtectedUserCredentials(t *testing.T) {
	e := newEnv(t)
	v := model.Version{Major: 2, Minor: 35}
	e.mem.Users["_apiserver_"] = &contract.User{ID: "_apiserver_", Company: "c1", Role: contract.RoleSystem}
	sys := ident("_apiserver_", "c1", contract.RoleSystem)
	for _, name := range []string{"auth.create_credentials", "auth.revoke_credentials"} {
		if resp := e.call(t, name, v, sys, map[string]any{"access_key": "k"}); resp.Code != 400 || resp.Subcode != 301 {
			t.Errorf("%s resp = %+v", name, resp)
		}
	}
}

func TestEditUser(t *testing.T) {
	e := newEnv(t)
	v := model.Version{Major: 2, Minor: 35}
	admin := ident("a1", "c1", contract.RoleAdmin)
	resp := e.call(t, "auth.edit_user", v, admin, map[string]any{"user": "u1", "role": "superuser"})
	data := asMap(t, resp.Data)
	if data["updated"] != int64(1) || asMap(t, data["fields"])["role"] != "superuser" || e.mem.Users["u1"].Role != "superuser" {
		t.Fatalf("resp = %+v", resp)
	}
	if resp := e.call(t, "auth.edit_user", v, admin, map[string]any{"user": "ghost", "role": "user"}); resp.Code != 400 || resp.Subcode != 301 {
		t.Fatalf("unknown user resp = %+v", resp)
	}
	if resp := e.call(t, "auth.edit_user", v, admin, map[string]any{"user": "u1", "role": "root"}); resp.Code != 400 {
		t.Fatalf("system role resp = %+v", resp)
	}
}

func TestEndpointRoles(t *testing.T) {
	e := newEnv(t)
	roles := map[string][]string{}
	for _, ep := range e.reg.List() {
		roles[ep.Name] = ep.AllowedRoles
	}
	if len(roles["auth.create_user"]) != 2 || len(roles["auth.get_token_for_user"]) != 2 || len(roles["auth.login"]) != 0 {
		t.Fatalf("roles = %+v", roles)
	}
	ep, _ := e.reg.Resolve("auth.fixed_users_mode", model.Version{Major: 2, Minor: 1})
	if ep.Authorize {
		t.Fatal("fixed_users_mode must not require authorization")
	}
}

func TestFixedUsersMode(t *testing.T) {
	e := newEnv(t)
	e.svc.Settings.FixedUsersEnabled = true
	e.svc.Settings.GuestEnabled = true
	e.svc.Settings.GuestUsername, e.svc.Settings.GuestPassword, e.svc.Settings.GuestName = "guest", "pw", "Guest"
	data := asMap(t, e.call(t, "auth.fixed_users_mode", model.Version{Major: 2, Minor: 1}, nil, nil).Data)
	guest := asMap(t, data["guest"])
	if data["enabled"] != true || guest["enabled"] != true || guest["username"] != "guest" || guest["password"] != "pw" {
		t.Fatalf("data = %+v", data)
	}
}

type fakeSwitcher struct {
	members map[string]string
	calls   int
}

func (f *fakeSwitcher) SwitchCompany(_ context.Context, _, company string) (string, bool, error) {
	f.calls++
	id, ok := f.members[company]
	return id, ok, nil
}

func TestLoginSwitchesCompany(t *testing.T) {
	e := newEnv(t)
	e.mem.Users["u2"] = &contract.User{ID: "u2", Name: "Bob", Company: "c2", Role: contract.RoleAdmin}
	sw := &fakeSwitcher{members: map[string]string{"c2": "u2"}}
	e.svc.Switcher = sw
	v := model.Version{Major: 2, Minor: 35}
	resp := e.call(t, "auth.login", v, ident("u1", "c1", contract.RoleUser), map[string]any{"company": "c2"})
	if resp.Code != 200 || len(resp.Cookies) != 1 {
		t.Fatalf("resp = %+v", resp)
	}
	token := asMap(t, resp.Data)["token"].(string)
	tok, err := e.svc.Tokens.Decode(token)
	if err != nil || tok.Identity.User != "u2" || tok.Identity.Company != "c2" || tok.Identity.CompanyName != "Other" || tok.Identity.Role != contract.RoleAdmin {
		t.Fatalf("tok = %+v, %v", tok, err)
	}
	if resp.Cookies[0].Value != token {
		t.Fatal("the cookie must carry the token of the new company")
	}
	denied := e.call(t, "auth.login", v, ident("u1", "c1", contract.RoleUser), map[string]any{"company": "c9"})
	if denied.Code != 400 {
		t.Fatalf("a company the person is not in must fail: %+v", denied)
	}
	before := sw.calls
	same := e.call(t, "auth.login", v, ident("u1", "c1", contract.RoleUser), map[string]any{"company": "c1"})
	if same.Code != 200 || sw.calls != before {
		t.Fatalf("the current company needs no switch: %+v", same)
	}
}

func TestLoginIgnoresCompanyWithoutSwitcher(t *testing.T) {
	e := newEnv(t)
	resp := e.call(t, "auth.login", model.Version{Major: 2, Minor: 35}, ident("u1", "c1", contract.RoleUser), map[string]any{"company": "c2"})
	tok, err := e.svc.Tokens.Decode(asMap(t, resp.Data)["token"].(string))
	if resp.Code != 200 || err != nil || tok.Identity.Company != "c1" {
		t.Fatalf("resp = %+v, tok = %+v, %v", resp, tok, err)
	}
}
