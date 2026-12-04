package user

import (
	"context"

	infra "github.com/clearml/clearml-server/internal/infrastructure/auth"
	"github.com/clearml/clearml-server/internal/model"
)

func NewRegistration() model.Registration {
	return model.Registration{Register: Register}
}

func ver(major, minor int) model.Version { return model.Version{Major: major, Minor: minor} }

var systemRoles = []string{infra.RoleSystem, infra.RoleRoot}

// Register adds all users.* endpoints. Database clients are only needed when handlers run.
func Register(registry model.Registry, deps model.Dependencies) error {
	svc, err := newService(deps)
	if err != nil {
		return err
	}
	return registerWith(registry, svc)
}

func registerWith(registry model.Registry, svc *Service) error {
	h := &handlers{svc: svc}
	endpoints := []model.Endpoint{
		{Name: "users.get_by_id", MinVersion: ver(2, 1), Authorize: true, Handler: h.getByID},
		{Name: "users.get_all_ex", MinVersion: ver(2, 1), Authorize: true, Internal: true, Handler: h.getAllEx},
		{Name: "users.get_all_ex", MinVersion: ver(2, 8), Authorize: true, Internal: true, Handler: h.getAllEx28},
		{Name: "users.get_all", MinVersion: ver(2, 1), Authorize: true, Internal: true, Handler: h.getAll},
		{Name: "users.get_current_user", MinVersion: ver(2, 1), Authorize: true, Handler: h.getCurrentUser},
		{Name: "users.get_current_user", MinVersion: ver(2, 20), Authorize: true, Handler: h.getCurrentUser},
		{Name: "users.get_current_user", MinVersion: ver(2, 26), Authorize: true, Handler: h.getCurrentUser},
		{Name: "users.get_current_user", MinVersion: ver(2, 31), Authorize: true, Handler: h.getCurrentUser},
		{Name: "users.create", MinVersion: ver(2, 1), Authorize: true, AllowedRoles: systemRoles, Internal: true, Handler: h.create},
		{Name: "users.delete", MinVersion: ver(2, 1), Authorize: true, AllowedRoles: systemRoles, Internal: true, Handler: h.delete},
		{Name: "users.update", MinVersion: ver(2, 1), Authorize: true, Handler: h.update},
		{Name: "users.get_preferences", MinVersion: ver(2, 1), Authorize: true, Handler: h.getPreferences},
		{Name: "users.set_preferences", MinVersion: ver(2, 1), Authorize: true, Handler: h.setPreferences},
		{Name: "users.set_preferences", MinVersion: ver(2, 33), Authorize: true, Handler: h.setPreferences},
	}
	for _, ep := range endpoints {
		if err := registry.Register(ep); err != nil {
			return err
		}
	}
	return nil
}

type handlers struct{ svc *Service }

func (h *handlers) getByID(ctx context.Context, req *model.Request) *model.Response {
	userID, err := infra.RequiredString(req.Data, "user")
	if err != nil {
		return infra.ErrorResponse(err)
	}
	u, err := h.svc.Get(ctx, req.Identity, userID)
	if err != nil {
		return infra.ErrorResponse(err)
	}
	return model.OK(map[string]any{"user": u})
}

func (h *handlers) list(ctx context.Context, req *model.Request, join bool, extraIDs []string) *model.Response {
	users, err := h.svc.List(ctx, req.Identity.CompanyID, req.Data, join, extraIDs)
	if err != nil {
		return infra.ErrorResponse(err)
	}
	return model.OK(map[string]any{"users": users})
}

func (h *handlers) getAllEx(ctx context.Context, req *model.Request) *model.Response {
	return h.list(ctx, req, true, nil)
}

