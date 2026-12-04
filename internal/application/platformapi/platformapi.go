// Package platformapi registers the login, server, storage, serving, workers and pipelines endpoints.
package platformapi

import (
	"github.com/clearml/clearml-server/internal/application/platformapi/login"
	"github.com/clearml/clearml-server/internal/application/platformapi/pipelines"
	"github.com/clearml/clearml-server/internal/application/platformapi/port"
	"github.com/clearml/clearml-server/internal/application/platformapi/server"
	"github.com/clearml/clearml-server/internal/application/platformapi/serving"
	"github.com/clearml/clearml-server/internal/application/platformapi/storage"
	"github.com/clearml/clearml-server/internal/application/platformapi/workers"
	"github.com/clearml/clearml-server/internal/model"
)

func NewRegistration() model.Registration { return NewRegistrationWithTasks(nil) }

// NewRegistrationWithTasks registers platform APIs with pipeline task operations.
func NewRegistrationWithTasks(tasks port.TaskOperations) model.Registration {
	return model.Registration{Register: func(registry model.Registry, deps model.Dependencies) error {
		for _, register := range []model.RegisterFunc{
			login.Register, server.Register, storage.Register, serving.Register, workers.Register,
		} {
			if err := register(registry, deps); err != nil {
				return err
			}
		}
		return pipelines.NewRegistrationWith(tasks).Register(registry, deps)
	}}
}

// Register registers every platform API subpackage.
func Register(registry model.Registry, deps model.Dependencies) error {
	return NewRegistration().Register(registry, deps)
}
