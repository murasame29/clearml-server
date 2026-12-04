package registry

import (
	"fmt"
	"sort"
	"sync"

	"github.com/clearml/clearml-server/internal/model"
)

type Registry struct {
	mu        sync.RWMutex
	endpoints map[string][]model.Endpoint
}

func New() *Registry {
	return &Registry{endpoints: make(map[string][]model.Endpoint)}
}

func (r *Registry) Register(endpoint model.Endpoint) error {
	if endpoint.Name == "" || endpoint.Handler == nil {
		return fmt.Errorf("endpoint name and handler are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	versions := r.endpoints[endpoint.Name]
	for _, existing := range versions {
		if existing.MinVersion.Compare(endpoint.MinVersion) == 0 {
			return fmt.Errorf("endpoint %s version %s already registered", endpoint.Name, endpoint.MinVersion)
		}
	}
	versions = append(versions, endpoint)
	sort.Slice(versions, func(i, j int) bool {
		return versions[i].MinVersion.Compare(versions[j].MinVersion) > 0
	})
	r.endpoints[endpoint.Name] = versions
	return nil
}

func (r *Registry) Resolve(name string, requested model.Version) (model.Endpoint, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	for _, endpoint := range r.endpoints[name] {
		if endpoint.MinVersion.Compare(requested) <= 0 {
			return endpoint, true
		}
	}
	return model.Endpoint{}, false
}

func (r *Registry) List() []model.Endpoint {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var result []model.Endpoint
	for _, endpoints := range r.endpoints {
		result = append(result, endpoints...)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Name == result[j].Name {
			return result[i].MinVersion.Compare(result[j].MinVersion) < 0
		}
		return result[i].Name < result[j].Name
	})
	return result
}
