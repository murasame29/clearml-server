package login

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/platformapi/settings"
	"github.com/clearml/clearml-server/internal/application/platformapi/testutil"
	"github.com/clearml/clearml-server/internal/application/sso"
	"github.com/clearml/clearml-server/internal/model"
)

type fakeAuth struct {
	identity *model.Identity
	err      error
	cookie   *http.Cookie
}

func (f *fakeAuth) Authenticate(_ context.Context, _ http.Header, cookie *http.Cookie) (*model.Identity, error) {
	f.cookie = cookie
	return f.identity, f.err
}

type fakeRevoker struct {
	session    string
	expiration int64
	now        int64
	calls      int
}

func (f *fakeRevoker) Revoke(_ context.Context, session string, expiration, now int64) error {
	f.session, f.expiration, f.now = session, expiration, now
	f.calls++
	return nil
}

func jwt(payload string) string {
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"HS256"}`)) + "." + enc([]byte(payload)) + ".sig"
}

var now = time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)

func newHarness(t *testing.T, auth model.Authenticator, env map[string]string) (model.Registry, *fakeRevoker) {
	t.Helper()
	revoker := &fakeRevoker{}
	svc := &Service{
		Settings: settings.Load(settings.APIServer{}, func(k string) string { return env[k] }),
		Auth:     auth, Revoker: revoker, Now: func() time.Time { return now },
	}
	return testutil.NewRegistry(t, svc.Register), revoker
}

func TestSupportedModes(t *testing.T) {
	tests := []struct {
		name          string
		env           map[string]string
		auth          model.Authenticator
		wantBasic     bool
		wantGuest     bool
		authenticated bool
	}{
		{"defaults", nil, nil, false, false, false},
		{"fixed users", map[string]string{"CLEARML__apiserver__auth__fixed_users__enabled": "true"}, nil, true, false, false},
		{"guest", map[string]string{
			"CLEARML__apiserver__auth__fixed_users__enabled":       "true",
			"CLEARML__services__auth__fixed_users__guest__enabled": "true",
		}, nil, true, true, false},
		{"guest needs fixed users", map[string]string{"CLEARML__services__auth__fixed_users__guest__enabled": "true"}, nil, false, false, false},
		{"authenticated caller", nil, &fakeAuth{identity: testutil.Identity}, false, false, true},
		{"invalid credentials", nil, &fakeAuth{err: errors.New("bad")}, false, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reg, _ := newHarness(t, tt.auth, tt.env)
			resp := testutil.Call(t, reg, "login.supported_modes", model.Version{Major: 2, Minor: 9}, nil)
			data := testutil.Data(t, resp)
			basic := data["basic"].(map[string]any)
			guest := basic["guest"].(map[string]any)
			if basic["enabled"] != tt.wantBasic || guest["enabled"] != tt.wantGuest || data["authenticated"] != tt.authenticated {
				t.Fatalf("data %v", data)
			}
			if tt.wantGuest && (guest["username"] != "guest" || guest["password"] != "guest" || guest["name"] != "Guest") {
				t.Fatalf("guest %v", guest)
			}
			if !tt.wantGuest && len(guest) != 1 {
				t.Fatalf("disabled guest must only report enabled: %v", guest)
			}
			if len(data["sso"].(map[string]any)) != 0 || len(data["sso_providers"].([]any)) != 0 {
				t.Fatalf("sso %v", data)
			}
			errs := data["server_errors"].(map[string]any)
			if errs["missed_es_upgrade"] != false || errs["es_connection_error"] != false {
				t.Fatalf("server_errors %v", errs)
			}
		})
	}
}

func TestLogoutRevokesTokenAndClearsCookie(t *testing.T) {
	tests := []struct {
		name      string
		headers   http.Header
		wantCalls int
		session   string
		exp       int64
	}{
		{"bearer header", http.Header{"Authorization": {"Bearer " + jwt(`{"session_id":"s1","exp":1900000000}`)}}, 1, "s1", 1900000000},
		{"cookie token", http.Header{"Cookie": {"clearml_token_basic=" + jwt(`{"session_id":"s2"}`)}}, 1, "s2", now.Unix() + 2592000},
		{"basic auth is not revoked", http.Header{"Authorization": {"Basic dXNlcjpwYXNz"}}, 0, "", 0},
		{"token without session", http.Header{"Authorization": {"Bearer " + jwt(`{"exp":1}`)}}, 0, "", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reg, revoker := newHarness(t, &fakeAuth{identity: testutil.Identity}, nil)
			resp := testutil.Call(t, reg, "login.logout", model.Version{Major: 2, Minor: 13}, &model.Request{Headers: tt.headers})
			if resp.Code != 200 {
				t.Fatalf("code=%d msg=%q", resp.Code, resp.Message)
			}
			if revoker.calls != tt.wantCalls || revoker.session != tt.session || revoker.expiration != tt.exp {
				t.Fatalf("revoker %+v", revoker)
			}
			if tt.wantCalls == 1 && revoker.now != now.Unix() {
				t.Fatalf("now=%d", revoker.now)
			}
			if len(resp.Cookies) != 1 {
				t.Fatalf("cookies %v", resp.Cookies)
			}
			cookie := resp.Cookies[0]
			if cookie.Name != "clearml_token_basic" || cookie.Value != "" || cookie.MaxAge >= 0 || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode {
				t.Fatalf("cookie %+v", cookie)
			}
		})
	}
}

func TestLogoutUnauthenticatedOnlyClearsCookie(t *testing.T) {
	reg, revoker := newHarness(t, nil, nil)
	headers := http.Header{"Authorization": {"Bearer " + jwt(`{"session_id":"s1"}`)}}
	resp := testutil.Call(t, reg, "login.logout", model.Version{Major: 2, Minor: 13}, &model.Request{Headers: headers})
	if resp.Code != 200 || revoker.calls != 0 || len(resp.Cookies) != 1 {
		t.Fatalf("code=%d calls=%d cookies=%v", resp.Code, revoker.calls, resp.Cookies)
	}
}

func TestEndpointVersionsAndAuthorization(t *testing.T) {
	reg, _ := newHarness(t, nil, nil)
	if _, ok := reg.Resolve("login.logout", model.Version{Major: 2, Minor: 12}); ok {
		t.Fatal("login.logout must require API 2.13")
	}
	for _, name := range []string{"login.supported_modes", "login.logout"} {
		endpoint, ok := reg.Resolve(name, testutil.Latest)
		if !ok || endpoint.Authorize {
			t.Fatalf("%s: found=%v authorize=%v", name, ok, endpoint.Authorize)
		}
	}
	if _, ok := reg.Resolve("login.supported_modes", model.Version{Major: 1}); !ok {
		t.Fatal("login.supported_modes must be available from 1.0")
	}
}

func TestRegisterWithoutDependencies(t *testing.T) {
	reg := testutil.NewRegistry(t, func(r model.Registry) error {
		return (&Service{Settings: settings.Defaults(settings.APIServer{})}).Register(r)
	})
	resp := testutil.Call(t, reg, "login.supported_modes", testutil.Latest, nil)
	if resp.Code != 200 {
		t.Fatalf("code=%d", resp.Code)
	}
}

type fakeSSO struct{ exclusive bool }

func (f fakeSSO) ListProviders(string) []sso.ProviderInfo {
	return []sso.ProviderInfo{{Name: "kc", DisplayName: "Keycloak", URL: "https://clearml.example/api/sso/saml/kc/login"}}
}
func (f fakeSSO) Exclusive() bool { return f.exclusive }

func TestSupportedModesListsSSOProviders(t *testing.T) {
	svc := &Service{Settings: settings.Load(settings.APIServer{}, func(string) string { return "" }), SSO: fakeSSO{exclusive: true}}
	reg := testutil.NewRegistry(t, svc.Register)
	data := testutil.Data(t, testutil.Call(t, reg, "login.supported_modes", testutil.Latest, nil))
	providers := data["sso_providers"].([]any)
	if len(providers) != 1 || data["sso"].(map[string]any)["kc"] != "https://clearml.example/api/sso/saml/kc/login" || data["sso_exclusive"] != true {
		t.Fatalf("data %v", data)
	}
	p := providers[0].(map[string]any)
	if p["name"] != "kc" || p["display_name"] != "Keycloak" {
		t.Fatalf("provider %v", p)
	}
	plain := testutil.Data(t, testutil.Call(t, testutil.NewRegistry(t, (&Service{Settings: svc.Settings}).Register), "login.supported_modes", testutil.Latest, nil))
	if _, has := plain["sso_exclusive"]; has {
		t.Fatalf("without SSO the response must match the Python server: %v", plain)
	}
}
