// Package report implements the reports.* API endpoints.
package report

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	org "github.com/clearml/clearml-server/internal/application/organization"
	store "github.com/clearml/clearml-server/internal/infrastructure/mongo/organization"
	"github.com/clearml/clearml-server/internal/model"
)

const (
	reportsTag     = "reports"
	hiddenTag      = "hidden"
	archivedTag    = "archived"
	statusCreated  = "created"
	statusPublish  = "published"
	typeReport     = "report"
	minNameLength  = 3
	shortenWidth   = 100
	shortenPlaceho = " [...]"
)

var updateFields = []string{"name", "tags", "comment", "report", "report_assets"}

// Repository is the data access used by reports.* endpoints.
type Repository interface {
	// GetTask returns the company or public task, nil when missing. Public tasks yield a no-write-permission error.
	GetTask(ctx context.Context, company, id string, only []string) (map[string]any, error)
	// UpdateTask applies $set/$unset/$addToSet/$pull operations and returns the matched count.
	UpdateTask(ctx context.Context, id string, ops map[string]map[string]any) (int, error)
	// ChangeTaskStatus updates the task only if it still has currentStatus and touches the project time.
	ChangeTaskStatus(ctx context.Context, id, projectID, currentStatus string, set map[string]any) (int, error)
	CreateTask(ctx context.Context, company, user string, fields map[string]any) (string, error)
	DeleteTask(ctx context.Context, id string) error
	ProjectForWrite(ctx context.Context, company, id string) (name string, found bool, err error)
	EnsureReportsProject(ctx context.Context, company, user, name string) (string, error)
	DeleteReportsProjectIfEmpty(ctx context.Context, projectID string) error
	MoveTask(ctx context.Context, company, user, taskID, projectID string, now time.Time) error
	ReportsProjectIDs(ctx context.Context, ids []any) ([]string, error)
	ProjectsWithChildren(ctx context.Context, ids []string) ([]string, error)
	GetReports(ctx context.Context, company string, params map[string]any, allowPublic bool) (docs []map[string]any, ret map[string]any, err error)
	GetTaskData(ctx context.Context, company string, params map[string]any, allowPublic, modelEvents bool) (docs []map[string]any, ret map[string]any, err error)
	Tags(ctx context.Context, company string) ([]string, error)
}

// EventsProvider returns the events part of reports.get_task_data.
type EventsProvider interface {
	// TaskEvents receives the validated request and returns the keys to merge into the response.
	TaskEvents(ctx context.Context, company string, taskIDs []string, request map[string]any) (map[string]any, error)
}

// Service implements the reports.* endpoints.
type Service struct {
	Repo   Repository
	Events EventsProvider
	Now    func() time.Time
}

