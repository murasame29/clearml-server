package project

import (
	"context"

	"github.com/clearml/clearml-server/internal/application/access"
	"github.com/clearml/clearml-server/internal/application/project/domain"
	"github.com/clearml/clearml-server/internal/model"
)

// WithAccess sets the RBAC policy; nil or a disabled policy leaves every query unchanged.
func WithAccess(p access.Policy) Option { return func(s *Service) { s.access = p } }

// visibility holds what the caller cannot see, see docs/auth/rbac.md section 3.3.
type visibility struct {
	// entities are the projects whose tasks and models are hidden.
	entities []string
	// projects are the projects hidden from lists; visible ancestors stay listed.
	projects []string
}

func (s *Service) visibility(ctx context.Context, id *model.Identity) (visibility, error) {
	if s.access == nil || !s.access.Enabled() {
		return visibility{}, nil
	}
	entities, err := s.access.DeniedProjects(ctx, id)
	if err != nil {
		return visibility{}, err
	}
	projects, err := s.access.ListableDenied(ctx, id)
	if err != nil {
		return visibility{}, err
	}
	return visibility{entities: entities, projects: projects}, nil
}

// ninCondOf excludes the values of a field; it is nil when there is nothing to exclude.
func ninCondOf(field string, values []string) domain.Cond {
	if len(values) == 0 {
		return nil
	}
	return domain.Field{Name: field, Op: domain.OpNin, Value: toAny(values)}
}

// entityCond excludes tasks and models of hidden projects.
func (v visibility) entityCond() domain.Cond { return ninCondOf("project", v.entities) }

// projectCond excludes projects hidden from lists.
func (v visibility) projectCond() domain.Cond { return ninCondOf("id", v.projects) }
