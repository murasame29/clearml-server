package fileserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/redis/go-redis/v9"

	app "github.com/clearml/clearml-server/internal/application/fileserver"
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
		} `json:"data"`
	}
	if err := json.NewDecoder(res.Body).Decode(&payload); err != nil {
		return app.TokenInfo{}, fmt.Errorf("validate token: decode: %w", err)
	}
	if !payload.Data.Valid {
		return app.TokenInfo{}, &app.AuthError{Status: http.StatusUnauthorized, Message: payload.Data.Msg}
	}
	info := app.TokenInfo{Company: "unknown", User: payload.Data.User}
	if payload.Data.Company != nil {
		info.Company = *payload.Data.Company
	}
	return info, nil
}

// RedisCache stores validated tokens in Redis.
type RedisCache struct {
	Client *redis.Client
}

func (c RedisCache) Get(ctx context.Context, key string) (string, bool, error) {
	v, err := c.Client.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("get: result: %w", err)
	}
	return v, true, nil
}

func (c RedisCache) Set(ctx context.Context, key, value string, ttl time.Duration) error {
	if err := c.Client.Set(ctx, key, value, ttl).Err(); err != nil {
		return fmt.Errorf("set: redis set: %w", err)
	}
	return nil
}
