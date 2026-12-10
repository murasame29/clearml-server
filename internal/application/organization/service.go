// Package organization implements the organization.* API endpoints.
package organization

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"github.com/clearml/clearml-server/internal/model/apierr"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/clearml/clearml-server/internal/application/access"
	"github.com/clearml/clearml-server/internal/model"
)

// Repository is the data access used by organization.* endpoints.
type Repository interface {
	Tags(ctx context.Context, company, entity string, includeSystem bool, filter map[string][]any, denied Denied) (map[string][]string, error)
	Users(ctx context.Context, company string) ([]map[string]any, error)
	Count(ctx context.Context, entity, company string, data map[string]any, allowPublic, excludeHidden bool, limit int, denied Denied) (int, error)
	ProjectsWithSelectedChildren(ctx context.Context, company string, users, projectIDs []string, allowPublic bool, denied Denied) ([]string, error)
	GetMany(ctx context.Context, entity, company string, params map[string]any, allowPublic bool, denied Denied) ([]map[string]any, error)
	ProjectBasename(ctx context.Context, id string) (name string, found bool, err error)
	Workloads(ctx context.Context, company string, projectIDs []string, from, to string, includeDev bool, breakdown, usage []string, denied Denied) (map[string]any, error)
}

// KV is the key/value store, shared between replicas, that holds prepared downloads.
type KV interface {
	SetEx(ctx context.Context, key string, ttl time.Duration, value []byte) error
	Get(ctx context.Context, key string) (value []byte, found bool, err error)
}

// Config holds services.organization settings.
type Config struct {
	MaxEntitiesCountConcurrency int
	DownloadRedisTimeout        time.Duration
	DownloadBatchSize           int
	MaxDownloadItems            int
	MaxProjectNameLength        int
}

// DefaultConfig returns the values from config/default/services/organization.conf.
func DefaultConfig() Config {
	return Config{
		MaxEntitiesCountConcurrency: 4,
		DownloadRedisTimeout:        300 * time.Second,
		DownloadBatchSize:           500,
		MaxDownloadItems:            50000,
		MaxProjectNameLength:        60,
	}
}

// Membership is a company the caller's person can work in.
type Membership struct {
	CompanyID string
	Name      string
	UserID    string
	Role      string
}

// Memberships lists the companies of the person behind a user; empty means the user has no multi-company identity.
type Memberships interface {
	Memberships(ctx context.Context, userID string) ([]Membership, error)
}

// Service implements the organization.* endpoints.
type Service struct {
	Repo   Repository
	KV     KV
	Config Config
	NewID  func() string
	// Memberships is nil unless providers map groups to companies.
	Memberships Memberships
	// Access hides projects the caller cannot read; nil means no restriction.
	Access access.Policy
}

// NewService builds a service; repo and kv may be nil until the call time.
func NewService(repo Repository, kv KV, cfg Config) *Service {
	return &Service{Repo: repo, KV: kv, Config: cfg, NewID: randomID}
}

func randomID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (s *Service) repo() (Repository, error) {
	if s.Repo == nil {
		return nil, apierr.DataError.New("database is not available")
	}
	return s.Repo, nil
}

// handle adapts a company scoped handler to model.Handler.
func (s *Service) handle(fn func(ctx context.Context, req *model.Request, company string) (*model.Response, error)) model.Handler {
	return func(ctx context.Context, req *model.Request) *model.Response {
		if req.Identity == nil {
			return apierr.Respond(apierr.InvalidCredentials.New(""))
		}
		data := req.Data
		if data == nil {
			req.Data = map[string]any{}
		}
		resp, err := fn(ctx, req, req.Identity.CompanyID)
		if err != nil {
			return apierr.Respond(err)
		}
		return resp
	}
}

