//go:build integration

package sso

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Multi-company sign-in against the stack of compose.multicompany.yaml (docs/auth/rbac.md §2 and §8.3).
// SSO_WEB_URL is the browser-visible web container, SSO_API_URL the apiserver, SSO_KEYCLOAK_URL Keycloak.
// The stack must be fresh: the first login of each user creates its users.

const (
	defaultCompany = "d1bd92a3b039400cbafc60a7a5b1e52b"
	betaCompany    = "b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2"
)

func envOr(t *testing.T, key string) string {
	t.Helper()
	v := os.Getenv(key)
	if v == "" {
		t.Skipf("set %s to run the multi-company SSO test", key)
	}
	return strings.TrimRight(v, "/")
}

type stack struct {
	t               *testing.T
	web, api, kc    string
	adminKCPassword string
}

type apiResult struct {
	Status int
	Code   int
	Data   map[string]any
}

func (s *stack) call(endpoint string, body map[string]any, authorization string) apiResult {
	s.t.Helper()
	raw, _ := json.Marshal(body)
	req, err := http.NewRequest(http.MethodPost, s.api+"/"+endpoint, bytes.NewReader(raw))
	if err != nil {
		s.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	var env struct {
		Meta struct {
			Code int `json:"result_code"`
		} `json:"meta"`
		Data map[string]any `json:"data"`
	}
	b, _ := io.ReadAll(resp.Body)
	_ = json.Unmarshal(b, &env)
	return apiResult{Status: resp.StatusCode, Code: env.Meta.Code, Data: env.Data}
}

func (s *stack) must(endpoint string, body map[string]any, authorization string) map[string]any {
	s.t.Helper()
	r := s.call(endpoint, body, authorization)
	if r.Status != 200 || r.Code != 200 {
		s.t.Fatalf("%s: HTTP %d, result_code %d", endpoint, r.Status, r.Code)
	}
	return r.Data
}

var (
	formAction = regexp.MustCompile(`(?is)<form[^>]*id="kc-form-login"[^>]*action="([^"]+)"`)
	samlInput  = regexp.MustCompile(`(?is)<input[^>]*name="(SAMLResponse|RelayState)"[^>]*value="([^"]*)"`)
)

func (s *stack) startSignIn() (*http.Client, *http.Cookie, []byte) {
	s.t.Helper()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(s.web + "/api/sso/saml/kc/login?next=/")
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	var flow *http.Cookie
	for _, cookie := range resp.Cookies() {
		if cookie.Name == "clearml_sso_flow" {
			flow = cookie
		}
	}
	if flow == nil {
		s.t.Fatal("SSO login set no flow cookie")
	}
	client.CheckRedirect = nil
	return client, flow, s.fetch(client, http.MethodGet, resp.Header.Get("Location"), nil)
}

func (s *stack) completeSignIn(client *http.Client, flow *http.Cookie, page []byte, user string) *http.Response {
	s.t.Helper()
	m := formAction.FindSubmatch(page)
	if m == nil {
		s.t.Fatalf("no Keycloak login form for %s", user)
	}
	form := url.Values{"username": {user}, "password": {"synthetic-pass-" + user}, "credentialId": {""}}
	page = s.fetch(client, http.MethodPost, html.UnescapeString(string(m[1])), form)
	saml := url.Values{}
	for _, in := range samlInput.FindAllSubmatch(page, -1) {
		saml.Set(string(in[1]), html.UnescapeString(string(in[2])))
	}
	if saml.Get("SAMLResponse") == "" {
		s.t.Fatalf("Keycloak returned no SAMLResponse for %s", user)
	}
	req, err := http.NewRequest(http.MethodPost, s.web+"/api/sso/saml/kc/acs", strings.NewReader(saml.Encode()))
	if err != nil {
		s.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	// The test stack uses HTTP; browsers allow this Secure cookie on localhost, while net/http's jar does not.
	req.AddCookie(flow)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	return resp
}

// signIn walks the browser flow (login redirect, Keycloak form, ACS post) and returns the session token.
func (s *stack) signIn(user string) string {
	s.t.Helper()
	client, flow, page := s.startSignIn()
	resp := s.completeSignIn(client, flow, page, user)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		s.t.Fatalf("ACS for %s: HTTP %d, location %q", user, resp.StatusCode, resp.Header.Get("Location"))
	}
	for _, c := range resp.Cookies() {
		if c.Name == "clearml_token_basic" && c.Value != "" {
			return c.Value
		}
	}
	s.t.Fatalf("ACS for %s set no session cookie (location %q)", user, resp.Header.Get("Location"))
	return ""
}

// signInRefused returns the error code the ACS redirect carries when the sign-in is refused.
func (s *stack) signInRefused(user string) string {
	s.t.Helper()
	client, flow, page := s.startSignIn()
	resp := s.completeSignIn(client, flow, page, user)
	defer resp.Body.Close()
	loc, _ := url.Parse(resp.Header.Get("Location"))
	if loc == nil {
		return ""
	}
	return loc.Query().Get("sso_error")
}

func (s *stack) fetch(client *http.Client, method, target string, form url.Values) []byte {
	s.t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequest(method, target, body)
	if err != nil {
		s.t.Fatal(err)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := client.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		s.t.Fatalf("%s %s: HTTP %d", method, target, resp.StatusCode)
	}
	return b
}

func bearer(token string) string { return "Bearer " + token }

func (s *stack) current(token string) (id, name, company, role string) {
	s.t.Helper()
	user := s.must("users.get_current_user", map[string]any{}, bearer(token))["user"].(map[string]any)
	co, _ := user["company"].(map[string]any)
	id, _ = user["id"].(string)
	name, _ = user["name"].(string)
	company, _ = co["id"].(string)
	role, _ = user["role"].(string)
	return
}

type companyEntry struct {
	ID, UserID, Role string
	Current          bool
}

func (s *stack) companies(token string) []companyEntry {
	s.t.Helper()
	list, _ := s.must("organization.get_user_companies", map[string]any{}, bearer(token))["companies"].([]any)
	out := make([]companyEntry, 0, len(list))
	for _, item := range list {
		m := item.(map[string]any)
		e := companyEntry{}
		e.ID, _ = m["id"].(string)
		e.UserID, _ = m["user_id"].(string)
		e.Role, _ = m["role"].(string)
		e.Current, _ = m["current"].(bool)
		out = append(out, e)
	}
	return out
}

func (s *stack) kcToken() string {
	s.t.Helper()
	resp, err := http.PostForm(s.kc+"/realms/master/protocol/openid-connect/token", url.Values{
		"grant_type": {"password"}, "client_id": {"admin-cli"}, "username": {"admin"}, "password": {"synthetic-admin-pass"},
	})
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	var tok struct {
		Access string `json:"access_token"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&tok)
	if tok.Access == "" {
		s.t.Fatalf("no Keycloak admin token: HTTP %d", resp.StatusCode)
	}
	return tok.Access
}

func (s *stack) kcJSON(method, path string, out any) {
	s.t.Helper()
	req, _ := http.NewRequestWithContext(context.Background(), method, s.kc+"/admin/realms/clearml"+path, nil)
	req.Header.Set("Authorization", bearer(s.kcToken()))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		s.t.Fatalf("keycloak %s %s: HTTP %d", method, path, resp.StatusCode)
	}
	if out != nil {
		_ = json.NewDecoder(resp.Body).Decode(out)
	}
}

// setGroup adds or removes the user's membership of a Keycloak group.
func (s *stack) setGroup(user, group string, member bool) {
	s.t.Helper()
	var users, groups []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	s.kcJSON(http.MethodGet, "/users?exact=true&username="+url.QueryEscape(user), &users)
	s.kcJSON(http.MethodGet, "/groups?exact=true&search="+url.QueryEscape(group), &groups)
	if len(users) != 1 || len(groups) != 1 {
		s.t.Fatalf("keycloak user %q or group %q not found", user, group)
	}
	method := http.MethodDelete
	if member {
		method = http.MethodPut
	}
	s.kcJSON(method, fmt.Sprintf("/users/%s/groups/%s", users[0].ID, groups[0].ID), nil)
}

func TestMultiCompanySignIn(t *testing.T) {
	s := &stack{t: t, web: envOr(t, "SSO_WEB_URL"), api: envOr(t, "SSO_API_URL"), kc: envOr(t, "SSO_KEYCLOAK_URL")}

	var kenDefault, kenBeta companyEntry
	var kenToken string

	t.Run("a person in two groups gets one user per company", func(t *testing.T) {
		s.t = t
		kenToken = s.signIn("ken")
		list := s.companies(kenToken)
		if len(list) != 2 {
			t.Fatalf("companies = %+v, want two", list)
		}
		for _, c := range list {
			switch c.ID {
			case defaultCompany:
				kenDefault = c
			case betaCompany:
				kenBeta = c
			}
		}
		if kenDefault.UserID == "" || kenBeta.UserID == "" || kenDefault.UserID == kenBeta.UserID {
			t.Fatalf("each company needs its own user: %+v", list)
		}
		if kenDefault.Role != "user" || kenBeta.Role != "admin" {
			t.Fatalf("roles = %q / %q, want user / admin from the groups", kenDefault.Role, kenBeta.Role)
		}
		id, name, company, _ := s.current(kenToken)
		cur := kenDefault
		if kenBeta.Current {
			cur = kenBeta
		}
		if id != cur.UserID || company != cur.ID || name != "Ken Thompson" {
			t.Fatalf("current user %s/%s (%s) does not match the current company entry %+v", id, company, name, cur)
		}
	})

	var betaToken, defaultToken string

	t.Run("auth.login switches company and issues a token for it", func(t *testing.T) {
		s.t = t
		betaToken = s.must("auth.login", map[string]any{"company": betaCompany}, bearer(kenToken))["token"].(string)
		defaultToken = s.must("auth.login", map[string]any{"company": defaultCompany}, bearer(kenToken))["token"].(string)
		id, _, company, role := s.current(betaToken)
		if id != kenBeta.UserID || company != betaCompany || role != "admin" {
			t.Fatalf("beta token: user %s company %s role %s", id, company, role)
		}
		id, _, company, role = s.current(defaultToken)
		if id != kenDefault.UserID || company != defaultCompany || role != "user" {
			t.Fatalf("default token: user %s company %s role %s", id, company, role)
		}
		if got := s.call("auth.login", map[string]any{"company": "unknown-company"}, bearer(kenToken)); got.Status == 200 && got.Code == 200 {
			t.Fatal("switching to a company the person is not in must fail")
		}
		for _, c := range s.companies(betaToken) {
			if c.Current != (c.ID == betaCompany) {
				t.Fatalf("current flag after switching: %+v", c)
			}
		}
	})

	var betaKey, defaultKey string

	t.Run("API keys belong to one company", func(t *testing.T) {
		s.t = t
		basic := func(token string) (string, string) {
			cred := s.must("auth.create_credentials", map[string]any{}, bearer(token))["credentials"].(map[string]any)
			key, secret := cred["access_key"].(string), cred["secret_key"].(string)
			return "Basic " + base64.StdEncoding.EncodeToString([]byte(key+":"+secret)), key
		}
		var b, d string
		b, _ = basic(betaToken)
		d, _ = basic(defaultToken)
		betaKey, defaultKey = b, d
		_, _, company, _ := s.current(s.must("auth.login", map[string]any{}, betaKey)["token"].(string))
		if company != betaCompany {
			t.Fatalf("beta key opened company %s", company)
		}
		_, _, company, _ = s.current(s.must("auth.login", map[string]any{}, defaultKey)["token"].(string))
		if company != defaultCompany {
			t.Fatalf("default key opened company %s", company)
		}
	})

	t.Run("a person in one group sees one company", func(t *testing.T) {
		s.t = t
		token := s.signIn("lin")
		list := s.companies(token)
		if len(list) != 1 || list[0].ID != defaultCompany || !list[0].Current || list[0].Role != "user" {
			t.Fatalf("companies = %+v", list)
		}
	})

	t.Run("target groups map intern and employee memberships", func(t *testing.T) {
		s.t = t
		employee := s.companies(s.signIn("employee"))
		if len(employee) != 2 || employee[0].Role != "user" || employee[1].Role != "user" {
			t.Fatalf("employee companies = %+v", employee)
		}
		intern := s.companies(s.signIn("intern"))
		if len(intern) != 1 || intern[0].ID != defaultCompany || intern[0].Role != "user" {
			t.Fatalf("intern companies = %+v", intern)
		}
	})

	t.Run("leaving a group closes only that company", func(t *testing.T) {
		s.t = t
		s.setGroup("ken", "team-b", false)
		again := s.signIn("ken")
		list := s.companies(again)
		if len(list) != 1 || list[0].ID != defaultCompany {
			t.Fatalf("companies = %+v, want only the default company", list)
		}
		deadline := time.Now().Add(15 * time.Second)
		for {
			r := s.call("users.get_current_user", map[string]any{}, bearer(betaToken))
			if r.Status == http.StatusUnauthorized {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("the beta token still works after the group was removed: HTTP %d", r.Status)
			}
			time.Sleep(time.Second)
		}
		if r := s.call("auth.login", map[string]any{}, betaKey); r.Status != http.StatusUnauthorized {
			t.Fatalf("the beta API key must stop working: HTTP %d", r.Status)
		}
		if r := s.call("users.get_current_user", map[string]any{}, bearer(defaultToken)); r.Status != 200 {
			t.Fatalf("the default company must keep working: HTTP %d", r.Status)
		}
		if r := s.call("auth.login", map[string]any{"company": betaCompany}, bearer(again)); r.Status == 200 && r.Code == 200 {
			t.Fatal("switching to the company that was left must fail")
		}
	})

	t.Run("rejoining reactivates the same user", func(t *testing.T) {
		s.t = t
		s.setGroup("ken", "team-b", true)
		token := s.signIn("ken")
		list := s.companies(token)
		if len(list) != 2 {
			t.Fatalf("companies = %+v, want two again", list)
		}
		for _, c := range list {
			if c.ID == betaCompany && c.UserID != kenBeta.UserID {
				t.Fatalf("beta user = %s, want the original %s", c.UserID, kenBeta.UserID)
			}
		}
		if r := s.call("auth.login", map[string]any{}, betaKey); r.Status != 200 {
			t.Fatalf("the original beta API key works again after rejoining: HTTP %d", r.Status)
		}
	})

	t.Run("a user without a mapped group is refused", func(t *testing.T) {
		s.t = t
		if code := s.signInRefused("denied"); code != "not_allowed" {
			t.Fatalf("sso_error = %q, want not_allowed", code)
		}
	})
}
