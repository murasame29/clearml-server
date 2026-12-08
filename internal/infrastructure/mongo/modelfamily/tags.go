package modelfamily

import (
	"context"
	"strings"
)

// InvalidateTags drops the cached tags of the company projects (and of the whole company) for the given fields.
func (s *Store) InvalidateTags(ctx context.Context, company string, projects []string, fields []string) error {
	if s.tags == nil {
		return nil
	}
	scopes := []string{""}
	scopes = append(scopes, projects...)
	for _, field := range fields {
		for _, project := range scopes {
			parts := []string{field, company}
			if project != "" {
				parts = append(parts, project)
			}
			parts = append(parts, "Model")
			if err := s.tags.DeleteByPattern(ctx, strings.Join(parts, "_")+"*"); err != nil {
				return translateMongoErr(err)
			}
		}
	}
	return nil
}
