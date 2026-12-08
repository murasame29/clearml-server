//go:build awsmock

// End-to-end checks of the AWS authentication flows against the mock stack of test/awsmock/compose.yaml.
// Run them with test/awsmock/run.sh, which attaches the Go container to the stack network and the CA volume.
package awsmock

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/clearml/clearml-server/internal/infrastructure/awsiam"
	"github.com/clearml/clearml-server/internal/infrastructure/database"
	"github.com/clearml/clearml-server/test/awsmock/docdbproxy"
	"github.com/clearml/clearml-server/test/awsmock/mockkit"
)

const (
	roleARN = "arn:aws:iam::123456789012:role/clearml"
	region  = "ap-northeast-1"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

var (
	stsURL    = env("AWSMOCK_STS_URL", "http://sts:5001")
	motoURL   = env("AWSMOCK_MOTO_URL", "http://moto:5000")
	docdbAddr = env("AWSMOCK_DOCDB_ADDR", "docdbproxy:27017")
	mongoAddr = env("AWSMOCK_MONGO_ADDR", "mongo:27017")
	caDir     = env("AWSMOCK_CA_DIR", "/ca")
)

// useIRSA gives the process the variables EKS injects into a pod and hides every other credential source.
func useIRSA(t *testing.T, role string) {
	t.Helper()
	t.Setenv("AWS_ROLE_ARN", role)
	t.Setenv("AWS_WEB_IDENTITY_TOKEN_FILE", filepath.Join(caDir, "token"))
	t.Setenv("AWS_REGION", region)
	t.Setenv("AWS_ENDPOINT_URL_STS", stsURL)
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", "/nonexistent")
	t.Setenv("AWS_CONFIG_FILE", "/nonexistent")
	for _, k := range []string{"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN", "AWS_PROFILE"} {
		t.Setenv(k, "")
	}
}

func irsaCredentials(t *testing.T) aws.Credentials {
	t.Helper()
	cfg, err := awsiam.LoadConfig(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	creds, err := cfg.Credentials.Retrieve(t.Context())
	if err != nil {
		t.Fatalf("retrieve IRSA credentials: %v", err)
	}
	return creds
}

func TestIRSAThroughStandardChain(t *testing.T) {
	useIRSA(t, roleARN)
	cfg, err := awsiam.LoadConfig(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	creds, err := cfg.Credentials.Retrieve(t.Context())
	if err != nil {
		t.Fatalf("AssumeRoleWithWebIdentity through the default chain: %v", err)
	}
	if !strings.Contains(creds.Source, "WebIdentity") || creds.SessionToken == "" || !creds.CanExpire {
		t.Fatalf("unexpected credentials: %+v", creds)
	}
	// The signed GetCallerIdentity call is verified by the STS proxy, so this also checks the secret key.
	out, err := sts.NewFromConfig(cfg).GetCallerIdentity(t.Context(), &sts.GetCallerIdentityInput{})
	if err != nil {
		t.Fatalf("GetCallerIdentity: %v", err)
	}
	if !strings.Contains(aws.ToString(out.Arn), ":assumed-role/clearml/") {
		t.Fatalf("arn = %s", aws.ToString(out.Arn))
	}

	bad := sts.New(sts.Options{
		Region: region, BaseEndpoint: aws.String(stsURL),
		Credentials: aws.NewCredentialsCache(staticCreds(creds.AccessKeyID, "wrong-secret", creds.SessionToken)),
	})
	if _, err := bad.GetCallerIdentity(t.Context(), &sts.GetCallerIdentityInput{}); err == nil {
		t.Fatal("a request signed with the wrong secret must be rejected")
	}
	unsigned := sts.New(sts.Options{Region: region, BaseEndpoint: aws.String(stsURL), Credentials: aws.AnonymousCredentials{}})
	if _, err := unsigned.GetCallerIdentity(t.Context(), &sts.GetCallerIdentityInput{}); err == nil {
		t.Fatal("an unsigned GetCallerIdentity must be rejected")
	}
}

func staticCreds(id, secret, token string) aws.CredentialsProvider {
	return aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
		return aws.Credentials{AccessKeyID: id, SecretAccessKey: secret, SessionToken: token}, nil
	})
}

// ---- DocumentDB (MONGODB-AWS) ----

func mongoURI(addr, caFile, dbName string, auth bool) string {
	u := fmt.Sprintf("mongodb://%s/%s?tls=true&tlsCAFile=%s&retryWrites=false&directConnection=true", addr, dbName, url.QueryEscape(caFile))
	if auth {
		u += "&authSource=%24external&authMechanism=MONGODB-AWS"
	}
	return u
}

func TestMongoIAMLogin(t *testing.T) {
	useIRSA(t, roleARN)
	dbName := fmt.Sprintf("awsmock_%d", time.Now().UnixNano())
	client, err := database.ConnectMongo(t.Context(), mongoURI(docdbAddr, filepath.Join(caDir, "docdb-ca.pem"), dbName, true))
	if err != nil {
		t.Fatalf("connect through MONGODB-AWS: %v", err)
	}
	defer func() { _ = client.Disconnect(t.Context()) }()
	coll := client.Database(dbName).Collection("t")
	if _, err := coll.InsertOne(t.Context(), bson.M{"_id": "a", "v": 1}); err != nil {
		t.Fatalf("insert: %v", err)
	}
	var got bson.M
	if err := coll.FindOne(t.Context(), bson.M{"_id": "a"}).Decode(&got); err != nil || got["v"] != int32(1) {
		t.Fatalf("find: %v %v", got, err)
	}
	if err := client.Database(dbName).Drop(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestMongoRejectsUnauthenticatedClient(t *testing.T) {
	useIRSA(t, roleARN)
	if _, err := database.ConnectMongo(t.Context(), mongoURI(docdbAddr, filepath.Join(caDir, "docdb-ca.pem"), "x", false)); err == nil {
		t.Fatal("a client that does not authenticate must not reach the database")
	}
}

func TestMongoRejectsRoleOutsideAllowList(t *testing.T) {
	useIRSA(t, "arn:aws:iam::123456789012:role/intruder")
	if _, err := database.ConnectMongo(t.Context(), mongoURI(docdbAddr, filepath.Join(caDir, "docdb-ca.pem"), "x", true)); err == nil {
		t.Fatal("a role without a $external user must be rejected")
	}
}

func TestMongoRejectsWrongSecret(t *testing.T) {
	useIRSA(t, roleARN)
	creds := irsaCredentials(t)
	uri := fmt.Sprintf("mongodb://%s:wrong-secret@%s/x?tls=true&tlsCAFile=%s&retryWrites=false&directConnection=true&authSource=%%24external&authMechanism=MONGODB-AWS&authMechanismProperties=AWS_SESSION_TOKEN:%s",
		creds.AccessKeyID, docdbAddr, url.QueryEscape(filepath.Join(caDir, "docdb-ca.pem")), url.QueryEscape(creds.SessionToken))
	if _, err := database.ConnectMongo(t.Context(), uri); err == nil {
		t.Fatal("a signature made with the wrong secret must be rejected by STS")
	}
}

func TestMongoRejectsStaleAndFutureSignatures(t *testing.T) {
	useIRSA(t, roleARN)
	cert, ca, err := mockkit.SelfSignedTLS("localhost", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	caFile := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(caFile, ca, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, skew := range map[string]time.Duration{"server clock 20 minutes ahead": 20 * time.Minute, "server clock 20 minutes behind": -20 * time.Minute} {
		t.Run(name, func(t *testing.T) {
			srv := &docdbproxy.Server{
				Backend: mongoAddr, STSURL: stsURL, STSHost: "sts." + region + ".amazonaws.com", AllowedRoleARNs: []string{roleARN},
				TLS: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12},
				Now: func() time.Time { return time.Now().Add(skew) },
			}
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = l.Close() }()
			go func() { _ = srv.Serve(l) }()
			if _, err := database.ConnectMongo(t.Context(), mongoURI(l.Addr().String(), caFile, "x", true)); err == nil {
				t.Fatal("a signature outside the STS time window must be rejected")
			}
		})
	}
}