func (s *Service) repo() (Repository, error) {
	if s.Repo == nil {
		return nil, org.DataError("database is not available")
	}
	return s.Repo, nil
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

type handlerFunc func(ctx context.Context, repo Repository, req *model.Request, company, user string) (any, error)

func (s *Service) handle(fn handlerFunc) model.Handler {
	return func(ctx context.Context, req *model.Request) *model.Response {
		if req.Identity == nil {
			return org.ErrorResponse(org.Unauthorized())
		}
		if req.Data == nil {
			req.Data = map[string]any{}
		}
		repo, err := s.repo()
		if err != nil {
			return org.ErrorResponse(err)
		}
		data, err := fn(ctx, repo, req, req.Identity.CompanyID, req.Identity.UserID)
		if err != nil {
			return org.ErrorResponse(err)
		}
		return model.OK(data)
	}
}

func invalidTaskID(company, id string) error {
	return org.NewError(400, 101, "invalid task id", "", "id", id, "company", company)
}

func invalidProjectID(id string) error {
	return org.NewError(400, 401, "invalid project id", "", "id", id)
}

// assertReport ports _assert_report: the task must exist, be writable and be a report.
func assertReport(ctx context.Context, repo Repository, company, id string, only []string) (map[string]any, error) {
	if len(only) > 0 {
		only = append(append([]string(nil), only...), "type")
	}
	task, err := repo.GetTask(ctx, company, id, only)
	if err != nil {
		return nil, err
	}
	if task == nil {
		return nil, invalidTaskID(company, id)
	}
	if t, _ := task["type"].(string); t != typeReport {
		return nil, org.NewError(400, 150, "passed task is not report", "", "id", id)
	}
	return task, nil
}

func str(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

// validateUpdateFields checks the optional report fields shared by create and update.
func validateReportFields(data map[string]any, nameRequired bool) error {
	name, present, err := org.OptString(data, "name")
	if err != nil {
		return err
	}
	if nameRequired && !present {
		return org.ValidationError("Field 'name' is required")
	}
	if present && len([]rune(name)) < minNameLength {
		return org.ValidationError(fmt.Sprintf("Field 'name' should be at least %d characters long", minNameLength))
	}
	for _, key := range []string{"comment", "report", "project"} {
		if _, _, err := org.OptString(data, key); err != nil {
			return err
		}
	}
	for _, key := range []string{"tags", "report_assets"} {
		if _, _, err := org.OptStringList(data, key); err != nil {
			return err
		}
	}
	return nil
}

// shorten ports textwrap.shorten(text, width=100).
func shorten(text string) string {
	words := strings.Fields(text)
	joined := strings.Join(words, " ")
	if len(joined) <= shortenWidth {
		return joined
	}
	out := ""
	for _, w := range words {
		next := w
		if out != "" {
			next = out + " " + w
		}
		if len(next)+len(shortenPlaceho) > shortenWidth {
			break
		}
		out = next
	}
	if out == "" {
		return strings.TrimSpace(shortenPlaceho)
	}
	return out + shortenPlaceho
}

// Update implements reports.update.
func (s *Service) Update(ctx context.Context, repo Repository, req *model.Request, company, user string) (any, error) {
	taskID, err := org.ReqString(req.Data, "task")
	if err != nil {
		return nil, err
	}
	if err := validateReportFields(req.Data, false); err != nil {
		return nil, err
	}
	task, err := assertReport(ctx, repo, company, taskID, []string{"status"})
	if err != nil {
		return nil, err
	}
	partial := map[string]any{}
	for _, f := range updateFields {
		if v, ok := req.Data[f]; ok {
			partial[f] = v
		}
	}
	if len(partial) == 0 {
		return map[string]any{"updated": 0}, nil
	}
	allowedForPublished := true
	for f := range partial {
		if f != "tags" && f != "name" && f != "comment" {
			allowedForPublished = false
		}
	}
	if status := str(task, "status"); status != statusCreated && !allowedForPublished {
		return nil, org.NewError(400, 110, "invalid task status", "", "expected", statusCreated, "status", status)
	}
	now := s.now()
	set := map[string]any{"last_change": now, "last_changed_by": user, "last_update": now}
	unset := map[string]any{}
	for f, v := range partial {
		if v == nil {
			unset[f] = 1
		} else {
			set[f] = v
		}
	}
	ops := map[string]map[string]any{"$set": set}
	if len(unset) > 0 {
		ops["$unset"] = unset
	}
	updated, err := repo.UpdateTask(ctx, taskID, ops)
	if err != nil {
		return nil, err
	}
	if updated == 0 {
		return map[string]any{"updated": 0}, nil
	}
	if tags, ok, _ := org.OptStringList(partial, "tags"); ok && len(tags) > 0 {
		sorted := append([]string(nil), tags...)
		sort.Strings(sorted)
		list := make([]any, len(sorted))
		for i, t := range sorted {
			list[i] = t
		}
		partial["tags"] = list
	}
	if report, ok := partial["report"].(string); ok && report != "" {
		partial["report"] = shorten(report)
	}
	return map[string]any{"updated": updated, "fields": partial}, nil
}

func (s *Service) ensureReportsProject(ctx context.Context, repo Repository, company, user, name string) (string, error) {
	return repo.EnsureReportsProject(ctx, company, user, name)
}

// Create implements reports.create.
func (s *Service) Create(ctx context.Context, repo Repository, req *model.Request, company, user string) (any, error) {
	if err := validateReportFields(req.Data, true); err != nil {
		return nil, err
	}
	name, _ := req.Data["name"].(string)
	projectName := ""
	if projectID, present, _ := org.OptString(req.Data, "project"); present && projectID != "" {
		n, found, err := repo.ProjectForWrite(ctx, company, projectID)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, invalidProjectID(projectID)
		}
		projectName = n
	}
	projectID, err := s.ensureReportsProject(ctx, repo, company, user, projectName)
	if err != nil {
		return nil, err
	}
	tags, _, _ := org.OptStringList(req.Data, "tags")
	fields := map[string]any{
		"project":     projectID,
		"name":        name,
		"tags":        tags,
		"type":        typeReport,
		"system_tags": []string{reportsTag, hiddenTag},
	}
	if comment, present, _ := org.OptString(req.Data, "comment"); present {
		fields["comment"] = comment
	}
	id, err := repo.CreateTask(ctx, company, user, fields)
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": id, "project_id": projectID}, nil
}

// Move implements reports.move.
func (s *Service) Move(ctx context.Context, repo Repository, req *model.Request, company, user string) (any, error) {
	taskID, err := org.ReqString(req.Data, "task")
	if err != nil {
		return nil, err
	}
	projectName, _, err := org.OptString(req.Data, "project_name")
	if err != nil {
		return nil, err
	}
	project, _, err := org.OptString(req.Data, "project")
	if err != nil {
		return nil, err
	}
	if _, hasProject := req.Data["project"]; !hasProject && projectName == "" {
		return nil, org.MissingRequiredFields("project or project_name is required")
	}
	task, err := assertReport(ctx, repo, company, taskID, []string{"project"})
	if err != nil {
		return nil, err
	}
	if projectName == "" && project != "" {
		n, found, err := repo.ProjectForWrite(ctx, company, project)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, invalidProjectID(project)
		}
		projectName = n
	}
	projectID, err := s.ensureReportsProject(ctx, repo, company, user, projectName)
	if err != nil {
		return nil, err
	}
	if err := repo.MoveTask(ctx, company, user, taskID, projectID, s.now()); err != nil {
		return nil, err
	}
	if old := str(task, "project"); old != "" {
		if err := repo.DeleteReportsProjectIfEmpty(ctx, old); err != nil {
			return nil, err
		}
	}
	return map[string]any{"project_id": projectID}, nil
}

