package database

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
)

func fixedAuth() ElasticAuth {
	return ElasticAuth{
		Mode:        ElasticAuthSigV4,
		Region:      "ap-northeast-1",
		Credentials: credentials.NewStaticCredentialsProvider("AKIDEXAMPLE", "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY", "tok"),
		Now:         func() time.Time { return time.Date(2026, 12, 7, 1, 2, 3, 0, time.UTC) },
	}
}

func TestSigV4Headers(t *testing.T) {
	var got *http.Request
	auth := fixedAuth()
	auth.Base = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		got = r
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: http.NoBody}, nil
	})
	rt, err := NewElasticTransport(context.Background(), auth)
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodPost, "https://search-x.ap-northeast-1.es.amazonaws.com/events*/_search?size=1", strings.NewReader(`{"q":1}`))
	req.Header.Set("Content-Type", "application/json")
	res, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.Header.Get("X-Elastic-Product") != "Elasticsearch" {
		t.Error("product header missing")
	}
	a := got.Header.Get("Authorization")
	for _, want := range []string{
		"AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/20261207/ap-northeast-1/es/aws4_request",
		"SignedHeaders=content-length;content-type;host;x-amz-date;x-amz-security-token",
	} {
		if !strings.Contains(a, want) {
			t.Errorf("Authorization %q lacks %q", a, want)
		}
	}
	if got.Header.Get("X-Amz-Date") != "20261207T010203Z" || got.Header.Get("X-Amz-Security-Token") != "tok" {
		t.Errorf("headers: %v", got.Header)
	}
	body, _ := io.ReadAll(got.Body)
	if string(body) != `{"q":1}` {
		t.Errorf("body not preserved: %q", body)
	}
}

func TestBasicAuth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "admin" || p != "pw" {
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer srv.Close()
	c, err := NewElasticHTTPClient(context.Background(), ElasticAuth{Mode: ElasticAuthBasic, Username: "admin", Password: "pw"}, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.Get(srv.URL)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("res=%v err=%v", res, err)
	}
}

func TestSigV4RegionFromHost(t *testing.T) {
	auth := fixedAuth()
	auth.Region = ""
	t.Setenv("AWS_REGION", "")
	t.Setenv("AWS_DEFAULT_REGION", "")
	t.Setenv("AWS_CONFIG_FILE", "/nonexistent")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", "/nonexistent")
	tr, err := newSigV4Transport(context.Background(), http.DefaultTransport, auth, []string{"https://vpc-d.eu-west-2.es.amazonaws.com"})
	if err != nil || tr.region != "eu-west-2" {
		t.Fatalf("region=%v err=%v", tr, err)
	}
	if _, err := newSigV4Transport(context.Background(), http.DefaultTransport, auth, []string{"http://localhost:9200"}); err == nil {
		t.Error("want error when region is unknown")
	}
}

func TestSigV4HostRegionBeatsSDKRegion(t *testing.T) {
	auth := fixedAuth()
	auth.Region = ""
	t.Setenv("AWS_REGION", "us-east-1")
	t.Setenv("AWS_CONFIG_FILE", "/nonexistent")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", "/nonexistent")
	tr, err := newSigV4Transport(context.Background(), http.DefaultTransport, auth, []string{"https://user:pw@vpc-d.eu-west-2.es.amazonaws.com:443/x"})
	if err != nil || tr.region != "eu-west-2" {
		t.Fatalf("tr=%v err=%v", tr, err)
	}
	auth.Region = "ap-south-1"
	tr, err = newSigV4Transport(context.Background(), http.DefaultTransport, auth, []string{"https://vpc-d.eu-west-2.es.amazonaws.com"})
	if err != nil || tr.region != "ap-south-1" {
		t.Fatalf("explicit region must win: tr=%v err=%v", tr, err)
	}
}

func TestSigV4SignsEachRequestAndEmptyBody(t *testing.T) {
	var seen []*http.Request
	var key string
	auth := fixedAuth()
	auth.Credentials = aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
		return aws.Credentials{AccessKeyID: key, SecretAccessKey: "s"}, nil
	})
	auth.Base = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		seen = append(seen, r)
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: http.NoBody}, nil
	})
	rt, err := NewElasticTransport(context.Background(), auth)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"AKIDONE", "AKIDTWO"} {
		key = k
		req, _ := http.NewRequest(http.MethodGet, "https://search-x.ap-northeast-1.es.amazonaws.com/_cat", nil)
		req.Header.Set("Authorization", "stale")
		if _, err := rt.RoundTrip(req); err != nil {
			t.Fatal(err)
		}
	}
	for i, k := range []string{"AKIDONE", "AKIDTWO"} {
		if a := seen[i].Header.Get("Authorization"); !strings.Contains(a, "Credential="+k+"/") {
			t.Errorf("request %d not re-signed with %s: %q", i, k, a)
		}
	}
}

func TestBasicRequiresUsername(t *testing.T) {
	if _, err := NewElasticTransport(context.Background(), ElasticAuth{Mode: ElasticAuthBasic}); err == nil {
		t.Error("want error for empty username")
	}
}

func TestUnknownMode(t *testing.T) {
	if _, err := NewElasticTransport(context.Background(), ElasticAuth{Mode: "kerberos"}); err == nil {
		t.Error("want error")
	}
}

var _ aws.CredentialsProvider = credentials.StaticCredentialsProvider{}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
