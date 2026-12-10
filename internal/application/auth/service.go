// Package auth implements the auth.* API endpoints and the request authenticator.
package auth

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	infra "github.com/clearml/clearml-server/internal/application/auth/contract"
	"github.com/clearml/clearml-server/internal/model"
)

// CompanySwitcher finds the user of the same person in another company (multi-company sign-in).
type CompanySwitcher interface {
	// SwitchCompany returns the user ID in the company; ok is false when the person is not an active member.
	SwitchCompany(ctx context.Context, userID, company string) (id string, ok bool, err error)
}

// Service holds the auth business logic.
type Service struct {
	Users      infra.UserStore
	Companies  infra.CompanyStore
	Backend    infra.BackendUserStore
	Tokens     infra.TokenService
	Settings   infra.Settings
	CookieName string
	// Switcher is nil unless providers map groups to companies; auth.login then accepts a company.
	Switcher CompanySwitcher
}

func notFound(err error) bool { return errors.Is(err, model.ErrNotFound) }

// TokenForUser issues a token for an existing user (company optional).
func (s *Service) TokenForUser(ctx context.Context, userID, company string, expirationSec int64) (string, error) {
	user, err := s.Users.Get(ctx, userID, company)
	if notFound(err) {
		return "", infra.InvalidUserID("", queryKV(userID, company)...)
	}
	if err != nil {
		return "", err
	}
	companyID := company
	if companyID == "" {
		companyID = user.Company
	}
	comp, err := s.Companies.Get(ctx, companyID)
	if notFound(err) {
		return "", infra.InvalidID("invalid company associated with user", "company", companyID)
	}
	if err != nil {
		return "", err
	}
	return s.Tokens.Create(infra.TokenIdentity{
		User: userID, Company: companyID, Role: user.Role, UserName: user.Name, CompanyName: comp.Name,
	}, expirationSec, nil)
}

func queryKV(id, company string) []any {
	kv := []any{"id", id}
	if company != "" {
		kv = append(kv, "company", company)
	}
	return kv
}

// CreateUser creates the user in the auth and backend databases.
func (s *Service) CreateUser(ctx context.Context, name, company, role, email, family, given, avatar string) (string, error) {
	if _, err := s.Companies.Get(ctx, company); err != nil {
		if notFound(err) {
			return "", infra.InvalidID("", "company", company)
		}
		return "", err
	}
	id, err := newID()
	if err != nil {
		return "", err
	}
	err = s.Users.Insert(ctx, &infra.User{ID: id, Name: name, Company: company, Role: role, Email: email})
	if errors.Is(err, model.ErrDuplicate) {
		return "", infra.ExpectedUniqueData("", "email", email)
	}
	if err != nil {
		return "", err
	}
	exists, err := s.Backend.Exists(ctx, id)
	if err == nil && exists {
		err = infra.UserIDExists("", "id", id)
	}
	if err == nil {
		err = s.Backend.Insert(ctx, &infra.BackendUser{
			ID: id, Company: company, Name: name, FamilyName: family, GivenName: given, Avatar: avatar,
			CreatedInVersion: s.Settings.ServerVersion,
		})
	}
	if err != nil {
		_, _ = s.Users.Delete(ctx, id, "")
		return "", infra.GeneralError("failed adding new user", "ex", err.Error())
	}
	return id, nil
}

// CreateCredentials generates a new key/secret pair for the user.
func (s *Service) CreateCredentials(ctx context.Context, userID, company, label string) (infra.Credential, error) {
	key, err := infra.NewClientID()
	if err != nil {
		return infra.Credential{}, err
	}
	secret, err := infra.NewSecretKey()
	if err != nil {
		return infra.Credential{}, err
	}
	cred := infra.Credential{Key: key, Secret: secret, Label: label}
	n, created, err := s.Users.AddCredential(ctx, userID, company, cred)
	if err != nil {
		return infra.Credential{}, err
	}
	cred.Created = &created
	if n == 0 {
		return infra.Credential{}, infra.InvalidUserID("", "id", userID, "company", company)
	}
	return cred, nil
}

// RevokeToken blocks the session of the bearer token found in the headers.
func (s *Service) RevokeToken(ctx context.Context, headers http.Header) error {
	authorization := headers.Get("Authorization")
	if authorization == "" {
		if c, err := (&http.Request{Header: headers}).Cookie(s.CookieName); err == nil {
			authorization = "Bearer " + c.Value
		}
	}
	kind, data, _ := strings.Cut(authorization, " ")
	if kind != "Bearer" {
		return nil
	}
	tok, err := s.Tokens.Decode(data)
	if err != nil {
		return nil
	}
	return s.Tokens.Revoke(ctx, tok)
}

// RegisterWithService registers the auth endpoints on a prebuilt service.
func RegisterWithService(registry model.Registry, svc *Service) error {
	return registerWith(registry, svc)
}

// SessionCookie builds the session cookie; an empty value clears it.
func (s *Service) SessionCookie(value string) *http.Cookie {
	st := s.Settings
	c := &http.Cookie{
		Name: s.CookieName, Value: value, Path: "/", HttpOnly: st.CookieHTTPOnly, Secure: st.CookieSecure,
		Domain: st.CookieDomain, MaxAge: int(min(st.CookieMaxAge, math.MaxInt32)),
	}
	switch strings.ToLower(st.CookieSameSite) {
	case "strict":
		c.SameSite = http.SameSiteStrictMode
	case "none":
		c.SameSite = http.SameSiteNoneMode
	default:
		c.SameSite = http.SameSiteLaxMode
	}
	if value == "" {
		c.MaxAge = -1
		c.Expires = time.Unix(0, 0)
	}
	return c
}
