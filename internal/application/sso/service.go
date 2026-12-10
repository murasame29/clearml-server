package sso

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/identity"
	"github.com/clearml/clearml-server/internal/model"
)

// Failure codes shown on the login page. Details stay in the log.
const (
	CodeInvalidResponse = "invalid_response"
	CodeExpired         = "expired"
	CodeReplay          = "replay"
	CodeNotAllowed      = "not_allowed"
	CodeUserDisabled    = "user_disabled"
	CodeProvisioning    = "provisioning_failed"
)

const flowTTL = 10 * time.Minute

// Failure is a sign-in error with a user-safe code.
type Failure struct {
	Code string
	Err  error
}

func (f *Failure) Error() string { return f.Code + ": " + f.Err.Error() }
func (f *Failure) Unwrap() error { return f.Err }

func fail(code string, format string, args ...any) *Failure {
	return &Failure{Code: code, Err: fmt.Errorf(format, args...)}
}

// ErrUnknownProvider is returned for a provider ID that is not configured.
var ErrUnknownProvider = errors.New("unknown sso provider")

// Redirect sends the browser to the identity provider: either a URL or a self-submitting HTML form.
type Redirect struct {
	URL  string
	HTML []byte
}

// AuthnRequest is a request for the identity provider together with its ID.
type AuthnRequest struct {
	ID string
	Redirect
}

// Assertion is a verified SAML assertion reduced to the fields the flow needs.
type Assertion struct {
	ID           string
	Issuer       string
	InResponseTo string
	NameID       string
	NameIDFormat string
	SessionIndex string
	Attributes   map[string][]string
	NotOnOrAfter time.Time
}

// SAMLClient is the protocol adapter of one provider. ParseResponse verifies the XML signature, issuer, audience,
// recipient, time window, assertion count and age before it returns.
type SAMLClient interface {
	Metadata(ctx context.Context) ([]byte, error)
	NewAuthnRequest(ctx context.Context, relayState string) (*AuthnRequest, error)
	ParseResponse(ctx context.Context, samlResponse string) (*Assertion, error)
	NewLogoutRequest(ctx context.Context, nameID, sessionIndex, relayState string) (*Redirect, error)
}

// Provider couples a configuration with its protocol adapter.
type Provider struct {
	Config ProviderConfig
	SAML   SAMLClient
}

// Flow is a pending SP-initiated login.
type Flow struct {
	Provider  string `json:"provider"`
	RequestID string `json:"request_id"`
	Next      string `json:"next"`
	// Nonce binds the flow to the browser that started it: the ACS is a cross-site POST, so RelayState alone
	// would let an attacker complete their own flow in a victim's browser (login CSRF).
	Nonce string `json:"nonce"`
}

// SessionRecord links a ClearML session to the identity provider session.
type SessionRecord struct {
	SessionID    string `json:"session_id"`
	UserID       string `json:"user_id"`
	Provider     string `json:"provider"`
	Subject      string `json:"subject"`
	SessionIndex string `json:"session_index"`
}

// FlowStore keeps short-lived login state. Its failures reject the login.
type FlowStore interface {
	SaveFlow(ctx context.Context, relayState string, f Flow, ttl time.Duration) error
	// TakeFlow reads and deletes the flow; a missing one is model.ErrNotFound.
	TakeFlow(ctx context.Context, relayState string) (*Flow, error)
	// FirstUse records the key and reports whether it was new.
	FirstUse(ctx context.Context, key string, ttl time.Duration) (bool, error)
	SaveSession(ctx context.Context, rec SessionRecord, ttl time.Duration) error
	SessionByID(ctx context.Context, sessionID string) (*SessionRecord, error)
	// SessionByUser returns the latest SSO session of the user through the provider.
	SessionByUser(ctx context.Context, provider, userID string) (*SessionRecord, error)
}

// Session is a ClearML session token.
type Session struct {
	Token   string
	ID      string
	UserID  string
	Expires time.Time
}

// Sessions issues, inspects and revokes ClearML session tokens.
type Sessions interface {
	Issue(ctx context.Context, userID, company string) (Session, error)
	// Inspect decodes a token without checking revocation.
	Inspect(token string) (Session, error)
	Revoke(ctx context.Context, sessionID string, expires time.Time) error
}

// Users provisions the user of an assertion.
type Users interface {
	LoginSAML(ctx context.Context, in identity.SAMLLogin) (*identity.SAMLResult, error)
}

// Service runs the SAML flows.
type Service struct {
	Settings  Settings
	Providers map[string]*Provider
	Order     []string
	Flows     FlowStore
	Users     Users
	Sessions  Sessions
	Logger    *slog.Logger
	Now       func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) logger() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.Default()
}

func (s *Service) provider(id string) (*Provider, error) {
	if p, ok := s.Providers[id]; ok {
		return p, nil
	}
	return nil, ErrUnknownProvider
}

// ProviderInfo is a provider as the login page lists it.
type ProviderInfo struct {
	Name        string
	DisplayName string
	URL         string
}

// Exclusive reports whether the login page shows only SSO.
func (s *Service) Exclusive() bool { return s != nil && s.Settings.Exclusive }