// Publish implements reports.publish.
func (s *Service) Publish(ctx context.Context, repo Repository, req *model.Request, company, user string) (any, error) {
	taskID, err := org.ReqString(req.Data, "task")
	if err != nil {
		return nil, err
	}
	message := ""
	if m, present, err := org.OptString(req.Data, "message"); err != nil {
		return nil, err
	} else if present {
		message = m
	}
	task, err := assertReport(ctx, repo, company, taskID, nil)
	if err != nil {
		return nil, err
	}
	now := s.now()
	current := str(task, "status")
	set := map[string]any{
		"status": statusPublish, "status_reason": "", "status_message": message,
		"status_changed": now, "last_update": now, "last_change": now, "last_changed_by": user,
		"published": now,
	}
	updated, err := repo.ChangeTaskStatus(ctx, taskID, str(task, "project"), current, set)
	if err != nil {
		return nil, err
	}
	if updated == 0 {
		return nil, org.NewError(400, 121, "failed changing task status. probably someone changed it before you", "",
			"task_id", taskID, "current_status", current, "new_status", statusPublish)
	}
	fields := make(map[string]any, len(set))
	for k, v := range set {
		if t, ok := v.(time.Time); ok {
			v = store.Timestamp(t)
		}
		fields[k] = v
	}
	return map[string]any{"updated": updated, "fields": fields}, nil
}

