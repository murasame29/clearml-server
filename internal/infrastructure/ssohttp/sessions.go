package ssohttp

import (
	"context"
	"time"

	"github.com/clearml/clearml-server/internal/application/auth"
	authc "github.com/clearml/clearml-server/internal/application/auth/contract"
	"github.com/clearml/clearml-server/internal/application/sso"
)

// Sessions issues ClearML tokens for SSO logins through the auth service.
type Sessions struct {
	Auth        *auth.Service
	Revocations authc.RevocationStore
	Now         func() time.Time
}

var _ sso.Sessions = Sessions{}

func session(token string, tok *authc.Token) sso.Session {
	s := sso.Session{Token: token, ID: tok.SessionID}
	if tok.Identity != nil {
		s.UserID = tok.Identity.User
	}
	if tok.Exp > 0 {
		s.Expires = time.Unix(tok.Exp, 0)
	}
	return s
}

func (s Sessions) Issue(ctx context.Context, userID, company string) (sso.Session, error) {
	token, err := s.Auth.TokenForUser(ctx, userID, company, 0)
	if err != nil {
		return sso.Session{}, err
	}
	tok, err := s.Auth.Tokens.Decode(token)
	if err != nil {
		return sso.Session{}, err
	}
	return session(token, tok), nil
}

func (s Sessions) Inspect(token string) (sso.Session, error) {
	tok, err := s.Auth.Tokens.Decode(token)
	if err != nil {
		return sso.Session{}, err
	}
	return session(token, tok), nil
}

func (s Sessions) Revoke(ctx context.Context, sessionID string, expires time.Time) error {
	if sessionID == "" {
		return nil
	}
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	if expires.IsZero() {
		expires = now.Add(time.Duration(s.Auth.Settings.DefaultExpirationSec) * time.Second)
	}
	return s.Revocations.Revoke(ctx, sessionID, expires, now)
}
