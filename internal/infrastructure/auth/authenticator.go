package auth

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	contract "github.com/clearml/clearml-server/internal/application/auth/contract"
	"net/http"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/model"
)

// Authenticator implements model.Authenticator for bearer tokens and basic credentials.
type Authenticator struct {
	Users     contract.UserStore
	Companies contract.CompanyStore
	Tokens    *Tokens
	Settings  contract.Settings
	// Gate rejects deactivated users and sessions issued before a forced sign-out. Nil allows everyone.
	Gate contract.AccessGate
	Now  func() time.Time
}

var _ model.Authenticator = (*Authenticator)(nil)

// AllowEndpoint applies the fixed-user guest endpoint allowlist.
func (a *Authenticator) AllowEndpoint(identity *model.Identity, endpoint string) bool {
	if identity == nil || identity.Role != contract.RoleGuest {
		return true
	}
	return a.Settings.IsGuestEndpoint(endpoint)
}

func (a *Authenticator) now() time.Time {
	if a.Now != nil {
		return a.Now().UTC()
	}
	return time.Now().UTC()
}

func headerValue(h http.Header, names ...string) string {
	for _, n := range names {
		if v := h.Get(n); v != "" {
			return v
		}
	}
	return ""
}

// Authenticate resolves the caller identity. Headers take precedence over the session cookie.
func (a *Authenticator) Authenticate(ctx context.Context, headers http.Header, cookie *http.Cookie) (*model.Identity, error) {
	authorization := headers.Get("Authorization")
	if strings.TrimSpace(authorization) == "" && cookie != nil && cookie.Value != "" {
		authorization = "Bearer " + cookie.Value
	}
	if strings.TrimSpace(authorization) == "" {
		return nil, contract.NoCredentials("")
	}
	kind, data, _ := strings.Cut(authorization, " ")
	var identity *model.Identity
	var err error
	switch kind {
	case "Bearer":
		identity, err = a.authorizeToken(ctx, data)
	case "Basic":
		identity, err = a.authorizeCredentials(ctx, data, headers)
	default:
		return nil, contract.BadAuthType("")
	}
	if err != nil {
		return nil, err
	}
	return a.impersonate(ctx, identity, headers)
}

func (a *Authenticator) authorizeToken(ctx context.Context, encoded string) (*model.Identity, error) {
	tok, err := a.Tokens.Authorize(ctx, encoded)
	if err != nil {
		return nil, err
	}
	if err := a.checkAccess(ctx, tok.Identity.User, tok.Iat); err != nil {
		return nil, err
	}
	// The stored role and company win over the claims, so demotions apply to tokens already issued.
	user, err := a.Users.Get(ctx, tok.Identity.User, "")
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		return nil, fmt.Errorf("get token user: %w", err)
	}
	if err != nil || user == nil || user.Company != tok.Identity.Company {
		return nil, contract.InvalidToken("token user no longer matches")
	}
	return &model.Identity{
		UserID:      user.ID,
		CompanyID:   user.Company,
		Role:        user.Role,
		UserName:    tok.Identity.UserName,
		CompanyName: tok.Identity.CompanyName,
	}, nil
}

