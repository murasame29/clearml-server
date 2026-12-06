package modelfamily

import (
	"context"
	"strings"
)

// InvalidateTags drops the cached tags of the company projects (and of the whole company) for the given fields.
func (s *Store) InvalidateTags(ctx context.Context, company string, projects []string, fields []string) error {
	if s.redis == nil {
		return nil
	}
	scopes := []string{""}
	for _, p := range projects {
		scopes = append(scopes, p)
	}
	for _, field := range fields {
		for _, project := range scopes {
			parts := []string{field, company}
			if project != "" {
				parts = append(parts, project)
			}
			parts = append(parts, "Model")
			pattern := strings.Join(parts, "_") + "*"
			iter := s.redis.Scan(ctx, 0, pattern, 100).Iterator()
			for iter.Next(ctx) {
				if err := s.redis.Del(ctx, iter.Val()).Err(); err != nil {
					return translateMongoErr(err)
				}
			}
			if err := iter.Err(); err != nil {
				return translateMongoErr(err)
			}
		}
	}
	return nil
}
