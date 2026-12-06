package awsmock_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"

	"github.com/clearml/clearml-server/internal/infrastructure/database"
	"github.com/clearml/clearml-server/test/awsmock"
)

const region = "ap-northeast-1"

func jwt(exp time.Time) string {
	enc := base64.RawURLEncoding.EncodeToString
	claims := fmt.Sprintf(`{"sub":"system:serviceaccount:clearml:apiserver","exp":%d}`, exp.Unix())
	return enc([]byte(`{"alg":"RS256"}`)) + "." + enc([]byte(claims)) + "." + enc([]byte("sig"))
}

type env struct {
	store *awsmock.Store
	proxy *httptest.Server
	mu    *sync.Mutex
	seen  *[]string
}

// setup wires IRSA environment variables, an STS mock, and a verifying proxy in front of a recording backend.
func setup(t *testing.T, ttl time.Duration) env {
	t.Helper()
	store := awsmock.NewStore(ttl)
	sts := httptest.NewServer(store.STSHandler())
	t.Cleanup(sts.Close)
	var mu sync.Mutex
	var seen []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.RequestURI()+" "+string(b))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(up.Close)
	target, _ := url.Parse(up.URL)
	proxy := httptest.NewServer((&awsmock.Verifier{Store: store, Service: "es", Region: region}).Proxy(target))
	t.Cleanup(proxy.Close)

	tokenFile := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenFile, []byte(jwt(time.Now().Add(time.Hour))), 0o600); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{
		"AWS_WEB_IDENTITY_TOKEN_FILE": tokenFile,
		"AWS_ROLE_ARN":                "arn:aws:iam::123456789012:role/clearml-apiserver",
		"AWS_ROLE_SESSION_NAME":       "clearml-test",
		"AWS_REGION":                  region,
		"AWS_ENDPOINT_URL_STS":        sts.URL,
		"AWS_EC2_METADATA_DISABLED":   "true",
		"AWS_CONFIG_FILE":             "/nonexistent",
		"AWS_SHARED_CREDENTIALS_FILE": "/nonexistent",
		"AWS_ACCESS_KEY_ID":           "",
		"AWS_SECRET_ACCESS_KEY":       "",
		"AWS_SESSION_TOKEN":           "",
		"AWS_PROFILE":                 "",
	} {
		t.Setenv(k, v)
	}
	return env{store: store, proxy: proxy, mu: &mu, seen: &seen}
}

func TestIRSAEndToEnd(t *testing.T) {
	e := setup(t, 15*time.Minute)
	client, err := database.NewElastic(database.ElasticAuth{Mode: database.ElasticAuthSigV4}, e.proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.Search(client.Search.WithIndex("events-*"), client.Search.WithBody(strings.NewReader(`{"size":0}`)))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("status %d: %s", res.StatusCode, b)
	}
	if e.store.Issued() != 1 {
		t.Errorf("sts issued %d credentials, want 1", e.store.Issued())
	}
	e.mu.Lock()
	seen := *e.seen
	e.mu.Unlock()
	if len(seen) != 1 || !strings.Contains(seen[0], "/events-*/_search") {
		t.Errorf("upstream saw %v", seen)
	}
	if _, err := client.Info(); err != nil {
		t.Fatal(err)
	}
	if e.store.Issued() != 1 {
		t.Errorf("credentials were not cached: %d", e.store.Issued())
	}
}

func TestTemplatePathAndQuery(t *testing.T) {
	e := setup(t, 15*time.Minute)
	hc, err := database.NewElasticHTTPClient(context.Background(), database.ElasticAuth{Mode: database.ElasticAuthSigV4}, e.proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodPut, e.proxy.URL+"/_index_template/events_log?x=a%20b&y=*", strings.NewReader(`{"index_patterns":["events-*"]}`))
	res, err := hc.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("res=%v err=%v", res, err)
	}
	res.Body.Close()
}

