package taskedit

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/taskedit/domain"
	mongotaskedit "github.com/clearml/clearml-server/internal/infrastructure/mongo/taskedit"
	"github.com/clearml/clearml-server/internal/model"
)

// Service implements the tasks.* editing endpoints on top of repository ports.
type Service struct {
	Tasks    domain.TaskRepository
	Models   domain.ModelRepository
	Projects domain.ProjectRepository
	Queues   domain.QueueRepository
	Tags     domain.TagsCache
	Events   domain.EventStore
	Now      func() time.Time
	NewID    func() string
	// DisableAsyncURLsDelete turns off scheduling of external urls for deletion.
	DisableAsyncURLsDelete bool
}

// NewRegistration returns the registration of the task editing endpoints.
func NewRegistration() model.Registration {
	return model.Registration{Register: Register}
}

// NewRegistrationWithService registers the endpoints against a prebuilt service.
func NewRegistrationWithService(svc *Service) model.Registration {
	return model.Registration{Register: func(registry model.Registry, _ model.Dependencies) error {
		return RegisterService(registry, svc)
	}}
}

// Register registers the endpoints using repositories built from deps.
func Register(registry model.Registry, deps model.Dependencies) error {
	repos := mongotaskedit.New(deps.Mongo, deps.Redis, deps.Elastic)
	svc := &Service{Now: deps.Now}
	if repos != nil {
		svc.Tasks, svc.Models, svc.Projects = repos.Tasks, repos.Models, repos.Projects
		svc.Queues, svc.Tags, svc.Events = repos.Queues, repos.Tags, repos.Events
	}
	return RegisterService(registry, svc)
}

type endpointFunc func(s *Service, ctx context.Context, c *call) (any, error)

type endpointDef struct {
	name    string
	version model.Version
	fn      endpointFunc
}

func v(major, minor int) model.Version { return model.Version{Major: major, Minor: minor} }

var endpointDefs = []endpointDef{
	{"tasks.validate", v(1, 0), (*Service).validate},
	{"tasks.create", v(1, 0), (*Service).create},
	{"tasks.clone", v(1, 0), (*Service).cloneTask},
	{"tasks.update", v(1, 0), (*Service).update},
	{"tasks.set_requirements", v(1, 0), (*Service).setRequirements},
	{"tasks.update_batch", v(1, 0), (*Service).updateBatch},
	{"tasks.edit", v(1, 0), (*Service).edit},
	{"tasks.edit_hyper_params", v(1, 0), (*Service).editHyperParams},
	{"tasks.delete_hyper_params", v(1, 0), (*Service).deleteHyperParams},
	{"tasks.edit_configuration", v(1, 0), (*Service).editConfiguration},
	{"tasks.delete_configuration", v(1, 0), (*Service).deleteConfiguration},
	{"tasks.archive", v(1, 0), (*Service).archive},
	{"tasks.archive_many", v(1, 0), (*Service).archiveMany},
	{"tasks.unarchive_many", v(1, 0), (*Service).unarchiveMany},
	{"tasks.delete", v(1, 0), (*Service).deleteTask},
	{"tasks.delete_many", v(1, 0), (*Service).deleteMany},
	{"tasks.publish", v(1, 0), (*Service).publish},
	{"tasks.publish_many", v(1, 0), (*Service).publishMany},
	{"tasks.edit_runtime", v(1, 0), (*Service).editRuntime},
	{"tasks.add_or_update_artifacts", v(2, 10), (*Service).addOrUpdateArtifacts},
	{"tasks.delete_artifacts", v(2, 10), (*Service).deleteArtifacts},
	{"tasks.make_public", v(2, 9), (*Service).makePublic},
	{"tasks.make_private", v(2, 9), (*Service).makePrivate},
	{"tasks.move", v(1, 0), (*Service).move},
	{"tasks.update_tags", v(1, 0), (*Service).updateTags},
	{"tasks.add_or_update_model", v(2, 13), (*Service).addOrUpdateModel},
	{"tasks.delete_models", v(2, 13), (*Service).deleteModels},
}

