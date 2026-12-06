// Package login implements the login.supported_modes and login.logout endpoints.
package login

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/platformapi/httpx"
	"github.com/clearml/clearml-server/internal/application/platformapi/port"
	"github.com/clearml/clearml-server/internal/application/platformapi/settings"
	"github.com/clearml/clearml-server/internal/application/sso"
	"github.com/clearml/clearml-server/internal/model"
	"github.com/clearml/clearml-server/internal/model/apierr"
)

// SSOProviders lists the SAML providers shown on the login page.
type SSOProviders interface {
	ListProviders(prefix string) []sso.ProviderInfo
	Exclusive() bool
}

// Service holds the login use cases.
type Service struct {
	Settings settings.Settings
	Auth     model.Authenticator
	Revoker  port.TokenRevoker
	// SSO is nil when SSO is disabled.
	SSO SSOProviders
	Now func() time.Time
}

// Register adds the login endpoints to the registry.
func (s *Service) Register(registry model.Registry) error {
	endpoints := []model.Endpoint{
		{Name: "login.supported_modes", MinVersion: model.Version{Major: 1}, Handler: httpx.Handle(s.supportedModes)},
		{Name: "login.logout", MinVersion: model.Version{Major: 2, Minor: 13}, Handler: s.logout},
	}
	for _, endpoint := range endpoints {
		if err := registry.Register(endpoint); err != nil {
			return err
		}
	}
	return nil
}

type guestMode struct {
	Enabled  bool   `json:"enabled"`
	Name     string `json:"name,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
}

type basicMode struct {
	Enabled bool      `json:"enabled"`
	Guest   guestMode `json:"guest"`
}

type serverErrors struct {
	MissedESUpgrade   bool `json:"missed_es_upgrade"`
	ESConnectionError bool `json:"es_connection_error"`
}

type supportedModes struct {
	Basic         basicMode      `json:"basic"`
	ServerErrors  serverErrors   `json:"server_errors"`
	SSO           map[string]any `json:"sso"`
	SSOProviders  []any          `json:"sso_providers"`
	SSOExclusive  *bool          `json:"sso_exclusive,omitempty"`
	Authenticated bool           `json:"authenticated"`
}

func (s *Service) supportedModes(ctx context.Context, req *model.Request) (any, error) {
	guest := guestMode{}
	if s.Settings.FixedUsersEnabled && s.Settings.Guest.Enabled {
		g := s.Settings.Guest
		guest = guestMode{Enabled: true, Name: g.Name, Username: g.Username, Password: g.Password}
	}
	identity := httpx.OptionalIdentity(ctx, req, s.Auth, s.Settings.SessionCookieName)
	modes := supportedModes{
		Basic:         basicMode{Enabled: s.Settings.FixedUsersEnabled, Guest: guest},
		ServerErrors:  serverErrors{MissedESUpgrade: s.Settings.MissedESUpgrade, ESConnectionError: s.Settings.ESConnectionError},
		SSO:           map[string]any{},
		SSOProviders:  []any{},
		Authenticated: identity != nil,
	}
	if s.SSO != nil {
		for _, p := range s.SSO.ListProviders("") {
			modes.SSO[p.Name] = p.URL
			modes.SSOProviders = append(modes.SSOProviders, map[string]any{"name": p.Name, "display_name": p.DisplayName, "url": p.URL})
		}
		exclusive := s.SSO.Exclusive()
		modes.SSOExclusive = &exclusive
	}
	return modes, nil
}

func (s *Service) logout(ctx context.Context, req *model.Request) *model.Response {
	if identity := httpx.OptionalIdentity(ctx, req, s.Auth, s.Settings.SessionCookieName); identity != nil {
		if err := s.revoke(ctx, req); err != nil {
			return apierr.Respond(err)
		}
	}
	resp := model.OK(map[string]any{})
	resp.Cookies = []*http.Cookie{{
		Name:     s.Settings.SessionCookieName,
		Value:    "",
		Path:     "/",
		Domain:   s.Settings.CookieDomain,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
		HttpOnly: true,
		Secure:   s.Settings.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	}}
	return resp
}

func (s *Service) revoke(ctx context.Context, req *model.Request) error {
	claims, ok := s.tokenClaims(req)
	if !ok || claims.SessionID == "" {
		return nil
	}
	if s.Revoker == nil {
		return apierr.InternalError.New("token revocation is not configured")
	}
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	expiration := claims.Exp
	if expiration == 0 {
		expiration = now.Unix() + s.Settings.DefaultExpirationSec
	}
	if err := s.Revoker.Revoke(ctx, claims.SessionID, expiration, now.Unix()); err != nil {
		return apierr.InternalError.New(err.Error())
	}
	return nil
}

type tokenClaims struct {
	SessionID string `json:"session_id"`
	Exp       int64  `json:"exp"`
}

// tokenClaims reads the claims of the bearer token or session cookie already accepted by the authenticator.
func (s *Service) tokenClaims(req *model.Request) (tokenClaims, bool) {
	raw := ""
	if header := req.Headers.Get("Authorization"); header != "" {
		scheme, value, _ := strings.Cut(header, " ")
		if strings.EqualFold(scheme, "bearer") {
			raw = strings.TrimSpace(value)
		}
	}
	if raw == "" {
		if cookie, err := httpx.Cookie(req.Headers, s.Settings.SessionCookieName); err == nil {
			raw = cookie.Value
		}
	}
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return tokenClaims{}, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return tokenClaims{}, false
	}
	var claims tokenClaims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return tokenClaims{}, false
	}
	return claims, true
}