func (s *Service) setArchived(ctx context.Context, repo Repository, req *model.Request, company, user string, archive bool) (any, error) {
	taskID, err := org.ReqString(req.Data, "task")
	if err != nil {
		return nil, err
	}
	message := ""
	if m, present, err := org.OptString(req.Data, "message"); err != nil {
		return nil, err
	} else if present {
		message = m
	}
	if _, err := assertReport(ctx, repo, company, taskID, nil); err != nil {
		return nil, err
	}
	ops := map[string]map[string]any{"$set": {
		"status_message": message, "status_reason": "", "last_change": s.now(), "last_changed_by": user,
	}}
	key := "unarchived"
	if archive {
		ops["$addToSet"] = map[string]any{"system_tags": archivedTag}
		key = "archived"
	} else {
		ops["$pull"] = map[string]any{"system_tags": archivedTag}
	}
	n, err := repo.UpdateTask(ctx, taskID, ops)
	if err != nil {
		return nil, err
	}
	return map[string]any{key: n}, nil
}

// Archive implements reports.archive.
func (s *Service) Archive(ctx context.Context, repo Repository, req *model.Request, company, user string) (any, error) {
	return s.setArchived(ctx, repo, req, company, user, true)
}

// Unarchive implements reports.unarchive.
func (s *Service) Unarchive(ctx context.Context, repo Repository, req *model.Request, company, user string) (any, error) {
	return s.setArchived(ctx, repo, req, company, user, false)
}

// Delete implements reports.delete. The Python code loads only the project field, so its status
// check always sees the default "created" status and never rejects; the same outcome is kept here.
func (s *Service) Delete(ctx context.Context, repo Repository, req *model.Request, company, _ string) (any, error) {
	taskID, err := org.ReqString(req.Data, "task")
	if err != nil {
		return nil, err
	}
	if _, err := org.OptBool(req.Data, "force", false); err != nil {
		return nil, err
	}
	task, err := assertReport(ctx, repo, company, taskID, []string{"project"})
	if err != nil {
		return nil, err
	}
	if err := repo.DeleteTask(ctx, taskID); err != nil {
		return nil, err
	}
	if project := str(task, "project"); project != "" {
		if err := repo.DeleteReportsProjectIfEmpty(ctx, project); err != nil {
			return nil, err
		}
	}
	return map[string]any{"deleted": 1}, nil
}

// GetTags implements reports.get_tags.
func (s *Service) GetTags(ctx context.Context, repo Repository, _ *model.Request, company, _ string) (any, error) {
	tags, err := repo.Tags(ctx, company)
	if err != nil {
		return nil, err
	}
	sorted := append([]string{}, tags...)
	sort.Strings(sorted)
	return map[string]any{"tags": sorted}, nil
}

// processIncludeSubprojects ports services.utils.process_include_subprojects.
func processIncludeSubprojects(ctx context.Context, repo Repository, data map[string]any) error {
	include, _ := data["include_subprojects"].(bool)
	delete(data, "include_subprojects")
	ids := projectIDList(data["project"])
	if len(ids) == 0 || !include {
		return nil
	}
	all, err := repo.ProjectsWithChildren(ctx, ids)
	if err != nil {
		return err
	}
	list := make([]any, len(all))
	for i, id := range all {
		list[i] = id
	}
	data["project"] = list
	return nil
}

