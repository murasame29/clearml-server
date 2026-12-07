//go:build awsmock

// OpenSearch with SigV4 through the proxies of test/awsmock/compose.yaml (--profile opensearch).
// Without that profile the tests are skipped, unless AWSMOCK_REQUIRE_OPENSEARCH=1 (set by run.sh opensearch).
package awsmock

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/credentials/stscreds"
	"github.com/aws/aws-sdk-go-v2/service/sts"

	"github.com/clearml/clearml-server/internal/infrastructure/database"
)

var (
	esURL      = env("AWSMOCK_ES_URL", "http://es-sigv4:5003")
	esShortURL = env("AWSMOCK_ES_SHORT_URL", "http://es-sigv4-short:5004")
)

const emptyHash = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

func requireOpenSearch(t *testing.T) {
	t.Helper()
	u, err := url.Parse(esURL)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.DialTimeout("tcp", u.Host, 2*time.Second)
	if err == nil {
		_ = conn.Close()
		return
	}
	if os.Getenv("AWSMOCK_REQUIRE_OPENSEARCH") == "1" {
		t.Fatalf("the opensearch profile is not up: %v", err)
	}
	t.Skipf("the opensearch profile is not up: %v", err)
}

// issuedCredentials counts the role sessions moto has issued so far.
func issuedCredentials(t *testing.T) int {
	t.Helper()
	res, err := http.Get(motoURL + "/moto-api/data.json")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var data struct {
		STS struct {
			AssumedRole []json.RawMessage `json:"AssumedRole"`
		} `json:"sts"`
	}
	if err := json.NewDecoder(res.Body).Decode(&data); err != nil {
		t.Fatal(err)
	}
	return len(data.STS.AssumedRole)
}

func signedGet(t *testing.T, base, path string, creds aws.Credentials, service, reg string, at time.Time) *http.Request {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, base+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := v4.NewSigner().SignHTTP(t.Context(), creds, req, emptyHash, service, reg, at); err != nil {
		t.Fatal(err)
	}
	return req
}

func TestOpenSearchSearchWithIRSAAndCredentialCache(t *testing.T) {
	requireOpenSearch(t)
	useIRSA(t, roleARN)
	client, err := database.NewElastic(database.ElasticAuth{Mode: database.ElasticAuthSigV4}, esURL)
	if err != nil {
		t.Fatal(err)
	}
	index := fmt.Sprintf("awsmock-%d", time.Now().UnixNano())
	if res, err := client.Index(index, strings.NewReader(`{"v":1}`), client.Index.WithRefresh("true"), client.Index.WithContext(t.Context())); err != nil || res.IsError() {
		t.Fatalf("index document: %v %v", res, err)
	}
	t.Cleanup(func() {
		if res, err := client.Indices.Delete([]string{index}); err == nil {
			_ = res.Body.Close()
		}
	})
	res, err := client.Search(client.Search.WithIndex(index), client.Search.WithBody(strings.NewReader(`{"query":{"match_all":{}}}`)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK || !strings.Contains(string(body), `"value":1`) {
		t.Fatalf("search through the verifying proxy: %d %s", res.StatusCode, body)
	}
	before := issuedCredentials(t)
	for range 5 {
		if res, err := client.Info(); err != nil || res.IsError() {
			t.Fatalf("info: %v %v", res, err)
		}
	}
	if after := issuedCredentials(t); after != before {
		t.Errorf("credentials were not cached: %d role sessions before, %d after 5 requests", before, after)
	}
}

func TestOpenSearchTemplatePathAndQuery(t *testing.T) {
	requireOpenSearch(t)
	useIRSA(t, roleARN)
	hc, err := database.NewElasticHTTPClient(t.Context(), database.ElasticAuth{Mode: database.ElasticAuthSigV4}, esURL)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("awsmock_%d", time.Now().UnixNano())
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPut, esURL+"/_index_template/"+name+"?create=false&cause=a%20b",
		strings.NewReader(`{"index_patterns":["awsmock-tpl-*"],"template":{"mappings":{"properties":{"x":{"type":"keyword"}}}}}`))
	req.Header.Set("Content-Type", "application/json")
	res, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("put template: %d %s", res.StatusCode, body)
	}
	del, _ := http.NewRequestWithContext(t.Context(), http.MethodDelete, esURL+"/_index_template/"+name, nil)
	if res, err := hc.Do(del); err == nil {
		_ = res.Body.Close()
	}
}

