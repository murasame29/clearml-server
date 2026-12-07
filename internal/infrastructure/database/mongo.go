package database

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"

	"github.com/clearml/clearml-server/internal/config"
	"github.com/clearml/clearml-server/internal/infrastructure/awsiam"
	"github.com/clearml/clearml-server/internal/infrastructure/mongo/dialect"
)

// ConfigureMongo applies process-wide MongoDB settings; call it before any repository is used.
func ConfigureMongo(cfg config.Mongo) { dialect.UseDocumentDB(cfg.DocumentDBCompat) }

// ConnectMongo connects with the URI. A URI with authMechanism=MONGODB-AWS and no static key
// (a URI username keeps the driver's own static-key handling) authenticates through the AWS SDK credential chain (IRSA), see docs/aws/documentdb.md.
func ConnectMongo(ctx context.Context, uri string) (*mongo.Client, error) {
	opts := options.Client().ApplyURI(uri)
	if needsAWSProvider(opts) {
		auth := opts.Auth
		awsCfg, err := awsiam.LoadConfig(ctx)
		if err != nil {
			return nil, fmt.Errorf("connect mongodb: %w", err)
		}
		auth.AWSCredentialsProvider = awsiam.NewMongoCredentialsProvider(awsCfg.Credentials)
	}
	client, err := mongo.Connect(opts)
	if err != nil {
		return nil, fmt.Errorf("connect mongodb: %w", err)
	}
	if err := client.Ping(ctx, readpref.Primary()); err != nil {
		_ = client.Disconnect(ctx)
		return nil, fmt.Errorf("ping mongodb: %w", err)
	}
	return client, nil
}

func needsAWSProvider(opts *options.ClientOptions) bool {
	a := opts.Auth
	return a != nil && a.AuthMechanism == "MONGODB-AWS" && a.Username == "" && a.AWSCredentialsProvider == nil
}

// Name returns the database named in the URI path, or fallback (the config key) when absent, as mongoengine does.
func Name(uri, fallback string) string {
	if u, err := url.Parse(uri); err == nil {
		if name := strings.Trim(u.Path, "/"); name != "" {
			return name
		}
	}
	return fallback
}

// BackendName is the backend database of the given connection URI.
func BackendName(uri string) string { return Name(uri, "backend") }

// AuthName is the auth database of the given connection URI.
func AuthName(uri string) string { return Name(uri, "auth") }
