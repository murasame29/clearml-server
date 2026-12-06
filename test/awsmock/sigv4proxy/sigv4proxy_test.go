package sigv4proxy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
)

func setup(t *testing.T, service string, now time.Time) (*httptest.Server, *int) {
	t.Helper()
	hits := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(upstream.Close)
	u, _ := url.Parse(upstream.URL)
	proxy := httptest.NewServer(&Handler{
		Service: service, Upstream: u, Now: func() time.Time { return now }, AllowUnsignedSTSAssume: true,
		Secrets: func(_ context.Context, id string) (string, error) {
			if id == "AKIASYNTHETIC0000000" {
				return "synthetic-secret", nil
			}
			return "", io.EOF
		},
	})
	t.Cleanup(proxy.Close)
	return proxy, &hits
}

func do(t *testing.T, base, method, path, body, service, secret string, at time.Time) int {
	t.Helper()
	req, err := http.NewRequest(method, base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	digest := sha256.Sum256([]byte(body))
	sum := hex.EncodeToString(digest[:])
	req.Header.Set("X-Amz-Content-Sha256", sum)
	creds := aws.Credentials{AccessKeyID: "AKIASYNTHETIC0000000", SecretAccessKey: secret, SessionToken: "synthetic-token"}
	signer := v4.NewSigner(func(o *v4.SignerOptions) { o.DisableURIPathEscaping = service == "s3" })
	if err := signer.SignHTTP(context.Background(), creds, req, sum, service, "ap-northeast-1", at); err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode
}

func TestAcceptsValidAndRejectsInvalid(t *testing.T) {
	now := time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)
	proxy, hits := setup(t, "s3", now)
	path := "/bucket/dir/key%20name?versions&prefix=a%2Fb"
	if got := do(t, proxy.URL, http.MethodGet, path, "", "s3", "synthetic-secret", now); got != http.StatusOK {
		t.Fatalf("valid request: %d", got)
	}
	if got := do(t, proxy.URL, http.MethodPost, "/bucket?delete", "<Delete/>", "s3", "synthetic-secret", now); got != http.StatusOK {
		t.Fatalf("valid POST: %d", got)
	}
	for name, c := range map[string]struct {
		service, secret string
		at              time.Time
	}{
		"wrong secret":    {"s3", "other-secret", now},
		"wrong service":   {"sts", "synthetic-secret", now},
		"stale request":   {"s3", "synthetic-secret", now.Add(-20 * time.Minute)},
		"request in 2030": {"s3", "synthetic-secret", now.Add(24 * time.Hour)},
	} {
		if got := do(t, proxy.URL, http.MethodGet, path, "", c.service, c.secret, c.at); got != http.StatusForbidden {
			t.Errorf("%s: status %d, want 403", name, got)
		}
	}
	if *hits != 2 {
		t.Fatalf("upstream hits = %d, want 2", *hits)
	}
}

func TestUnsignedRequests(t *testing.T) {
	now := time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)
	proxy, hits := setup(t, "sts", now)
	post := func(body string) int {
		resp, err := http.Post(proxy.URL, "application/x-www-form-urlencoded", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if got := post("Action=AssumeRoleWithWebIdentity&Version=2011-06-15"); got != http.StatusOK {
		t.Fatalf("unsigned web identity call: %d", got)
	}
	if got := post("Action=GetCallerIdentity&Version=2011-06-15"); got != http.StatusForbidden {
		t.Fatalf("unsigned GetCallerIdentity: %d", got)
	}
	if *hits != 1 {
		t.Fatalf("hits = %d", *hits)
	}
}
