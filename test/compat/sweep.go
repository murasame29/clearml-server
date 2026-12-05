package compat

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// Endpoint describes one API endpoint from docs/compat/endpoints.json.
type Endpoint struct {
	Name       string   `json:"name"`
	Service    string   `json:"service"`
	Action     string   `json:"action"`
	Internal   bool     `json:"internal"`
	Authorize  bool     `json:"authorize"`
	AllowRoles []string `json:"allow_roles"`
	Versions   []struct {
		Version string `json:"version"`
	} `json:"versions"`
}

// LoadEndpoints reads the endpoint inventory produced by hack/api_inventory.py.
func LoadEndpoints(path string) ([]Endpoint, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Endpoints []Endpoint `json:"endpoints"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	sort.Slice(doc.Endpoints, func(i, j int) bool { return doc.Endpoints[i].Name < doc.Endpoints[j].Name })
	return doc.Endpoints, nil
}

// DefaultEndpointsFile locates the inventory relative to this package.
func DefaultEndpointsFile() string {
	if p := os.Getenv("COMPAT_ENDPOINTS_FILE"); p != "" {
		return p
	}
	return filepath.Join("..", "..", "docs", "compat", "endpoints.json")
}

// SweepCases sends an empty authenticated request to every endpoint at every
// declared version plus the unversioned path. It exercises routing, version
// negotiation, authorization and request validation on the whole surface.
func SweepCases(endpoints []Endpoint) []Case {
	var out []Case
	for _, ep := range endpoints {
		unordered := sweepUnordered(ep.Name)
		out = append(out, Case{
			Name:           "sweep " + ep.Name,
			Method:         "POST",
			Path:           "/" + ep.Name,
			Body:           map[string]any{},
			UnorderedPaths: unordered,
		})
		for _, v := range ep.Versions {
			out = append(out, Case{
				Name:           fmt.Sprintf("sweep %s v%s", ep.Name, v.Version),
				Method:         "POST",
				Path:           "/v" + v.Version + "/" + ep.Name,
				Body:           map[string]any{},
				UnorderedPaths: unordered,
			})
		}
	}
	return out
}

func sweepUnordered(endpoint string) []string {
	switch endpoint {
	case "tasks.get_types":
		return []string{"data.types"}
	case "models.get_frameworks":
		return []string{"data.frameworks"}
	case "projects.get_project_tags", "projects.get_task_tags", "projects.get_model_tags", "reports.get_tags":
		return []string{"data.tags", "data.system_tags"}
	}
	return nil
}
