// Package apicompat holds compatibility data captured from the Python
// reference server. The version map is the authoritative endpoint
// registration table: the Python server selects a handler by the endpoint's
// min_version, which is what clients observe as meta.endpoint.actual_version.
package apicompat

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sort"
	"sync"

	"github.com/clearml/clearml-server/internal/model"
)

//go:embed versions.json
var versionsJSON []byte

var (
	once     sync.Once
	versions map[string][]model.Version
	errOnce  error
)

// Versions returns endpoint min_versions sorted descending, as registered by
// the Python reference server (internal/apicompat/versions.json, captured from the reference server.endpoints).
func Versions() (map[string][]model.Version, error) {
	once.Do(func() {
		raw := map[string][]string{}
		if err := json.Unmarshal(versionsJSON, &raw); err != nil {
			errOnce = fmt.Errorf("apicompat versions: %w", err)
			return
		}
		versions = make(map[string][]model.Version, len(raw))
		for name, list := range raw {
			parsed := make([]model.Version, 0, len(list))
			for _, value := range list {
				v, err := model.ParseVersion(value)
				if err != nil {
					errOnce = fmt.Errorf("apicompat %s: %w", name, err)
					return
				}
				parsed = append(parsed, v)
			}
			sort.Slice(parsed, func(i, j int) bool { return parsed[i].Compare(parsed[j]) > 0 })
			versions[name] = parsed
		}
	})
	return versions, errOnce
}
