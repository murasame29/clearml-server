package report

import (
	"github.com/clearml/clearml-server/internal/model"
)

func v(minor int) model.Version { return model.Version{Major: 2, Minor: minor} }

// RegisterService registers every reports.* endpoint version using the given service.
func RegisterService(registry model.Registry, s *Service) error {
	endpoints := []struct {
		name     string
		versions []model.Version
		fn       handlerFunc
	}{
		{"reports.create", []model.Version{v(23), v(24)}, s.Create},
		{"reports.update", []model.Version{v(23), v(24)}, s.Update},
		{"reports.move", []model.Version{v(23)}, s.Move},
		{"reports.publish", []model.Version{v(23)}, s.Publish},
		{"reports.archive", []model.Version{v(23)}, s.Archive},
		{"reports.unarchive", []model.Version{v(23)}, s.Unarchive},
		{"reports.delete", []model.Version{v(23)}, s.Delete},
		{"reports.get_task_data", []model.Version{v(23), v(25), v(26)}, s.GetTaskData},
		{"reports.get_all_ex", []model.Version{v(23), v(26), v(27)}, s.GetAllEx},
		{"reports.get_tags", []model.Version{v(23)}, s.GetTags},
	}
	for _, e := range endpoints {
		for _, ver := range e.versions {
			if err := registry.Register(model.Endpoint{
				Name: e.name, MinVersion: ver, Handler: s.handle(e.fn), Authorize: true,
			}); err != nil {
				return err
			}
		}
	}
	return nil
}
