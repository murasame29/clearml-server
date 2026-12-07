//go:build awsmock

// End-to-end checks of the AWS authentication flows against the mock stack of test/awsmock/compose.yaml.
// Run them with test/awsmock/run.sh, which attaches the Go container to the stack network and the CA volume.
package awsmock

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/redis/go-redis/v9"
	"go.mongodb.org/mongo-driver/v2/bson"

	asyncapp "github.com/clearml/clearml-server/internal/application/asyncjob"
	"github.com/clearml/clearml-server/internal/application/platformapi/port"
	"github.com/clearml/clearml-server/internal/config"
	"github.com/clearml/clearml-server/internal/infrastructure/awsiam"
	"github.com/clearml/clearml-server/internal/infrastructure/database"
	"github.com/clearml/clearml-server/internal/infrastructure/storage/asyncjob"
	"github.com/clearml/clearml-server/test/awsmock/docdbproxy"
	"github.com/clearml/clearml-server/test/awsmock/mockkit"
	"github.com/clearml/clearml-server/test/awsmock/valkeyproxy"
)

const (
	roleARN   = "arn:aws:iam::123456789012:role/clearml"
	region    = "ap-northeast-1"
	cacheName = "clearml-cache"
	iamUser   = "clearml"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

var (
	stsURL     = env("AWSMOCK_STS_URL", "http://sts:5001")
	s3Addr     = env("AWSMOCK_S3_ADDR", "s3:5002")
	motoURL    = env("AWSMOCK_MOTO_URL", "http://moto:5000")
	docdbAddr  = env("AWSMOCK_DOCDB_ADDR", "docdbproxy:27017")
	mongoAddr  = env("AWSMOCK_MONGO_ADDR", "mongo:27017")
	valkeyAddr = env("AWSMOCK_VALKEY_ADDR", "valkeyproxy:6379")
	shortAddr  = env("AWSMOCK_VALKEY_SHORT_ADDR", "valkeyproxy-short:6379")
	plainValk  = env("AWSMOCK_VALKEY_PLAIN_ADDR", "valkey:6379")
	caDir      = env("AWSMOCK_CA_DIR", "/ca")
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

// ---- ElastiCache (Valkey) ----

func tlsWithCA(serverName string, caPEM []byte) (*tls.Config, error) {
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		return nil, fmt.Errorf("no certificate in CA PEM")
	}
	return &tls.Config{RootCAs: pool, ServerName: serverName, MinVersion: tls.VersionTLS12}, nil
}

func redisConfig(addr, caFile string) config.Redis {
	host, port, _ := net.SplitHostPort(addr)
	p, _ := strconv.Atoi(port)
	return config.Redis{
		Host: host, Port: p, TLSCAFile: caFile, TLSServerName: host,
		IAM: true, IAMUser: iamUser, IAMCacheName: cacheName, IAMRegion: region,
	}
}

func TestValkeyIAMCommandsTransactionsAndLock(t *testing.T) {
	useIRSA(t, roleARN)
	client, err := database.ConnectRedis(t.Context(), redisConfig(valkeyAddr, filepath.Join(caDir, "valkey-ca.pem")), 0)
	if err != nil {
		t.Fatalf("connect with an IAM token: %v", err)
	}
	defer func() { _ = client.Close() }()
	key := fmt.Sprintf("awsmock:%d", time.Now().UnixNano())
	if err := client.Set(t.Context(), key, "v", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	pipe := client.TxPipeline()
	incr := pipe.Incr(t.Context(), key+":n")
	pipe.Expire(t.Context(), key+":n", time.Minute)
	if _, err := pipe.Exec(t.Context()); err != nil || incr.Val() != 1 {
		t.Fatalf("MULTI/EXEC on an IAM connection: %v %d", err, incr.Val())
	}
	ran := false
	if err := database.WithDistributedLock(t.Context(), client, key, 10*time.Second, 0, func(context.Context) error { ran = true; return nil }); err != nil || !ran {
		t.Fatalf("lock with Lua release: %v ran=%v", err, ran)
	}
	if client.Exists(t.Context(), "dist_lock_"+key).Val() != 0 {
		t.Fatal("the Lua release script did not delete the lock")
	}
}

func TestValkeyGeneratesFreshTokenForEveryConnection(t *testing.T) {
	useIRSA(t, roleARN)
	cfg := redisConfig(valkeyAddr, filepath.Join(caDir, "valkey-ca.pem"))
	cfg.ConnMaxLifetime = time.Second
	opts, err := database.RedisOptions(t.Context(), cfg, 0)
	if err != nil {
		t.Fatal(err)
	}
	var tokens []string
	inner := opts.CredentialsProviderContext
	opts.CredentialsProviderContext = func(ctx context.Context) (string, string, error) {
		u, p, err := inner(ctx)
		tokens = append(tokens, p)
		return u, p, err
	}
	client := redis.NewClient(opts)
	defer func() { _ = client.Close() }()
	for range 4 {
		if err := client.Ping(t.Context()).Err(); err != nil {
			t.Fatalf("ping: %v", err)
		}
		time.Sleep(1200 * time.Millisecond)
	}
	if len(tokens) < 3 {
		t.Fatalf("expected a new connection (and token) per ConnMaxLifetime, got %d", len(tokens))
	}
	seen := map[string]bool{}
	for _, tok := range tokens {
		if seen[tok] {
			t.Fatal("a token was reused for a second connection")
		}
		seen[tok] = true
	}
}

func TestValkeyReconnectsAfterServerSideCutoff(t *testing.T) {
	useIRSA(t, roleARN)
	cfg := redisConfig(shortAddr, filepath.Join(caDir, "valkey-short-ca.pem"))
	opts, err := database.RedisOptions(t.Context(), cfg, 0)
	if err != nil {
		t.Fatal(err)
	}
	if opts.ConnMaxLifetime != 11*time.Hour {
		t.Fatalf("default IAM connection lifetime = %s, want 11h (below the 12h cut-off)", opts.ConnMaxLifetime)
	}
	count := 0
	inner := opts.CredentialsProviderContext
	opts.CredentialsProviderContext = func(ctx context.Context) (string, string, error) { count++; return inner(ctx) }
	client := redis.NewClient(opts)
	defer func() { _ = client.Close() }()
	if err := client.Ping(t.Context()).Err(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(6500 * time.Millisecond) // the proxy drops IAM connections after 5s, standing in for 12h
	if err := client.Ping(t.Context()).Err(); err != nil {
		t.Fatalf("the client must reconnect with a new token after the cut-off: %v", err)
	}
	if count < 2 {
		t.Fatalf("token provider calls = %d, want a new token after the cut-off", count)
	}
}

func TestValkeyReauthExtendsTheConnection(t *testing.T) {
	useIRSA(t, roleARN)
	cfg := redisConfig(shortAddr, filepath.Join(caDir, "valkey-short-ca.pem"))
	opts, err := database.RedisOptions(t.Context(), cfg, 0)
	if err != nil {
		t.Fatal(err)
	}
	opts.MaxRetries = -1 // surface a dropped connection instead of reconnecting
	client := redis.NewClient(opts)
	defer func() { _ = client.Close() }()
	conn := client.Conn()
	defer func() { _ = conn.Close() }()
	if err := conn.Ping(t.Context()).Err(); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		time.Sleep(3 * time.Second)
		_, token, err := opts.CredentialsProviderContext(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if err := conn.Do(t.Context(), "AUTH", iamUser, token).Err(); err != nil {
			t.Fatalf("re-AUTH: %v", err)
		}
	}
	if err := conn.Ping(t.Context()).Err(); err != nil {
		t.Fatalf("a connection re-authenticated every 3s must outlive the 5s cut-off: %v", err)
	}
	time.Sleep(6500 * time.Millisecond)
	if err := conn.Ping(t.Context()).Err(); err == nil {
		t.Fatal("a connection that stopped re-authenticating must be dropped")
	}
}

func TestValkeyRejectsReauthInsideMulti(t *testing.T) {
	useIRSA(t, roleARN)
	opts, err := database.RedisOptions(t.Context(), redisConfig(valkeyAddr, filepath.Join(caDir, "valkey-ca.pem")), 0)
	if err != nil {
		t.Fatal(err)
	}
	client := redis.NewClient(opts)
	defer func() { _ = client.Close() }()
	conn := client.Conn()
	defer func() { _ = conn.Close() }()
	if err := conn.Do(t.Context(), "MULTI").Err(); err != nil {
		t.Fatal(err)
	}
	_, token, _ := opts.CredentialsProviderContext(t.Context())
	err = conn.Do(t.Context(), "AUTH", iamUser, token).Err()
	if err == nil || !strings.Contains(err.Error(), "MULTI") {
		t.Fatalf("re-AUTH inside MULTI must be refused, got %v", err)
	}
	_ = conn.Do(t.Context(), "DISCARD").Err()
}

// mint signs an ElastiCache connect request the way the SDK does, with room to get each field wrong.
func mint(t *testing.T, creds aws.Credentials, host, user, signRegion, service string, serverless bool, at time.Time) string {
	t.Helper()
	q := url.Values{"Action": {"connect"}, "User": {user}, "X-Amz-Expires": {"900"}}
	if serverless {
		q.Set("ResourceType", "ServerlessCache")
	}
	req, err := http.NewRequest(http.MethodGet, (&url.URL{Scheme: "http", Host: host, Path: "/", RawQuery: q.Encode()}).String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	signed, _, err := v4.NewSigner().PresignHTTP(t.Context(), creds, req, "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855", service, signRegion, at)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimPrefix(signed, "http://")
}

func TestValkeyRejectsBadTokens(t *testing.T) {
	useIRSA(t, roleARN)
	creds := irsaCredentials(t)
	now := time.Now().UTC()
	flip := func(s string) string {
		return s[:len(s)-1] + map[bool]string{true: "0", false: "1"}[strings.HasSuffix(s, "1")]
	}
	good := mint(t, creds, cacheName, iamUser, region, "elasticache", false, now)
	cases := map[string]struct{ user, token string }{
		"valid token (control)":  {iamUser, good},
		"expired 16 minutes ago": {iamUser, mint(t, creds, cacheName, iamUser, region, "elasticache", false, now.Add(-16*time.Minute))},
		"wrong signing service":  {iamUser, mint(t, creds, cacheName, iamUser, region, "s3", false, now)},
		"wrong region":           {iamUser, mint(t, creds, cacheName, iamUser, "us-east-1", "elasticache", false, now)},
		"upper-case cache name":  {iamUser, mint(t, creds, "Clearml-Cache", iamUser, region, "elasticache", false, now)},
		"other cache":            {iamUser, mint(t, creds, "other-cache", iamUser, region, "elasticache", false, now)},
		"other user":             {"intruder", mint(t, creds, cacheName, "intruder", region, "elasticache", false, now)},
		"user differs from AUTH": {iamUser, mint(t, creds, cacheName, "intruder", region, "elasticache", false, now)},
		"serverless mismatch":    {iamUser, mint(t, creds, cacheName, iamUser, region, "elasticache", true, now)},
		"tampered signature":     {iamUser, flip(good)},
		"not a token":            {iamUser, "hunter2"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			caPEM, err := os.ReadFile(filepath.Join(caDir, "valkey-ca.pem"))
			if err != nil {
				t.Fatal(err)
			}
			host, _, _ := net.SplitHostPort(valkeyAddr)
			tlsCfg, err := tlsWithCA(host, caPEM)
			if err != nil {
				t.Fatal(err)
			}
			client := redis.NewClient(&redis.Options{Addr: valkeyAddr, Username: c.user, Password: c.token, TLSConfig: tlsCfg, MaxRetries: -1})
			defer func() { _ = client.Close() }()
			err = client.Ping(t.Context()).Err()
			if strings.HasPrefix(name, "valid") {
				if err != nil {
					t.Fatalf("control token rejected: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "WRONGPASS") {
				t.Fatalf("expected WRONGPASS, got %v", err)
			}
		})
	}
}

func TestValkeyRejectsUnauthenticatedAndExpiredByServerClock(t *testing.T) {
	useIRSA(t, roleARN)
	cert, ca, err := mockkit.SelfSignedTLS("localhost", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	srv := &valkeyproxy.Server{
		Backend: plainValk, TLS: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12},
		Secrets: mockkit.MotoSecrets(motoURL), CacheNames: []string{cacheName}, User: iamUser, Region: region,
		Now: func() time.Time { return time.Now().Add(16 * time.Minute) }, // the token minted now is 16 minutes old for this server
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	go func() { _ = srv.Serve(l) }()
	tlsCfg, err := tlsWithCA("127.0.0.1", ca)
	if err != nil {
		t.Fatal(err)
	}
	none := redis.NewClient(&redis.Options{Addr: l.Addr().String(), TLSConfig: tlsCfg, MaxRetries: -1})
	defer func() { _ = none.Close() }()
	if err := none.Ping(t.Context()).Err(); err == nil || !strings.Contains(err.Error(), "NOAUTH") {
		t.Fatalf("a client without credentials must get NOAUTH, got %v", err)
	}
	cfg := redisConfig(l.Addr().String(), "")
	cfg.TLSServerName = "127.0.0.1"
	opts, err := database.RedisOptions(t.Context(), cfg, 0)
	if err != nil {
		t.Fatal(err)
	}
	opts.TLSConfig = tlsCfg
	opts.MaxRetries = -1
	client := redis.NewClient(opts)
	defer func() { _ = client.Close() }()
	if err := client.Ping(t.Context()).Err(); err == nil || !strings.Contains(err.Error(), "WRONGPASS") {
		t.Fatalf("a 15 minute token must be refused after it expired, got %v", err)
	}
}

// ---- S3 (async-delete, IRSA through the default credential chain) ----

func TestS3DeleteWithIRSACredentials(t *testing.T) {
	useIRSA(t, roleARN)
	t.Setenv("AWS_ENDPOINT_URL_S3", "http://"+s3Addr)
	cfg, err := awsiam.LoadConfig(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	admin := s3.NewFromConfig(cfg, func(o *s3.Options) { o.UsePathStyle = true })
	bucket := fmt.Sprintf("awsmock-%d", time.Now().UnixNano())
	if _, err := admin.CreateBucket(t.Context(), &s3.CreateBucketInput{
		Bucket: aws.String(bucket), CreateBucketConfiguration: &s3types.CreateBucketConfiguration{LocationConstraint: s3types.BucketLocationConstraint(region)},
	}); err != nil {
		t.Fatalf("create bucket with IRSA credentials: %v", err)
	}
	keys := []string{"proj/a.txt", "proj/b.txt"}
	for _, k := range keys {
		if _, err := admin.PutObject(t.Context(), &s3.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String(k), Body: strings.NewReader("x")}); err != nil {
			t.Fatalf("put %s: %v", k, err)
		}
	}

	yes := true
	secure := false
	store := asyncjob.NewS3Storage(&port.AWSSettings{
		Region: region, UseCredentialsChain: &yes,
		Buckets: []port.AWSBucket{{Bucket: bucket, Host: s3Addr, Secure: &secure, UseCredentialsChain: &yes}},
	})
	var paths []string
	groups := store.GroupURLs([]asyncapp.URL{{URL: "s3://" + bucket + "/" + keys[0]}, {URL: "s3://" + bucket + "/" + keys[1]}})
	if len(groups) != 1 {
		t.Fatalf("groups = %+v", groups)
	}
	client, err := store.NewClient(t.Context(), groups[0].Base, groups[0].URLs)
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range groups[0].URLs {
		p, err := client.Path(u)
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	deleted, failed, err := client.DeleteMany(t.Context(), paths)
	if err != nil || len(failed) != 0 || len(deleted) != 2 {
		t.Fatalf("delete with IRSA credentials: deleted=%v failed=%v err=%v", deleted, failed, err)
	}
	list, err := admin.ListObjectsV2(t.Context(), &s3.ListObjectsV2Input{Bucket: aws.String(bucket)})
	if err != nil || len(list.Contents) != 0 {
		t.Fatalf("objects left after delete: %v %v", list, err)
	}

	creds := irsaCredentials(t)
	forged := s3.New(s3.Options{
		Region: region, BaseEndpoint: aws.String("http://" + s3Addr), UsePathStyle: true,
		Credentials: staticCreds(creds.AccessKeyID, "wrong-secret", creds.SessionToken),
	})
	if _, err := forged.ListObjectsV2(t.Context(), &s3.ListObjectsV2Input{Bucket: aws.String(bucket)}); err == nil {
		t.Fatal("an S3 request signed with the wrong secret must be rejected")
	}
}
