package auth

import (
	"context"
	"net/http"
	"time"

	infra "github.com/clearml/clearml-server/internal/application/auth/contract"
	"github.com/clearml/clearml-server/internal/model"
)

var (
	v21  = model.Version{Major: 2, Minor: 1}
	v22  = model.Version{Major: 2, Minor: 2}
	v217 = model.Version{Major: 2, Minor: 17}
	v219 = model.Version{Major: 2, Minor: 19}

	systemRoles = []string{infra.RoleSystem, infra.RoleRoot}
	adminRoles  = []string{infra.RoleSystem, infra.RoleRoot, infra.RoleAdmin}
)

func registerWith(registry model.Registry, svc *Service) error {
	h := &handlers{svc: svc}
	endpoints := []model.Endpoint{
		{Name: "auth.login", MinVersion: v21, Authorize: true, Handler: h.login},
		{Name: "auth.logout", MinVersion: v22, Authorize: true, Handler: h.logout},
		{Name: "auth.get_token_for_user", MinVersion: v21, Authorize: true, AllowedRoles: systemRoles, Internal: true, Handler: h.getTokenForUser},
		{Name: "auth.validate_token", MinVersion: v21, Authorize: true, AllowedRoles: systemRoles, Internal: true, Handler: h.validateToken},
		{Name: "auth.create_user", MinVersion: v21, Authorize: true, AllowedRoles: systemRoles, Internal: true, Handler: h.createUser},
		{Name: "auth.create_credentials", MinVersion: v21, Authorize: true, Handler: h.createCredentials},
		{Name: "auth.create_credentials", MinVersion: v217, Authorize: true, Handler: h.createCredentials},
		{Name: "auth.get_credentials", MinVersion: v21, Authorize: true, Handler: h.getCredentials},
		{Name: "auth.edit_credentials", MinVersion: v219, Authorize: true, Handler: h.editCredentials},
		{Name: "auth.revoke_credentials", MinVersion: v21, Authorize: true, Handler: h.revokeCredentials},
		{Name: "auth.edit_user", MinVersion: v21, Authorize: true, AllowedRoles: adminRoles, Handler: h.editUser},
		{Name: "auth.fixed_users_mode", MinVersion: v21, Authorize: false, Internal: true, Handler: h.fixedUsersMode},
	}
	for _, ep := range endpoints {
		if err := registry.Register(ep); err != nil {
			return err
		}
	}
	return nil
}

type handlers struct{ svc *Service }

func timeString(t *time.Time) any {
	if t == nil {
		return nil
	}
	u := t.UTC()
	if u.Nanosecond()/1000 != 0 {
		return u.Format("2006-01-02T15:04:05.000000")
	}
	return u.Format("2006-01-02T15:04:05")
}

func (h *handlers) expiration(data map[string]any) (int64, error) {
	exp, ok, err := infra.Int(data, "expiration_sec")
	if err != nil || !ok {
		return 0, err
	}
	if max := h.svc.Settings.MaxExpirationSec; max > 0 && exp > max {
		return 0, infra.ValidationError("expiration_sec: must be less than or equal to the maximum", "max", max)
	}
	return exp, nil
}

func (h *handlers) authCookie(value string) *http.Cookie { return h.svc.SessionCookie(value) }

func (h *handlers) login(ctx context.Context, req *model.Request) *model.Response {
	exp, err := h.expiration(req.Data)
	if err != nil {
		return infra.ErrorResponse(err)
	}
	userID, company := req.Identity.UserID, req.Identity.CompanyID
	if h.svc.Switcher != nil {
		target, ok, err := h.switchTarget(ctx, req)
		if err != nil {
			return infra.ErrorResponse(err)
		}
		if ok {
			userID, company = target.user, target.company
		}
	}
	token, err := h.svc.TokenForUser(ctx, userID, company, exp)
	if err != nil {
		return infra.ErrorResponse(err)
	}
	resp := model.OK(map[string]any{"token": token})
	resp.Cookies = []*http.Cookie{h.authCookie(token)}
	return resp
}

type switchTarget struct{ user, company string }

// switchTarget resolves the optional company of auth.login to the user of the same person in it.
func (h *handlers) switchTarget(ctx context.Context, req *model.Request) (switchTarget, bool, error) {
	company, _, err := infra.String(req.Data, "company")
	if err != nil {
		return switchTarget{}, false, err
	}
	if company == "" || company == req.Identity.CompanyID {
		return switchTarget{}, false, nil
	}
	id, ok, err := h.svc.Switcher.SwitchCompany(ctx, req.Identity.UserID, company)
	if err != nil {
		return switchTarget{}, false, err
	}
	if !ok {
		return switchTarget{}, false, infra.InvalidID("cannot generate token in another company", "company", company)
	}
	return switchTarget{user: id, company: company}, true, nil
}

