package taskedit

import (
	"context"
	"fmt"
	"strings"

	"github.com/redis/go-redis/v9"
)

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
