package ssoconfig

import (
	"strings"
	"testing"
)

func env(kv ...string) ([]string, getenv) {
	m := map[string]string{}
	var list []string
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
		list = append(list, kv[i]+"="+kv[i+1])
	}
	return list, func(k string) string { return m[k] }
}

func TestDefaultsAreDisabled(t *testing.T) {
	list, get := env()
	s, err := load(list, get, "c1")
	if err != nil || s.SSO.Enabled || s.SCIM.Enabled || s.SCIM.DefaultRole != "user" || len(s.SCIM.GroupRoles) != 0 {
		t.Fatalf("settings = %+v, %v", s, err)
	}
}

func TestLoadSSO(t *testing.T) {
	list, get := env(
		ssoPrefix+"enabled", "true",
		ssoPrefix+"base_url", "https://clearml.example/api/",
		ssoPrefix+"providers", `[{"id":"kc","display_name":"Keycloak","idp_metadata_url":"https://idp.example/md","group_roles":{"admins":"admin"}}]`,
	)
	s, err := load(list, get, "c1")
	if err != nil {
		t.Fatal(err)
	}
	p := s.SSO.Providers[0]
	if s.WebURL != "https://clearml.example" || p.Company != "c1" || p.SPEntityID != "https://clearml.example/api/sso/saml/kc/metadata" ||
		*p.ClockSkewSec != 60 || p.Attributes.Email != "email" || !p.JITEnabled() {
		t.Fatalf("settings = %+v / %+v", s, p)
	}
}

func TestLoadRejectsBadSSO(t *testing.T) {
	for name, kv := range map[string][]string{
		"unknown field": {ssoPrefix + "enabled", "true", ssoPrefix + "base_url", "https://a.example/api", ssoPrefix + "providers", `[{"id":"kc","idp_metadata_url":"x","typo":1}]`},
		"no base url":   {ssoPrefix + "enabled", "true", ssoPrefix + "providers", `[{"id":"kc","idp_metadata_url":"x"}]`},
		"bad bool":      {ssoPrefix + "enabled", "maybe"},
	} {
		list, get := env(kv...)
		if _, err := load(list, get, "c1"); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestLoadSCIM(t *testing.T) {
	list, get := env(
		scimPrefix+"enabled", "true",
		scimPrefix+"tokens", `[{"name":"okta","token":"synthetic-token-000001"}]`,
		scimPrefix+"group_roles__clearml-admins", "admin",
		scimPrefix+"group_roles", `{"ML":"superuser"}`,
	)
	s, err := load(list, get, "c1")
	if err != nil {
		t.Fatal(err)
	}
	if s.SCIM.Tokens[0].Company != "c1" || s.SCIM.GroupRoles["clearml-admins"] != "admin" || s.SCIM.GroupRoles["ml"] != "superuser" {
		t.Fatalf("scim = %+v", s.SCIM)
	}
	for name, kv := range map[string][]string{
		"no tokens":   {scimPrefix + "enabled", "true"},
		"short token": {scimPrefix + "enabled", "true", scimPrefix + "tokens", `[{"name":"a","token":"short"}]`},
		"duplicate":   {scimPrefix + "enabled", "true", scimPrefix + "tokens", `[{"name":"a","token":"synthetic-token-000001"},{"name":"b","token":"synthetic-token-000001"}]`},
		"root role":   {scimPrefix + "group_roles", `{"g":"root"}`},
	} {
		list, get := env(kv...)
		if _, err := load(list, get, "c1"); err == nil || strings.Contains(err.Error(), "synthetic-token") {
			t.Errorf("%s: want an error that does not echo the token, got %v", name, err)
		}
	}
}

const multiProviders = `[{"id":"kc","idp_metadata_url":"x","group_companies":{"team-a":{"company":"c1","role":"user"},"team-b":{"company":"c2","role":"admin"}}}]`

func multiEnv(extra ...string) (list []string, get getenv) {
	kv := append([]string{ssoPrefix + "enabled", "true", ssoPrefix + "base_url", "https://a.example/api", ssoPrefix + "providers", multiProviders}, extra...)
	return env(kv...)
}

func TestLoadMultiCompany(t *testing.T) {
	list, get := multiEnv(companiesKey, `[{"id":"c2","name":"Beta"}]`)
	s, err := load(list, get, "c1")
	if err != nil {
		t.Fatal(err)
	}
	p := s.SSO.Providers[0]
	if !s.MultiCompany() || p.UnmappedGroups != "deny" || len(s.Companies) != 1 || s.Companies[0].Name != "Beta" {
		t.Fatalf("settings = %+v / %+v", s, p)
	}
}

func TestLoadRejectsBadMultiCompany(t *testing.T) {
	for name, kv := range map[string][]string{
		"unknown company":   {},
		"duplicate company": {companiesKey, `[{"id":"c2"},{"id":"c2"}]`},
		"bad list":          {companiesKey, `{"id":"c2"}`},
		"scim company":      {companiesKey, `[{"id":"c2"}]`, scimPrefix + "enabled", "true", scimPrefix + "tokens", `[{"name":"o","token":"synthetic-token-000001","company":"c9"}]`},
	} {
		list, get := multiEnv(kv...)
		if _, err := load(list, get, "c1"); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestLoadRejectsGroupRolesWithGroupCompanies(t *testing.T) {
	list, get := env(ssoPrefix+"enabled", "true", ssoPrefix+"base_url", "https://a.example/api", companiesKey, `[{"id":"c2"}]`,
		ssoPrefix+"providers", `[{"id":"kc","idp_metadata_url":"x","group_roles":{"a":"admin"},"group_companies":{"b":{"company":"c2"}}}]`)
	if _, err := load(list, get, "c1"); err == nil || !strings.Contains(err.Error(), "group_roles") {
		t.Fatalf("got %v, want a group_roles conflict", err)
	}
}

func TestSingleCompanyDoesNotCheckCompanies(t *testing.T) {
	list, get := env(scimPrefix+"enabled", "true", scimPrefix+"tokens", `[{"name":"o","token":"synthetic-token-000001","company":"elsewhere"}]`)
	if _, err := load(list, get, "c1"); err != nil {
		t.Fatalf("a single-company setup keeps its behaviour: %v", err)
	}
}

func TestLoadSharedGroupCompanies(t *testing.T) {
	list, get := env(
		groupCompaniesKey, `{"clearml-intern":{"company":"c1","role":"user"},"clearml-employee":[{"company":"c1","role":"user"},{"company":"c2","role":"user"}]}`,
		companiesKey, `[{"id":"c2","name":"Employees"}]`,
		scimPrefix+"enabled", "true",
		scimPrefix+"tokens", `[{"name":"okta","token":"synthetic-token-000001","company":"c1"}]`,
	)
	s, err := load(list, get, "c1")
	if err != nil {
		t.Fatal(err)
	}
	grants := s.SSO.GroupCompanies.Resolve([]string{"clearml-employee"})
	if !s.MultiCompany() || len(grants) != 2 || grants["c1"] != "user" || grants["c2"] != "user" {
		t.Fatalf("settings = %+v, grants = %v", s, grants)
	}
}
