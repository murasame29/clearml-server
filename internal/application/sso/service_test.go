package sso_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/identity"
	"github.com/clearml/clearml-server/internal/application/sso"
	"github.com/clearml/clearml-server/internal/model"
)

type fakeSAML struct {
	assertion *sso.Assertion
	err       error
	requests  int
}

func (f *fakeSAML) Metadata(context.Context) ([]byte, error) { return []byte("<md/>"), nil }
func (f *fakeSAML) NewAuthnRequest(_ context.Context, relay string) (*sso.AuthnRequest, error) {
	f.requests++
	return &sso.AuthnRequest{ID: "_req" + relay[:4], URL: "https://idp.example/sso?RelayState=" + relay}, nil
}
func (f *fakeSAML) ParseResponse(context.Context, string) (*sso.Assertion, error) {
	if f.err != nil {
		return nil, f.err
	}
	cp := *f.assertion
	return &cp, nil
}
func (f *fakeSAML) NewLogoutRequest(_ context.Context, nameID, idx, _ string) (*sso.Redirect, error) {
	return &sso.Redirect{URL: "https://idp.example/slo?name=" + nameID + "&idx=" + idx}, nil
}

type memFlows struct {
	flows    map[string]sso.Flow
	used     map[string]bool
	sessions map[string]sso.SessionRecord
}

func newFlows() *memFlows {
	return &memFlows{flows: map[string]sso.Flow{}, used: map[string]bool{}, sessions: map[string]sso.SessionRecord{}}
}

