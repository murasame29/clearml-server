package container

import (
	"fmt"
	"net/http"
	"time"

	"github.com/clearml/clearml-server/internal/application/auth"
	"github.com/clearml/clearml-server/internal/application/identity"
	"github.com/clearml/clearml-server/internal/application/scim"
	"github.com/clearml/clearml-server/internal/application/sso"
	infraauth "github.com/clearml/clearml-server/internal/infrastructure/auth"
	"github.com/clearml/clearml-server/internal/infrastructure/clock"
	authmongo "github.com/clearml/clearml-server/internal/infrastructure/mongo/auth"
	identitymongo "github.com/clearml/clearml-server/internal/infrastructure/mongo/identity"
	"github.com/clearml/clearml-server/internal/infrastructure/mongo/sharedstate"
	ssomongo "github.com/clearml/clearml-server/internal/infrastructure/mongo/sso"
	"github.com/clearml/clearml-server/internal/infrastructure/saml"
	"github.com/clearml/clearml-server/internal/infrastructure/scimhttp"
	"github.com/clearml/clearml-server/internal/infrastructure/ssoconfig"
	"github.com/clearml/clearml-server/internal/infrastructure/ssohttp"
)

// IdentityStack is the SSO and SCIM wiring. It is nil when both are disabled, which leaves every response unchanged.
type IdentityStack struct {
	Gate   *identity.Gate
	SSO    *sso.Service
	Routes map[string]http.Handler
}

func newIdentityStack(deps Dependencies, authSvc *auth.Service) (*IdentityStack, error) {
	cfg, err := ssoconfig.Load(deps.Config.APIServer.DefaultCompany)
	if err != nil {
		return nil, fmt.Errorf("load sso/scim settings: %w", err)
	}
	if !cfg.SSO.Enabled && !cfg.SCIM.Enabled {
		return nil, nil
	}
	now := clock.NowFunc(deps.Now)
	store := identitymongo.NewIdentities(deps.Auth, now)
	gate := &identity.Gate{Store: store, TTL: time.Duration(cfg.SCIM.GateTTLSec) * time.Second, Now: deps.Now}
	samlRoles := map[string]identity.ProviderRoles{}
	for _, p := range cfg.SSO.Providers {
		mapping, err := identity.NewRoleMapping(p.GroupRoles)
		if err != nil {
			return nil, err
		}
		samlRoles[p.ID] = identity.ProviderRoles{Mapping: mapping, DefaultRole: p.DefaultRole}
	}
	idSvc := &identity.Service{
		Identities: store, Groups: identitymongo.NewGroups(deps.Auth, now),
		Users: authmongo.NewUsers(deps.Auth, now), Backend: authmongo.NewBackendUsers(deps.Backend, now), Creator: authSvc, Gate: gate,
		Settings: identity.Settings{DefaultRole: cfg.SCIM.DefaultRole, SCIMRoles: cfg.SCIM.GroupRoles, SAMLRoles: samlRoles, MaxMembers: 10000},
	}
	if deps.Access != nil && deps.Access.Engine != nil {
		idSvc.Access = deps.Access.Engine
	}
	stack := &IdentityStack{Gate: gate, Routes: map[string]http.Handler{}}
	if cfg.SCIM.Enabled {
		tokens := make([]scimhttp.Token, 0, len(cfg.SCIM.Tokens))
		for _, t := range cfg.SCIM.Tokens {
			tokens = append(tokens, scimhttp.NewToken(t.Name, t.Token, t.Company))
		}
		stack.Routes[scimhttp.PathPrefix+"/"] = &scimhttp.Handler{
			Service: &scim.Service{Identity: idSvc, MaxResults: cfg.SCIM.MaxResults}, Tokens: tokens, Logger: deps.Logger, TrustForwarded: cfg.SCIM.TrustForwarded,
		}
	}
	if cfg.SSO.Enabled {
		svc, err := newSSOService(deps, cfg, idSvc, authSvc)
		if err != nil {
			return nil, err
		}
		stack.SSO = svc
		stack.Routes[ssohttp.PathPrefix] = &ssohttp.Handler{
			Service: svc, WebURL: cfg.WebURL, Cookie: authSvc.SessionCookie, CookieName: authSvc.CookieName, Logger: deps.Logger,
		}
	}
	return stack, nil
}

func newSSOService(deps Dependencies, cfg ssoconfig.Settings, idSvc *identity.Service, authSvc *auth.Service) (*sso.Service, error) {
	state := sharedstate.New(deps.Backend, deps.Now)
	svc := &sso.Service{
		Settings: cfg.SSO, Providers: map[string]*sso.Provider{}, Flows: ssomongo.Store{State: state}, Users: idSvc,
		Sessions: ssohttp.Sessions{Auth: authSvc, Revocations: infraauth.Revocations{Store: state}, Now: deps.Now},
		Logger:   deps.Logger, Now: deps.Now,
	}
	for _, p := range cfg.SSO.Providers {
		client, err := saml.New(saml.Options{Settings: cfg.SSO, Config: p, Logger: deps.Logger, Now: deps.Now})
		if err != nil {
			return nil, err
		}
		svc.Providers[p.ID] = &sso.Provider{Config: p, SAML: client}
		svc.Order = append(svc.Order, p.ID)
	}
	return svc, nil
}
