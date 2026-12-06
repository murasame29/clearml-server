package taskedit

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/clearml/clearml-server/internal/application/taskedit/domain"
	"github.com/clearml/clearml-server/internal/infrastructure/clock"
	"github.com/redis/go-redis/v9"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type queues struct {
	coll *mongo.Collection
	now  clock.NowFunc
}

func (r *queues) RemoveTask(ctx context.Context, company, queueID, taskID string) (int, error) {
	var queue struct {
		Entries []bson.M `bson:"entries"`
	}
	err := r.coll.FindOne(ctx, bson.M{"_id": queueID, "company": company, "entries.task": taskID}).Decode(&queue)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return 0, domain.InvalidQueueOrTaskNotQueued("",
			domain.A("task", taskID), domain.A("id", queueID), domain.A("company", company))
	}
	if err != nil {
		return 0, fmt.Errorf("remove task: decode: %w", err)
	}
	removed := 0
	for _, e := range queue.Entries {
		if t, _ := e["task"].(string); t == taskID {
			removed++
		}
	}
	res, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": queueID, "company": company, "entries.task": taskID},
		bson.M{"$pull": bson.M{"entries": bson.M{"task": taskID}}, "$set": bson.M{"last_update": r.now.Now()}})
	if err != nil {
		return 0, fmt.Errorf("remove task: update one: %w", err)
	}
	if res.MatchedCount == 0 {
		return 0, nil
	}
	return removed, nil
}

func (r *queues) RemoveTaskFromAll(ctx context.Context, company, taskID, exclude string) (int64, error) {
	filter := bson.M{"company": company, "entries.task": taskID}
	if exclude != "" {
		filter["_id"] = bson.M{"$ne": exclude}
	}
	res, err := r.coll.UpdateMany(ctx, filter,
		bson.M{"$pull": bson.M{"entries": bson.M{"task": taskID}}, "$set": bson.M{"last_update": r.now.Now()}})
	if err != nil {
		return 0, fmt.Errorf("remove task from all: update many: %w", err)
	}
	return res.MatchedCount, nil
}

type noopTags struct{}

func (noopTags) UpdateTags(context.Context, string, []string, bool, bool) error { return nil }
func (noopTags) ResetTags(context.Context, string, []string) error              { return nil }

// tagsCache invalidates the Redis keys of the legacy tags cache.
type tagsCache struct{ redis *redis.Client }

func (c *tagsCache) UpdateTags(ctx context.Context, company string, projects []string, tags, systemTags bool) error {
	var fields []string
	if tags {
		fields = append(fields, "tags")
	}
	if systemTags {
		fields = append(fields, "system_tags")
	}
	return c.deleteKeys(ctx, company, projects, fields)
}

func (c *tagsCache) ResetTags(ctx context.Context, company string, projects []string) error {
	return c.deleteKeys(ctx, company, projects, []string{"tags", "system_tags"})
}

func (c *tagsCache) deleteKeys(ctx context.Context, company string, projects []string, fields []string) error {
	seen := map[string]bool{}
	scopes := append([]string{""}, projects...)
	for _, field := range fields {
		for _, project := range scopes {
			parts := []string{field, company}
			if project != "" {
				parts = append(parts, project)
			}
			parts = append(parts, "Task")
			pattern := joinKey(parts) + "*"
			if seen[pattern] {
				continue
			}
			seen[pattern] = true
			keys, err := c.redis.Keys(ctx, escapeGlob(pattern)).Result()
			if err != nil {
				return fmt.Errorf("delete keys: result: %w", err)
			}
			if len(keys) > 0 {
				if err := c.redis.Del(ctx, keys...).Err(); err != nil {
					return fmt.Errorf("delete keys: err: %w", err)
				}
			}
		}
	}
	return nil
}

func joinKey(parts []string) string {
	var out strings.Builder
	for i, p := range parts {
		if i > 0 {
			out.WriteString("_")
		}
		out.WriteString(p)
	}
	return out.String()
}

// escapeGlob keeps the trailing wildcard and escapes glob characters in the key part.
func escapeGlob(pattern string) string {
	body := pattern[:len(pattern)-1]
	out := make([]byte, 0, len(pattern)+4)
	for i := 0; i < len(body); i++ {
		switch body[i] {
		case '*', '?', '[', ']', '\\':
			out = append(out, '\\')
		}
		out = append(out, body[i])
	}
	return string(out) + "*"
}
