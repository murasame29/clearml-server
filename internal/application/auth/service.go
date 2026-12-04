// Package auth implements the auth.* API endpoints and the request authenticator.
package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	infra "github.com/clearml/clearml-server/internal/infrastructure/auth"
	authmongo "github.com/clearml/clearml-server/internal/infrastructure/mongo/auth"
	"github.com/clearml/clearml-server/internal/model"
)

// Service holds the auth business logic.
type Service struct {
	Users      infra.UserStore
	Companies  infra.CompanyStore
	Backend    infra.BackendUserStore
	Tokens     *infra.Tokens
	Settings   infra.Settings
	CookieName string
	Now        func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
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
	now := s.now()
	err = s.Users.Insert(ctx, &infra.User{ID: id, Name: name, Company: company, Role: role, Email: email, Created: &now})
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
			Created: &now, CreatedInVersion: s.Settings.ServerVersion,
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
	now := s.now()
	cred := infra.Credential{Key: key, Secret: secret, Label: label, Created: &now}
	n, err := s.Users.AddCredential(ctx, userID, company, cred)
	if err != nil {
		return infra.Credential{}, err
	}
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

// NewAuthenticator builds the request authenticator from the shared dependencies.
func NewAuthenticator(deps model.Dependencies) (model.Authenticator, error) {
	svc, err := newService(deps)
	if err != nil {
		return nil, err
	}
	return &infra.Authenticator{
		Users: svc.Users, Companies: svc.Companies, Tokens: svc.Tokens, Settings: svc.Settings, Now: deps.Now,
	}, nil
}

func newService(deps model.Dependencies) (*Service, error) {
	settings, err := infra.LoadSettings()
	if err != nil {
		return nil, err
	}
	cookie := deps.Config.APIServer.SessionCookieName
	if cookie == "" {
		cookie = "clearml_token_basic"
	}
	return &Service{
		Users:     authmongo.NewUsers(deps.AuthMongo),
		Companies: authmongo.NewCompanies(deps.Mongo),
		Backend:   authmongo.NewBackendUsers(deps.Mongo),
		Tokens: &infra.Tokens{
			Settings: settings, Revocations: infra.RedisRevocations{Client: deps.Redis},
			APIVersion: deps.Config.APIServer.MaxVersion, Now: deps.Now,
		},
		Settings:   settings,
		CookieName: cookie,
		Now:        deps.Now,
	}, nil
}
