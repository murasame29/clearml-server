package database

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/clearml/clearml-server/internal/config"
	"github.com/clearml/clearml-server/internal/infrastructure/awsiam"
)

// defaultIAMConnMaxLifetime keeps connections below the 12 hours after which ElastiCache drops IAM connections.
const defaultIAMConnMaxLifetime = 11 * time.Hour

// ConnectRedis connects to Redis or Valkey; with cfg.IAM each new connection authenticates with a fresh ElastiCache IAM token.
func ConnectRedis(ctx context.Context, cfg config.Redis, db int) (*redis.Client, error) {
	opts, err := RedisOptions(ctx, cfg, db)
	if err != nil {
		return nil, err
	}
	return ConnectRedisOptions(ctx, opts)
}

// ConnectRedisOptions connects with prebuilt options, so callers sharing one cfg resolve IAM settings once.
func ConnectRedisOptions(ctx context.Context, opts *redis.Options) (*redis.Client, error) {
	client := redis.NewClient(opts)
	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("ping redis: %w", err)
	}
	return client, nil
}

// RedisOptions builds the go-redis options for cfg.
func RedisOptions(ctx context.Context, cfg config.Redis, db int) (*redis.Options, error) {
	opts := &redis.Options{
		Addr:            net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)),
		DB:              db,
		ConnMaxLifetime: cfg.ConnMaxLifetime,
	}
	if cfg.TLS || cfg.IAM {
		tlsCfg, err := redisTLS(cfg)
		if err != nil {
			return nil, err
		}
		opts.TLSConfig = tlsCfg
	}
	if !cfg.IAM {
		return opts, nil
	}
	if cfg.IAMUser == "" || cfg.IAMCacheName == "" {
		return nil, errors.New("redis iam auth needs CLEARML_REDIS_IAM_USER and CLEARML_REDIS_IAM_CACHE_NAME")
	}
	if opts.ConnMaxLifetime < 0 {
		return nil, errors.New("CLEARML_REDIS_CONN_MAX_LIFETIME must not be negative")
	}
	if opts.ConnMaxLifetime == 0 {
		opts.ConnMaxLifetime = defaultIAMConnMaxLifetime
	}
	if opts.ConnMaxLifetime >= awsiam.MaxConnectionLifetime {
		return nil, fmt.Errorf("CLEARML_REDIS_CONN_MAX_LIFETIME %s must be shorter than %s with IAM auth", opts.ConnMaxLifetime, awsiam.MaxConnectionLifetime)
	}
	awsCfg, err := awsiam.LoadConfig(ctx)
	if err != nil {
		return nil, err
	}
	region := cfg.IAMRegion
	if region == "" {
		region = awsCfg.Region
	}
	if region == "" {
		return nil, errors.New("redis iam auth needs CLEARML_REDIS_IAM_REGION or AWS_REGION")
	}
	gen := awsiam.TokenGenerator{
		Credentials: awsCfg.Credentials, CacheName: cfg.IAMCacheName, User: cfg.IAMUser, Region: region, Serverless: cfg.IAMServerless,
	}
	opts.CredentialsProviderContext = func(ctx context.Context) (string, string, error) {
		token, err := gen.Token(ctx)
		return cfg.IAMUser, token, err
	}
	return opts, nil
}

func redisTLS(cfg config.Redis) (*tls.Config, error) {
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: cfg.TLSServerName}
	if tlsCfg.ServerName == "" {
		tlsCfg.ServerName = strings.TrimSpace(cfg.Host)
	}
	if cfg.TLSCAFile != "" {
		pem, err := os.ReadFile(cfg.TLSCAFile)
		if err != nil {
			return nil, fmt.Errorf("read redis tls ca file: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("redis tls ca file %s has no certificates", cfg.TLSCAFile)
		}
		tlsCfg.RootCAs = pool
	}
	return tlsCfg, nil
}