// GetTags implements organization.get_tags.
func (s *Service) GetTags(ctx context.Context, req *model.Request, company string) (*model.Response, error) {
	repo, err := s.repo()
	if err != nil {
		return nil, err
	}
	includeSystem, err := OptBool(req.Data, "include_system", false)
	if err != nil {
		return nil, err
	}
	filter := map[string][]any{}
	if f, present, err := OptMap(req.Data, "filter"); err != nil {
		return nil, err
	} else if present {
		for _, name := range []string{"tags", "system_tags"} {
			vals, ok := f[name].([]any)
			if f[name] != nil && !ok {
				return nil, apierr.ValidationError.New(fmt.Sprintf("Field '%s' should be a list of strings", name))
			}
			for _, v := range vals {
				if _, isStr := v.(string); !isStr && v != nil {
					return nil, apierr.ValidationError.New(fmt.Sprintf("Field '%s' should be a list of strings", name))
				}
			}
			if len(vals) > 0 {
				filter[name] = vals
			}
		}
	}
	denied, err := s.denied(ctx, req)
	if err != nil {
		return nil, err
	}
	merged := map[string]map[string]bool{}
	for _, entity := range []string{"model", "task"} {
		tags, err := repo.Tags(ctx, company, entity, includeSystem, filter, denied)
		if err != nil {
			return nil, err
		}
		for field, vals := range tags {
			if merged[field] == nil {
				merged[field] = map[string]bool{}
			}
			for _, v := range vals {
				merged[field][v] = true
			}
		}
	}
	out := map[string]any{}
	for field, set := range merged {
		list := make([]string, 0, len(set))
		for v := range set {
			list = append(list, v)
		}
		sort.Strings(list)
		out[field] = list
	}
	return model.OK(out), nil
}

// GetUserCompanies implements organization.get_user_companies.
func (s *Service) GetUserCompanies(ctx context.Context, req *model.Request, company string) (*model.Response, error) {
	repo, err := s.repo()
	if err != nil {
		return nil, err
	}
	if s.Memberships != nil {
		members, err := s.Memberships.Memberships(ctx, req.Identity.UserID)
		if err != nil {
			return nil, err
		}
		if len(members) > 0 {
			return s.userCompanies(ctx, repo, req, members)
		}
	}
	entry, err := companyEntry(ctx, repo, company, req.Identity.CompanyName)
	if err != nil {
		return nil, err
	}
	return model.OK(map[string]any{"companies": []any{entry}}), nil
}

func companyEntry(ctx context.Context, repo Repository, company, name string) (map[string]any, error) {
	users, err := repo.Users(ctx, company)
	if err != nil {
		return nil, err
	}
	owners := append([]map[string]any(nil), users...)
	sort.SliceStable(owners, func(i, j int) bool {
		a, _ := owners[i]["name"].(string)
		b, _ := owners[j]["name"].(string)
		return a < b
	})
	return map[string]any{"id": company, "name": name, "allocated": len(users), "owners": owners}, nil
}

// userCompanies lists every company of the person with the caller's user ID and role in it.
func (s *Service) userCompanies(ctx context.Context, repo Repository, req *model.Request, members []Membership) (*model.Response, error) {
	companies := make([]any, 0, len(members))
	for _, m := range members {
		name := m.Name
		if m.CompanyID == req.Identity.CompanyID {
			name = req.Identity.CompanyName
		}
		entry, err := companyEntry(ctx, repo, m.CompanyID, name)
		if err != nil {
			return nil, err
		}
		entry["user_id"], entry["role"], entry["current"] = m.UserID, m.Role, m.CompanyID == req.Identity.CompanyID
		companies = append(companies, entry)
	}
	return model.OK(map[string]any{"companies": companies}), nil
}

type countJob struct {
	field  string
	entity string
	data   map[string]any
}

// entityCountClasses keeps the Python dictionary order.
var entityCountClasses = []struct{ field, entity string }{
	{"projects", "project"}, {"tasks", "task"}, {"models", "model"}, {"pipelines", "project"},
	{"pipeline_runs", "task"}, {"reports", "task"},
}