func (h *handlers) logout(ctx context.Context, req *model.Request) *model.Response {
	if err := h.svc.RevokeToken(ctx, req.Headers); err != nil {
		return infra.ErrorResponse(err)
	}
	resp := model.OK(map[string]any{})
	resp.Cookies = []*http.Cookie{h.authCookie("")}
	return resp
}

func (h *handlers) getTokenForUser(ctx context.Context, req *model.Request) *model.Response {
	user, err := infra.RequiredString(req.Data, "user")
	if err != nil {
		return infra.ErrorResponse(err)
	}
	company, _, err := infra.String(req.Data, "company")
	if err != nil {
		return infra.ErrorResponse(err)
	}
	exp, err := h.expiration(req.Data)
	if err != nil {
		return infra.ErrorResponse(err)
	}
	id := req.Identity
	if !infra.IsSystemRole(id.Role) {
		if id.Role != infra.RoleAdmin && id.UserID != user {
			return infra.ErrorResponse(infra.InvalidUserID("cannot generate token for another user"))
		}
		if id.CompanyID != company {
			return infra.ErrorResponse(infra.InvalidID("cannot generate token in another company"))
		}
	}
	token, err := h.svc.TokenForUser(ctx, user, company, exp)
	if err != nil {
		return infra.ErrorResponse(err)
	}
	return model.OK(map[string]any{"token": token})
}

func (h *handlers) validateToken(ctx context.Context, req *model.Request) *model.Response {
	encoded, err := infra.RequiredString(req.Data, "token")
	if err != nil {
		return infra.ErrorResponse(err)
	}
	invalid := func(err error) *model.Response {
		return model.OK(map[string]any{"valid": false, "msg": err.Error()})
	}
	tok, err := h.svc.Tokens.Decode(encoded)
	if err != nil {
		return invalid(err)
	}
	revoked, err := h.svc.Tokens.IsRevoked(ctx, tok)
	if err != nil {
		return invalid(err)
	}
	return model.OK(map[string]any{
		"valid": !revoked, "user": tok.Identity.User, "company": tok.Identity.Company, "role": tok.Identity.Role,
	})
}

func (h *handlers) createUser(ctx context.Context, req *model.Request) *model.Response {
	d := req.Data
	name, err := infra.RequiredString(d, "name")
	if err != nil {
		return infra.ErrorResponse(err)
	}
	company, err := infra.RequiredString(d, "company")
	if err != nil {
		return infra.ErrorResponse(err)
	}
	email, err := infra.RequiredString(d, "email")
	if err != nil {
		return infra.ErrorResponse(err)
	}
	role, ok, err := infra.String(d, "role")
	if err != nil {
		return infra.ErrorResponse(err)
	}
	if !ok || role == "" {
		role = infra.RoleUser
	}
	if !infra.IsValidRole(role) {
		return infra.ErrorResponse(infra.ValidationError("role: invalid value", "role", role))
	}
	var opt [3]string
	for i, key := range []string{"family_name", "given_name", "avatar"} {
		if opt[i], _, err = infra.String(d, key); err != nil {
			return infra.ErrorResponse(err)
		}
	}
	if !infra.IsSystemRole(req.Identity.Role) && company != req.Identity.CompanyID {
		return infra.ErrorResponse(infra.InvalidID("cannot create user in another company"))
	}
	id, err := h.svc.CreateUser(ctx, name, company, role, email, opt[0], opt[1], opt[2])
	if err != nil {
		return infra.ErrorResponse(err)
	}
	return model.OK(map[string]any{"id": id})
}

func (h *handlers) createCredentials(ctx context.Context, req *model.Request) *model.Response {
	id := req.Identity
	if h.svc.Settings.IsProtectedUser(id.UserID) {
		return infra.ErrorResponse(infra.InvalidUserID("protected identity"))
	}
	label, _, err := infra.String(req.Data, "label")
	if err != nil {
		return infra.ErrorResponse(err)
	}
	cred, err := h.svc.CreateCredentials(ctx, id.UserID, id.CompanyID, label)
	if err != nil {
		return infra.ErrorResponse(err)
	}
	creds := map[string]any{"access_key": cred.Key, "secret_key": cred.Secret}
	if label != "" {
		creds["label"] = label
	}
	return model.OK(map[string]any{"credentials": creds})
}

