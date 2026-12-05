package port

import (
	"context"
	"time"
)

// StorageSettings is the company storage settings document (collection storage_settings).
type StorageSettings struct {
	ID         string
	Company    string
	LastUpdate *time.Time
	AWS        *AWSSettings
	Google     *GoogleSettings
	Azure      *AzureSettings
}

type AWSBucket struct {
	Bucket              string `json:"bucket,omitempty" bson:"bucket,omitempty"`
	Subdir              string `json:"subdir,omitempty" bson:"subdir,omitempty"`
	Host                string `json:"host,omitempty" bson:"host,omitempty"`
	Key                 string `json:"key,omitempty" bson:"key,omitempty"`
	Secret              string `json:"secret,omitempty" bson:"secret,omitempty"`
	Token               string `json:"token,omitempty" bson:"token,omitempty"`
	Multipart           *bool  `json:"multipart,omitempty" bson:"multipart,omitempty"`
	ACL                 string `json:"acl,omitempty" bson:"acl,omitempty"`
	Secure              *bool  `json:"secure,omitempty" bson:"secure,omitempty"`
	Region              string `json:"region,omitempty" bson:"region,omitempty"`
	Verify              *bool  `json:"verify,omitempty" bson:"verify,omitempty"`
	UseCredentialsChain *bool  `json:"use_credentials_chain,omitempty" bson:"use_credentials_chain,omitempty"`
}

type AWSSettings struct {
	Key                 string      `json:"key,omitempty" bson:"key,omitempty"`
	Secret              string      `json:"secret,omitempty" bson:"secret,omitempty"`
	Region              string      `json:"region,omitempty" bson:"region,omitempty"`
	Token               string      `json:"token,omitempty" bson:"token,omitempty"`
	UseCredentialsChain *bool       `json:"use_credentials_chain,omitempty" bson:"use_credentials_chain,omitempty"`
	Buckets             []AWSBucket `json:"buckets,omitempty" bson:"buckets,omitempty"`
}

type GoogleBucket struct {
	Bucket          string `json:"bucket,omitempty" bson:"bucket,omitempty"`
	Subdir          string `json:"subdir,omitempty" bson:"subdir,omitempty"`
	Project         string `json:"project,omitempty" bson:"project,omitempty"`
	CredentialsJSON string `json:"credentials_json,omitempty" bson:"credentials_json,omitempty"`
}

type GoogleSettings struct {
	Project         string         `json:"project,omitempty" bson:"project,omitempty"`
	CredentialsJSON string         `json:"credentials_json,omitempty" bson:"credentials_json,omitempty"`
	Buckets         []GoogleBucket `json:"buckets,omitempty" bson:"buckets,omitempty"`
}

type AzureContainer struct {
	AccountName   string `json:"account_name,omitempty" bson:"account_name,omitempty"`
	AccountKey    string `json:"account_key,omitempty" bson:"account_key,omitempty"`
	ContainerName string `json:"container_name,omitempty" bson:"container_name,omitempty"`
}

type AzureSettings struct {
	Containers []AzureContainer `json:"containers,omitempty" bson:"containers,omitempty"`
}

// StorageRepository reads and updates company storage settings.
type StorageRepository interface {
	Get(ctx context.Context, companyID string) (*StorageSettings, error)
	// Set replaces the given provider sections and returns the matched/modified count.
	Set(ctx context.Context, companyID string, update StorageUpdate) (int, error)
	// Reset unsets the given provider keys (aws, google, azure) and returns the modified count.
	Reset(ctx context.Context, companyID string, keys []string) (int, error)
}

// StorageUpdate carries the provider sections to replace; nil sections are left untouched.
type StorageUpdate struct {
	AWS    *AWSSettings
	Google *GoogleSettings
	Azure  *AzureSettings
}
