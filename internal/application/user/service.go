// Package user implements the users.* API endpoints.
package user

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	infra "github.com/clearml/clearml-server/internal/infrastructure/auth"
	authmongo "github.com/clearml/clearml-server/internal/infrastructure/mongo/auth"
	"github.com/clearml/clearml-server/internal/model"
)

// Service holds the users.* business logic.
type Service struct {
	Backend         infra.BackendUserStore
	Auth            infra.UserStore
	Companies       infra.CompanyStore
	ServerVersion   string
	MaxDownloadRows int64
	Now             func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func notFound(err error) bool { return errors.Is(err, model.ErrNotFound) }

// Get returns a user as an API dict. System roles may read users of any company.
func (s *Service) Get(ctx context.Context, id *model.Identity, userID string) (map[string]any, error) {
	company := id.CompanyID
	if id.Role == infra.RoleSystem {
		company = ""
	}
	u, err := s.Backend.Get(ctx, userID, company)
	if notFound(err) {
		kv := []any{"id", userID}
		if company != "" {
			kv = append(kv, "company", company)
		}
		return nil, infra.InvalidUserID("", kv...)
	}
	if err != nil {
		return nil, err
	}
	return infra.BackendUserMap(u, true), nil
}

// Create inserts a backend user.
func (s *Service) Create(ctx context.Context, u *infra.BackendUser) error {
	exists, err := s.Backend.Exists(ctx, u.ID)
	if err != nil {
		return err
	}
	if exists {
		return infra.UserIDExists("", "id", u.ID)
	}
	now := s.now()
	u.Created = &now
	u.CreatedInVersion = s.ServerVersion
	if err := s.Backend.Insert(ctx, u); err != nil {
		if errors.Is(err, model.ErrDuplicate) {
			return infra.UserIDExists("", "id", u.ID)
		}
		return err
	}
	return nil
}

// Delete removes a backend user.
func (s *Service) Delete(ctx context.Context, userID string) error {
	n, err := s.Backend.Delete(ctx, userID)
	if err != nil {
		return err
	}
	if n == 0 {
		return infra.InvalidUserID("", "id", userID)
	}
	return nil
}

var updatableFields = []string{"name", "family_name", "given_name"}

// Update applies user-settable fields and mirrors the name to the auth database.
func (s *Service) Update(ctx context.Context, company, userID string, data map[string]any) (int64, map[string]any, error) {
	fields := map[string]any{}
	for _, key := range updatableFields {
		v, ok, err := infra.String(data, key)
		if err != nil {
			return 0, nil, err
		}
		if ok {
			fields[key] = v
		}
	}
	if len(fields) == 0 {
		return 0, fields, nil
	}
	n, err := s.Backend.UpdateFields(ctx, company, userID, fields)
	if err != nil {
		return 0, nil, err
	}
	if name, ok := fields["name"].(string); ok {
		if err := s.Auth.SetName(ctx, userID, name); err != nil {
			return 0, nil, err
		}
	}
	return n, fields, nil
}

// Preferences returns the decoded preferences of a user.
func (s *Service) Preferences(ctx context.Context, id *model.Identity) (map[string]any, error) {
	u, err := s.Get(ctx, id, id.UserID)
	if err != nil {
		return nil, err
	}
	raw, _ := u["preferences"].(string)
	return infra.ParsePreferences(raw), nil
}

// SetPreferences merges dotted-path changes into the user preferences.
func (s *Service) SetPreferences(ctx context.Context, id *model.Identity, changes map[string]any, returnUpdated bool) (map[string]any, error) {
	for key, value := range changes {
		if err := validatePreferenceKeys(key, value, true); err != nil {
			return nil, err
		}
	}
	base, err := s.Preferences(ctx, id)
	if err != nil {
		return nil, err
	}
	updated := deepCopy(base).(map[string]any)
	keys := make([]string, 0, len(changes))
	for k := range changes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if err := setPath(updated, key, changes[key]); err != nil {
			return nil, infra.InvalidPreferencesUpdate("", "key", key, "value", fmt.Sprint(changes[key]))
		}
	}
	var count int64
	if !reflect.DeepEqual(updated, base) {
		raw, err := json.Marshal(updated)
		if err != nil {
			return nil, err
		}
		count, err = s.Backend.SetPreferences(ctx, id.CompanyID, id.UserID, string(raw))
		if err != nil {
			return nil, err
		}
	}
	fields := map[string]any{}
	if count > 0 && returnUpdated {
		fields["preferences"] = updated
	}
	return map[string]any{"updated": count, "fields": fields}, nil
}

func validatePreferenceKeys(key string, value any, top bool) error {
	if strings.HasPrefix(key, "$") || (!top && strings.Contains(key, ".")) {
		return infra.FieldsValueError(fmt.Sprintf("Key %s is invalid. Keys cannot start with '$' or contain '.'.", key))
	}
	if m, ok := value.(map[string]any); ok {
		for k, v := range m {
			if err := validatePreferenceKeys(k, v, false); err != nil {
				return err
			}
		}
	}
	return nil
}

