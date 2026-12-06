package asyncjob

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// TokenIssuer signs HS256 bearer tokens compatible with apiserver Token.create_encoded_token.
type TokenIssuer struct {
	Auth          *mongo.Database
	Backend       *mongo.Database
	UserID        string
	CompanyID     string
	Secret        string
	APIVersion    string
	ServerVersion string
	ServerBuild   string
	Env           string
	Now           func() time.Time
}

type claims struct {
	AuthType      string         `json:"auth_type"`
	Identity      map[string]any `json:"identity"`
	Exp           int64          `json:"exp,omitempty"`
	Iat           int64          `json:"iat"`
	Env           string         `json:"env,omitempty"`
	SessionID     string         `json:"session_id"`
	APIVersion    string         `json:"api_version"`
	ServerVersion string         `json:"server_version"`
	ServerBuild   string         `json:"server_build"`
	FeatureSet    string         `json:"feature_set"`
}

func (t *TokenIssuer) Token(ctx context.Context, expiration time.Duration) (string, error) {
	var user struct {
		Role string `bson:"role"`
		Name string `bson:"name"`
	}
	err := t.Auth.Collection("user").FindOne(ctx, bson.M{"_id": t.UserID, "company": t.CompanyID}).Decode(&user)
	if err != nil {
		return "", fmt.Errorf("find user %s: %w", t.UserID, err)
	}
	var company struct {
		Name string `bson:"name"`
	}
	if err := t.Backend.Collection("company").FindOne(ctx, bson.M{"_id": t.CompanyID}).Decode(&company); err != nil {
		return "", fmt.Errorf("find company %s: %w", t.CompanyID, err)
	}
	return t.sign(user.Role, user.Name, company.Name, expiration)
}

func (t *TokenIssuer) sign(role, userName, companyName string, expiration time.Duration) (string, error) {
	now := time.Now().UTC()
	if t.Now != nil {
		now = t.Now()
	}
	sid := make([]byte, 16)
	if _, err := rand.Read(sid); err != nil {
		return "", fmt.Errorf("sign: read: %w", err)
	}
	identity := map[string]any{"user": t.UserID, "company": t.CompanyID, "role": role}
	if userName != "" {
		identity["user_name"] = userName
	}
	if companyName != "" {
		identity["company_name"] = companyName
	}
	c := claims{
		AuthType: "bearer_token", Identity: identity, Iat: now.Unix(), Env: t.Env,
		SessionID: hex.EncodeToString(sid), APIVersion: t.APIVersion,
		ServerVersion: t.ServerVersion, ServerBuild: t.ServerBuild, FeatureSet: "basic",
	}
	if expiration > 0 {
		c.Exp = now.Add(expiration).Unix()
	}
	return encodeHS256(c, t.Secret)
}

func encodeHS256(payload any, secret string) (string, error) {
	enc := base64.RawURLEncoding
	header := enc.EncodeToString([]byte(`{"typ":"JWT","alg":"HS256"}`))
	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encode hs256: marshal: %w", err)
	}
	signing := header + "." + enc.EncodeToString(body)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(signing))
	return signing + "." + enc.EncodeToString(mac.Sum(nil)), nil
}
