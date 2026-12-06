package asyncjob

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	app "github.com/clearml/clearml-server/internal/application/asyncjob"
	"github.com/clearml/clearml-server/internal/application/platformapi/port"
)

type s3Resolved struct {
	base      string
	bucket    string
	key       string
	region    string
	accessKey string
	secret    string
	token     string
	endpoint  string
	pathStyle bool
	verify    bool
	useChain  bool
}

// S3Storage deletes objects from AWS S3 or S3-compatible endpoints.
type S3Storage struct {
	settings *port.AWSSettings
}

func NewS3Storage(settings *port.AWSSettings) *S3Storage {
	if settings == nil {
		settings = &port.AWSSettings{}
	}
	return &S3Storage{settings: settings}
}

func (s *S3Storage) Name() string { return "AWS" }

func (s *S3Storage) GroupURLs(urls []app.URL) []app.Group {
	groups := map[string][]app.URL{}
	for _, item := range urls {
		resolved, ok := s.resolve(item.URL)
		if !ok {
			groups[""] = append(groups[""], item)
			continue
		}
		groups[resolved.base] = append(groups[resolved.base], item)
	}
	return orderedGroups(groups)
}

func (s *S3Storage) NewClient(ctx context.Context, base string, urls []app.URL) (app.Client, error) {
	if base == "" {
		return nil, fmt.Errorf("S3 bucket is not configured")
	}
	var resolved s3Resolved
	var ok bool
	if len(urls) > 0 {
		resolved, ok = s.resolve(urls[0].URL)
	}
	if !ok {
		resolved, ok = s.resolve(base + "/placeholder")
	}
	if !ok {
		return nil, fmt.Errorf("invalid S3 configuration for %s", base)
	}
	options := []func(*awsconfig.LoadOptions) error{}
	if resolved.region != "" {
		options = append(options, awsconfig.WithRegion(resolved.region))
	}
	if !resolved.useChain {
		if resolved.accessKey == "" || resolved.secret == "" {
			return nil, fmt.Errorf("missing key or secret for AWS S3 host: %s, bucket: %s", resolved.endpoint, resolved.bucket)
		}
		options = append(options, awsconfig.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(resolved.accessKey, resolved.secret, resolved.token),
		))
	}
	if !resolved.verify {
		options = append(options, awsconfig.WithHTTPClient(&http.Client{
			Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}, //nolint:gosec // ClearML verify=false setting
		}))
	}
	cfg, err := awsconfig.LoadDefaultConfig(ctx, options...)
	if err != nil {
		return nil, fmt.Errorf("new client: load default config: %w", err)
	}
	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		if resolved.endpoint != "" {
			o.BaseEndpoint = aws.String(resolved.endpoint)
			o.UsePathStyle = resolved.pathStyle
		}
	})
	return &s3Client{client: client, bucket: resolved.bucket, stripBucket: resolved.endpoint != ""}, nil
}

func (s *S3Storage) resolve(raw string) (s3Resolved, bool) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "s3" {
		return s3Resolved{}, false
	}
	bucket := parsed.Host
	key := strings.TrimPrefix(parsed.Path, "/")
	if bucket == "" {
		return s3Resolved{}, false
	}

	resolved := s3Resolved{
		base:   "s3://" + bucket,
		bucket: bucket,
		key:    key,
		region: s.settings.Region,
		verify: true,
	}
	for _, candidate := range s.settings.Buckets {
		host := strings.TrimPrefix(strings.TrimPrefix(candidate.Host, "https://"), "http://")
		bucketMatch := candidate.Bucket != "" && candidate.Bucket == bucket
		hostMatch := host != "" && strings.EqualFold(host, parsed.Host)
		if !bucketMatch && !hostMatch {
			continue
		}
		resolved.bucket = candidate.Bucket
		if resolved.bucket == "" {
			resolved.bucket = bucket
		}
		resolved.accessKey = candidate.Key
		resolved.secret = candidate.Secret
		resolved.token = candidate.Token
		if candidate.Region != "" {
			resolved.region = candidate.Region
		}
		if candidate.Verify != nil {
			resolved.verify = *candidate.Verify
		}
		if candidate.UseCredentialsChain != nil {
			resolved.useChain = *candidate.UseCredentialsChain
		}
		if host != "" {
			scheme := "https"
			if candidate.Secure != nil && !*candidate.Secure {
				scheme = "http"
			}
			resolved.endpoint = scheme + "://" + host
			resolved.base = resolved.endpoint + "/" + resolved.bucket
			resolved.pathStyle = true
		} else {
			resolved.base = "s3://" + resolved.bucket
		}
		break
	}
	if resolved.accessKey == "" {
		resolved.accessKey = s.settings.Key
	}
	if resolved.secret == "" {
		resolved.secret = s.settings.Secret
	}
	if resolved.token == "" {
		resolved.token = s.settings.Token
	}
	if resolved.region == "" {
		resolved.region = s.settings.Region
	}
	if s.settings.UseCredentialsChain != nil && *s.settings.UseCredentialsChain {
		resolved.useChain = true
	}
	return resolved, true
}

type s3Client struct {
	client      *s3.Client
	bucket      string
	stripBucket bool
}

func (c *s3Client) ChunkSize() int { return 1000 }

func (c *s3Client) Path(u app.URL) (string, error) {
	parsed, err := url.Parse(u.URL)
	if err != nil {
		return "", fmt.Errorf("path: parse: %w", err)
	}
	path := strings.TrimPrefix(parsed.Path, "/")
	if c.stripBucket {
		path = strings.TrimPrefix(path, c.bucket+"/")
	}
	if path == "" {
		return "", fmt.Errorf("empty S3 key")
	}
	return path, nil
}

func (c *s3Client) DeleteMany(ctx context.Context, paths []string) ([]string, map[string][]string, error) {
	objects := make([]s3types.ObjectIdentifier, 0, len(paths))
	for _, path := range paths {
		objects = append(objects, s3types.ObjectIdentifier{Key: aws.String(path)})
	}
	out, err := c.client.DeleteObjects(ctx, &s3.DeleteObjectsInput{
		Bucket: aws.String(c.bucket),
		Delete: &s3types.Delete{Objects: objects},
	})
	if err != nil {
		return nil, nil, fmt.Errorf("delete many: delete objects: %w", err)
	}
	deleted := make([]string, 0, len(out.Deleted))
	for _, item := range out.Deleted {
		deleted = append(deleted, aws.ToString(item.Key))
	}
	failed := map[string][]string{}
	for _, item := range out.Errors {
		reason := aws.ToString(item.Message)
		failed[reason] = append(failed[reason], aws.ToString(item.Key))
	}
	return deleted, failed, nil
}

func orderedGroups(groups map[string][]app.URL) []app.Group {
	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]app.Group, 0, len(keys))
	for _, key := range keys {
		result = append(result, app.Group{Base: key, URLs: groups[key]})
	}
	return result
}
