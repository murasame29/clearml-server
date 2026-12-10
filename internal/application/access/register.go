package access

import (
	"context"

	"github.com/clearml/clearml-server/internal/model"
	"github.com/clearml/clearml-server/internal/model/apierr"
)

var (
	// writerRoles may call the management endpoints; the handlers then check Manage on the project.
	writerRoles = []string{roleSystem, roleRoot, roleAdmin, "superuser", "user"}
	version     = model.Version{Major: 2, Minor: 1}
)

type handlerFunc func(ctx context.Context, id *model.Identity, data map[string]any) (map[string]any, error)

func wrap(fn handlerFunc) model.Handler {
	return func(ctx context.Context, req *model.Request) *model.Response {
		if req.Identity == nil {
			return apierr.Respond(apierr.InvalidCredentials.New(""))
		}
		data := req.Data
		if data == nil {
			data = map[string]any{}
		}
		out, err := fn(ctx, req.Identity, data)
		if err != nil {
			return apierr.Respond(err)
		}
		return model.OK(out)
	}
}

// Register registers access_rules.* and user_groups.*. Call it only when RBAC is enabled.
func (s *Service) Register(registry model.Registry) error {
	endpoints := []struct {
		name  string
		roles []string
		fn    handlerFunc
	}{
		{"access_rules.create", writerRoles, s.Create},
		{"access_rules.get_all", writerRoles, s.GetAll},
		{"access_rules.update", writerRoles, s.Update},
		{"access_rules.delete", writerRoles, s.Delete},
		{"access_rules.get_my_access", nil, s.GetMyAccess},
		{"user_groups.get_all", writerRoles, s.GetAllGroups},
	}
	for _, e := range endpoints {
		if err := registry.Register(model.Endpoint{
			Name: e.name, MinVersion: version, Authorize: true, AllowedRoles: e.roles, Handler: wrap(e.fn),
		}); err != nil {
			return err
		}
	}
	return nil
}
