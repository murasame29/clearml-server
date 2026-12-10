package registry

import (
	"fmt"
	"sort"
	"sync"

	"github.com/clearml/clearml-server/internal/apicompat"
	"github.com/clearml/clearml-server/internal/model"
)

type Registry struct {
	mu        sync.RWMutex
	endpoints map[string][]model.Endpoint
	compat    map[string][]model.Version
	annotate  func(model.Endpoint) model.Endpoint
}

func New() *Registry {
	r := &Registry{endpoints: make(map[string][]model.Endpoint)}
	if versions, err := apicompat.Versions(); err == nil {
		r.compat = versions
	}
	return r
}

// NewAnnotated returns a registry that passes every endpoint through annotate on registration.
func NewAnnotated(annotate func(model.Endpoint) model.Endpoint) *Registry {
	r := New()
	r.annotate = annotate
	return r
}

func (r *Registry) Register(endpoint model.Endpoint) error {
	if r.annotate != nil {
		endpoint = r.annotate(endpoint)
	}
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

	registered := r.endpoints[name]
	if len(registered) == 0 {
		return model.Endpoint{}, false
	}

	compat := r.compat[name]
	if len(compat) == 0 {
		for _, endpoint := range registered {
			if endpoint.MinVersion.Compare(requested) <= 0 {
				return endpoint, true
			}
		}
		return model.Endpoint{}, false
	}

	// Match the Python registry: the requested version selects the highest
	// registered min_version that is <= requested. If none matches, Python
	// reports the endpoint as missing even when a newer handler exists.
	found := false
	for _, v := range compat {
		if v.Compare(requested) <= 0 {
			found = true
			break
		}
	}
	if !found {
		return model.Endpoint{}, false
	}

	// Keep the Go handler that best matches the request. When the requested
	// version predates every Go registration (Python has a single old
	// min_version while Go split handlers by schema version), fall back to the
	// oldest handler instead of rejecting the call.
	var selected *model.Endpoint
	for i := range registered {
		if registered[i].MinVersion.Compare(requested) <= 0 {
			selected = &registered[i]
			break
		}
	}
	if selected == nil {
		selected = &registered[len(registered)-1]
	}
	out := *selected
	return out, true
}

// CompatVersion returns the min_version the Python reference server would
// report as actual_version for this request.
func (r *Registry) CompatVersion(name string, requested model.Version) (model.Version, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, v := range r.compat[name] {
		if v.Compare(requested) <= 0 {
			return v, true
		}
	}
	return model.Version{}, false
}

// CompatVersions returns the Python reference min_versions for an endpoint.
func (r *Registry) CompatVersions(name string) []model.Version {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]model.Version(nil), r.compat[name]...)
}

// CompatEndpoints lists every endpoint known to the Python reference server.
func (r *Registry) CompatEndpoints() map[string][]model.Version {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string][]model.Version, len(r.compat))
	for name, versions := range r.compat {
		out[name] = append([]model.Version(nil), versions...)
	}
	return out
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
