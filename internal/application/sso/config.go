// Package sso runs the SAML 2.0 service provider flows: login, assertion handling, provisioning hand-off and logout.
package sso

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/clearml/clearml-server/internal/application/identity"
)

var providerIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// Settings is the SSO configuration.
type Settings struct {
	Enabled bool
	// BaseURL is the browser-visible API root, for example https://clearml.example.com/api.
	BaseURL        string
	Exclusive      bool
	GroupCompanies identity.GroupCompanies
	Providers      []ProviderConfig
}

// Attributes names the SAML attributes that carry user data.
type Attributes struct {
	Email      string `json:"email"`
	Name       string `json:"name"`
	GivenName  string `json:"given_name"`
	FamilyName string `json:"family_name"`
	Groups     string `json:"groups"`
}

// ProviderConfig configures one SAML identity provider.
type ProviderConfig struct {
	ID                string            `json:"id"`
	DisplayName       string            `json:"display_name"`
	Company           string            `json:"company"`
	IDPMetadataURL    string            `json:"idp_metadata_url"`
	IDPMetadataFile   string            `json:"idp_metadata_file"`
	IDPMetadataXML    string            `json:"idp_metadata_xml"`
	IDPEntityID       string            `json:"idp_entity_id"`
	IDPSSOURL         string            `json:"idp_sso_url"`
	IDPSLOURL         string            `json:"idp_slo_url"`
	IDPCertificates   []string          `json:"idp_certificates"`
	SPEntityID        string            `json:"sp_entity_id"`
	SPCertificateFile string            `json:"sp_certificate_file"`
	SPPrivateKeyFile  string            `json:"sp_private_key_file"`
	SignRequests      bool              `json:"sign_requests"`
	SSOBinding        string            `json:"sso_binding"`
	NameIDFormat      string            `json:"name_id_format"`
	Attributes        Attributes        `json:"attributes"`
	JIT               *bool             `json:"jit"`
	DefaultRole       string            `json:"default_role"`
	GroupRoles        map[string]string `json:"group_roles"`
	// GroupCompanies maps SAML groups to companies and roles; see docs/auth/rbac.md §1.5.
	GroupCompanies    identity.GroupCompanies `json:"group_companies"`
	UnmappedGroups    string                  `json:"unmapped_groups"`
	AllowIDPInitiated bool                    `json:"allow_idp_initiated"`
	AllowedDomains    []string                `json:"allowed_email_domains"`
	// LinkByEmail lets a first sign-in take over an existing user with the same e-mail. It is implied by
	// allowed_email_domains; without either, existing users are never linked by e-mail.
	LinkByEmail     bool `json:"link_by_email"`
	ClockSkewSec    *int `json:"clock_skew_sec"`
	MaxAssertionAge *int `json:"max_assertion_age_sec"`
	SLOEnabled      bool `json:"slo_enabled"`
}

// Defaults for optional provider settings.
const (
	DefaultClockSkewSec    = 60
	DefaultMaxAssertionAge = 300
)

// WithDefaults fills the optional settings.
func (p ProviderConfig) WithDefaults(settings Settings, defaultCompany string) ProviderConfig {
	if p.DisplayName == "" {
		p.DisplayName = p.ID
	}
	if p.Company == "" {
		p.Company = defaultCompany
	}
	if p.SPEntityID == "" {
		p.SPEntityID = settings.URL("/sso/saml/" + p.ID + "/metadata")
	}
	if p.SSOBinding == "" {
		p.SSOBinding = "redirect"
	}
	if p.NameIDFormat == "" {
		p.NameIDFormat = "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress"
	}
	if p.DefaultRole == "" {
		p.DefaultRole = "user"
	}
	if len(p.GroupCompanies) > 0 && p.UnmappedGroups == "" {
		p.UnmappedGroups = identity.UnmappedDeny
	}
	d := &p.Attributes
	for field, def := range map[*string]string{
		&d.Email: "email", &d.Name: "displayName", &d.GivenName: "givenName", &d.FamilyName: "surname", &d.Groups: "groups",
	} {
		if *field == "" {
			*field = def
		}
	}
	if p.ClockSkewSec == nil {
		v := DefaultClockSkewSec
		p.ClockSkewSec = &v
	}
	if p.MaxAssertionAge == nil {
		v := DefaultMaxAssertionAge
		p.MaxAssertionAge = &v
	}
	return p
}

