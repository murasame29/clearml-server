// Package mockkit holds the pieces shared by the AWS authentication test proxies:
// a self-signed TLS certificate, a SigV4 query-string verifier and a moto credential lookup.
// It is test tooling only and must never be linked into a server binary.
package mockkit

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// SelfSignedTLS returns a certificate valid for hosts and its PEM, which clients use as the trusted CA.
func SelfSignedTLS(hosts ...string) (tls.Certificate, []byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, nil, fmt.Errorf("generate key: %w", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(time.Now().UnixNano()),
		Subject:               pkix.Name{CommonName: "awsmock"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	for _, h := range hosts {
		if ip := net.ParseIP(h); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, h)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, nil, fmt.Errorf("create certificate: %w", err)
	}
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	return cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), nil
}

// Presigned is a parsed ElastiCache IAM token (a SigV4 query-string presigned GET without the scheme).
type Presigned struct {
	Host          string
	User          string
	Serverless    bool
	AccessKeyID   string
	Region        string
	Service       string
	Date          time.Time
	Expires       time.Duration
	SignedHeaders string
	SessionToken  string
	Signature     string

	canonicalQuery string
	scopeDate      string
}

// ParsePresigned splits the token into its signed fields; it does not verify anything.
func ParsePresigned(token string) (*Presigned, error) {
	u, err := url.Parse("http://" + token)
	if err != nil {
		return nil, fmt.Errorf("parse token: %w", err)
	}
	q := u.Query()
	p := &Presigned{
		Host: u.Host, User: q.Get("User"), Serverless: q.Get("ResourceType") == "ServerlessCache",
		SignedHeaders: q.Get("X-Amz-SignedHeaders"), SessionToken: q.Get("X-Amz-Security-Token"), Signature: q.Get("X-Amz-Signature"),
	}
	if u.Path != "/" || q.Get("Action") != "connect" || q.Get("X-Amz-Algorithm") != "AWS4-HMAC-SHA256" {
		return nil, errors.New("token is not an ElastiCache connect request")
	}
	scope := strings.Split(q.Get("X-Amz-Credential"), "/")
	if len(scope) != 5 || scope[4] != "aws4_request" {
		return nil, errors.New("malformed credential scope")
	}
	p.AccessKeyID, p.scopeDate, p.Region, p.Service = scope[0], scope[1], scope[2], scope[3]
	if p.Date, err = time.Parse("20060102T150405Z", q.Get("X-Amz-Date")); err != nil {
		return nil, fmt.Errorf("bad X-Amz-Date: %w", err)
	}
	secs, err := strconv.Atoi(q.Get("X-Amz-Expires"))
	if err != nil {
		return nil, fmt.Errorf("bad X-Amz-Expires: %w", err)
	}
	p.Expires = time.Duration(secs) * time.Second
	q.Del("X-Amz-Signature")
	p.canonicalQuery = strings.ReplaceAll(q.Encode(), "+", "%20")
	return p, nil
}

// SignatureFor recomputes the SigV4 signature of the token with secret.
func (p *Presigned) SignatureFor(secret string) string {
	canonical := strings.Join([]string{"GET", "/", p.canonicalQuery, "host:" + p.Host + "\n", "host",
		"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"}, "\n")
	sum := sha256.Sum256([]byte(canonical))
	scope := strings.Join([]string{p.scopeDate, p.Region, p.Service, "aws4_request"}, "/")
	toSign := "AWS4-HMAC-SHA256\n" + p.Date.Format("20060102T150405Z") + "\n" + scope + "\n" + hex.EncodeToString(sum[:])
	k := hmacSHA256([]byte("AWS4"+secret), p.scopeDate)
	k = hmacSHA256(k, p.Region)
	k = hmacSHA256(k, p.Service)
	k = hmacSHA256(k, "aws4_request")
	return hex.EncodeToString(hmacSHA256(k, toSign))
}

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}

// SecretLookup returns the secret key of an access key issued by the STS mock.
type SecretLookup func(ctx context.Context, accessKeyID string) (string, error)

// SessionTokenLookup returns the session token moto issued together with an access key.
type SessionTokenLookup func(ctx context.Context, accessKeyID string) (string, error)

// MotoSessionTokens reads issued session tokens from /moto-api/data.json (sts.AssumedRole).
func MotoSessionTokens(baseURL string) SessionTokenLookup {
	return func(ctx context.Context, accessKeyID string) (string, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(baseURL, "/")+"/moto-api/data.json", nil)
		if err != nil {
			return "", fmt.Errorf("build moto request: %w", err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return "", fmt.Errorf("query moto: %w", err)
		}
		defer func() { _ = resp.Body.Close() }()
		var data struct {
			STS struct {
				AssumedRole []struct {
					ID    string `json:"access_key_id"`
					Token string `json:"session_token"`
				} `json:"AssumedRole"`
			} `json:"sts"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
			return "", fmt.Errorf("decode moto data: %w", err)
		}
		for _, k := range data.STS.AssumedRole {
			if k.ID == accessKeyID {
				return k.Token, nil
			}
		}
		return "", fmt.Errorf("unknown access key %s", accessKeyID)
	}
}

// MotoSecrets reads issued secrets from moto's introspection endpoint (/moto-api/data.json).
// Real AWS has no such endpoint; it exists so the test proxies can verify signatures without sharing state with the client.
func MotoSecrets(baseURL string) SecretLookup {
	return func(ctx context.Context, accessKeyID string) (string, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(baseURL, "/")+"/moto-api/data.json", nil)
		if err != nil {
			return "", fmt.Errorf("build moto request: %w", err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return "", fmt.Errorf("query moto: %w", err)
		}
		defer func() { _ = resp.Body.Close() }()
		var data struct {
			IAM struct {
				AccessKey []struct {
					ID     string `json:"access_key_id"`
					Secret string `json:"secret_access_key"`
				} `json:"AccessKey"`
			} `json:"iam"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
			return "", fmt.Errorf("decode moto data: %w", err)
		}
		for _, k := range data.IAM.AccessKey {
			if k.ID == accessKeyID {
				return k.Secret, nil
			}
		}
		return "", fmt.Errorf("unknown access key %s", accessKeyID)
	}
}
