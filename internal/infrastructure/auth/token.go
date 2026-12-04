package auth

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"strings"
	"time"
)

// TokenIdentity is the identity claim of a token.
type TokenIdentity struct {
	User        string `json:"user,omitempty"`
	Company     string `json:"company,omitempty"`
	Role        string `json:"role,omitempty"`
	UserName    string `json:"user_name,omitempty"`
	CompanyName string `json:"company_name,omitempty"`
}

// Token is the JWT payload used by the ClearML server.
type Token struct {
	AuthType      string              `json:"auth_type,omitempty"`
	Identity      *TokenIdentity      `json:"identity,omitempty"`
	Entities      map[string][]string `json:"entities,omitempty"`
	Exp           int64               `json:"exp,omitempty"`
	Iat           int64               `json:"iat,omitempty"`
	Nbf           int64               `json:"nbf,omitempty"`
	SessionID     string              `json:"session_id,omitempty"`
	Env           string              `json:"env,omitempty"`
	APIVersion    string              `json:"api_version,omitempty"`
	ServerVersion string              `json:"server_version,omitempty"`
	ServerBuild   string              `json:"server_build,omitempty"`
	FeatureSet    string              `json:"feature_set,omitempty"`
}

var (
	ErrTokenSignature = errors.New("Signature verification failed")
	ErrTokenExpired   = errors.New("Signature has expired")
	ErrTokenNotYet    = errors.New("The token is not yet valid (nbf)")
	ErrTokenFormat    = errors.New("Not enough segments")
)

func hmacFor(alg string) (func() hash.Hash, bool) {
	switch alg {
	case "HS256":
		return sha256.New, true
	case "HS384":
		return sha512.New384, true
	case "HS512":
		return sha512.New, true
	}
	return nil, false
}

func (t *Token) Encode(secret string) (string, error) {
	header, _ := json.Marshal(map[string]string{"typ": "JWT", "alg": "HS256"})
	payload, err := json.Marshal(t)
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding
	signing := enc.EncodeToString(header) + "." + enc.EncodeToString(payload)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(signing))
	return signing + "." + enc.EncodeToString(mac.Sum(nil)), nil
}

// DecodeToken verifies the signature and time claims and returns the token.
func DecodeToken(encoded, secret string, now time.Time) (*Token, error) {
	return decodeToken(encoded, secret, now, true)
}

// DecodeTokenUnverified parses the payload without any verification.
func DecodeTokenUnverified(encoded string) (*Token, error) {
	return decodeToken(encoded, "", time.Time{}, false)
}

func decodeToken(encoded, secret string, now time.Time, verify bool) (*Token, error) {
	parts := strings.Split(encoded, ".")
	if len(parts) != 3 {
		return nil, ErrTokenFormat
	}
	enc := base64.RawURLEncoding
	headerRaw, err := enc.DecodeString(strings.TrimRight(parts[0], "="))
	if err != nil {
		return nil, errors.New("Invalid header padding")
	}
	var header struct {
		Alg string `json:"alg"`
	}
	if err := json.Unmarshal(headerRaw, &header); err != nil {
		return nil, errors.New("Invalid header string")
	}
	payloadRaw, err := enc.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil, errors.New("Invalid payload padding")
	}
	if verify {
		newHash, ok := hmacFor(header.Alg)
		if !ok {
			return nil, errors.New("The specified alg value is not allowed")
		}
		sig, err := enc.DecodeString(strings.TrimRight(parts[2], "="))
		if err != nil {
			return nil, errors.New("Invalid crypto padding")
		}
		mac := hmac.New(newHash, []byte(secret))
		mac.Write([]byte(parts[0] + "." + parts[1]))
		if !hmac.Equal(sig, mac.Sum(nil)) {
			return nil, ErrTokenSignature
		}
	}
	var token Token
	dec := json.NewDecoder(bytes.NewReader(payloadRaw))
	if err := dec.Decode(&token); err != nil {
		return nil, errors.New("Invalid payload string")
	}
	if verify {
		if token.Exp != 0 && now.Unix() >= token.Exp {
			return nil, ErrTokenExpired
		}
		if token.Nbf != 0 && now.Unix() < token.Nbf {
			return nil, ErrTokenNotYet
		}
	}
	return &token, nil
}

// NewSessionID returns a random 32 character hex session id.
func NewSessionID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
