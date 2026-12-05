package queue

import (
	"net/url"
	"strings"

	"github.com/clearml/clearml-server/internal/model"
)

const defaultDatabase = "backend"

func NewRegistration() model.Registration {
	return model.Registration{Register: Register}
}

// Register wires the adapters available in deps and registers every queues.* endpoint.
// Missing clients leave the matching repository nil; handlers then fail at call time.
func Register(registry model.Registry, deps model.Dependencies) error {
	svc := NewService(deps)
	for _, ep := range svc.Endpoints() {
		if err := registry.Register(ep); err != nil {
			return err
		}
	}
	return nil
}

// NewService builds a Service from the shared dependencies.
func NewService(deps model.Dependencies) *Service {
	return &Service{Now: deps.Now, Logger: deps.Logger}
}

// DatabaseName extracts the Mongo database name from a backend URI.
func DatabaseName(uri string) string {
	return databaseName(uri)
}

func databaseName(uri string) string {
	u, err := url.Parse(uri)
	if err != nil {
		return defaultDatabase
	}
	if name := strings.Trim(u.Path, "/"); name != "" {
		return name
	}
	return defaultDatabase
}
