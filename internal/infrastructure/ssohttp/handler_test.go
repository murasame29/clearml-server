package ssohttp_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/sso"
	"github.com/clearml/clearml-server/internal/infrastructure/ssohttp"
	"github.com/clearml/clearml-server/internal/model"
)

type samlStub struct{}

func (samlStub) Metadata(context.Context) ([]byte, error) { return nil, nil }
func (samlStub) NewAuthnRequest(context.Context, string) (*sso.AuthnRequest, error) {
	return &sso.AuthnRequest{ID: "_r", URL: "https://idp.example/sso"}, nil
}
func (samlStub) ParseResponse(context.Context, string) (*sso.Assertion, error) {
	return &sso.Assertion{ID: "_a", NameID: "a@example.com", InResponseTo: "_r", NotOnOrAfter: time.Now().Add(time.Minute)}, nil
}
func (samlStub) NewLogoutRequest(context.Context, string, string, string) (*sso.Redirect, error) {
	return nil, nil
}

type flowStub struct{ flows map[string]sso.Flow }

func (f flowStub) SaveFlow(_ context.Context, k string, fl sso.Flow, _ time.Duration) error {
	f.flows[k] = fl
	return nil
}
func (f flowStub) TakeFlow(_ context.Context, k string) (*sso.Flow, error) {
	fl, ok := f.flows[k]
	if !ok {
		return nil, model.ErrNotFound
	}
	return &fl, nil
}
func (flowStub) FirstUse(context.Context, string, time.Duration) (bool, error)       { return true, nil }
func (flowStub) SaveSession(context.Context, sso.SessionRecord, time.Duration) error { return nil }
func (flowStub) SessionByID(context.Context, string) (*sso.SessionRecord, error) {
	return nil, model.ErrNotFound
}
func (flowStub) SessionByUser(context.Context, string, string) (*sso.SessionRecord, error) {
	return nil, model.ErrNotFound
}

func newHandler() (*ssohttp.Handler, flowStub) {
	skew, age := 60, 300
	flows := flowStub{flows: map[string]sso.Flow{}}
	svc := &sso.Service{
		Providers: map[string]*sso.Provider{"kc": {Config: sso.ProviderConfig{ID: "kc", ClockSkewSec: &skew, MaxAssertionAge: &age}, SAML: samlStub{}}},
		Flows:     flows,
	}
	return &ssohttp.Handler{Service: svc, WebURL: "https://web.example", Cookie: func(v string) *http.Cookie { return &http.Cookie{Name: "t", Value: v} }}, flows
}

func TestLoginSetsCrossSiteFlowCookie(t *testing.T) {
	h, _ := newHandler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/sso/saml/kc/login", nil))
	var c *http.Cookie
	for _, x := range rec.Result().Cookies() {
		if x.Name == "clearml_sso_flow" {
			c = x
		}
	}
	if c == nil || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteNoneMode || c.MaxAge <= 0 || c.Path != "/api/sso/saml/kc/acs" {
		t.Fatalf("flow cookie = %+v", c)
	}
}

func TestFlowCookiePathFollowsBaseURLWhenProxyStripsPrefix(t *testing.T) {
	h, _ := newHandler()
	h.Service.Settings.BaseURL = "https://web.example/api"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sso/saml/kc/login", nil))
	var c *http.Cookie
	for _, x := range rec.Result().Cookies() {
		if x.Name == "clearml_sso_flow" {
			c = x
		}
	}
	if c == nil || c.Path != "/api/sso/saml/kc/acs" {
		t.Fatalf("flow cookie = %+v", c)
	}
}

func TestACSWithoutFlowCookieIsRejected(t *testing.T) {
	h, flows := newHandler()
	flows.flows["relay"] = sso.Flow{Provider: "kc", RequestID: "_r", Nonce: "n"}
	form := url.Values{"SAMLResponse": {"x"}, "RelayState": {"relay"}}
	req := httptest.NewRequest(http.MethodPost, "/sso/saml/kc/acs", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if loc := rec.Header().Get("Location"); !strings.Contains(loc, "sso_error=invalid_response") {
		t.Fatalf("location = %q", loc)
	}
}

func TestLogoutOnlyAcceptsPost(t *testing.T) {
	h, _ := newHandler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sso/saml/kc/logout", nil))
	if rec.Code != http.StatusNotFound || len(rec.Result().Cookies()) != 0 {
		t.Fatalf("GET logout = %d, cookies %v", rec.Code, rec.Result().Cookies())
	}
}