// ListProviders returns the providers in configuration order. prefix replaces the configured API root in the URLs.
func (s *Service) ListProviders(prefix string) []ProviderInfo {
	if s == nil {
		return nil
	}
	root := strings.TrimRight(prefix, "/")
	if root == "" {
		root = strings.TrimRight(s.Settings.BaseURL, "/")
	}
	out := make([]ProviderInfo, 0, len(s.Order))
	for _, id := range s.Order {
		p := s.Providers[id]
		out = append(out, ProviderInfo{Name: id, DisplayName: p.Config.DisplayName, URL: root + "/sso/saml/" + id + "/login"})
	}
	return out
}

// Metadata returns the SP metadata XML of a provider.
func (s *Service) Metadata(ctx context.Context, id string) ([]byte, error) {
	p, err := s.provider(id)
	if err != nil {
		return nil, err
	}
	return p.SAML.Metadata(ctx)
}

// SafeNext keeps only a local path, so a login cannot redirect to another site.
func SafeNext(next string) string {
	if next == "" || next[0] != '/' || strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\\\r\n\t") {
		return "/"
	}
	u, err := url.Parse(next)
	if err != nil || u.Scheme != "" || u.Host != "" {
		return "/"
	}
	return next
}

func randomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// Started is a begun login: the redirect to the identity provider and the nonce the browser must present at the ACS.
type Started struct {
	Redirect
	Nonce string
}

// Start begins an SP-initiated login.
func (s *Service) Start(ctx context.Context, id, next string) (*Started, error) {
	p, err := s.provider(id)
	if err != nil {
		return nil, err
	}
	relay := randomToken(24)
	req, err := p.SAML.NewAuthnRequest(ctx, relay)
	if err != nil {
		return nil, fmt.Errorf("build authn request: %w", err)
	}
	nonce := randomToken(24)
	if err := s.Flows.SaveFlow(ctx, relay, Flow{Provider: id, RequestID: req.ID, Next: SafeNext(next), Nonce: nonce}, flowTTL); err != nil {
		return nil, fmt.Errorf("save login flow: %w", err)
	}
	return &Started{Redirect: req.Redirect, Nonce: nonce}, nil
}

// LoginResult is a successful sign-in.
type LoginResult struct {
	Session Session
	Next    string
}

// Complete verifies the response of the identity provider and signs the user in. nonce is the value of the flow
// cookie the browser sent; it is only checked for SP-initiated responses.
func (s *Service) Complete(ctx context.Context, id, samlResponse, relayState, nonce string) (*LoginResult, error) {
	p, err := s.provider(id)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(samlResponse) == "" {
		return nil, fail(CodeInvalidResponse, "SAMLResponse is missing")
	}
	a, err := p.SAML.ParseResponse(ctx, samlResponse)
	if err != nil {
		if f, ok := errors.AsType[*Failure](err); ok {
			return nil, f
		}
		return nil, &Failure{Code: CodeInvalidResponse, Err: err}
	}
	next, err := s.resolveFlow(ctx, p, a, relayState, nonce)
	if err != nil {
		return nil, err
	}
	login, err := s.userFromAssertion(p.Config, a)
	if err != nil {
		return nil, err
	}
	// Claimed last so that a response rejected above does not burn the assertion ID.
	if err := s.claimAssertion(ctx, p, a); err != nil {
		return nil, err
	}
	res, err := s.Users.LoginSAML(ctx, login)
	if err != nil {
		return nil, loginFailure(err)
	}
	session, err := s.Sessions.Issue(ctx, res.UserID, res.Company)
	if err != nil {
		return nil, fmt.Errorf("issue session: %w", err)
	}
	ttl := time.Until(session.Expires)
	if ttl <= 0 || session.Expires.IsZero() {
		ttl = 30 * 24 * time.Hour
	}
	rec := SessionRecord{SessionID: session.ID, UserID: res.UserID, Provider: id, Subject: login.Subject, SessionIndex: a.SessionIndex}
	if err := s.Flows.SaveSession(ctx, rec, ttl); err != nil {
		s.logger().Warn("cannot record sso session", "provider", id, "error", err)
	}
	return &LoginResult{Session: session, Next: next}, nil
}

// claimAssertion rejects an assertion that was seen before.
func (s *Service) claimAssertion(ctx context.Context, p *Provider, a *Assertion) error {
	skew := time.Duration(*p.Config.ClockSkewSec) * time.Second
	ttl := max(a.NotOnOrAfter.Add(skew).Sub(s.now()), time.Minute)
	first, err := s.Flows.FirstUse(ctx, "replay:"+p.Config.ID+":"+a.ID, ttl)
	if err != nil {
		return fail(CodeInvalidResponse, "replay cache unavailable: %v", err)
	}
	if !first {
		return fail(CodeReplay, "assertion %s was already used", a.ID)
	}
	return nil
}

