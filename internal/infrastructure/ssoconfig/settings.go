// Package ssoconfig reads the SSO and SCIM settings from CLEARML__apiserver__auth__{sso,scim}__* (HOCON is flattened to these).
package ssoconfig

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/clearml/clearml-server/internal/application/identity"
	"github.com/clearml/clearml-server/internal/application/sso"
)

const (
	ssoPrefix  = "CLEARML__apiserver__auth__sso__"
	scimPrefix = "CLEARML__apiserver__auth__scim__"
	// companiesKey is the JSON list of companies created at startup in addition to the default one.
	companiesKey      = "CLEARML__apiserver__auth__companies"
	groupCompaniesKey = "CLEARML__apiserver__auth__group_companies"
)

// Company is an additional company created at startup.
type Company struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Token is a SCIM client token from the configuration.
type Token struct {
	Name    string `json:"name"`
	Token   string `json:"token"`
	Company string `json:"company"`
}

// SCIM holds the SCIM settings.
type SCIM struct {
	Enabled     bool
	Tokens      []Token
	MaxResults  int
	DefaultRole string
	GroupRoles  identity.RoleMapping
	GateTTLSec  int
	// TrustForwarded builds SCIM links from X-Forwarded-* headers.
	TrustForwarded bool
}

// Settings is everything SSO and SCIM need.
type Settings struct {
	SSO sso.Settings
	// WebURL is where the browser returns after sign-in, by default the origin of the SSO base URL.
	WebURL string
	SCIM   SCIM
	// Companies are created at startup in addition to the default company.
	Companies []Company
}

// MultiCompany reports whether one person can belong to several companies.
func (s Settings) MultiCompany() bool { return len(s.SSO.GroupCompanies) > 0 || s.SSO.MultiCompany() }

// LoadCompanies reads the additional companies from the process environment.
func LoadCompanies() ([]Company, error) { return companies(os.Getenv) }

func companies(get getenv) ([]Company, error) {
	raw := strings.TrimSpace(get(companiesKey))
	if raw == "" {
		return nil, nil
	}
	var list []Company
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&list); err != nil {
		return nil, fmt.Errorf("%s must be a JSON list of {id, name}: %w", companiesKey, err)
	}
	seen := map[string]bool{}
	for i := range list {
		c := &list[i]
		c.ID, c.Name = strings.TrimSpace(c.ID), strings.TrimSpace(c.Name)
		if c.ID == "" {
			return nil, fmt.Errorf("%s: entry %d has no id", companiesKey, i)
		}
		if c.Name == "" {
			c.Name = c.ID
		}
		if seen[c.ID] {
			return nil, fmt.Errorf("%s: company %q is listed twice", companiesKey, c.ID)
		}
		seen[c.ID] = true
	}
	return list, nil
}

// checkCompanies rejects settings that name a company that does not exist. It only applies when
// multiple companies are in use, so a single-company setup keeps its current behaviour.
func (s Settings) checkCompanies(defaultCompany string) error {
	if !s.MultiCompany() && len(s.Companies) == 0 {
		return nil
	}
	known := map[string]bool{defaultCompany: true}
	for _, c := range s.Companies {
		known[c.ID] = true
	}
	for group, grants := range s.SSO.GroupCompanies {
		for _, grant := range grants {
			if !known[grant.Company] {
				return fmt.Errorf("group %q maps to company %q, which is neither the default company nor listed in %s",
					group, grant.Company, companiesKey)
			}
		}
	}
	for _, p := range s.SSO.Providers {
		if !known[p.Company] {
			return fmt.Errorf("sso provider %q: company %q is neither the default company nor listed in %s", p.ID, p.Company, companiesKey)
		}
		for group, grants := range p.GroupCompanies {
			for _, grant := range grants {
				if !known[grant.Company] {
					return fmt.Errorf("sso provider %q: group %q maps to company %q, which is neither the default company nor listed in %s",
						p.ID, group, grant.Company, companiesKey)
				}
			}
		}
	}
	if s.SCIM.Enabled {
		for _, t := range s.SCIM.Tokens {
			if !known[t.Company] {
				return fmt.Errorf("scim token %q: company %q is neither the default company nor listed in %s", t.Name, t.Company, companiesKey)
			}
		}
	}
	return nil
}

type getenv func(string) string

func boolValue(get getenv, key string, def bool) (bool, error) {
	raw := strings.TrimSpace(get(key))
	if raw == "" {
		return def, nil
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%s: %w", key, err)
	}
	return v, nil
}

func intValue(get getenv, key string, def int) (int, error) {
	raw := strings.TrimSpace(get(key))
	if raw == "" {
		return def, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("%s must be a non-negative integer", key)
	}
	return v, nil
}

