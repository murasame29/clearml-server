package project

import (
	"context"
	"errors"
	"maps"
	"strings"

	"github.com/clearml/clearml-server/internal/application/project/domain"
	"github.com/clearml/clearml-server/internal/model"
)

const deletedModelTombstone = "__DELETED__"

// childProjectIDs returns the project tree ids and the pipeline and dataset projects among them.
func (s *Service) childProjectIDs(ctx context.Context, projectID string) (all, pipelines, datasets []string, err error) {
	if all, err = s.idsWithChildren(ctx, []string{projectID}); err != nil {
		return
	}
	pick := func(tag, basename string) ([]string, error) {
		vals, err := s.repo.Distinct(ctx, domain.KindProject, domain.AndOf(inCond("id", all), inCond("system_tags", []string{tag}),
			domain.Field{Name: "basename", Op: domain.OpNe, Value: basename}), "id")
		return anyStrings(vals), err
	}
	if pipelines, err = pick(pipelineTag, pipelinesProject); err != nil {
		return
	}
	datasets, err = pick(datasetTag, datasetsProjectName)
	return
}

func subtract(items []string, remove ...[]string) []string {
	skip := map[string]bool{}
	for _, r := range remove {
		for _, i := range r {
			skip[i] = true
		}
	}
	var out []string
	for _, i := range items {
		if !skip[i] {
			out = append(out, i)
		}
	}
	return out
}

func (s *Service) activeControllers(pipelines []string) domain.Cond {
	return domain.AndOf(inCond("project", pipelines), eqCond("type", "controller"), ninCond("system_tags", archivedTag))
}

func (s *Service) validateDelete(ctx context.Context, req *model.Request) (any, error) {
	company := req.Identity.CompanyID
	r := newReader(req.Data)
	r.requireModel("project")
	id := r.str("project")
	if r.err != nil {
		return nil, r.err
	}
	project, err := s.getForWriting(ctx, company, id, "id", "path", "system_tags", "company")
	if err != nil {
		return nil, err
	}
	if project == nil {
		return nil, errInvalidProjectID(id)
	}
	all, pipelines, datasets, err := s.childProjectIDs(ctx, id)
	if err != nil {
		return nil, err
	}
	ret := map[string]any{"pipelines": 0, "datasets": 0}
	if len(pipelines) > 0 {
		vals, err := s.repo.Distinct(ctx, domain.KindTask, s.activeControllers(pipelines), "project")
		if err != nil {
			return nil, err
		}
		ret["pipelines"] = len(vals)
	}
	if len(datasets) > 0 {
		vals, err := s.repo.Distinct(ctx, domain.KindTask, domain.AndOf(inCond("project", datasets), ninCond("system_tags", archivedTag)), "project")
		if err != nil {
			return nil, err
		}
		ret["datasets"] = len(vals)
	}
	regular := subtract(all, pipelines, datasets)
	counts := map[string]any{"tasks": 0, "non_archived_tasks": 0, "models": 0, "non_archived_models": 0, "reports": 0, "non_archived_reports": 0}
	if len(regular) > 0 {
		in := inCond("project", regular)
		nonArchived := ninCond("system_tags", archivedTag)
		reports := inCond("system_tags", []string{reportsTag})
		count := func(kind domain.Kind, conds ...domain.Cond) (int64, error) {
			return s.repo.Count(ctx, kind, domain.AndOf(conds...))
		}
		var e error
		get := func(key string, kind domain.Kind, conds ...domain.Cond) {
			if e != nil {
				return
			}
			var n int64
			if n, e = count(kind, conds...); e == nil {
				counts[key] = n
			}
		}
		get("tasks", domain.KindTask, in, ninCond("system_tags", reportsTag))
		get("non_archived_tasks", domain.KindTask, in, ninCond("system_tags", reportsTag), nonArchived)
		get("models", domain.KindModel, in)
		get("non_archived_models", domain.KindModel, in, nonArchived)
		get("reports", domain.KindTask, in, reports)
		get("non_archived_reports", domain.KindTask, in, reports, nonArchived)
		if e != nil {
			return nil, e
		}
	}
	maps.Copy(ret, counts)
	return ret, nil
}

