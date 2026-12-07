package awsiam

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
)

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}

// expectedSignature is an independent SigV4 query-string implementation for GET / with only the host header signed.
func expectedSignature(secret, date, region, service, canonicalQuery, host, scope string) string {
	canonical := strings.Join([]string{"GET", "/", canonicalQuery, "host:" + host + "\n", "host", emptyPayloadSHA256}, "\n")
	sum := sha256.Sum256([]byte(canonical))
	toSign := "AWS4-HMAC-SHA256\n" + date + "\n" + scope + "\n" + hex.EncodeToString(sum[:])
	k := hmacSHA256([]byte("AWS4"+secret), date[:8])
	k = hmacSHA256(k, region)
	k = hmacSHA256(k, service)
	k = hmacSHA256(k, "aws4_request")
	return hex.EncodeToString(hmacSHA256(k, toSign))
}

func TestTokenMatchesIndependentSigV4(t *testing.T) {
	const secret = "synthetic-secret-key"
	signingTime := time.Date(2026, 12, 7, 1, 2, 3, 0, time.UTC)
	for _, serverless := range []bool{false, true} {
		g := TokenGenerator{
			Credentials: credentials.NewStaticCredentialsProvider("AKIASYNTHETIC0000000", secret, "synthetic-session-token"),
			CacheName:   "Clearml-Cache", User: "clearml-user", Region: "ap-northeast-1", Serverless: serverless,
			Now: func() time.Time { return signingTime },
		}
		token, err := g.Token(context.Background())
		if err != nil {
			t.Fatalf("Token: %v", err)
		}
		if strings.HasPrefix(token, "http://") || !strings.HasPrefix(token, "clearml-cache/?") {
			t.Fatalf("token must be the presigned URL without scheme and with a lower-case cache name: %q", token)
		}
		u, err := url.Parse("http://" + token)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		if q.Get("Action") != "connect" || q.Get("User") != "clearml-user" || q.Get("X-Amz-Expires") != "900" {
			t.Fatalf("unexpected query: %v", q)
		}
		if (q.Get("ResourceType") == "ServerlessCache") != serverless {
			t.Fatalf("serverless=%v but ResourceType=%q", serverless, q.Get("ResourceType"))
		}
		if q.Get("X-Amz-Security-Token") != "synthetic-session-token" || q.Get("X-Amz-SignedHeaders") != "host" {
			t.Fatalf("unexpected signed query: %v", q)
		}
		date := q.Get("X-Amz-Date")
		if date != "20261207T010203Z" {
			t.Fatalf("X-Amz-Date = %s", date)
		}
		scope := "20261207/ap-northeast-1/elasticache/aws4_request"
		if q.Get("X-Amz-Credential") != "AKIASYNTHETIC0000000/"+scope {
			t.Fatalf("X-Amz-Credential = %s", q.Get("X-Amz-Credential"))
		}
		signature := q.Get("X-Amz-Signature")
		q.Del("X-Amz-Signature")
		want := expectedSignature(secret, date, "ap-northeast-1", "elasticache", canonicalQuery(q), "clearml-cache", scope)
		if signature != want {
			t.Fatalf("signature = %s, independent SigV4 = %s", signature, want)
		}
	}
}

func canonicalQuery(q url.Values) string {
	// url.Values.Encode sorts by key and escapes with the RFC 3986 set that SigV4 needs, except for the space and tilde forms unused here.
	return strings.ReplaceAll(q.Encode(), "+", "%20")
}

func TestTokenIsFreshPerCall(t *testing.T) {
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	g := TokenGenerator{
		Credentials: credentials.NewStaticCredentialsProvider("AKIASYNTHETIC0000000", "synthetic-secret-key", ""),
		CacheName:   "c", User: "u", Region: "us-east-1", Now: func() time.Time { return now },
	}
	a, _ := g.Token(context.Background())
	now = now.Add(time.Second)
	b, _ := g.Token(context.Background())
	if a == b {
		t.Fatal("tokens generated at different times must differ")
	}
}

func TestTokenPropagatesCredentialError(t *testing.T) {
	g := TokenGenerator{Credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
		return aws.Credentials{}, context.DeadlineExceeded
	}), CacheName: "c", User: "u", Region: "us-east-1"}
	if _, err := g.Token(context.Background()); err == nil {
		t.Fatal("expected an error")
	}
}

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