func TestOpenSearchProxyRejections(t *testing.T) {
	requireOpenSearch(t)
	useIRSA(t, roleARN)
	good := irsaCredentials(t)
	now := time.Now()
	wrongSecret := good
	wrongSecret.SecretAccessKey = "wrong-secret"
	forged := good
	forged.SessionToken = "forged"
	unsigned, _ := http.NewRequest(http.MethodGet, esURL+"/_cluster/health", nil)
	tampered := signedGet(t, esURL, "/_search", good, "es", region, now)
	tampered.Method = http.MethodPost
	tampered.Body = io.NopCloser(strings.NewReader(`{"size":1}`))
	tampered.ContentLength = 10
	cases := []struct {
		name string
		req  *http.Request
		want int
		code string
	}{
		{"valid", signedGet(t, esURL, "/_cluster/health", good, "es", region, now), http.StatusOK, ""},
		{"wrong secret", signedGet(t, esURL, "/_cluster/health", wrongSecret, "es", region, now), http.StatusForbidden, "SignatureDoesNotMatch"},
		{"wrong service", signedGet(t, esURL, "/_cluster/health", good, "s3", region, now), http.StatusForbidden, "SignatureDoesNotMatch"},
		{"wrong region", signedGet(t, esURL, "/_cluster/health", good, "es", "us-east-1", now), http.StatusForbidden, "SignatureDoesNotMatch"},
		{"clock 1 hour behind", signedGet(t, esURL, "/_cluster/health", good, "es", region, now.Add(-time.Hour)), http.StatusForbidden, "RequestTimeTooSkewed"},
		{"forged session token", signedGet(t, esURL, "/_cluster/health", forged, "es", region, now), http.StatusForbidden, "InvalidClientTokenId"},
		{"unsigned", unsigned, http.StatusForbidden, "MissingAuthenticationToken"},
	}
	for _, c := range cases {
		res, err := http.DefaultClient.Do(c.req)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		_ = res.Body.Close()
		if res.StatusCode != c.want || res.Header.Get("X-Amzn-ErrorType") != c.code {
			t.Errorf("%s: status=%d code=%q, want %d %q", c.name, res.StatusCode, res.Header.Get("X-Amzn-ErrorType"), c.want, c.code)
		}
	}
	// The body is changed after signing; the hash in the signature no longer matches it.
	sum := sha256.Sum256([]byte(`{"size":0}`))
	tampered.Header.Set("X-Amz-Content-Sha256", hex.EncodeToString(sum[:]))
	res, err := http.DefaultClient.Do(tampered)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("a body that differs from the signed hash was accepted: %d", res.StatusCode)
	}
}

// TestOpenSearchCredentialsExpireAndRefresh uses a role session of 5 s and a proxy that drops a credential 5 s after first use.
func TestOpenSearchCredentialsExpireAndRefresh(t *testing.T) {
	requireOpenSearch(t)
	useIRSA(t, roleARN)
	stsClient := sts.New(sts.Options{Region: region, BaseEndpoint: aws.String(stsURL), Credentials: aws.AnonymousCredentials{}})
	provider := aws.NewCredentialsCache(stscreds.NewWebIdentityRoleProvider(stsClient, roleARN,
		stscreds.IdentityTokenFile(filepath.Join(caDir, "token")), func(o *stscreds.WebIdentityRoleOptions) { o.Duration = 5 * time.Second }))
	client, err := database.NewElastic(database.ElasticAuth{Mode: database.ElasticAuthSigV4, Region: region, Credentials: provider}, esShortURL)
	if err != nil {
		t.Fatal(err)
	}
	first, err := provider.Retrieve(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	before := issuedCredentials(t)
	deadline := time.Now().Add(18 * time.Second)
	requests := 0
	for time.Now().Before(deadline) {
		res, err := client.Info()
		if err != nil || res.StatusCode != http.StatusOK {
			t.Fatalf("request %d: the client did not recover from an expiring credential: %v %v", requests, res, err)
		}
		_ = res.Body.Close()
		requests++
		time.Sleep(400 * time.Millisecond)
	}
	if got := issuedCredentials(t) - before; got < 3 {
		t.Errorf("%d new role sessions in 18 s with a 5 s lifetime, want at least 3", got)
	}
	res, err := http.DefaultClient.Do(signedGet(t, esShortURL, "/_cluster/health", first, "es", region, time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusForbidden || res.Header.Get("X-Amzn-ErrorType") != "ExpiredToken" {
		t.Errorf("an expired credential was accepted: %d %q", res.StatusCode, res.Header.Get("X-Amzn-ErrorType"))
	}
	t.Logf("%d requests succeeded across credential rotations", requests)
}
