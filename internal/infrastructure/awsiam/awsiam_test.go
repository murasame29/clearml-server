package awsiam

import (
	"context"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
)

func TestMongoProviderMapsCredentials(t *testing.T) {
	expires := time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)
	p := NewMongoCredentialsProvider(aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
		return aws.Credentials{AccessKeyID: "AKIA", SecretAccessKey: "s", SessionToken: "t", CanExpire: true, Expires: expires}, nil
	}))
	got, err := p.Retrieve(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.AccessKeyID != "AKIA" || got.SecretAccessKey != "s" || got.SessionToken != "t" || !got.CanExpire || !got.Expires.Equal(expires) {
		t.Fatalf("got %+v", got)
	}
}
