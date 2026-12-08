package tasklifecycle

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/clearml/clearml-server/internal/infrastructure/clock"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

var defaultFileserverPrefixes = []string{"https://", "http://"}

type storageRule struct {
	prefix  string
	storage string
}

// URLScheduler stores file URLs in url_to_delete for the async deletion job.
type URLScheduler struct {
	coll  *mongo.Collection
	rules []storageRule
	now   clock.NowFunc
}

// NewURLScheduler creates a scheduler; nil fileserverPrefixes selects the defaults.
func NewURLScheduler(coll *mongo.Collection, fileserverPrefixes []string, now clock.NowFunc) *URLScheduler {
	if fileserverPrefixes == nil {
		fileserverPrefixes = defaultFileserverPrefixes
	}
	rules := []storageRule{{"s3://", "s3"}, {"azure://", "azure"}, {"gs://", "gs"}}
	for _, p := range fileserverPrefixes {
		rules = append(rules, storageRule{p, "fileserver"})
	}
	return &URLScheduler{coll: coll, rules: rules, now: now}
}

func (s *URLScheduler) storageType(u string) string {
	for _, r := range s.rules {
		if strings.HasPrefix(u, r.prefix) {
			return r.storage
		}
	}
	return ""
}

// folderOf returns the URL without its last path segment, query and fragment.
func folderOf(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(segments) <= 1 {
		return ""
	}
	parsed.Path = "/" + strings.Join(segments[:len(segments)-1], "/")
	parsed.RawPath = ""
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return strings.TrimRight(parsed.String(), "/")
}

// Schedule mirrors task_cleanup.schedule_for_delete and returns the urls it took over.
func (s *URLScheduler) Schedule(ctx context.Context, company, user, taskID string, urls []string, canDeleteFolders bool) ([]string, error) {
	sorted := append([]string(nil), urls...)
	sort.Strings(sorted)
	scheduled := map[string]map[string]bool{}
	processed := make([]string, 0, len(sorted))
	for _, u := range sorted {
		storage := s.storageType(u)
		if storage == "" {
			continue
		}
		if scheduled[storage] == nil {
			scheduled[storage] = map[string]bool{}
		}
		target, fileType := u, "file"
		if storage == "fileserver" && canDeleteFolders {
			if folder := folderOf(u); folder != "" {
				target, fileType = folder, "folder"
			}
		}
		if !scheduled[storage][target] {
			if err := s.store(ctx, company, user, taskID, target, storage, fileType); err != nil {
				return nil, err
			}
			scheduled[storage][target] = true
		}
		processed = append(processed, u)
	}
	return processed, nil
}

func (s *URLScheduler) store(ctx context.Context, company, user, taskID, target, storage, fileType string) error {
	id, err := NewID()
	if err != nil {
		return err
	}
	now := s.now.Now()
	_, err = s.coll.InsertOne(ctx, bson.M{
		"_id": id, "company": company, "user": user, "url": target, "task": taskID,
		"created": now, "storage_type": storage, "type": fileType, "retry_count": 0, "status": "created",
	})
	if err == nil {
		return nil
	}
	if !mongo.IsDuplicateKeyError(err) {
		return fmt.Errorf("store: insert one: %w", err)
	}
	_, err = s.coll.UpdateOne(ctx, bson.M{"company": company, "url": target}, bson.M{
		"$set": bson.M{
			"user": user, "task": taskID, "created": now, "retry_count": 0, "status": "created",
		},
		"$unset": bson.M{"last_failure_time": 1, "last_failure_reason": 1},
	})
	if err != nil {
		return fmt.Errorf("store: update one: %w", err)
	}
	return nil
}

// NewID returns a UUID4 hex string without dashes, like database.utils.id.
func NewID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("new id: read: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return hex.EncodeToString(b[:]), nil
}
