package project

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/application/project/domain"
	mongoproject "github.com/clearml/clearml-server/internal/infrastructure/mongo/project"
	"github.com/clearml/clearml-server/internal/model"
	elasticsearch "github.com/elastic/go-elasticsearch/v8"
)

// NewRegistration returns the registration of the projects.* endpoints.
func NewRegistration() model.Registration {
	return model.Registration{Register: Register}
}

// NewRegistrationWithServices wires external event cleanup and URL scheduling.
func NewRegistrationWithServices(cleaner domain.ContentCleaner, scheduler domain.URLScheduler) model.Registration {
	return model.Registration{Register: func(registry model.Registry, deps model.Dependencies) error {
		return register(registry, deps, cleaner, scheduler)
	}}
}

// Register wires the service to the configured databases and registers the endpoints.
func Register(registry model.Registry, deps model.Dependencies) error {
	return register(registry, deps, nil, nil)
}

func register(registry model.Registry, deps model.Dependencies, cleaner domain.ContentCleaner, scheduler domain.URLScheduler) error {
	var opts []Option
	var repo domain.Repository
	if deps.Mongo != nil {
		repo = mongoproject.New(deps.Mongo, deps.Config.Mongo.BackendURI)
	}
	if deps.Redis != nil {
		opts = append(opts, WithKV(redisKV{client: deps.Redis}))
	}
	if cleaner != nil {
		opts = append(opts, WithCleaner(cleaner))
	} else if deps.Elastic != nil {
		opts = append(opts, WithCleaner(elasticCleaner{client: deps.Elastic}))
	}
	if scheduler != nil {
		opts = append(opts, WithURLScheduler(scheduler))
	}
	if deps.Now != nil {
		opts = append(opts, WithClock(deps.Now))
	}
	return NewService(repo, opts...).Register(registry)
}

// Register registers the endpoints of the service.
func (s *Service) Register(registry model.Registry) error {
	v := func(major, minor int) model.Version { return model.Version{Major: major, Minor: minor} }
	endpoints := []struct {
		name    string
		min     model.Version
		h       handler
		useWrap bool
		intern  bool
	}{
		{"projects.get_by_id", v(1, 0), s.getByIDHandler, true, false},
		{"projects.get_all_ex", v(1, 0), s.getAllEx, true, true},
		{"projects.get_all", v(1, 0), s.getAll, true, false},
		{"projects.create", v(1, 0), s.create, true, false},
		{"projects.update", v(1, 0), s.update, true, false},
		{"projects.move", v(1, 0), s.move, true, false},
		{"projects.merge", v(1, 0), s.merge, true, false},
		{"projects.validate_delete", v(1, 0), s.validateDelete, true, false},
		{"projects.delete", v(1, 0), s.deleteProject, true, false},
		{"projects.get_unique_metric_variants", v(1, 0), s.getUniqueMetricVariants, true, false},
		{"projects.get_model_metadata_keys", v(1, 0), s.getModelMetadataKeys, true, false},
		{"projects.get_model_metadata_values", v(1, 0), s.getModelMetadataValues, true, false},
		{"projects.get_hyper_parameters", v(2, 9), s.getHyperParameters, true, false},
		{"projects.get_hyperparam_values", v(2, 13), s.getHyperparamValues, true, false},
		{"projects.get_project_tags", v(1, 0), s.getProjectTags, true, false},
		{"projects.get_task_tags", v(2, 8), s.entityTags(domain.KindTask, "Task"), true, false},
		{"projects.get_model_tags", v(2, 8), s.entityTags(domain.KindModel, "Model"), true, false},
		{"projects.make_public", v(2, 9), s.setPublic(true), true, false},
		{"projects.make_private", v(2, 9), s.setPublic(false), true, false},
		{"projects.get_task_parents", v(2, 12), s.getTaskParents, true, false},
		{"projects.get_user_names", v(1, 0), s.getUserNames, true, false},
	}
	for _, e := range endpoints {
		if err := registry.Register(model.Endpoint{
			Name: e.name, MinVersion: e.min, Authorize: true, Internal: e.intern, Handler: s.wrap(e.h),
		}); err != nil {
			return err
		}
	}
	return nil
}

// elasticCleaner deletes task and model events from the events indices.
type elasticCleaner struct{ client *elasticsearch.Client }

func (c elasticCleaner) DeleteEvents(ctx context.Context, company string, ids []string, _ bool) error {
	index := "events-*-" + strings.ToLower(company)
	for start := 0; start < len(ids); start += 100 {
		end := start + 100
		if end > len(ids) {
			end = len(ids)
		}
		body, _ := json.Marshal(map[string]any{"query": map[string]any{"terms": map[string]any{"task": ids[start:end]}}})
		res, err := c.client.DeleteByQuery([]string{index}, bytes.NewReader(body),
			c.client.DeleteByQuery.WithContext(ctx),
			c.client.DeleteByQuery.WithConflicts("proceed"),
			c.client.DeleteByQuery.WithIgnoreUnavailable(true),
			c.client.DeleteByQuery.WithAllowNoIndices(true),
			c.client.DeleteByQuery.WithWaitForCompletion(false),
		)
		if err != nil {
			return err
		}
		_ = res.Body.Close()
		if res.IsError() {
			return fmt.Errorf("delete events: %s", res.Status())
		}
	}
	return nil
}

var _ = time.Second
