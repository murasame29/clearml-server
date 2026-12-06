// Package asyncjob implements cloud storage deletion for the async URL job.
package asyncjob

import (
	"context"
	"fmt"
	"os"

	"github.com/clearml/clearml-server/internal/application/platformapi/port"
)

// CompanySettings is the storage configuration available to one company.
type CompanySettings struct {
	AWS    *port.AWSSettings
	Google *port.GoogleSettings
	Azure  *port.AzureSettings
}

// LoadCompanySettings reads storage settings from Mongo and falls back to environment credentials.
func LoadCompanySettings(ctx context.Context, repo port.StorageRepository, company string) (CompanySettings, error) {
	var stored *port.StorageSettings
	if repo != nil {
		var err error
		stored, err = repo.Get(ctx, company)
		if err != nil {
			return CompanySettings{}, fmt.Errorf("load storage settings for company %s: %w", company, err)
		}
	}
	settings := CompanySettings{
		AWS:    envAWS(),
		Google: envGoogle(),
		Azure:  envAzure(),
	}
	if stored == nil {
		return settings, nil
	}
	if stored.AWS != nil {
		settings.AWS = mergeAWS(settings.AWS, stored.AWS)
	}
	if stored.Google != nil {
		settings.Google = stored.Google
	}
	if stored.Azure != nil {
		settings.Azure = stored.Azure
	}
	return settings, nil
}

func envAWS() *port.AWSSettings {
	return &port.AWSSettings{
		Key:    os.Getenv("AWS_ACCESS_KEY_ID"),
		Secret: os.Getenv("AWS_SECRET_ACCESS_KEY"),
		Token:  os.Getenv("AWS_SESSION_TOKEN"),
		Region: first(os.Getenv("AWS_DEFAULT_REGION"), os.Getenv("AWS_REGION")),
	}
}

func envGoogle() *port.GoogleSettings {
	return &port.GoogleSettings{
		Project:         first(os.Getenv("GOOGLE_CLOUD_PROJECT"), os.Getenv("GCLOUD_PROJECT")),
		CredentialsJSON: os.Getenv("GOOGLE_APPLICATION_CREDENTIALS"),
	}
}

func envAzure() *port.AzureSettings {
	account := os.Getenv("AZURE_STORAGE_ACCOUNT")
	key := os.Getenv("AZURE_STORAGE_KEY")
	if account == "" {
		return &port.AzureSettings{}
	}
	return &port.AzureSettings{Containers: []port.AzureContainer{{
		AccountName: account,
		AccountKey:  key,
	}}}
}

func mergeAWS(base, override *port.AWSSettings) *port.AWSSettings {
	if base == nil {
		base = &port.AWSSettings{}
	}
	out := *base
	if override.Key != "" {
		out.Key = override.Key
	}
	if override.Secret != "" {
		out.Secret = override.Secret
	}
	if override.Token != "" {
		out.Token = override.Token
	}
	if override.Region != "" {
		out.Region = override.Region
	}
	if override.UseCredentialsChain != nil {
		out.UseCredentialsChain = override.UseCredentialsChain
	}
	if len(override.Buckets) > 0 {
		out.Buckets = override.Buckets
	}
	return &out
}

func first(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