func (m *memFlows) SaveFlow(_ context.Context, relay string, f sso.Flow, _ time.Duration) error {
	m.flows[relay] = f
	return nil
}
func (m *memFlows) TakeFlow(_ context.Context, relay string) (*sso.Flow, error) {
	f, ok := m.flows[relay]
	if !ok {
		return nil, model.ErrNotFound
	}
	delete(m.flows, relay)
	return &f, nil
}
func (m *memFlows) FirstUse(_ context.Context, key string, _ time.Duration) (bool, error) {
	if m.used[key] {
		return false, nil
	}
	m.used[key] = true
	return true, nil
}
func (m *memFlows) SaveSession(_ context.Context, r sso.SessionRecord, _ time.Duration) error {
	m.sessions[r.SessionID] = r
	return nil
}
func (m *memFlows) SessionByUser(_ context.Context, provider, user string) (*sso.SessionRecord, error) {
	for _, r := range m.sessions {
		if r.Provider == provider && r.UserID == user {
			return &r, nil
		}
	}
	return nil, model.ErrNotFound
}
func (m *memFlows) SessionByID(_ context.Context, id string) (*sso.SessionRecord, error) {
	r, ok := m.sessions[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	return &r, nil
}

type fakeUsers struct {
	last identity.SAMLLogin
	err  error
}

func (f *fakeUsers) LoginSAML(_ context.Context, in identity.SAMLLogin) (*identity.SAMLResult, error) {
	f.last = in
	if f.err != nil {
		return nil, f.err
	}
	return &identity.SAMLResult{UserID: "u1", Company: in.Company}, nil
}

type fakeSessions struct{ revoked []string }

func (f *fakeSessions) Issue(_ context.Context, user, _ string) (sso.Session, error) {
	return sso.Session{Token: "tok-" + user, ID: "sess-" + user, Expires: time.Now().Add(time.Hour)}, nil
}
func (f *fakeSessions) Inspect(token string) (sso.Session, error) {
	if token == "bad" {
		return sso.Session{}, errors.New("bad token")
	}
	return sso.Session{Token: token, ID: "sess-" + token, UserID: "u1", Expires: time.Now().Add(time.Hour)}, nil
}
func (f *fakeSessions) Revoke(_ context.Context, id string, _ time.Time) error {
	f.revoked = append(f.revoked, id)
	return nil
}

type rig struct {
	svc      *sso.Service
	saml     *fakeSAML
	flows    *memFlows
	users    *fakeUsers
	sessions *fakeSessions
	nonce    string
}

func newRig(t *testing.T, mutate func(*sso.ProviderConfig)) *rig {
	t.Helper()
	settings := sso.Settings{Enabled: true, BaseURL: "https://clearml.example/api"}
	cfg := sso.ProviderConfig{ID: "kc", IDPMetadataXML: "<x/>"}
	if mutate != nil {
		mutate(&cfg)
	}
	cfg = cfg.WithDefaults(settings, "c1")
	r := &rig{
		saml: &fakeSAML{assertion: &sso.Assertion{
			ID: "_a1", NameID: "ada@example.com", NameIDFormat: "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress",
			SessionIndex: "idx1", NotOnOrAfter: time.Now().Add(time.Minute),
			Attributes: map[string][]string{"email": {"ada@example.com"}, "displayName": {"Ada"}, "groups": {"a", " ", "b"}},
		}},
		flows: newFlows(), users: &fakeUsers{}, sessions: &fakeSessions{},
	}
	r.svc = &sso.Service{
		Settings: settings, Providers: map[string]*sso.Provider{"kc": {Config: cfg, SAML: r.saml}}, Order: []string{"kc"},
		Flows: r.flows, Users: r.users, Sessions: r.sessions,
	}
	return r
}

func code(t *testing.T, err error) string {
	t.Helper()
	f, ok := errors.AsType[*sso.Failure](err)
	if !ok {
		t.Fatalf("got %v, want a *sso.Failure", err)
	}
	return f.Code
}

// begin runs Start and returns the relay state and request ID the response must reference.
func (r *rig) begin(t *testing.T, next string) (relay, requestID string) {
	t.Helper()
	st, err := r.svc.Start(context.Background(), "kc", next)
	if err != nil {
		t.Fatal(err)
	}
	r.nonce = st.Nonce
	for k, f := range r.flows.flows {
		return k, f.RequestID
	}
	t.Fatal("no flow saved")
	return "", ""
}

func TestSPInitiatedLogin(t *testing.T) {
	r := newRig(t, nil)
	relay, reqID := r.begin(t, "/projects")
	r.saml.assertion.InResponseTo = reqID
	res, err := r.svc.Complete(context.Background(), "kc", "resp", relay, r.nonce)
	if err != nil {
		t.Fatal(err)
	}
	if res.Next != "/projects" || res.Session.Token != "tok-u1" {
		t.Fatalf("result = %+v", res)
	}
	in := r.users.last
	if in.Subject != "ada@example.com" || in.Email != "ada@example.com" || in.Company != "c1" || !in.JIT || len(in.Groups) != 2 {
		t.Fatalf("login = %+v", in)
	}
	if rec := r.flows.sessions["sess-u1"]; rec.Subject != "ada@example.com" || rec.SessionIndex != "idx1" {
		t.Fatalf("session record = %+v", rec)
	}
}

func TestReplayIsRejected(t *testing.T) {
	r := newRig(t, func(c *sso.ProviderConfig) { c.AllowIDPInitiated = true })
	if _, err := r.svc.Complete(context.Background(), "kc", "resp", "", ""); err != nil {
		t.Fatal(err)
	}
	_, err := r.svc.Complete(context.Background(), "kc", "resp", "", "")
	if got := code(t, err); got != sso.CodeReplay {
		t.Fatalf("code = %s, want replay", got)
	}
	// An SP-initiated response cannot be replayed either: the flow is consumed by the first use.
	r2 := newRig(t, nil)
	relay, reqID := r2.begin(t, "/")
	r2.saml.assertion.InResponseTo = reqID
	if _, err := r2.svc.Complete(context.Background(), "kc", "resp", relay, r2.nonce); err != nil {
		t.Fatal(err)
	}
	if _, err := r2.svc.Complete(context.Background(), "kc", "resp", relay, r2.nonce); err == nil {
		t.Fatal("the second use of a flow must fail")
	}
}

func TestInResponseToMustMatchTheFlow(t *testing.T) {
	r := newRig(t, nil)
	relay, _ := r.begin(t, "/")
	r.saml.assertion.InResponseTo = "_someone_elses_request"
	_, err := r.svc.Complete(context.Background(), "kc", "resp", relay, r.nonce)
	if got := code(t, err); got != sso.CodeInvalidResponse {
		t.Fatalf("code = %s", got)
	}
	if len(r.users.last.Subject) != 0 {
		t.Fatal("no user may be provisioned for a mismatching response")
	}
	// An unknown relay state fails too: the flow is single use.
	r.saml.assertion.ID = "_a2"
	_, err = r.svc.Complete(context.Background(), "kc", "resp", "unknown-relay", "")
	if got := code(t, err); got != sso.CodeInvalidResponse {
		t.Fatalf("code = %s", got)
	}
}

func TestIDPInitiatedOnlyWhenAllowed(t *testing.T) {
	r := newRig(t, nil)
	_, err := r.svc.Complete(context.Background(), "kc", "resp", "/ignored", "")
	if got := code(t, err); got != sso.CodeNotAllowed {
		t.Fatalf("code = %s, want not_allowed", got)
	}
	r = newRig(t, func(c *sso.ProviderConfig) { c.AllowIDPInitiated = true })
	res, err := r.svc.Complete(context.Background(), "kc", "resp", "/experiments", "")
	if err != nil || res.Next != "/experiments" {
		t.Fatalf("got %+v, %v", res, err)
	}
	r = newRig(t, func(c *sso.ProviderConfig) { c.AllowIDPInitiated = true })
	res, err = r.svc.Complete(context.Background(), "kc", "resp", "https://evil.example/", "")
	if err != nil || res.Next != "/" {
		t.Fatalf("an absolute relay state must not be followed: %+v, %v", res, err)
	}
}

func TestAdapterFailuresPassThrough(t *testing.T) {
	r := newRig(t, nil)
	r.saml.err = &sso.Failure{Code: sso.CodeExpired, Err: errors.New("too old")}
	_, err := r.svc.Complete(context.Background(), "kc", "resp", "", "")
	if got := code(t, err); got != sso.CodeExpired {
		t.Fatalf("code = %s", got)
	}
	r.saml.err = errors.New("signature mismatch")
	_, err = r.svc.Complete(context.Background(), "kc", "resp", "", "")
	if got := code(t, err); got != sso.CodeInvalidResponse {
		t.Fatalf("code = %s", got)
	}
	_, err = r.svc.Complete(context.Background(), "kc", "", "", "")
	if got := code(t, err); got != sso.CodeInvalidResponse {
		t.Fatalf("an empty response: code = %s", got)
	}
}

func TestAllowedEmailDomains(t *testing.T) {
	r := newRig(t, func(c *sso.ProviderConfig) { c.AllowedDomains = []string{"corp.example"}; c.AllowIDPInitiated = true })
	_, err := r.svc.Complete(context.Background(), "kc", "resp", "", "")
	if got := code(t, err); got != sso.CodeNotAllowed {
		t.Fatalf("code = %s", got)
	}
}

func TestTransientNameIDUsesEmail(t *testing.T) {
	r := newRig(t, func(c *sso.ProviderConfig) { c.AllowIDPInitiated = true })
	r.saml.assertion.NameID = "_opaque-transient"
	r.saml.assertion.NameIDFormat = "urn:oasis:names:tc:SAML:2.0:nameid-format:transient"
	if _, err := r.svc.Complete(context.Background(), "kc", "resp", "", ""); err != nil {
		t.Fatal(err)
	}
	if r.users.last.Subject != "ada@example.com" {
		t.Fatalf("subject = %q, want the e-mail", r.users.last.Subject)
	}
	r = newRig(t, func(c *sso.ProviderConfig) { c.AllowIDPInitiated = true })
	r.saml.assertion.NameIDFormat = "urn:oasis:names:tc:SAML:2.0:nameid-format:transient"
	r.saml.assertion.Attributes = nil
	_, err := r.svc.Complete(context.Background(), "kc", "resp", "", "")
	if got := code(t, err); got != sso.CodeInvalidResponse {
		t.Fatalf("a transient NameID without e-mail: code = %s", got)
	}
}

func TestProvisioningFailureCodes(t *testing.T) {
	for want, cause := range map[string]error{
		sso.CodeUserDisabled: identity.ErrUserDisabled,
		sso.CodeNotAllowed:   identity.ErrNotProvisioned,
		sso.CodeProvisioning: identity.ErrLinkConflict,
	} {
		r := newRig(t, func(c *sso.ProviderConfig) { c.AllowIDPInitiated = true })
		r.users.err = cause
		_, err := r.svc.Complete(context.Background(), "kc", "resp", "", "")
		if got := code(t, err); got != want {
			t.Errorf("%v: code = %s, want %s", cause, got, want)
		}
	}
}

func TestLogout(t *testing.T) {
	r := newRig(t, func(c *sso.ProviderConfig) { c.SLOEnabled = true; c.AllowIDPInitiated = true })
	if _, err := r.svc.Complete(context.Background(), "kc", "resp", "", ""); err != nil {
		t.Fatal(err)
	}
	red, err := r.svc.Logout(context.Background(), "kc", "tok-u1")
	if err != nil || red == nil || red.URL != "https://idp.example/slo?name=ada@example.com&idx=idx1" {
		t.Fatalf("redirect = %+v, %v", red, err)
	}
	if len(r.sessions.revoked) != 2 || r.sessions.revoked[0] != "sess-tok-u1" || r.sessions.revoked[1] != "sess-u1" {
		t.Fatalf("revoked = %v", r.sessions.revoked)
	}
	if red, err := r.svc.Logout(context.Background(), "kc", "bad"); red != nil || err != nil {
		t.Fatalf("an invalid token has nothing to log out: %+v, %v", red, err)
	}
	r = newRig(t, func(c *sso.ProviderConfig) { c.AllowIDPInitiated = true })
	_, _ = r.svc.Complete(context.Background(), "kc", "resp", "", "")
	if red, _ := r.svc.Logout(context.Background(), "kc", "tok-u1"); red != nil {
		t.Fatal("single logout is off by default: only the local session ends")
	}
	if len(r.sessions.revoked) != 2 {
		t.Fatal("the local sessions must still be revoked")
	}
}

func TestSafeNext(t *testing.T) {
	for in, want := range map[string]string{
		"/dashboard?x=1": "/dashboard?x=1", "": "/", "dashboard": "/", "//evil.example": "/", "/\\evil.example": "/",
		"https://evil.example": "/", "/ok\r\nSet-Cookie: a=b": "/", "/a/../b": "/a/../b",
	} {
		if got := sso.SafeNext(in); got != want {
			t.Errorf("SafeNext(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSettingsValidate(t *testing.T) {
	ok := sso.ProviderConfig{ID: "kc", IDPMetadataURL: "https://idp.example/metadata"}
	cases := map[string]sso.Settings{
		"base url":         {Enabled: true, BaseURL: "api", Providers: []sso.ProviderConfig{ok}},
		"duplicate id":     {Enabled: true, BaseURL: "https://a.example/api", Providers: []sso.ProviderConfig{ok, ok}},
		"bad id":           {Enabled: true, BaseURL: "https://a.example/api", Providers: []sso.ProviderConfig{{ID: "a/b", IDPMetadataURL: "x"}}},
		"no idp":           {Enabled: true, BaseURL: "https://a.example/api", Providers: []sso.ProviderConfig{{ID: "kc"}}},
		"sign without key": {Enabled: true, BaseURL: "https://a.example/api", Providers: []sso.ProviderConfig{{ID: "kc", IDPMetadataURL: "x", SignRequests: true}}},
		"system role":      {Enabled: true, BaseURL: "https://a.example/api", Providers: []sso.ProviderConfig{{ID: "kc", IDPMetadataURL: "x", GroupRoles: map[string]string{"g": "root"}}}},
		"default role":     {Enabled: true, BaseURL: "https://a.example/api", Providers: []sso.ProviderConfig{{ID: "kc", IDPMetadataURL: "x", DefaultRole: "system"}}},
	}
	for name, s := range cases {
		if err := s.Validate(); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	if err := (sso.Settings{Enabled: true, BaseURL: "https://a.example/api", Providers: []sso.ProviderConfig{ok}}).Validate(); err != nil {
		t.Fatal(err)
	}
	if err := (sso.Settings{BaseURL: "garbage"}).Validate(); err != nil {
		t.Fatal("a disabled configuration is never validated")
	}
}

func TestListProviders(t *testing.T) {
	r := newRig(t, nil)
	got := r.svc.ListProviders("")
	if len(got) != 1 || got[0].URL != "https://clearml.example/api/sso/saml/kc/login" || got[0].DisplayName != "kc" {
		t.Fatalf("providers = %+v", got)
	}
	if got := r.svc.ListProviders("https://other.example/api/"); got[0].URL != "https://other.example/api/sso/saml/kc/login" {
		t.Fatalf("prefix ignored: %+v", got)
	}
}

func TestLoginCSRFIsRejected(t *testing.T) {
	for name, nonce := range map[string]string{"no cookie": "", "another browser": "other-nonce"} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, nil)
			relay, reqID := r.begin(t, "/")
			r.saml.assertion.InResponseTo = reqID
			_, err := r.svc.Complete(context.Background(), "kc", "resp", relay, nonce)
			if got := code(t, err); got != sso.CodeInvalidResponse {
				t.Fatalf("code = %s", got)
			}
			if r.users.last.Subject != "" {
				t.Fatal("no user may be provisioned without the flow cookie")
			}
		})
	}
}

func TestRejectedResponseDoesNotBurnTheAssertion(t *testing.T) {
	r := newRig(t, func(c *sso.ProviderConfig) { c.AllowedDomains = []string{"corp.example"} })
	relay, reqID := r.begin(t, "/")
	r.saml.assertion.InResponseTo = reqID
	if _, err := r.svc.Complete(context.Background(), "kc", "resp", relay, r.nonce); code(t, err) != sso.CodeNotAllowed {
		t.Fatal("the domain must be rejected")
	}
	if r.flows.used["replay:kc:_a1"] {
		t.Fatal("a response rejected before provisioning must not claim the assertion ID")
	}
}

func TestLinkByEmailFollowsConfig(t *testing.T) {
	for name, tc := range map[string]struct {
		mutate func(*sso.ProviderConfig)
		want   bool
	}{
		"default":         {nil, false},
		"allowed domains": {func(c *sso.ProviderConfig) { c.AllowedDomains = []string{"example.com"} }, true},
		"opt-in":          {func(c *sso.ProviderConfig) { c.LinkByEmail = true }, true},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, tc.mutate)
			if _, err := r.svc.Complete(context.Background(), "kc", "resp", "", ""); err == nil {
				t.Fatal("IdP-initiated must be refused by default")
			}
			r2 := newRig(t, func(c *sso.ProviderConfig) {
				c.AllowIDPInitiated = true
				if tc.mutate != nil {
					tc.mutate(c)
				}
			})
			if _, err := r2.svc.Complete(context.Background(), "kc", "resp", "", ""); err != nil {
				t.Fatal(err)
			}
			if r2.users.last.LinkByEmail != tc.want {
				t.Fatalf("LinkByEmail = %v, want %v", r2.users.last.LinkByEmail, tc.want)
			}
		})
	}
}

func TestMultiCompanySettings(t *testing.T) {
	p := sso.ProviderConfig{ID: "kc", IDPMetadataURL: "x", GroupCompanies: map[string]identity.GroupCompanyGrant{"g": {Company: "c2", Role: "user"}}}
	s := sso.Settings{Enabled: true, BaseURL: "https://a.example/api", Providers: []sso.ProviderConfig{p}}
	if err := s.Validate(); err != nil || !s.MultiCompany() {
		t.Fatalf("validate = %v, multi = %v", err, s.MultiCompany())
	}
	if got := p.WithDefaults(s, "c1").UnmappedGroups; got != identity.UnmappedDeny {
		t.Fatalf("unmapped_groups default = %q, want deny", got)
	}
	if (sso.Settings{Enabled: true, Providers: []sso.ProviderConfig{{ID: "kc"}}}).MultiCompany() {
		t.Fatal("providers without group_companies are single-company")
	}
}