func setPath(root map[string]any, path string, value any) error {
	parts := strings.Split(path, ".")
	cur := root
	for _, p := range parts[:len(parts)-1] {
		if p == "" {
			return errors.New("empty path segment")
		}
		next, ok := cur[p]
		if !ok {
			child := map[string]any{}
			cur[p] = child
			cur = child
			continue
		}
		child, isMap := next.(map[string]any)
		if !isMap {
			return fmt.Errorf("%s is not an object", p)
		}
		cur = child
	}
	last := parts[len(parts)-1]
	if last == "" {
		return errors.New("empty path segment")
	}
	cur[last] = value
	return nil
}

func deepCopy(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = deepCopy(val)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = deepCopy(val)
		}
		return out
	}
	return v
}

// List implements users.get_all and users.get_all_ex. With join, the company reference is expanded.
func (s *Service) List(ctx context.Context, company string, data map[string]any, join bool, extraIDs []string) ([]map[string]any, error) {
	q := infra.ListQuery{Company: company}
	var err error
	if q.IDs, _, err = infra.StringList(data, "id"); err != nil {
		return nil, err
	}
	if extraIDs != nil {
		q.IDs = extraIDs
	}
	if q.NameRegex, _, err = infra.String(data, "name"); err != nil {
		return nil, err
	}
	if q.OrderBy, _, err = infra.StringList(data, "order_by"); err != nil {
		return nil, err
	}
	only, _, err := infra.StringList(data, "only_fields")
	if err != nil {
		return nil, err
	}
	page, hasPage, err := infra.Int(data, "page")
	if err != nil {
		return nil, err
	}
	size, hasSize, err := infra.Int(data, "page_size")
	if err != nil {
		return nil, err
	}
	if hasPage && page < 0 || hasSize && size < 1 {
		return nil, infra.ValidationError("page must be >= 0 and page_size >= 1")
	}
	if hasSize {
		p, ps := int(page), int(size)
		q.Page, q.PageSize = &p, &ps
	}
	companyFields, projection := splitProjection(only, join)
	q.Projection = projection
	items, err := s.Backend.List(ctx, q)
	if err != nil {
		return nil, err
	}
	if join {
		return s.expandCompany(ctx, items, companyFields)
	}
	return items, nil
}

// splitProjection separates company sub-fields from the stored-field projection.
func splitProjection(only []string, join bool) (companyFields []string, projection []string) {
	seen := map[string]bool{}
	for _, f := range only {
		top, sub, _ := strings.Cut(f, ".")
		if top == "company" && join && sub != "" {
			companyFields = append(companyFields, sub)
		}
		if top == "company" && join && sub == "" {
			companyFields = append(companyFields, "name")
		}
		if !seen[top] {
			seen[top] = true
			projection = append(projection, top)
		}
	}
	return companyFields, projection
}

func (s *Service) expandCompany(ctx context.Context, items []map[string]any, fields []string) ([]map[string]any, error) {
	cache := map[string]*infra.Company{}
	for _, item := range items {
		id, ok := item["company"].(string)
		if !ok {
			continue
		}
		expanded := map[string]any{"id": id}
		if len(fields) > 0 {
			c, cached := cache[id]
			if !cached {
				var err error
				c, err = s.Companies.Get(ctx, id)
				if err != nil && !notFound(err) {
					return nil, err
				}
				cache[id] = c
			}
			if c != nil {
				for _, f := range fields {
					if f == "name" {
						expanded["name"] = c.Name
					}
				}
			}
		}
		item["company"] = expanded
	}
	return items, nil
}

// Current returns the get_current_user payload.
func (s *Service) Current(ctx context.Context, id *model.Identity) (map[string]any, error) {
	items, err := s.List(ctx, id.CompanyID, map[string]any{
		"id": []any{id.UserID}, "only_fields": allUserFields(),
	}, true, nil)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, infra.InvalidUser("failed loading user")
	}
	user := items[0]
	user["role"] = id.Role
	return map[string]any{
		"user": user,
		"getting_started": map[string]any{
			"agentName": "clearml", "configure": "clearml-init",
			"install": "pip install clearml", "packageName": "clearml",
		},
		"settings": map[string]any{"max_download_items": s.MaxDownloadRows},
	}, nil
}

func allUserFields() []any {
	return []any{"id", "company.name", "name", "family_name", "given_name", "avatar", "created_in_version", "created"}
}

// ActiveUsers returns the IDs of users active in the given projects.
func (s *Service) ActiveUsers(ctx context.Context, company string, projects, userIDs []string) ([]string, error) {
	return s.Backend.ActiveUserIDs(ctx, company, projects, userIDs)
}

func newService(deps model.Dependencies) (*Service, error) {
	settings, err := infra.LoadSettings()
	if err != nil {
		return nil, err
	}
	return &Service{
		Backend:         authmongo.NewBackendUsers(deps.Mongo),
		Auth:            authmongo.NewUsers(deps.AuthMongo),
		Companies:       authmongo.NewCompanies(deps.Mongo),
		ServerVersion:   settings.ServerVersion,
		MaxDownloadRows: settings.MaxDownloadItems,
		Now:             deps.Now,
	}, nil
}
