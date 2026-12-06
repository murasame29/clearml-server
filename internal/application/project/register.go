package project

import (
	"github.com/clearml/clearml-server/internal/application/project/domain"
	"github.com/clearml/clearml-server/internal/model"
)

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
