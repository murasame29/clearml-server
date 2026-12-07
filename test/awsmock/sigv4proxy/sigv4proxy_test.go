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

func newHandler(service string, now time.Time) (*Handler, *httptest.Server) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
	}))
	u, _ := url.Parse(upstream.URL)
	h := &Handler{
		Service: service, Upstream: u, Now: func() time.Time { return now }, Region: "ap-northeast-1",
		Secrets: func(context.Context, string) (string, error) { return "synthetic-secret", nil },
		SessionTokens: func(context.Context, string) (string, error) {
			return "synthetic-token", nil
		},
	}
	return h, upstream
}

func signed(t *testing.T, target, service, region, token, body string, at time.Time) *http.Request {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, target+"/events-*/_search", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(body))
	creds := aws.Credentials{AccessKeyID: "AKIASYNTHETIC0000000", SecretAccessKey: "synthetic-secret", SessionToken: token}
	if err := v4.NewSigner().SignHTTP(context.Background(), creds, req, hex.EncodeToString(sum[:]), service, region, at); err != nil {
		t.Fatal(err)
	}
	return req
}

func TestRegionTokenAndErrorTypes(t *testing.T) {
	now := time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)
	h, upstream := newHandler("es", now)
	defer upstream.Close()
	proxy := httptest.NewServer(h)
	defer proxy.Close()
	cases := []struct {
		name string
		req  *http.Request
		code string
	}{
		{"valid", signed(t, proxy.URL, "es", "ap-northeast-1", "synthetic-token", `{"size":0}`, now), ""},
		{"wrong region", signed(t, proxy.URL, "es", "us-east-1", "synthetic-token", "", now), "SignatureDoesNotMatch"},
		{"forged session token", signed(t, proxy.URL, "es", "ap-northeast-1", "forged", "", now), "InvalidClientTokenId"},
		{"skewed clock", signed(t, proxy.URL, "es", "ap-northeast-1", "synthetic-token", "", now.Add(-time.Hour)), "RequestTimeTooSkewed"},
	}
	for _, c := range cases {
		resp, err := http.DefaultClient.Do(c.req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if got := resp.Header.Get("X-Amzn-ErrorType"); got != c.code {
			t.Errorf("%s: error type %q, want %q (status %d)", c.name, got, c.code, resp.StatusCode)
		}
	}
}

func TestBodyDifferingFromSignedHashIsRejected(t *testing.T) {
	now := time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)
	h, upstream := newHandler("es", now)
	defer upstream.Close()
	proxy := httptest.NewServer(h)
	defer proxy.Close()
	req := signed(t, proxy.URL, "es", "ap-northeast-1", "synthetic-token", `{"size":0}`, now)
	sum := sha256.Sum256([]byte(`{"size":0}`))
	req.Header.Set("X-Amz-Content-Sha256", hex.EncodeToString(sum[:]))
	req.Body = io.NopCloser(strings.NewReader(`{"size":1}`))
	req.ContentLength = int64(len(`{"size":1}`))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || resp.Header.Get("X-Amzn-ErrorType") != "XAmzContentSHA256Mismatch" {
		t.Fatalf("tampered body: %d %q", resp.StatusCode, resp.Header.Get("X-Amzn-ErrorType"))
	}
}

func TestMaxCredentialAge(t *testing.T) {
	now := time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)
	h, upstream := newHandler("es", now)
	defer upstream.Close()
	h.MaxCredentialAge = time.Minute
	h.Now = func() time.Time { return now }
	proxy := httptest.NewServer(h)
	defer proxy.Close()
	status := func() (int, string) {
		resp, err := http.DefaultClient.Do(signed(t, proxy.URL, "es", "ap-northeast-1", "synthetic-token", "", now))
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode, resp.Header.Get("X-Amzn-ErrorType")
	}
	if got, _ := status(); got != http.StatusOK {
		t.Fatalf("fresh credential: %d", got)
	}
	now = now.Add(2 * time.Minute)
	if got, code := status(); got != http.StatusForbidden || code != "ExpiredToken" {
		t.Fatalf("old credential: %d %q", got, code)
	}
}
