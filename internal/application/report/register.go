package report

import (
	"github.com/clearml/clearml-server/internal/model"

	store "github.com/clearml/clearml-server/internal/infrastructure/mongo/report"
)

// NewRegistration returns the reports.* registration without an events backend.
func NewRegistration() model.Registration {
	return model.Registration{Register: Register}
}

// NewRegistrationWithEvents returns a registration that serves get_task_data events from the provider.
func NewRegistrationWithEvents(events EventsProvider) model.Registration {
	return model.Registration{Register: func(registry model.Registry, deps model.Dependencies) error {
		return register(registry, deps, events)
	}}
}

// Register wires the reports.* endpoints; handlers need a Mongo client at call time.
func Register(registry model.Registry, deps model.Dependencies) error {
	return register(registry, deps, nil)
}

func register(registry model.Registry, deps model.Dependencies, events EventsProvider) error {
	s := &Service{Events: events, Now: deps.Now}
	if deps.Mongo != nil {
		s.Repo = store.NewRepository(deps.Mongo, deps.Redis, deps.Now)
	}
	return RegisterService(registry, s)
}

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