// GetEntitiesCount implements organization.get_entities_count.
func (s *Service) GetEntitiesCount(ctx context.Context, req *model.Request, company string) (*model.Response, error) {
	repo, err := s.repo()
	if err != nil {
		return nil, err
	}
	activeUsers, _, err := OptStringList(req.Data, "active_users")
	if err != nil {
		return nil, err
	}
	searchHidden, err := OptBool(req.Data, "search_hidden", false)
	if err != nil {
		return nil, err
	}
	allowPublic, err := OptBool(req.Data, "allow_public", true)
	if err != nil {
		return nil, err
	}
	limit, _, err := OptInt(req.Data, "limit")
	if err != nil {
		return nil, err
	}
	denied, err := s.denied(ctx, req)
	if err != nil {
		return nil, err
	}
	var jobs []countJob
	for _, c := range entityCountClasses {
		data, present, err := OptMap(req.Data, c.field)
		if err != nil {
			return nil, err
		}
		if present {
			jobs = append(jobs, countJob{field: c.field, entity: c.entity, data: CopyMap(data)})
		}
	}

	calc := func(j countJob) (int, error) {
		data := j.data
		switch j.field {
		case "reports":
			data["type"] = "report"
		case "pipeline_runs":
			data["type"] = "controller"
		}
		if len(activeUsers) > 0 {
			if j.entity == "project" {
				var requested []string
				switch t := data["id"].(type) {
				case string:
					requested = []string{t}
				case []any:
					for _, x := range t {
						if str, ok := x.(string); ok {
							requested = append(requested, str)
						}
					}
				}
				ids, err := repo.ProjectsWithSelectedChildren(ctx, company, activeUsers, requested, allowPublic, denied)
				if err != nil {
					return 0, err
				}
				if len(ids) == 0 {
					return 0, nil
				}
				list := make([]any, len(ids))
				for i, id := range ids {
					list[i] = id
				}
				data["id"] = list
			} else if !truthyValue(data["user"]) {
				list := make([]any, len(activeUsers))
				for i, u := range activeUsers {
					list[i] = u
				}
				data["user"] = list
			}
		}
		hideHidden := (j.entity == "project" || j.entity == "task") && !searchHidden &&
			(j.field == "projects" || j.field == "tasks")
		return repo.Count(ctx, j.entity, company, data, allowPublic, hideHidden, limit, denied)
	}

	type result struct {
		count int
		err   error
	}
	results := make([]result, len(jobs))
	workers := s.Config.MaxEntitiesCountConcurrency
	if workers <= 0 {
		for i, j := range jobs {
			c, err := calc(j)
			results[i] = result{c, err}
		}
	} else {
		var wg sync.WaitGroup
		sem := make(chan struct{}, workers)
		for i, j := range jobs {
			wg.Add(1)
			sem <- struct{}{}
			go func() {
				defer wg.Done()
				defer func() { <-sem }()
				c, err := calc(j)
				results[i] = result{c, err}
			}()
		}
		wg.Wait()
	}
	out := map[string]any{}
	errs := map[string]any{}
	for i, j := range jobs {
		if results[i].err != nil {
			errs[j.field] = results[i].err.Error()
			continue
		}
		out[j.field] = results[i].count
	}
	if len(errs) > 0 {
		out["errors"] = errs
	}
	return model.OK(out), nil
}

func truthyValue(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case string:
		return t != ""
	case []any:
		return len(t) > 0
	case bool:
		return t
	case float64:
		return t != 0
	}
	return true
}

// GetProjectWorkloads implements organization.get_project_workloads.
func (s *Service) GetProjectWorkloads(ctx context.Context, req *model.Request, company string) (*model.Response, error) {
	repo, err := s.repo()
	if err != nil {
		return nil, err
	}
	projects, present, err := OptStringList(req.Data, "projects")
	if err != nil {
		return nil, err
	}
	if !present || len(projects) < 1 {
		return nil, apierr.ValidationError.New("Field 'projects' is required and should not be empty")
	}
	from, err := ReqString(req.Data, "from_date")
	if err != nil {
		return nil, err
	}
	to, err := ReqString(req.Data, "to_date")
	if err != nil {
		return nil, err
	}
	includeDev, err := OptBool(req.Data, "include_development", false)
	if err != nil {
		return nil, err
	}
	breakdown, _, err := OptStringList(req.Data, "breakdown_keys")
	if err != nil {
		return nil, err
	}
	for _, k := range breakdown {
		if k != "project" && k != "user" && k != "queue" {
			return nil, apierr.ValidationError.New(fmt.Sprintf("Value '%s' of field 'breakdown_keys' is not one of project, user, queue", k))
		}
	}
	usage, _, err := OptStringList(req.Data, "usage_fields")
	if err != nil {
		return nil, err
	}
	for _, k := range usage {
		if k != "duration" && k != "cpu_usage" && k != "gpu_usage" {
			return nil, apierr.ValidationError.New(fmt.Sprintf("Value '%s' of field 'usage_fields' is not one of duration, cpu_usage, gpu_usage", k))
		}
	}
	denied, err := s.denied(ctx, req)
	if err != nil {
		return nil, err
	}
	res, err := repo.Workloads(ctx, company, projects, from, to, includeDev, breakdown, usage, denied)
	if err != nil {
		return nil, err
	}
	return model.OK(res), nil
}

func joinNonEmpty(sep string, parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}
