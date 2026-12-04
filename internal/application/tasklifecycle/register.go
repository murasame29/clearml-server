package tasklifecycle

import (
	"fmt"
	"strconv"
	"strings"

	mongorepo "github.com/clearml/clearml-server/internal/infrastructure/mongo/tasklifecycle"
	"github.com/clearml/clearml-server/internal/model"
)

// endpointVersions lists the schema versions of each endpoint (schema/services/tasks.conf).
var endpointVersions = []struct {
	name     string
	versions []string
}{
	{"tasks.stop", []string{"2.1", "2.30"}},
	{"tasks.stop_many", []string{"2.13", "2.30"}},
	{"tasks.stopped", []string{"2.1"}},
	{"tasks.started", []string{"2.1"}},
	{"tasks.failed", []string{"2.1"}},
	{"tasks.close", []string{"2.1"}},
	{"tasks.enqueue", []string{"1.5", "2.19", "2.22", "2.31"}},
	{"tasks.enqueue_many", []string{"2.13", "2.19", "2.22"}},
	{"tasks.dequeue", []string{"1.5", "2.25", "2.26"}},
	{"tasks.dequeue_many", []string{"2.13", "2.25", "2.26"}},
	{"tasks.reset", []string{"2.1", "2.13", "2.21"}},
	{"tasks.reset_many", []string{"2.13", "2.21"}},
	{"tasks.completed", []string{"2.2", "2.20"}},
	{"tasks.ping", []string{"2.1"}},
}

// NewRegistration returns the registration of the task lifecycle endpoints.
func NewRegistration() model.Registration {
	return model.Registration{Register: Register}
}

// NewRegistrationWithServices builds the registration with external collaborators.
func NewRegistrationWithServices(events EventService, workers WorkerService, metrics QueueMetrics) model.Registration {
	return model.Registration{Register: func(registry model.Registry, deps model.Dependencies) error {
		d := buildDeps(deps)
		d.Events = events
		d.Workers = workers
		d.Metrics = metrics
		return NewService(d).register(registry)
	}}
}

// Register registers the endpoints. Repositories are built from deps.Mongo when it is set.
func Register(registry model.Registry, deps model.Dependencies) error {
	svc := NewService(buildDeps(deps))
	return svc.register(registry)
}

func buildDeps(deps model.Dependencies) Deps {
	d := Deps{Config: DefaultConfig(), Clock: deps.Now, Logger: deps.Logger}
	if deps.Mongo != nil {
		repos := mongorepo.NewRepositories(deps.Mongo)
		d.Tasks, d.Queues, d.Models, d.Projects, d.URLs = repos.Tasks, repos.Queues, repos.Models, repos.Projects, repos.URLs
	}
	return d
}

func (s *Service) register(registry model.Registry) error {
	handlers := map[string]endpointFunc{
		"tasks.stop":         s.stopHandler,
		"tasks.stop_many":    s.stopManyHandler,
		"tasks.stopped":      s.simpleHandler(s.Stopped),
		"tasks.started":      s.startedHandler,
		"tasks.failed":       s.simpleHandler(s.Failed),
		"tasks.close":        s.simpleHandler(s.Close),
		"tasks.enqueue":      s.enqueueHandler,
		"tasks.enqueue_many": s.enqueueManyHandler,
		"tasks.dequeue":      s.dequeueHandler,
		"tasks.dequeue_many": s.dequeueManyHandler,
		"tasks.reset":        s.resetHandler,
		"tasks.reset_many":   s.resetManyHandler,
		"tasks.completed":    s.completedHandler,
		"tasks.ping":         s.pingHandler,
	}
	for _, ep := range endpointVersions {
		for _, v := range ep.versions {
			version, err := parseVersion(v)
			if err != nil {
				return err
			}
			err = registry.Register(model.Endpoint{
				Name:       ep.name,
				MinVersion: version,
				Handler:    s.handler(handlers[ep.name]),
				Authorize:  true,
			})
			if err != nil {
				return fmt.Errorf("register %s %s: %w", ep.name, v, err)
			}
		}
	}
	return nil
}

func parseVersion(v string) (model.Version, error) {
	major, minor, ok := strings.Cut(v, ".")
	if !ok {
		return model.Version{}, fmt.Errorf("invalid version %q", v)
	}
	maj, err1 := strconv.Atoi(major)
	min, err2 := strconv.Atoi(minor)
	if err1 != nil || err2 != nil {
		return model.Version{}, fmt.Errorf("invalid version %q", v)
	}
	return model.Version{Major: maj, Minor: min}, nil
}