// resolveFlow ties the response to the login the browser started, or accepts an unsolicited one when allowed.
func (s *Service) resolveFlow(ctx context.Context, p *Provider, a *Assertion, relayState, nonce string) (string, error) {
	if a.InResponseTo == "" {
		if !p.Config.AllowIDPInitiated {
			return "", fail(CodeNotAllowed, "IdP-initiated login is disabled")
		}
		return SafeNext(relayState), nil
	}
	flow, err := s.Flows.TakeFlow(ctx, relayState)
	switch {
	case errors.Is(err, model.ErrNotFound):
		return "", fail(CodeInvalidResponse, "no pending login for the relay state")
	case err != nil:
		return "", fail(CodeInvalidResponse, "login state unavailable: %v", err)
	case flow.Provider != p.Config.ID || flow.RequestID != a.InResponseTo:
		return "", fail(CodeInvalidResponse, "InResponseTo %q does not match the pending login", a.InResponseTo)
	case flow.Nonce == "" || subtle.ConstantTimeCompare([]byte(flow.Nonce), []byte(nonce)) != 1:
		return "", fail(CodeInvalidResponse, "the browser does not hold the flow cookie of this login")
	}
	return flow.Next, nil
}

func first(values []string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func (s *Service) userFromAssertion(cfg ProviderConfig, a *Assertion) (identity.SAMLLogin, error) {
	attrs := cfg.Attributes
	email := first(a.Attributes[attrs.Email])
	subject := strings.TrimSpace(a.NameID)
	if strings.HasSuffix(a.NameIDFormat, ":transient") || strings.HasSuffix(a.NameIDFormat, "nameid-format:transient") {
		subject = email
	}
	if email == "" && strings.HasSuffix(a.NameIDFormat, "emailAddress") {
		email = subject
	}
	if subject == "" {
		return identity.SAMLLogin{}, fail(CodeInvalidResponse, "the assertion has no usable subject")
	}
	if len(cfg.AllowedDomains) > 0 {
		_, domain, _ := strings.Cut(email, "@")
		if !slices.ContainsFunc(cfg.AllowedDomains, func(d string) bool { return strings.EqualFold(d, domain) }) {
			return identity.SAMLLogin{}, fail(CodeNotAllowed, "e-mail domain %q is not allowed", domain)
		}
	}
	var groups []string
	for _, g := range a.Attributes[attrs.Groups] {
		if g = strings.TrimSpace(g); g != "" {
			groups = append(groups, g)
		}
	}
	login := identity.SAMLLogin{
		Provider: cfg.ID, Company: cfg.Company, Subject: subject, Email: email,
		DisplayName: first(a.Attributes[attrs.Name]), GivenName: first(a.Attributes[attrs.GivenName]),
		FamilyName: first(a.Attributes[attrs.FamilyName]), Groups: groups, JIT: cfg.JITEnabled(), DefaultRole: cfg.DefaultRole,
		LinkByEmail:    len(cfg.AllowedDomains) > 0 || cfg.LinkByEmail,
		UnmappedGroups: cfg.UnmappedGroups,
	}
	groupCompanies := s.Settings.GroupCompanies
	if len(cfg.GroupCompanies) > 0 {
		groupCompanies = cfg.GroupCompanies
	}
	if len(groupCompanies) > 0 {
		gc, err := identity.NewGroupCompanies(groupCompanies)
		if err != nil {
			return identity.SAMLLogin{}, fail(CodeProvisioning, "group_companies: %v", err)
		}
		login.GroupCompanies = gc
	}
	return login, nil
}

func loginFailure(err error) error {
	switch {
	case errors.Is(err, identity.ErrUserDisabled):
		return &Failure{Code: CodeUserDisabled, Err: err}
	case errors.Is(err, identity.ErrNotProvisioned):
		return &Failure{Code: CodeNotAllowed, Err: err}
	}
	return &Failure{Code: CodeProvisioning, Err: err}
}

// Logout revokes the ClearML session and the session the login issued. It returns a redirect to the identity provider
// when single logout applies.
func (s *Service) Logout(ctx context.Context, id, token string) (*Redirect, error) {
	p, err := s.provider(id)
	if err != nil {
		return nil, err
	}
	if token == "" {
		return nil, nil
	}
	sess, err := s.Sessions.Inspect(token)
	if err != nil {
		return nil, nil
	}
	if err := s.Sessions.Revoke(ctx, sess.ID, sess.Expires); err != nil {
		return nil, fmt.Errorf("revoke session: %w", err)
	}
	rec, err := s.Flows.SessionByID(ctx, sess.ID)
	if err != nil && sess.UserID != "" {
		// The web UI exchanges the login token for a new one, so look the login up by user.
		rec, err = s.Flows.SessionByUser(ctx, id, sess.UserID)
	}
	if err != nil || rec.Provider != id {
		return nil, nil
	}
	if rec.SessionID != sess.ID {
		if err := s.Sessions.Revoke(ctx, rec.SessionID, time.Time{}); err != nil {
			s.logger().Warn("cannot revoke the sso login session", "provider", id, "error", err)
		}
	}
	if !p.Config.SLOEnabled {
		return nil, nil
	}
	return p.SAML.NewLogoutRequest(ctx, rec.Subject, rec.SessionIndex, randomToken(16))
}
