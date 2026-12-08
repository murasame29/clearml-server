// Package awsiam adapts the AWS SDK credential chain (IRSA, environment, instance role) to
// DocumentDB MONGODB-AWS authentication.
// See docs/aws/README.md.
package awsiam

import (
	"context"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// credentialTimeout bounds one credential retrieval (an STS call under IRSA).
const credentialTimeout = 10 * time.Second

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