func (h *handlers) getCredentials(ctx context.Context, req *model.Request) *model.Response {
	id := req.Identity
	user, err := h.svc.Users.Get(ctx, id.UserID, id.CompanyID)
	if notFound(err) {
		return infra.ErrorResponse(infra.InvalidUserID("", "id", id.UserID, "company", id.CompanyID))
	}
	if err != nil {
		return infra.ErrorResponse(err)
	}
	creds := make([]map[string]any, 0, len(user.Credentials))
	for _, c := range user.Credentials {
		item := map[string]any{"access_key": c.Key}
		if c.LastUsed != nil {
			item["last_used"] = timeString(c.LastUsed)
		}
		if c.Label != "" {
			item["label"] = c.Label
		}
		if c.LastUsedFrom != "" {
			item["last_used_from"] = c.LastUsedFrom
		}
		creds = append(creds, item)
	}
	return model.OK(map[string]any{"credentials": creds})
}

func (h *handlers) editCredentials(ctx context.Context, req *model.Request) *model.Response {
	key, err := infra.RequiredString(req.Data, "access_key")
	if err != nil {
		return infra.ErrorResponse(err)
	}
	label, _, err := infra.String(req.Data, "label")
	if err != nil {
		return infra.ErrorResponse(err)
	}
	id := req.Identity
	n, err := h.svc.Users.SetCredentialLabel(ctx, id.UserID, id.CompanyID, key, label)
	if err != nil {
		return infra.ErrorResponse(err)
	}
	if n == 0 {
		return infra.ErrorResponse(infra.InvalidAccessKey("invalid user or invalid access key",
			"user", id.UserID, "access_key", key, "company", id.CompanyID))
	}
	return model.OK(map[string]any{"updated": n})
}

func (h *handlers) revokeCredentials(ctx context.Context, req *model.Request) *model.Response {
	key, err := infra.RequiredString(req.Data, "access_key")
	if err != nil {
		return infra.ErrorResponse(err)
	}
	id := req.Identity
	if h.svc.Settings.IsProtectedUser(id.UserID) {
		return infra.ErrorResponse(infra.InvalidUserID("protected identity"))
	}
	n, err := h.svc.Users.PullCredential(ctx, id.UserID, id.CompanyID, key)
	if err != nil {
		return infra.ErrorResponse(err)
	}
	if n == 0 {
		return infra.ErrorResponse(infra.InvalidUser("invalid user or invalid access key",
			"id", id.UserID, "company", id.CompanyID, "credentials__key", key))
	}
	return model.OK(map[string]any{"revoked": n})
}

func (h *handlers) editUser(ctx context.Context, req *model.Request) *model.Response {
	user, err := infra.RequiredString(req.Data, "user")
	if err != nil {
		return infra.ErrorResponse(err)
	}
	role, hasRole, err := infra.String(req.Data, "role")
	if err != nil {
		return infra.ErrorResponse(err)
	}
	fields := map[string]any{}
	if !hasRole {
		if _, err := h.svc.Users.Get(ctx, user, req.Identity.CompanyID); err != nil {
			if notFound(err) {
				return infra.ErrorResponse(infra.InvalidUserID(""))
			}
			return infra.ErrorResponse(err)
		}
		return model.OK(map[string]any{"updated": 0, "fields": fields})
	}
	if !infra.IsCompanyRole(role) {
		return infra.ErrorResponse(infra.ValidationError("role: invalid value", "role", role))
	}
	matched, modified, err := h.svc.Users.SetRole(ctx, user, req.Identity.CompanyID, role)
	if err != nil {
		return infra.ErrorResponse(err)
	}
	if matched == 0 {
		return infra.ErrorResponse(infra.InvalidUserID(""))
	}
	fields["role"] = role
	return model.OK(map[string]any{"updated": modified, "fields": fields})
}

func (h *handlers) fixedUsersMode(_ context.Context, _ *model.Request) *model.Response {
	s := h.svc.Settings
	guest := map[string]any{"enabled": s.FixedUsersEnabled && s.GuestEnabled}
	if g := s.GuestUser(); g != nil {
		guest["name"] = g.Name
		guest["username"] = g.Username
		guest["password"] = g.Password
	}
	return model.OK(map[string]any{
		"enabled": s.FixedUsersEnabled, "guest": guest, "server_errors": map[string]any{},
	})
}
