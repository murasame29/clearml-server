package organization

import (
	"context"

	"github.com/clearml/clearml-server/internal/model"
)

// Denied lists the projects a caller cannot read. The zero value means no restriction.
type Denied struct {
	// Projects filters the project field of tasks and models.
	Projects []string
	// Listable filters the _id of projects (restricted ancestors of readable projects stay visible).
	Listable []string
}

// denied resolves the caller's restrictions; a nil or disabled policy yields the zero value.
func (s *Service) denied(ctx context.Context, req *model.Request) (Denied, error) {
	if s.Access == nil || !s.Access.Enabled() || req.Identity == nil {
		return Denied{}, nil
	}
	var d Denied
	var err error
	if d.Projects, err = s.Access.DeniedProjects(ctx, req.Identity); err != nil {
		return Denied{}, err
	}
	if d.Listable, err = s.Access.ListableDenied(ctx, req.Identity); err != nil {
		return Denied{}, err
	}
	return d, nil
}
