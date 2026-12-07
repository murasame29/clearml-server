package database

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	elasticsearch "github.com/elastic/go-elasticsearch/v8"
)

// Authentication modes for Elasticsearch and OpenSearch. See docs/aws/opensearch.md.
const (
	ElasticAuthNone  = "none"
	ElasticAuthBasic = "basic"
	ElasticAuthSigV4 = "sigv4"
)

// ElasticAuth selects how requests to Elasticsearch or OpenSearch are authenticated.
type ElasticAuth struct {
	Mode     string
	Username string
	Password string
	// Region and Service apply to sigv4. Empty Region falls back to the SDK region, then to the endpoint host.
	Region  string
	Service string
	// Credentials overrides the AWS default credential chain (tests only).
	Credentials aws.CredentialsProvider
	// Now overrides the signing clock (tests only).
	Now func() time.Time
	// Base overrides the HTTP transport (tests only).
	Base http.RoundTripper
}

// NewElastic creates a client for addresses. OpenSearch is accepted by adding the product header the v8 client checks.
func NewElastic(auth ElasticAuth, addresses ...string) (*elasticsearch.Client, error) {
	rt, err := NewElasticTransport(context.Background(), auth, addresses...)
	if err != nil {
		return nil, err
	}
	client, err := elasticsearch.NewClient(elasticsearch.Config{Addresses: addresses, Transport: rt})
	if err != nil {
		return nil, fmt.Errorf("create elasticsearch client: %w", err)
	}
	return client, nil
}

// NewElasticHTTPClient returns a plain HTTP client with the same authentication, for raw REST calls.
func NewElasticHTTPClient(ctx context.Context, auth ElasticAuth, addresses ...string) (*http.Client, error) {
	rt, err := NewElasticTransport(ctx, auth, addresses...)
	if err != nil {
		return nil, err
	}
	return &http.Client{Transport: rt}, nil
}

// NewElasticTransport builds the authenticating round tripper for the given mode.
func NewElasticTransport(ctx context.Context, auth ElasticAuth, addresses ...string) (http.RoundTripper, error) {
	base := auth.Base
	if base == nil {
		base = newPooledTransport()
	}
	var rt http.RoundTripper
	switch auth.Mode {
	case "", ElasticAuthNone:
		rt = base
	case ElasticAuthBasic:
		rt = &basicAuthTransport{base: base, username: auth.Username, password: auth.Password}
	case ElasticAuthSigV4:
		signer, err := newSigV4Transport(ctx, base, auth, addresses)
		if err != nil {
			return nil, err
		}
		rt = signer
	default:
		return nil, fmt.Errorf("unknown elasticsearch auth mode %q", auth.Mode)
	}
	return productHeaderTransport{base: rt}, nil
}

// elasticIdleConnsPerHost keeps enough idle connections for concurrent requests; the net/http default of 2
// closes the rest after each request and exhausted local ports under load.
const elasticIdleConnsPerHost = 64

func newPooledTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConns = 4 * elasticIdleConnsPerHost
	t.MaxIdleConnsPerHost = elasticIdleConnsPerHost
	return t
}

// productHeaderTransport sets X-Elastic-Product on successful responses; OpenSearch does not send it.
type productHeaderTransport struct{ base http.RoundTripper }

func (t productHeaderTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := t.base.RoundTrip(req) //nolint:wrapcheck // round trippers must return transport errors unchanged
	if err == nil && res.StatusCode >= 200 && res.StatusCode < 300 && res.Header.Get("X-Elastic-Product") == "" {
		res.Header.Set("X-Elastic-Product", "Elasticsearch")
	}
	return res, err //nolint:wrapcheck // see above
}

type basicAuthTransport struct {
	base               http.RoundTripper
	username, password string
}

func (t *basicAuthTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Header.Get("Authorization") != "" || t.username == "" {
		return t.base.RoundTrip(req) //nolint:wrapcheck // round trippers return transport errors unchanged
	}
	clone := req.Clone(req.Context())
	clone.SetBasicAuth(t.username, t.password)
	return t.base.RoundTrip(clone) //nolint:wrapcheck // round trippers return transport errors unchanged
}

type sigV4Transport struct {
	base    http.RoundTripper
	signer  *v4.Signer
	creds   aws.CredentialsProvider
	region  string
	service string
	now     func() time.Time
}

var hostRegion = regexp.MustCompile(`\.([a-z]{2}(?:-[a-z]+)+-\d)\.(?:es|aoss)\.amazonaws\.com(?:\.cn)?$`)

func newSigV4Transport(ctx context.Context, base http.RoundTripper, auth ElasticAuth, addresses []string) (*sigV4Transport, error) {
	creds, region := auth.Credentials, auth.Region
	if creds == nil || region == "" {
		cfg, err := awsconfig.LoadDefaultConfig(ctx)
		if err != nil {
			return nil, fmt.Errorf("load aws config: %w", err)
		}
		if creds == nil {
			creds = cfg.Credentials
		}
		if region == "" {
			region = cfg.Region
		}
	}
	if region == "" {
		for _, address := range addresses {
			if m := hostRegion.FindStringSubmatch(hostOf(address)); m != nil {
				region = m[1]
				break
			}
		}
	}
	if region == "" {
		return nil, fmt.Errorf("aws region for sigv4 is unknown: set CLEARML_ELASTIC_AWS_REGION or AWS_REGION")
	}
	service := auth.Service
	if service == "" {
		service = "es"
	}
	now := auth.Now
	if now == nil {
		now = time.Now
	}
	return &sigV4Transport{base: base, signer: v4.NewSigner(), creds: creds, region: region, service: service, now: now}, nil
}

func hostOf(address string) string {
	address = strings.TrimPrefix(strings.TrimPrefix(address, "https://"), "http://")
	host, _, _ := strings.Cut(address, "/")
	host, _, _ = strings.Cut(host, ":")
	return host
}

func (t *sigV4Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	creds, err := t.creds.Retrieve(ctx)
	if err != nil {
		return nil, fmt.Errorf("retrieve aws credentials: %w", err)
	}
	var payload []byte
	if req.Body != nil && req.Body != http.NoBody {
		if payload, err = io.ReadAll(req.Body); err != nil {
			return nil, fmt.Errorf("read request body for signing: %w", err)
		}
		_ = req.Body.Close()
	}
	sum := sha256.Sum256(payload)
	clone := req.Clone(ctx)
	clone.Header.Del("Authorization")
	if payload != nil {
		clone.Body = io.NopCloser(bytes.NewReader(payload))
		clone.ContentLength = int64(len(payload))
		clone.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(payload)), nil }
	}
	if err := t.signer.SignHTTP(ctx, creds, clone, hex.EncodeToString(sum[:]), t.service, t.region, t.now()); err != nil {
		return nil, fmt.Errorf("sign request: %w", err)
	}
	return t.base.RoundTrip(clone) //nolint:wrapcheck // round trippers return transport errors unchanged
}