// RegisterService registers every endpoint of svc.
func RegisterService(registry model.Registry, svc *Service) error {
	for _, def := range endpointDefs {
		err := registry.Register(model.Endpoint{
			Name:       def.name,
			MinVersion: def.version,
			Authorize:  true,
			Handler:    svc.handler(def),
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) handler(def endpointDef) model.Handler {
	return func(ctx context.Context, req *model.Request) *model.Response {
		if req.Identity == nil {
			return model.Error(http.StatusUnauthorized, 0, "missing identity", nil)
		}
		if s.Tasks == nil || s.Models == nil || s.Projects == nil || s.Queues == nil || s.Tags == nil {
			return errorResponse(domain.InternalError("task storage is not configured"))
		}
		c := &call{
			req:     req,
			company: req.Identity.CompanyID,
			user:    req.Identity.UserID,
			version: req.RequestedVersion,
			data:    map[string]any{},
		}
		if data, ok := normalize(req.Data).(map[string]any); ok && data != nil {
			c.data = data
		}
		result, err := def.fn(s, ctx, c)
		if err != nil {
			return errorResponse(err)
		}
		if result == nil {
			result = map[string]any{}
		}
		return model.OK(jsonSafe(result))
	}
}

func errorResponse(err error) *model.Response {
	var apiErr *domain.Error
	if errors.As(err, &apiErr) {
		data := apiErr.Data
		if data == nil {
			data = map[string]any{}
		}
		return model.Error(apiErr.Code, apiErr.Subcode, apiErr.Msg, jsonSafeMap(data))
	}
	wrapped := domain.InternalError("", domain.A("err", err.Error()))
	return model.Error(wrapped.Code, wrapped.Subcode, wrapped.Msg, wrapped.Data)
}

func jsonSafeMap(m map[string]any) map[string]any {
	out, _ := jsonSafe(m).(map[string]any)
	return out
}

func (s *Service) now() time.Time {
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	return now.UTC().Truncate(time.Millisecond)
}

func (s *Service) newID() string {
	if s.NewID != nil {
		return s.NewID()
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("generate id: %v", err))
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return hex.EncodeToString(b[:])
}

func pyTuple(items []string) string {
	quoted := make([]string, len(items))
	for i, item := range items {
		quoted[i] = "'" + item + "'"
	}
	if len(quoted) == 1 {
		return "(" + quoted[0] + ",)"
	}
	return "(" + strings.Join(quoted, ", ") + ")"
}

func isAPIError(err error) bool {
	var apiErr *domain.Error
	return errors.As(err, &apiErr)
}

func (s *Service) touchProjects(ctx context.Context, ids ...string) error {
	var valid []string
	for _, id := range ids {
		if id != "" {
			valid = append(valid, id)
		}
	}
	if len(valid) == 0 {
		return nil
	}
	return s.Projects.Touch(ctx, valid, s.now())
}

func (s *Service) updateCachedTags(ctx context.Context, company, project string, fields map[string]any) error {
	var projects []string
	if project != "" {
		projects = []string{project}
	}
	return s.Tags.UpdateTags(ctx, company, projects, fields["tags"] != nil, fields["system_tags"] != nil)
}

func (s *Service) resetCachedTags(ctx context.Context, company string, projects []string) error {
	var valid []string
	for _, p := range projects {
		if p != "" {
			valid = append(valid, p)
		}
	}
	return s.Tags.ResetTags(ctx, company, uniqueStrings(valid))
}

// taskWithWriteAccess loads a task and fails for missing or public ones.
func (s *Service) taskWithWriteAccess(ctx context.Context, company, id string) (domain.Doc, error) {
	docs, err := s.Tasks.Find(ctx, domain.Filter{IDs: []string{id}, Companies: []string{company, ""}})
	if err != nil {
		return nil, err
	}
	if len(docs) == 0 {
		return nil, domain.InvalidTaskID("", domain.A("id", id), domain.A("company", company))
	}
	if docString(docs[0], "company") == "" {
		return nil, domain.NoWritePermission(fmt.Sprintf("cannot modify public task(s), ids=%s", pyTuple([]string{id})))
	}
	return docs[0], nil
}

func (s *Service) manyTasksForWriting(ctx context.Context, company string, ids []string) ([]domain.Doc, error) {
	docs, err := s.Tasks.Find(ctx, domain.Filter{IDs: ids, Companies: []string{company, ""}})
	if err != nil || company == "" {
		return docs, err
	}
	var forbidden []string
	for _, d := range docs {
		if docString(d, "company") == "" {
			forbidden = append(forbidden, docString(d, "_id"))
		}
	}
	if len(forbidden) > 0 {
		return nil, domain.NoWritePermission(fmt.Sprintf("cannot modify public task(s), ids=%s", pyTuple(forbidden)))
	}
	return docs, nil
}

func (s *Service) assertWritableTasks(ctx context.Context, company string, ids []string) ([]domain.Doc, error) {
	docs, err := s.manyTasksForWriting(ctx, company, ids)
	if err != nil {
		return nil, err
	}
	found := map[string]bool{}
	for _, d := range docs {
		found[docString(d, "_id")] = true
	}
	var missing []string
	for _, id := range uniqueStrings(ids) {
		if !found[id] {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		return nil, domain.InvalidTaskID("", domain.A("ids", missing))
	}
	return docs, nil
}

// taskForUpdate returns a task that is in an updatable status.
func (s *Service) taskForUpdate(ctx context.Context, company, id string, allowAllStatuses, force bool) (domain.Doc, error) {
	task, err := s.taskWithWriteAccess(ctx, company, id)
	if err != nil {
		return nil, err
	}
	if allowAllStatuses {
		return task, nil
	}
	allowed := []string{statusCreated}
	if force {
		allowed = append(allowed, statusQueued, statusInProgress)
	}
	status := docString(task, "status")
	if !containsString(allowed, status) {
		return nil, domain.InvalidTaskStatus("", domain.A("expected", statusCreated), domain.A("status", status))
	}
	return task, nil
}

// updateTask applies ops to a task and stamps the change time and author.
func (s *Service) updateTask(ctx context.Context, task domain.Doc, user string, ops domain.Update, setLastUpdate bool) (int64, error) {
	now := s.now()
	if ops.Set == nil {
		ops.Set = map[string]any{}
	}
	ops.Set["last_change"] = now
	ops.Set["last_changed_by"] = user
	if setLastUpdate {
		ops.Set["last_update"] = now
	}
	return s.Tasks.Update(ctx, domain.Filter{IDs: []string{docString(task, "_id")}}, ops)
}
