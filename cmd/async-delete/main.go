// Command async-delete removes files scheduled in url_to_delete (port of apiserver/jobs/async_urls_delete.py).
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/clearml/clearml-server/internal/application/asyncjob"
	"github.com/clearml/clearml-server/internal/config"
	"github.com/clearml/clearml-server/internal/infrastructure/database"
	mongoasync "github.com/clearml/clearml-server/internal/infrastructure/mongo/asyncjob"
	platformmongo "github.com/clearml/clearml-server/internal/infrastructure/mongo/platformapi"
	cloudstorage "github.com/clearml/clearml-server/internal/infrastructure/storage/asyncjob"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

const (
	defaultTokenSecret = "Rq8FW84sSqVgq7WvBB_4EzNl9y8z8IGiDXX3C345_a5AZfcwZcwCIA"
	envPrefix          = "CLEARML__services__async_urls_delete__"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("async-delete", flag.ContinueOnError)
	var fileserverHost string
	fs.StringVar(&fileserverHost, "fileserver-host", "", "Fileserver host address")
	fs.StringVar(&fileserverHost, "fh", "", "Fileserver host address (short)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	backendClient, err := database.ConnectMongo(ctx, cfg.Mongo.BackendURI)
	if err != nil {
		return err
	}
	defer disconnect(backendClient)
	authClient, err := database.ConnectMongo(ctx, cfg.Mongo.AuthURI)
	if err != nil {
		return err
	}
	defer disconnect(authClient)
	backend := backendClient.Database(dbName(cfg.Mongo.BackendURI, "backend"))
	auth := authClient.Database(dbName(cfg.Mongo.AuthURI, "auth"))

	if fileserverHost == "" {
		fileserverHost = envOr("CLEARML__hosts__fileserver", "http://localhost:8081")
	}
	maxRetries := envInt(envPrefix+"max_retries", 3)
	fsConfig := asyncjob.FileserverConfig{
		Host:            fileserverHost,
		URLPrefixes:     envList(envPrefix + "fileserver__url_prefixes"),
		Timeout:         time.Duration(envInt(envPrefix+"fileserver__timeout_sec", 300)) * time.Second,
		TokenExpiration: time.Duration(envInt(envPrefix+"fileserver__token_expiration_sec", 600)) * time.Second,
	}

	repo := mongoasync.NewRepository(backend)
	settingsRepo := platformmongo.NewStorageRepository(backend, time.Now)
	runner := &asyncjob.Runner{
		Repo:         repo,
		Logger:       logger,
		MaxRetries:   maxRetries,
		RetryTimeout: time.Duration(envInt(envPrefix+"retry_timeout_sec", 60)) * time.Second,
		IdleSleep:    10 * time.Second,
		Storages: map[string]func(string) (asyncjob.Storage, error){
			asyncjob.StorageFileserver: func(company string) (asyncjob.Storage, error) {
				tokens := &mongoasync.TokenIssuer{
					Auth: auth, Backend: backend, UserID: "__apiserver__", CompanyID: cfg.APIServer.DefaultCompany,
					Secret:        envOr("CLEARML__secure__auth__token_secret", defaultTokenSecret),
					APIVersion:    cfg.APIServer.MaxVersion,
					ServerVersion: envOr("CLEARML_SERVER_VERSION", "2.4.0"),
					ServerBuild:   os.Getenv("CLEARML_SERVER_BUILD"),
					Env:           os.Getenv("CLEARML_ENV"),
				}
				return asyncjob.NewFileserverStorage(fsConfig, tokens), nil
			},
			asyncjob.StorageS3: func(company string) (asyncjob.Storage, error) {
				settings, err := cloudstorage.LoadCompanySettings(ctx, settingsRepo, company)
				if err != nil {
					return nil, err
				}
				return cloudstorage.NewS3Storage(settings.AWS), nil
			},
			asyncjob.StorageAzure: func(company string) (asyncjob.Storage, error) {
				settings, err := cloudstorage.LoadCompanySettings(ctx, settingsRepo, company)
				if err != nil {
					return nil, err
				}
				return cloudstorage.NewAzureStorage(settings.Azure), nil
			},
			asyncjob.StorageGS: func(company string) (asyncjob.Storage, error) {
				settings, err := cloudstorage.LoadCompanySettings(ctx, settingsRepo, company)
				if err != nil {
					return nil, err
				}
				return cloudstorage.NewGoogleStorage(settings.Google), nil
			},
		},
	}
	logger.Info("async delete started", "fileserver", fileserverHost)
	err = runner.Run(ctx)
	logger.Info("async delete stopped")
	return err
}

func disconnect(c *mongo.Client) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = c.Disconnect(ctx)
}

func dbName(uri, fallback string) string {
	if u, err := url.Parse(uri); err == nil {
		if name := strings.Trim(u.Path, "/"); name != "" {
			return name
		}
	}
	return fallback
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if n, err := strconv.Atoi(os.Getenv(key)); err == nil {
		return n
	}
	return fallback
}

// envList parses "[a, b]" style values used for list settings in environment overrides.
func envList(key string) []string {
	raw := strings.TrimSpace(os.Getenv(key))
	raw = strings.TrimSuffix(strings.TrimPrefix(raw, "["), "]")
	var res []string
	for p := range strings.SplitSeq(raw, ",") {
		if p = strings.Trim(strings.TrimSpace(p), `"'`); p != "" {
			res = append(res, p)
		}
	}
	return res
}