// groupRoles merges a JSON object value with the per-group keys HOCON flattening produces (key__<group>=role).
func groupRoles(environ []string, key string, get getenv) (map[string]string, error) {
	out := map[string]string{}
	if raw := strings.TrimSpace(get(key)); raw != "" {
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			return nil, fmt.Errorf("%s must be a JSON object of group to role: %w", key, err)
		}
	}
	for _, kv := range environ {
		name, value, _ := strings.Cut(kv, "=")
		if group, ok := strings.CutPrefix(name, key+"__"); ok && group != "" {
			out[group] = value
		}
	}
	return out, nil
}

// Load reads the settings from the process environment.
func Load(defaultCompany string) (Settings, error) {
	return load(os.Environ(), os.Getenv, defaultCompany)
}

func load(environ []string, get getenv, defaultCompany string) (Settings, error) {
	var s Settings
	var err error
	if s.SSO.Enabled, err = boolValue(get, ssoPrefix+"enabled", false); err != nil {
		return s, err
	}
	if s.SSO.Exclusive, err = boolValue(get, ssoPrefix+"exclusive", false); err != nil {
		return s, err
	}
	s.SSO.BaseURL = strings.TrimRight(strings.TrimSpace(get(ssoPrefix+"base_url")), "/")
	s.WebURL = strings.TrimRight(strings.TrimSpace(get(ssoPrefix+"web_url")), "/")
	if raw := strings.TrimSpace(get(groupCompaniesKey)); raw != "" {
		if err := json.Unmarshal([]byte(raw), &s.SSO.GroupCompanies); err != nil {
			return s, fmt.Errorf("%s must be a JSON object of group grants: %w", groupCompaniesKey, err)
		}
	}
	if raw := strings.TrimSpace(get(ssoPrefix + "providers")); raw != "" && s.SSO.Enabled {
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&s.SSO.Providers); err != nil {
			return s, fmt.Errorf("%sproviders must be a JSON list of providers: %w", ssoPrefix, err)
		}
	}
	if err := s.SSO.Validate(); err != nil {
		return s, err
	}
	if s.SSO.GroupCompanies, err = identity.NewGroupCompanies(s.SSO.GroupCompanies); err != nil {
		return s, err
	}
	for i := range s.SSO.Providers {
		s.SSO.Providers[i] = s.SSO.Providers[i].WithDefaults(s.SSO, defaultCompany)
	}
	if s.SSO.Enabled && s.WebURL == "" {
		s.WebURL = origin(s.SSO.BaseURL)
	}
	if err := loadSCIM(&s.SCIM, environ, get, defaultCompany); err != nil {
		return s, err
	}
	if s.Companies, err = companies(get); err != nil {
		return s, err
	}
	if err := s.checkCompanies(defaultCompany); err != nil {
		return s, err
	}
	return s, nil
}

func origin(raw string) string {
	scheme, rest, ok := strings.Cut(raw, "://")
	if !ok {
		return raw
	}
	host, _, _ := strings.Cut(rest, "/")
	return scheme + "://" + host
}

func loadSCIM(s *SCIM, environ []string, get getenv, defaultCompany string) error {
	var err error
	if s.Enabled, err = boolValue(get, scimPrefix+"enabled", false); err != nil {
		return err
	}
	if s.MaxResults, err = intValue(get, scimPrefix+"max_results", 200); err != nil {
		return err
	}
	if s.GateTTLSec, err = intValue(get, scimPrefix+"gate_cache_sec", 5); err != nil {
		return err
	}
	if s.TrustForwarded, err = boolValue(get, scimPrefix+"trust_forwarded_headers", false); err != nil {
		return err
	}
	s.DefaultRole = strings.TrimSpace(get(scimPrefix + "default_role"))
	if s.DefaultRole == "" {
		s.DefaultRole = "user"
	}
	if !identity.ValidRole(s.DefaultRole) {
		return fmt.Errorf("%sdefault_role %q is not a company role", scimPrefix, s.DefaultRole)
	}
	raw, err := groupRoles(environ, scimPrefix+"group_roles", get)
	if err != nil {
		return err
	}
	if s.GroupRoles, err = identity.NewRoleMapping(raw); err != nil {
		return fmt.Errorf("%sgroup_roles: %w", scimPrefix, err)
	}
	if !s.Enabled {
		return nil
	}
	if raw := strings.TrimSpace(get(scimPrefix + "tokens")); raw != "" {
		if err := json.Unmarshal([]byte(raw), &s.Tokens); err != nil {
			return fmt.Errorf("%stokens must be a JSON list: %w", scimPrefix, err)
		}
	}
	if len(s.Tokens) == 0 {
		return errors.New("scim is enabled but no tokens are configured")
	}
	seen := map[string]bool{}
	for i := range s.Tokens {
		t := &s.Tokens[i]
		if len(t.Token) < 16 {
			return fmt.Errorf("scim token %q must be at least 16 characters", t.Name)
		}
		if seen[t.Token] {
			return fmt.Errorf("scim token %q is configured twice", t.Name)
		}
		seen[t.Token] = true
		if t.Company == "" {
			t.Company = defaultCompany
		}
	}
	return nil
}