func (s *Service) deleteProject(ctx context.Context, req *model.Request) (any, error) {
	company, user := req.Identity.CompanyID, req.Identity.UserID
	r := newReader(req.Data)
	r.requireModel("project")
	id := r.str("project")
	force := r.boolean("force", false)
	deleteContents := r.boolean("delete_contents", false)
	deleteExternalArtifacts := r.boolean("delete_external_artifacts", true)
	if r.err != nil {
		return nil, r.err
	}
	project, err := s.getForWriting(ctx, company, id, "id", "path", "system_tags", "company")
	if err != nil {
		return nil, err
	}
	if project == nil {
		return nil, errInvalidProjectID(id)
	}
	all, pipelines, datasets, err := s.childProjectIDs(ctx, id)
	if err != nil {
		return nil, err
	}
	if !force {
		if err := s.checkDeletable(ctx, id, all, pipelines, datasets); err != nil {
			return nil, err
		}
	}
	res := map[string]any{"deleted": int64(0), "disassociated_tasks": int64(0), "deleted_models": int64(0), "deleted_tasks": int64(0), "urls": nil}
	if !deleteContents {
		for _, kind := range []domain.Kind{domain.KindTask, domain.KindModel} {
			n, err := s.repo.Update(ctx, kind, inCond("project", all), domain.Update{Unset: []string{"project"}})
			if err != nil {
				return nil, err
			}
			if kind == domain.KindTask {
				res["disassociated_tasks"] = n
			}
		}
	} else {
		deletedModels, modelURLs, modelEventURLs, err := s.deleteModels(ctx, company, user, all)
		if err != nil {
			return nil, err
		}
		deletedTasks, artifactURLs, taskEventURLs, err := s.deleteTasks(ctx, company, user, all)
		if err != nil {
			return nil, err
		}
		eventURLs := uniqueStrings(append(modelEventURLs, taskEventURLs...))
		if deleteExternalArtifacts && s.scheduler != nil {
			urls := uniqueStrings(append(append(append([]string{}, modelURLs...), artifactURLs...), eventURLs...))
			if len(urls) > 0 {
				scheduled, err := s.scheduler.Schedule(ctx, company, user, id, urls, true)
				if err != nil {
					return nil, err
				}
				modelURLs = append([]string{}, subtract(modelURLs, scheduled)...)
				artifactURLs = append([]string{}, subtract(artifactURLs, scheduled)...)
			}
		}
		res["deleted_models"], res["deleted_tasks"] = deletedModels, deletedTasks
		res["urls"] = map[string]any{
			"model_urls":    modelURLs,
			"artifact_urls": artifactURLs,
			"event_urls":    []any{},
		}
	}
	affected := append(append([]string(nil), all...), strs(project, "path")...)
	deleted, err := s.repo.Delete(ctx, domain.KindProject, inCond("id", all))
	if err != nil {
		return nil, err
	}
	res["deleted"] = deleted
	s.resetCachedTags(ctx, company, affected)
	return res, nil
}

func (s *Service) checkDeletable(ctx context.Context, id string, all, pipelines, datasets []string) error {
	if len(pipelines) > 0 {
		n, err := s.repo.Count(ctx, domain.KindTask, s.activeControllers(pipelines))
		if err != nil {
			return err
		}
		if n > 0 {
			return newErr(bad, 413, "project has associated pipelines with active controllers", "id", id).
				withExtra("please archive all the controllers or use force=true")
		}
	}
	if len(datasets) > 0 {
		n, err := s.repo.Count(ctx, domain.KindTask, domain.AndOf(inCond("project", datasets), ninCond("system_tags", archivedTag)))
		if err != nil {
			return err
		}
		if n > 0 {
			return newErr(bad, 406, "project has associated non-empty datasets", "id", id).
				withExtra("please delete all the dataset versions or use force=true")
		}
	}
	regular := subtract(all, pipelines, datasets)
	if len(regular) == 0 {
		return nil
	}
	for _, c := range []struct {
		kind domain.Kind
		code int
		msg  string
	}{{domain.KindTask, 402, "project has associated tasks"}, {domain.KindModel, 405, "project has associated models"}} {
		n, err := s.repo.Count(ctx, c.kind, domain.AndOf(inCond("project", regular), ninCond("system_tags", archivedTag)))
		if err != nil {
			return err
		}
		if n > 0 {
			return newErr(bad, c.code, c.msg, "id", id).withExtra("use force=true")
		}
	}
	return nil
}

