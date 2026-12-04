package organization

import (
	"github.com/clearml/clearml-server/internal/model"

	store "github.com/clearml/clearml-server/internal/infrastructure/mongo/organization"
)

// NewRegistration returns the organization.* registration.
func NewRegistration() model.Registration {
	return model.Registration{Register: Register}
}

// Register wires the organization.* endpoints; handlers need a Mongo client at call time.
func Register(registry model.Registry, deps model.Dependencies) error {
	var repo Repository
	var kv KV
	if deps.Mongo != nil {
		r := store.NewRepository(deps.Mongo, deps.Redis, deps.Now)
		repo, kv = r, r
	}
	return RegisterService(registry, NewService(repo, kv, DefaultConfig()))
}

func v(minor int) model.Version { return model.Version{Major: 2, Minor: minor} }

// RegisterService registers every organization.* endpoint version using the given service.
func RegisterService(registry model.Registry, s *Service) error {
	endpoints := []struct {
		name     string
		versions []model.Version
		fn       func(*Service) model.Handler
	}{
		{"organization.get_tags", []model.Version{v(8)}, func(s *Service) model.Handler { return s.handle(s.GetTags) }},
		{"organization.get_user_companies", []model.Version{v(12)}, func(s *Service) model.Handler { return s.handle(s.GetUserCompanies) }},
		{"organization.get_entities_count", []model.Version{v(20), v(22), v(23), v(33), v(34)},
			func(s *Service) model.Handler { return s.handle(s.GetEntitiesCount) }},
		{"organization.prepare_download_for_get_all", []model.Version{v(26)},
			func(s *Service) model.Handler { return s.handle(s.PrepareDownloadForGetAll) }},
		{"organization.download_for_get_all", []model.Version{v(26)},
			func(s *Service) model.Handler { return s.handle(s.DownloadForGetAll) }},
		{"organization.get_project_workloads", []model.Version{v(34)},
			func(s *Service) model.Handler { return s.handle(s.GetProjectWorkloads) }},
	}
	for _, e := range endpoints {
		for _, ver := range e.versions {
			if err := registry.Register(model.Endpoint{
				Name: e.name, MinVersion: ver, Handler: e.fn(s), Authorize: true,
			}); err != nil {
				return err
			}
		}
	}
	return nil
}
