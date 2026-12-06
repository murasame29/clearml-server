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
