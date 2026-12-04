// Package storage implements the storage.get_settings, set_settings and reset_settings endpoints.
package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/clearml/clearml-server/internal/application/platformapi/apierr"
	"github.com/clearml/clearml-server/internal/application/platformapi/httpx"
	"github.com/clearml/clearml-server/internal/application/platformapi/port"
	"github.com/clearml/clearml-server/internal/application/platformapi/settings"
	mongostore "github.com/clearml/clearml-server/internal/infrastructure/mongo/platformapi"
	"github.com/clearml/clearml-server/internal/model"
)

func NewRegistration() model.Registration { return model.Registration{Register: Register} }

// Service holds the storage settings use cases.
type Service struct {
	Settings settings.Settings
	Repo     port.StorageRepository
	Getenv   func(string) string
}

func Register(registry model.Registry, deps model.Dependencies) error {
	svc := &Service{Settings: settings.Load(deps.Config, nil), Getenv: os.Getenv}
	if deps.Mongo != nil {
		db := deps.Mongo.Database(mongostore.DatabaseName(deps.Config.Mongo.BackendURI, "backend"))
		svc.Repo = mongostore.NewStorageRepository(db, deps.Now)
	}
	return svc.Register(registry)
}

// Register adds the storage endpoints to the registry.
func (s *Service) Register(registry model.Registry) error {
	for name, handler := range map[string]httpx.Func{
		"storage.get_settings":   s.getSettings,
		"storage.set_settings":   s.setSettings,
		"storage.reset_settings": s.resetSettings,
	} {
		err := registry.Register(model.Endpoint{
			Name: name, MinVersion: model.Version{Major: 1}, Authorize: true, Internal: true,
			Handler: httpx.Handle(handler),
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) repo() (port.StorageRepository, error) {
	if s.Repo == nil {
		return nil, apierr.Internal("storage repository is not configured")
	}
	return s.Repo, nil
}

func (s *Service) getSettings(ctx context.Context, req *model.Request) (any, error) {
	identity, err := httpx.RequireIdentity(req)
	if err != nil {
		return nil, err
	}
	repo, err := s.repo()
	if err != nil {
		return nil, err
	}
	db, err := repo.Get(ctx, identity.CompanyID)
	if err != nil {
		return nil, apierr.DataError(err.Error())
	}
	var lastUpdate any
	if db != nil && db.LastUpdate != nil {
		lastUpdate = port.NewTime(*db.LastUpdate)
	}
	return map[string]any{"settings": map[string]any{
		"aws":         s.awsView(db),
		"google":      s.googleView(db),
		"azure":       s.azureView(db),
		"last_update": lastUpdate,
	}}, nil
}

func nullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func boolOr(value *bool, def bool) bool {
	if value == nil {
		return def
	}
	return *value
}

func stripURL(value string) string {
	return strings.TrimRight(strings.Trim(value, "\"'"), "/")
}

func (s *Service) awsView(db *port.StorageSettings) map[string]any {
	if db == nil || db.AWS == nil {
		d := s.Settings.Storage
		return map[string]any{
			"key": d.AWSKey, "secret": d.AWSSecret, "token": d.AWSToken, "region": d.AWSRegion,
			"use_credentials_chain": d.AWSUseCredentialsChain, "buckets": []any{},
		}
	}
	aws := db.AWS
	buckets := []any{}
	for _, b := range aws.Buckets {
		chain := boolOr(b.UseCredentialsChain, false)
		if !((b.Key != "" && b.Secret != "") || chain) {
			continue
		}
		var verify any
		if b.Verify != nil {
			verify = *b.Verify
		}
		buckets = append(buckets, map[string]any{
			"bucket": stripURL(b.Bucket), "subdir": stripURL(b.Subdir), "host": b.Host, "key": b.Key,
			"secret": b.Secret, "token": b.Token, "multipart": boolOr(b.Multipart, true), "acl": b.ACL,
			"secure": boolOr(b.Secure, true), "region": b.Region, "verify": verify,
			"use_credentials_chain": chain, "extra_args": nil, "profile": "",
		})
	}
	var chain any
	if aws.UseCredentialsChain != nil {
		chain = *aws.UseCredentialsChain
	}
	return map[string]any{
		"key": nullable(aws.Key), "secret": nullable(aws.Secret), "token": nullable(aws.Token),
		"region": nullable(aws.Region), "use_credentials_chain": chain, "buckets": buckets,
	}
}

func (s *Service) googleView(db *port.StorageSettings) map[string]any {
	if db == nil || db.Google == nil {
		d := s.Settings.Storage
		return map[string]any{
			"project": nullable(d.GoogleProject), "credentials_json": nullable(assureJSONString(d.GoogleCredentials)),
			"buckets": []any{},
		}
	}
	google := db.Google
	buckets := []any{}
	for _, b := range google.Buckets {
		buckets = append(buckets, map[string]any{
			"bucket": b.Bucket, "subdir": stripURL(b.Subdir), "project": nullable(b.Project),
			"credentials_json": nullable(b.CredentialsJSON), "pool_connections": nil, "pool_maxsize": nil,
		})
	}
	return map[string]any{
		"project": nullable(google.Project), "credentials_json": nullable(google.CredentialsJSON), "buckets": buckets,
	}
}

func (s *Service) azureView(db *port.StorageSettings) map[string]any {
	containers := []any{}
	if db == nil || db.Azure == nil {
		getenv := s.getenv()
		account, key := getenv("AZURE_STORAGE_ACCOUNT"), getenv("AZURE_STORAGE_KEY")
		useDefault := truthy(getenv("CLEARML_AZURE_STORAGE_USE_DEFAULT_CREDENTIAL"))
		if account != "" && (key != "" || useDefault) {
			containers = append(containers, map[string]any{
				"account_name": account, "account_key": nullable(key), "container_name": nil,
				"use_default_credential": useDefault,
			})
		}
		return map[string]any{"containers": containers}
	}
	for _, c := range db.Azure.Containers {
		containers = append(containers, map[string]any{
			"account_name": c.AccountName, "account_key": nullable(c.AccountKey),
			"container_name": nullable(c.ContainerName), "use_default_credential": false,
		})
	}
	return map[string]any{"containers": containers}
}

func (s *Service) getenv() func(string) string {
	if s.Getenv != nil {
		return s.Getenv
	}
	return os.Getenv
}

func truthy(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "y", "yes", "t", "true", "on", "1":
		return true
	}
	return false
}

// assureJSONString returns the JSON content of a credentials value that is either JSON or a file path.
func assureJSONString(value string) string {
	if value == "" {
		return ""
	}
	if json.Valid([]byte(value)) {
		return value
	}
	content, err := os.ReadFile(value)
	if err != nil {
		return ""
	}
	return string(content)
}

type setRequest struct {
	AWS    *port.AWSSettings    `json:"aws"`
	Google *port.GoogleSettings `json:"google"`
	Azure  *port.AzureSettings  `json:"azure"`
}

func (s *Service) setSettings(ctx context.Context, req *model.Request) (any, error) {
	identity, err := httpx.RequireIdentity(req)
	if err != nil {
		return nil, err
	}
	var request setRequest
	if err := httpx.Decode(req, &request); err != nil {
		return nil, err
	}
	if request.AWS == nil && request.Google == nil && request.Azure == nil {
		return nil, apierr.Validation("No settings were provided")
	}
	if request.AWS != nil {
		applyAWSDefaults(request.AWS)
	}
	if request.Google != nil && request.Google.CredentialsJSON != "" {
		var probe any
		if err := json.Unmarshal([]byte(request.Google.CredentialsJSON), &probe); err != nil {
			return nil, apierr.Validation(fmt.Sprintf("Invalid json credentials: %v", err))
		}
	}
	repo, err := s.repo()
	if err != nil {
		return nil, err
	}
	updated, err := repo.Set(ctx, identity.CompanyID, port.StorageUpdate{AWS: request.AWS, Google: request.Google, Azure: request.Azure})
	if err != nil {
		return nil, apierr.DataError(err.Error())
	}
	return map[string]any{"updated": updated}, nil
}

func applyAWSDefaults(aws *port.AWSSettings) {
	if aws.UseCredentialsChain == nil {
		aws.UseCredentialsChain = ptr(false)
	}
	for i := range aws.Buckets {
		b := &aws.Buckets[i]
		if b.Multipart == nil {
			b.Multipart = ptr(true)
		}
		if b.Secure == nil {
			b.Secure = ptr(true)
		}
		if b.Verify == nil {
			b.Verify = ptr(true)
		}
		if b.UseCredentialsChain == nil {
			b.UseCredentialsChain = ptr(false)
		}
	}
}

func ptr[T any](v T) *T { return &v }

func (s *Service) resetSettings(ctx context.Context, req *model.Request) (any, error) {
	identity, err := httpx.RequireIdentity(req)
	if err != nil {
		return nil, err
	}
	var request struct {
		Keys []string `json:"keys"`
	}
	if err := httpx.Decode(req, &request); err != nil {
		return nil, err
	}
	for _, key := range request.Keys {
		switch key {
		case "aws", "google", "azure":
		default:
			return nil, apierr.Validation(fmt.Sprintf("value '%s' is wrong, expected to be one of: aws, google, azure", key))
		}
	}
	repo, err := s.repo()
	if err != nil {
		return nil, err
	}
	updated, err := repo.Reset(ctx, identity.CompanyID, request.Keys)
	if err != nil {
		return nil, apierr.DataError(err.Error())
	}
	return map[string]any{"updated": updated}, nil
}