var errNoCleaner = errors.New("events cleaner is not configured")

func (s *Service) deleteEvents(ctx context.Context, company string, ids []string, isModel bool) error {
	if s.cleaner == nil {
		return errNoCleaner
	}
	return s.cleaner.DeleteEvents(ctx, company, ids, isModel)
}

func (s *Service) collectEventURLs(ctx context.Context, company string, ids []string, isModel bool) ([]string, error) {
	if s.cleaner == nil {
		return nil, errNoCleaner
	}
	var urls []string
	if collector, ok := s.cleaner.(domain.URLEventCollector); ok {
		collected, err := collector.CollectURLs(ctx, company, ids)
		if err != nil {
			return nil, err
		}
		urls = collected
	}
	if err := s.cleaner.DeleteEvents(ctx, company, ids, isModel); err != nil {
		return nil, err
	}
	return uniqueStrings(urls), nil
}

func (s *Service) deleteModels(ctx context.Context, company, user string, projects []string) (int64, []string, []string, error) {
	models, err := s.repo.Find(ctx, domain.KindModel, domain.FindQuery{
		Cond: inCond("project", projects), Include: []string{"id", "task", "uri"},
	})
	if err != nil || len(models) == 0 {
		return 0, []string{}, []string{}, err
	}
	ids := uniqueStrings(idsOf(models))
	var taskIDs, urls []string
	for _, m := range models {
		if t := str(m, "task"); t != "" {
			taskIDs = append(taskIDs, t)
		}
		if u := str(m, "uri"); u != "" {
			urls = append(urls, u)
		}
	}
	err = s.repo.DetachDeletedModels(ctx, domain.DetachModelsParams{
		Projects: projects, ModelIDs: ids, TaskIDs: uniqueStrings(taskIDs), User: user, Tombstone: deletedModelTombstone,
	})
	if err != nil {
		return 0, nil, nil, err
	}
	eventURLs, err := s.collectEventURLs(ctx, company, ids, true)
	if err != nil {
		return 0, nil, nil, err
	}
	n, err := s.repo.Delete(ctx, domain.KindModel, inCond("project", projects))
	return n, uniqueStrings(urls), eventURLs, err
}

func (s *Service) deleteTasks(ctx context.Context, company, user string, projects []string) (int64, []string, []string, error) {
	tasks, err := s.repo.Find(ctx, domain.KindTask, domain.FindQuery{
		Cond: inCond("project", projects), Include: []string{"id", "execution"},
	})
	if err != nil || len(tasks) == 0 {
		return 0, []string{}, []string{}, err
	}
	ids := uniqueStrings(idsOf(tasks))
	outside := domain.Field{Name: "project", Op: domain.OpNin, Value: toAny(projects)}
	meta := map[string]any{"last_changed_by": user}
	if _, err := s.repo.Update(ctx, domain.KindTask, domain.AndOf(inCond("parent", ids), outside),
		domain.Update{Set: meta, Unset: []string{"parent"}, Now: []string{"last_change"}}); err != nil {
		return 0, nil, nil, err
	}
	if _, err := s.repo.Update(ctx, domain.KindModel, domain.AndOf(inCond("task", ids), outside),
		domain.Update{Set: meta, Unset: []string{"task"}, Now: []string{"last_change"}}); err != nil {
		return 0, nil, nil, err
	}
	var urls []string
	for _, t := range tasks {
		exec, _ := t["execution"].(map[string]any)
		artifacts, _ := exec["artifacts"].(map[string]any)
		for _, a := range artifacts {
			am, _ := a.(map[string]any)
			if uri := str(am, "uri"); uri != "" && str(am, "mode") == "output" {
				urls = append(urls, uri)
			}
		}
	}
	eventURLs, err := s.collectEventURLs(ctx, company, ids, false)
	if err != nil {
		return 0, nil, nil, err
	}
	n, err := s.repo.Delete(ctx, domain.KindTask, inCond("project", projects))
	return n, uniqueStrings(urls), eventURLs, err
}

var _ = strings.TrimSpace
