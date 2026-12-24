package auth

import (
	"context"
	"errors"
	contract "github.com/clearml/clearml-server/internal/application/auth/contract"
	"time"
)

// Tokens creates, validates and revokes JWT session tokens.
type Tokens struct {
	Settings    contract.Settings
	Revocations contract.RevocationStore
	APIVersion  string
	Now         func() time.Time
}

func (t *Tokens) now() time.Time {
	if t.Now != nil {
		return t.Now().UTC()
	}
	return time.Now().UTC()
}

// Create issues a signed token. System role tokens get no expiry unless requested.
func (t *Tokens) Create(identity contract.TokenIdentity, expirationSec int64, entities map[string][]string) (string, error) {
	if identity.Role != contract.RoleSystem && expirationSec == 0 {
		expirationSec = t.Settings.DefaultExpirationSec
	}
	if max := t.Settings.MaxExpirationSec; identity.Role != contract.RoleSystem && max > 0 && expirationSec > max {
		expirationSec = max
	}
	session, err := contract.NewSessionID()
	if err != nil {
		return "", err
	}
	now := t.now()
	tok := &contract.Token{
		AuthType:      "Bearer",
		Identity:      &identity,
		Entities:      entities,
		Iat:           now.Unix(),
		SessionID:     session,
		Env:           t.Settings.Environment,
		APIVersion:    t.APIVersion,
		ServerVersion: t.Settings.ServerVersion,
		ServerBuild:   t.Settings.ServerBuild,
		FeatureSet:    "basic",
	}
	if expirationSec > 0 {
		tok.Exp = now.Add(time.Duration(expirationSec) * time.Second).Unix()
	}
	return tok.Encode(t.Settings.TokenSecret)
}

// Decode verifies the token and requires an identity claim.
func (t *Tokens) Decode(encoded string) (*contract.Token, error) {
	tok, err := contract.DecodeToken(encoded, t.Settings.TokenSecret, t.now())
	if err != nil {
		return nil, err
	}
	if tok.Identity == nil || *tok.Identity == (contract.TokenIdentity{}) {
		return nil, contract.InvalidToken("token missing identity")
	}
	return tok, nil
}

// IsRevoked reports whether the token session was revoked.
func (t *Tokens) IsRevoked(ctx context.Context, tok *contract.Token) (bool, error) {
	if tok == nil || tok.SessionID == "" || t.Revocations == nil {
		return false, nil
	}
	return t.Revocations.IsRevoked(ctx, tok.SessionID)
}

// Revoke blocks the token session until the token expires.
func (t *Tokens) Revoke(ctx context.Context, tok *contract.Token) error {
	if tok == nil || tok.SessionID == "" {
		return nil
	}
	if t.Revocations == nil {
		return errors.New("token revocation store is not configured")
	}
	now := t.now()
	expires := now.Add(time.Duration(t.Settings.DefaultExpirationSec) * time.Second)
	if tok.Exp != 0 {
		expires = time.Unix(tok.Exp, 0)
	}
	return t.Revocations.Revoke(ctx, tok.SessionID, expires, now)
}

// Authorize decodes a bearer token and rejects revoked ones, returning API style errors.
func (t *Tokens) Authorize(ctx context.Context, encoded string) (*contract.Token, error) {
	tok, err := t.Decode(encoded)
	if err != nil {
		if _, ok := errors.AsType[*contract.APIError](err); ok {
			return nil, err
		}
		return nil, contract.InvalidToken("invalid jwt token", "reason", err.Error())
	}
	revoked, err := t.IsRevoked(ctx, tok)
	if err != nil {
		return nil, contract.GeneralError("failed checking token revocation", "ex", err.Error())
	}
	if revoked {
		return nil, contract.InvalidToken("revoked token")
	}
	return tok, nil
}