func projectIDList(v any) []string {
	switch t := v.(type) {
	case string:
		if t == "" {
			return nil
		}
		return []string{t}
	case []any:
		var out []string
		for _, x := range t {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// GetAllEx implements reports.get_all_ex.
func (s *Service) GetAllEx(ctx context.Context, repo Repository, req *model.Request, company, _ string) (any, error) {
	allowPublic, err := org.OptBool(req.Data, "allow_public", true)
	if err != nil {
		return nil, err
	}
	data := org.CopyMap(req.Data)
	data["type"] = typeReport
	if err := processIncludeSubprojects(ctx, repo, data); err != nil {
		return nil, err
	}
	if v, ok := data["project"]; ok {
		var ids []any
		if list, isList := v.([]any); isList {
			ids = list
		} else {
			ids = []any{v}
		}
		projectIDs, err := repo.ReportsProjectIDs(ctx, ids)
		if err != nil {
			return nil, err
		}
		if len(projectIDs) == 0 {
			return map[string]any{"tasks": []any{}}, nil
		}
		list := make([]any, len(projectIDs))
		for i, id := range projectIDs {
			list[i] = id
		}
		data["project"] = list
	}
	docs, ret, err := repo.GetReports(ctx, company, data, allowPublic)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"tasks": nonNilDocs(docs)}
	for k, v := range ret {
		out[k] = v
	}
	return out, nil
}

func nonNilDocs(docs []map[string]any) []map[string]any {
	if docs == nil {
		return []map[string]any{}
	}
	return docs
}

// validateEventsRequest checks the embedded events request objects of get_task_data.
func validateEventsRequest(data map[string]any) (needEvents bool, err error) {
	for _, key := range []string{"debug_images", "plots", "scalar_metrics_iter_histogram", "single_value_metrics"} {
		m, present, err := org.OptMap(data, key)
		if err != nil {
			return false, err
		}
		if !present {
			continue
		}
		needEvents = true
		if key == "single_value_metrics" {
			continue
		}
		if iters, ok, err := org.OptInt(m, "iters"); err != nil {
			return false, err
		} else if ok && iters < 1 {
			return false, org.ValidationError("Field 'iters' should be at least 1")
		}
		if metrics, ok := m["metrics"].([]any); ok {
			for _, item := range metrics {
				mv, isMap := item.(map[string]any)
				if !isMap {
					return false, org.ValidationError("Field 'metrics' items should be objects")
				}
				if _, err := org.ReqString(mv, "metric"); err != nil {
					return false, err
				}
				if _, _, err := org.OptStringList(mv, "variants"); err != nil {
					return false, err
				}
			}
		} else if m["metrics"] != nil {
			return false, org.ValidationError("Field 'metrics' should be a list")
		}
		if key == "scalar_metrics_iter_histogram" {
			if samples, ok, err := org.OptInt(m, "samples"); err != nil {
				return false, err
			} else if ok && (samples < 1 || samples > 6000) {
				return false, org.ValidationError("Field 'samples' should be between 1 and 6000")
			}
		}
	}
	return needEvents, nil
}

// GetTaskData implements reports.get_task_data.
func (s *Service) GetTaskData(ctx context.Context, repo Repository, req *model.Request, company, _ string) (any, error) {
	allowPublic, err := org.OptBool(req.Data, "allow_public", true)
	if err != nil {
		return nil, err
	}
	modelEvents, err := org.OptBool(req.Data, "model_events", false)
	if err != nil {
		return nil, err
	}
	needEvents, err := validateEventsRequest(req.Data)
	if err != nil {
		return nil, err
	}
	data := org.CopyMap(req.Data)
	if err := processIncludeSubprojects(ctx, repo, data); err != nil {
		return nil, err
	}
	docs, ret, err := repo.GetTaskData(ctx, company, data, allowPublic, modelEvents)
	if err != nil {
		return nil, err
	}
	res := map[string]any{"tasks": nonNilDocs(docs)}
	for k, v := range ret {
		res[k] = v
	}
	if !needEvents {
		return res, nil
	}
	if s.Events == nil {
		return nil, org.DataError("events backend is not available")
	}
	ids := make([]string, 0, len(docs))
	for _, d := range docs {
		if id, ok := d["id"].(string); ok {
			ids = append(ids, id)
		}
	}
	events, err := s.Events.TaskEvents(ctx, company, ids, req.Data)
	if err != nil {
		return nil, err
	}
	for k, v := range events {
		res[k] = v
	}
	return res, nil
}