func (a *Authenticator) authorizeCredentials(ctx context.Context, data string, headers http.Header) (*model.Identity, error) {
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return nil, contract.BadCredentials(err.Error())
	}
	accessKey, secret, _ := strings.Cut(latin1(raw), ":")

	var fixed *contract.FixedUser
	if users, ferr := a.Settings.FixedUsers(); ferr == nil {
		for i := range users {
			if users[i].Username == accessKey {
				fixed = &users[i]
				break
			}
		}
	}
	var user *contract.User
	if fixed != nil {
		ok := secret == fixed.Password
		if a.Settings.FixedUsersHashed {
			ok = contract.CompareSecretHash(secret, fixed.Password)
		}
		if !ok {
			return nil, contract.InvalidCredentials("bad username or password")
		}
		user, err = a.Users.Get(ctx, fixed.ID, "")
	} else {
		user, err = a.Users.FindByCredentials(ctx, accessKey, secret)
	}
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		return nil, fmt.Errorf("find user by credentials: %w", err)
	}
	if err != nil || user == nil {
		return nil, contract.InvalidCredentials("failed to locate provided credentials")
	}
	if fixed == nil {
		from := headerValue(headers, "X-Clearml-Worker", "X-Trains-Worker")
		if from == "" {
			from = realIP(headers)
		}
		if terr := a.Users.TouchCredential(ctx, user.ID, accessKey, a.now(), from); terr != nil {
			return nil, contract.GeneralError("failed updating credentials", "ex", terr.Error())
		}
	}
	company, err := a.Companies.Get(ctx, user.Company)
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		return nil, fmt.Errorf("get company %s: %w", user.Company, err)
	}
	if err != nil || company == nil {
		return nil, contract.InvalidCredentials("invalid user company")
	}
	if err := a.checkAccess(ctx, user.ID, 0); err != nil {
		return nil, err
	}
	return &model.Identity{
		UserID: user.ID, CompanyID: user.Company, Role: user.Role,
		UserName: user.Name, CompanyName: company.Name,
	}, nil
}

// checkAccess applies the SSO/SCIM gate. iat is the token issue time, or 0 for API keys.
func (a *Authenticator) checkAccess(ctx context.Context, userID string, iat int64) error {
	if a.Gate == nil {
		return nil
	}
	access, err := a.Gate.Check(ctx, userID)
	if err != nil {
		return fmt.Errorf("check user access: %w", err)
	}
	if !access.Active {
		return contract.InvalidCredentials("user is deactivated")
	}
	if iat > 0 && !access.NotBefore.IsZero() && iat < access.NotBefore.Unix() {
		return contract.InvalidToken("session was invalidated")
	}
	return nil
}

func realIP(h http.Header) string {
	if v := h.Get("X-Forwarded-For"); v != "" {
		return v
	}
	if v := h.Get("X-Real-IP"); v != "" {
		return v
	}
	return "untrackable"
}

func latin1(b []byte) string {
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}

// impersonate applies the Act-As / Impersonate-As headers.
func (a *Authenticator) impersonate(ctx context.Context, id *model.Identity, h http.Header) (*model.Identity, error) {
	actAs := headerValue(h, "X-Clearml-Act-As", "X-Trains-Act-As")
	impersonateAs := headerValue(h, "X-Clearml-Impersonate-As", "X-Trains-Impersonate-As")
	if actAs == "" && impersonateAs == "" {
		return id, nil
	}
	if actAs != "" && impersonateAs != "" {
		return nil, contract.InvalidHeaders("only one allowed", "headers", []string{"act-as", "impersonate-as"})
	}
	if !contract.IsSystemRole(id.Role) && id.Role != contract.RoleAdmin {
		return nil, contract.ImpersonationError("impersonation not allowed", "role", id.Role)
	}
	userID := actAs
	if userID == "" {
		userID = impersonateAs
	}
	company := id.CompanyID
	if id.Role == contract.RoleRoot {
		company = ""
	}
	user, err := a.Users.Get(ctx, userID, company)
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		return nil, fmt.Errorf("get impersonated user %s: %w", userID, err)
	}
	if err != nil || user == nil {
		return nil, contract.ImpersonationError("unknown user", "id", userID)
	}
	comp, err := a.Companies.Get(ctx, user.Company)
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		return nil, fmt.Errorf("get company %s: %w", user.Company, err)
	}
	if err != nil || comp == nil {
		return nil, contract.ImpersonationError("unknown company for user", "id", userID, "company", user.Company)
	}
	if err := a.checkAccess(ctx, user.ID, 0); err != nil {
		return nil, contract.ImpersonationError("user is deactivated", "id", userID)
	}
	if actAs != "" {
		return &model.Identity{
			UserID: user.ID, CompanyID: user.Company, Role: id.Role,
			UserName:    id.UserName + " (acting as " + user.Name + ")",
			CompanyName: comp.Name,
		}, nil
	}
	return &model.Identity{
		UserID: user.ID, CompanyID: user.Company, Role: user.Role,
		UserName:    user.Name + " (impersonated by " + id.UserName + ")",
		CompanyName: comp.Name,
	}, nil
}