// JITEnabled reports whether unknown users may be created at sign-in.
func (p ProviderConfig) JITEnabled() bool { return p.JIT == nil || *p.JIT }

// URL joins a path onto the API root.
func (s Settings) URL(path string) string { return strings.TrimRight(s.BaseURL, "/") + path }

// ACSURL, SLOURL and MetadataURL are the endpoints of a provider.
func (s Settings) ACSURL(id string) string      { return s.URL("/sso/saml/" + id + "/acs") }
func (s Settings) SLOURL(id string) string      { return s.URL("/sso/saml/" + id + "/slo") }
func (s Settings) MetadataURL(id string) string { return s.URL("/sso/saml/" + id + "/metadata") }

// Validate rejects a configuration the server must not start with.
func (s Settings) Validate() error {
	if _, err := identity.NewGroupCompanies(s.GroupCompanies); err != nil {
		return fmt.Errorf("sso: group_companies: %w", err)
	}
	if !s.Enabled {
		return nil
	}
	u, err := url.Parse(s.BaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("sso: base_url must be an absolute http(s) URL")
	}
	seen := map[string]bool{}
	for i, p := range s.Providers {
		if !providerIDPattern.MatchString(p.ID) {
			return fmt.Errorf("sso: provider %d: id %q must be letters, digits, '-' or '_'", i, p.ID)
		}
		if seen[strings.ToLower(p.ID)] {
			return fmt.Errorf("sso: duplicate provider id %q", p.ID)
		}
		seen[strings.ToLower(p.ID)] = true
		if err := p.validate(); err != nil {
			return fmt.Errorf("sso: provider %q: %w", p.ID, err)
		}
	}
	return nil
}

func (p ProviderConfig) validate() error {
	hasMetadata := p.IDPMetadataURL != "" || p.IDPMetadataFile != "" || p.IDPMetadataXML != ""
	manual := p.IDPSSOURL != "" && p.IDPEntityID != "" && len(p.IDPCertificates) > 0
	if !hasMetadata && !manual {
		return errors.New("set idp_metadata_url, idp_metadata_file, idp_metadata_xml or idp_entity_id, idp_sso_url and idp_certificates")
	}
	if p.SPEntityID != "" {
		if u, err := url.Parse(p.SPEntityID); err != nil || u.Scheme == "" {
			return errors.New("sp_entity_id must be a URL or URN")
		}
	}
	if (p.SPCertificateFile == "") != (p.SPPrivateKeyFile == "") {
		return errors.New("sp_certificate_file and sp_private_key_file must be set together")
	}
	if p.SLOEnabled && p.SPPrivateKeyFile == "" {
		return errors.New("slo_enabled needs sp_certificate_file and sp_private_key_file: logout requests are always signed")
	}
	if p.SignRequests && p.SPPrivateKeyFile == "" {
		return errors.New("sign_requests needs sp_certificate_file and sp_private_key_file")
	}
	if p.SSOBinding != "" && p.SSOBinding != "redirect" && p.SSOBinding != "post" {
		return errors.New("sso_binding must be redirect or post")
	}
	if p.DefaultRole != "" && !identity.ValidRole(p.DefaultRole) {
		return fmt.Errorf("default_role %q is not a company role", p.DefaultRole)
	}
	if _, err := identity.NewRoleMapping(p.GroupRoles); err != nil {
		return err
	}
	if len(p.GroupCompanies) > 0 && len(p.GroupRoles) > 0 {
		return errors.New("group_roles and group_companies cannot be used together: group_companies decides the role of each company")
	}
	if _, err := identity.NewGroupCompanies(p.GroupCompanies); err != nil {
		return err
	}
	switch p.UnmappedGroups {
	case "", identity.UnmappedDeny, identity.UnmappedProviderCompany:
	default:
		return fmt.Errorf("unmapped_groups %q must be deny or provider_company", p.UnmappedGroups)
	}
	return nil
}

// MultiCompany reports whether any provider maps groups to companies.
func (s Settings) MultiCompany() bool {
	return s.Enabled && (len(s.GroupCompanies) > 0 || slices.ContainsFunc(s.Providers, func(p ProviderConfig) bool { return len(p.GroupCompanies) > 0 }))
}