func (h *handlers) getAllEx28(ctx context.Context, req *model.Request) *model.Response {
	projects, ok, err := infra.StringList(req.Data, "active_in_projects")
	if err != nil {
		return infra.ErrorResponse(err)
	}
	if !ok {
		return h.list(ctx, req, true, nil)
	}
	ids, _, err := infra.StringList(req.Data, "id")
	if err != nil {
		return infra.ErrorResponse(err)
	}
	active, err := h.svc.ActiveUsers(ctx, req.Identity.CompanyID, projects, ids)
	if err != nil {
		return infra.ErrorResponse(err)
	}
	if len(active) == 0 {
		return model.OK(map[string]any{"users": []any{}})
	}
	return h.list(ctx, req, true, active)
}

func (h *handlers) getAll(ctx context.Context, req *model.Request) *model.Response {
	return h.list(ctx, req, false, nil)
}

func (h *handlers) getCurrentUser(ctx context.Context, req *model.Request) *model.Response {
	data, err := h.svc.Current(ctx, req.Identity)
	if err != nil {
		return infra.ErrorResponse(err)
	}
	return model.OK(data)
}

func (h *handlers) create(ctx context.Context, req *model.Request) *model.Response {
	d := req.Data
	u := &infra.BackendUser{}
	var err error
	if u.ID, err = infra.RequiredString(d, "id"); err != nil {
		return infra.ErrorResponse(err)
	}
	if u.Name, err = infra.RequiredString(d, "name"); err != nil {
		return infra.ErrorResponse(err)
	}
	if u.Company, err = infra.RequiredString(d, "company"); err != nil {
		return infra.ErrorResponse(err)
	}
	for key, dst := range map[string]*string{"family_name": &u.FamilyName, "given_name": &u.GivenName, "avatar": &u.Avatar} {
		if *dst, _, err = infra.String(d, key); err != nil {
			return infra.ErrorResponse(err)
		}
	}
	if err := h.svc.Create(ctx, u); err != nil {
		return infra.ErrorResponse(err)
	}
	return model.OK(map[string]any{})
}

func (h *handlers) delete(ctx context.Context, req *model.Request) *model.Response {
	userID, err := infra.RequiredString(req.Data, "user")
	if err != nil {
		return infra.ErrorResponse(err)
	}
	if err := h.svc.Delete(ctx, userID); err != nil {
		return infra.ErrorResponse(err)
	}
	return model.OK(map[string]any{})
}

func (h *handlers) update(ctx context.Context, req *model.Request) *model.Response {
	userID, err := infra.RequiredString(req.Data, "user")
	if err != nil {
		return infra.ErrorResponse(err)
	}
	n, fields, err := h.svc.Update(ctx, req.Identity.CompanyID, userID, req.Data)
	if err != nil {
		return infra.ErrorResponse(err)
	}
	return model.OK(map[string]any{"updated": n, "fields": fields})
}

func (h *handlers) getPreferences(ctx context.Context, req *model.Request) *model.Response {
	prefs, err := h.svc.Preferences(ctx, req.Identity)
	if err != nil {
		return infra.ErrorResponse(err)
	}
	return model.OK(map[string]any{"preferences": prefs})
}

func (h *handlers) setPreferences(ctx context.Context, req *model.Request) *model.Response {
	raw, ok := req.Data["preferences"]
	if !ok || raw == nil {
		return infra.ErrorResponse(infra.ValidationError("preferences is a required property"))
	}
	changes, isMap := raw.(map[string]any)
	if !isMap {
		return infra.ErrorResponse(infra.ValidationError("preferences: must be an object"))
	}
	returnUpdated := true
	if v, present := req.Data["return_updated"]; present && v != nil {
		b, isBool := v.(bool)
		if !isBool {
			return infra.ErrorResponse(infra.ValidationError("return_updated: must be a boolean"))
		}
		returnUpdated = b
	}
	res, err := h.svc.SetPreferences(ctx, req.Identity, changes, returnUpdated)
	if err != nil {
		return infra.ErrorResponse(err)
	}
	return model.OK(res)
}