func signedRequest(t *testing.T, e env, creds aws.Credentials, service, reg string, at time.Time) *http.Request {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, e.proxy.URL+"/_cluster/health", nil)
	emptyHash := "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	if err := v4.NewSigner().SignHTTP(context.Background(), creds, req, emptyHash, service, reg, at); err != nil {
		t.Fatal(err)
	}
	return req
}

func stsCreds(t *testing.T) aws.Credentials {
	t.Helper()
	cfg, err := awsconfig.LoadDefaultConfig(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	c, err := cfg.Credentials.Retrieve(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestProxyRejections(t *testing.T) {
	e := setup(t, 15*time.Minute)
	good := stsCreds(t)
	now := time.Now()
	bad := good
	bad.SecretAccessKey = "wrong-secret"
	forged := good
	forged.SessionToken = "forged"
	unsigned, _ := http.NewRequest(http.MethodGet, e.proxy.URL+"/", nil)
	cases := []struct {
		name string
		req  *http.Request
		want int
		code string
	}{
		{"valid", signedRequest(t, e, good, "es", region, now), 200, ""},
		{"wrong secret", signedRequest(t, e, bad, "es", region, now), 403, "SignatureDoesNotMatch"},
		{"wrong service", signedRequest(t, e, good, "s3", region, now), 403, "SignatureDoesNotMatch"},
		{"wrong region", signedRequest(t, e, good, "es", "us-east-1", now), 403, "SignatureDoesNotMatch"},
		{"skewed clock", signedRequest(t, e, good, "es", region, now.Add(-time.Hour)), 403, "RequestTimeTooSkewed"},
		{"forged token", signedRequest(t, e, forged, "es", region, now), 403, "InvalidClientTokenId"},
		{"unsigned", unsigned, 403, "MissingAuthenticationToken"},
	}
	for _, c := range cases {
		res, err := http.DefaultClient.Do(c.req)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		res.Body.Close()
		if res.StatusCode != c.want || res.Header.Get("X-Amzn-ErrorType") != c.code {
			t.Errorf("%s: status=%d code=%q, want %d %q", c.name, res.StatusCode, res.Header.Get("X-Amzn-ErrorType"), c.want, c.code)
		}
	}
}

func TestExpiredCredentialsRejectedAndRefreshed(t *testing.T) {
	e := setup(t, 2*time.Second)
	client, err := database.NewElastic(database.ElasticAuth{Mode: database.ElasticAuthSigV4}, e.proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Info(); err != nil {
		t.Fatal(err)
	}
	old := stsCreds(t)
	time.Sleep(2500 * time.Millisecond)
	res, err := http.DefaultClient.Do(signedRequest(t, e, old, "es", region, time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.Header.Get("X-Amzn-ErrorType") != "ExpiredToken" {
		t.Errorf("expired credential accepted: %d %s", res.StatusCode, res.Header.Get("X-Amzn-ErrorType"))
	}
	before := e.store.Issued()
	res2, err := client.Info()
	if err != nil || res2.StatusCode != 200 {
		t.Fatalf("client did not recover after expiry: %v %v", res2, err)
	}
	if e.store.Issued() <= before {
		t.Errorf("credentials were not refreshed (issued %d -> %d)", before, e.store.Issued())
	}
}

func TestSTSRejectsBadToken(t *testing.T) {
	store := awsmock.NewStore(time.Hour)
	sts := httptest.NewServer(store.STSHandler())
	defer sts.Close()
	for name, tok := range map[string]string{"not a jwt": "abc", "expired": jwt(time.Now().Add(-time.Hour))} {
		form := url.Values{"Action": {"AssumeRoleWithWebIdentity"}, "RoleArn": {"arn:aws:iam::1:role/r"}, "WebIdentityToken": {tok}}
		res, err := http.PostForm(sts.URL, form)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 400 {
			t.Errorf("%s: status %d", name, res.StatusCode)
		}
	}
}
