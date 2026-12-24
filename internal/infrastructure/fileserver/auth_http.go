package fileserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	app "github.com/clearml/clearml-server/internal/application/fileserver"
	"github.com/clearml/clearml-server/internal/infrastructure/memcache"
)

// APIValidator validates tokens through the API server auth.validate_token endpoint.
type APIValidator struct {
	Host       string
	UserKey    string
	UserSecret string
	Client     *http.Client
}

func (v *APIValidator) ValidateToken(ctx context.Context, token string) (app.TokenInfo, error) {
	body, _ := json.Marshal(map[string]string{"token": token})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, v.Host+"/auth.validate_token", bytes.NewReader(body))
	if err != nil {
		return app.TokenInfo{}, fmt.Errorf("validate token: new request with context: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth(v.UserKey, v.UserSecret)
	client := v.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	res, err := client.Do(req)
	if err != nil {
		return app.TokenInfo{}, fmt.Errorf("validate token: do: %w", err)
	}
	defer res.Body.Close()

	switch {
	case res.StatusCode == http.StatusInternalServerError:
		return app.TokenInfo{}, &app.AuthError{Status: 500, Message: fmt.Sprintf("Internal error (status=%d)", res.StatusCode)}
	case res.StatusCode != http.StatusOK:
		return app.TokenInfo{}, &app.AuthError{Status: res.StatusCode}
	}

	var payload struct {
		Data struct {
			Valid   bool    `json:"valid"`
			Msg     string  `json:"msg"`
			Company *string `json:"company"`
			User    *string `json:"user"`
			Role    string  `json:"role"`
		} `json:"data"`
	}
	if err := json.NewDecoder(res.Body).Decode(&payload); err != nil {
		return app.TokenInfo{}, fmt.Errorf("validate token: decode: %w", err)
	}
	if !payload.Data.Valid {
		return app.TokenInfo{}, &app.AuthError{Status: http.StatusUnauthorized, Message: payload.Data.Msg}
	}
	info := app.TokenInfo{User: payload.Data.User, Role: payload.Data.Role}
	if payload.Data.Company != nil {
		info.Company = *payload.Data.Company
	}
	return info, nil
}

// tokenCache keeps validated tokens in process memory; the tokens are re-validated against the API server
// after the TTL, so replicas need not share them.
type tokenCache struct{ cache *memcache.Cache }

func (c tokenCache) Get(ctx context.Context, key string) (string, bool, error) {
	return c.cache.Get(ctx, key)
}

func (c tokenCache) Set(ctx context.Context, key, value string, ttl time.Duration) error {
	return c.cache.SetEx(ctx, key, value, ttl)
}
