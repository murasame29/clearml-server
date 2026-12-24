package fileserver

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// AuthError carries the HTTP status and body the fileserver answers with.
type AuthError struct {
	Status  int
	Message string
}

func (e *AuthError) Error() string { return e.Message }

// TokenInfo is the validated token owner, cached as JSON.
type TokenInfo struct {
	Company string  `json:"company"`
	User    *string `json:"user"`
	Role    string  `json:"role,omitempty"`
}

// TokenValidator asks the API server whether a token is valid; failures are *AuthError.
type TokenValidator interface {
	ValidateToken(ctx context.Context, token string) (TokenInfo, error)
}

// TokenCache stores validated tokens; errors are treated as a cache miss.
type TokenCache interface {
	Get(ctx context.Context, key string) (string, bool, error)
	Set(ctx context.Context, key, value string, ttl time.Duration) error
}

// Authenticator validates bearer tokens or session cookies.
type Authenticator struct {
	Validator   TokenValidator
	Cache       TokenCache
	CookieNames []string
	CacheTTL    time.Duration
	Logger      *slog.Logger
}

// Token extracts the token from the Authorization header or the configured cookies.
func (a *Authenticator) Token(r *http.Request) (string, *AuthError) {
	if h := r.Header.Get("Authorization"); h != "" {
		if !strings.HasPrefix(h, "Bearer ") {
			a.log().Error("Only bearer token authorization is supported")
			return "", &AuthError{http.StatusUnauthorized, "Only bearer token authorization is supported"}
		}
		return h[len("Bearer "):], nil
	}
	for _, name := range a.CookieNames {
		if c, err := r.Cookie(name); err == nil && c.Value != "" {
			return c.Value, nil
		}
	}
	return "", nil
}

// Validate requires a valid token on the request.
func (a *Authenticator) Validate(r *http.Request) *AuthError {
	_, aerr := a.Authenticate(r)
	return aerr
}

// Authenticate requires a valid token on the request and returns its owner.
func (a *Authenticator) Authenticate(r *http.Request) (TokenInfo, *AuthError) {
	token, aerr := a.Token(r)
	if aerr != nil {
		return TokenInfo{}, aerr
	}
	if token == "" {
		a.log().Error("Error getting token")
		return TokenInfo{}, &AuthError{Status: http.StatusUnauthorized}
	}
	return a.validateToken(r.Context(), token)
}

func (a *Authenticator) validateToken(ctx context.Context, token string) (TokenInfo, *AuthError) {
	hash := token
	if len(token) > 256 {
		sum := sha256.Sum256([]byte(token))
		hash = hex.EncodeToString(sum[:])
	}
	key := "token_" + hash
	if a.Cache != nil {
		if v, ok, err := a.Cache.Get(ctx, key); err != nil {
			a.log().Warn("token cache read failed", slog.Any("error", err))
		} else if ok {
			var info TokenInfo
			if json.Unmarshal([]byte(v), &info) == nil {
				return info, nil
			}
		}
	}

	info, err := a.Validator.ValidateToken(ctx, token)
	if err != nil {
		if aerr, ok := errors.AsType[*AuthError](err); ok {
			return TokenInfo{}, aerr
		}
		a.log().Error("Failed decoding token", slog.Any("error", err))
		return TokenInfo{}, &AuthError{Status: http.StatusInternalServerError}
	}
	if a.Cache != nil {
		if data, err := json.Marshal(info); err == nil {
			if err := a.Cache.Set(ctx, key, string(data), a.CacheTTL); err != nil {
				a.log().Warn("token cache write failed", slog.Any("error", err))
			}
		}
	}
	return info, nil
}

func (a *Authenticator) log() *slog.Logger {
	if a.Logger != nil {
		return a.Logger
	}
	return slog.Default()
}
