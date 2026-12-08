// Package mockkit holds the pieces shared by the AWS authentication test proxies:
// a self-signed TLS certificate, a SigV4 query-string verifier and a moto credential lookup.
// It is test tooling only and must never be linked into a server binary.
package mockkit

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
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
