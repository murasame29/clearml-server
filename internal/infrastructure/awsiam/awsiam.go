// Package awsiam adapts the AWS SDK credential chain (IRSA, environment, instance role) to
// DocumentDB MONGODB-AWS authentication and ElastiCache IAM authentication tokens.
// See docs/aws/README.md.
package awsiam

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const (
	// TokenTTL is the validity of an ElastiCache IAM authentication token.
	TokenTTL = 15 * time.Minute
	// MaxConnectionLifetime is the point at which ElastiCache disconnects an IAM-authenticated connection.
	MaxConnectionLifetime = 12 * time.Hour

	// credentialTimeout bounds one credential retrieval (an STS call under IRSA).
	credentialTimeout = 10 * time.Second

	elastiCacheService = "elasticache"
	emptyPayloadSHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
)

// LoadConfig resolves the default AWS configuration. AWS_WEB_IDENTITY_TOKEN_FILE and AWS_ROLE_ARN
// (IRSA) are handled by the SDK, and AWS_ENDPOINT_URL_STS redirects the STS call.
func LoadConfig(ctx context.Context) (aws.Config, error) {
	cfg, err := awsconfig.LoadDefaultConfig(ctx)
	if err != nil {
		return aws.Config{}, fmt.Errorf("load aws config: %w", err)
	}
	return cfg, nil
}

type mongoProvider struct{ creds aws.CredentialsProvider }

// NewMongoCredentialsProvider lets the Mongo driver authenticate with MONGODB-AWS using the SDK chain.
// The driver's own chain only knows the global STS endpoint, so IRSA must go through the SDK.
func NewMongoCredentialsProvider(creds aws.CredentialsProvider) options.AWSCredentialsProvider {
	return mongoProvider{creds: creds}
}

func (p mongoProvider) Retrieve(ctx context.Context) (options.AWSCredentials, error) {
	ctx, cancel := context.WithTimeout(ctx, credentialTimeout)
	defer cancel()
	c, err := p.creds.Retrieve(ctx)
	if err != nil {
		return options.AWSCredentials{}, fmt.Errorf("retrieve aws credentials: %w", err)
	}
	return options.AWSCredentials{
		AccessKeyID:     c.AccessKeyID,
		SecretAccessKey: c.SecretAccessKey,
		SessionToken:    c.SessionToken,
		Source:          c.Source,
		CanExpire:       c.CanExpire,
		Expires:         c.Expires,
		AccountID:       c.AccountID,
	}, nil
}

// TokenGenerator creates ElastiCache IAM authentication tokens (SigV4 presigned connect requests).
type TokenGenerator struct {
	Credentials aws.CredentialsProvider
	// CacheName is the replication group ID or serverless cache name; it is lower-cased as ElastiCache requires.
	CacheName  string
	User       string
	Region     string
	Serverless bool
	// Now overrides the signing time in tests.
	Now func() time.Time
}

// Token returns a token valid for TokenTTL. It is used as the password of AUTH/HELLO.
func (g TokenGenerator) Token(ctx context.Context) (string, error) {
	rctx, cancel := context.WithTimeout(ctx, credentialTimeout)
	defer cancel()
	creds, err := g.Credentials.Retrieve(rctx)
	if err != nil {
		return "", fmt.Errorf("retrieve aws credentials: %w", err)
	}
	query := url.Values{"Action": {"connect"}, "User": {g.User}, "X-Amz-Expires": {fmt.Sprint(int(TokenTTL.Seconds()))}}
	if g.Serverless {
		query.Set("ResourceType", "ServerlessCache")
	}
	target := url.URL{Scheme: "http", Host: strings.ToLower(g.CacheName), Path: "/", RawQuery: query.Encode()}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return "", fmt.Errorf("build token request: %w", err)
	}
	now := time.Now
	if g.Now != nil {
		now = g.Now
	}
	signed, _, err := v4.NewSigner().PresignHTTP(ctx, creds, req, emptyPayloadSHA256, elastiCacheService, g.Region, now())
	if err != nil {
		return "", fmt.Errorf("presign elasticache token: %w", err)
	}
	return strings.TrimPrefix(signed, "http://"), nil
}
