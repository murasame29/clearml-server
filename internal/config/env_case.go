package config

import (
	"fmt"
	"os"
	"sort"
	"strings"
)

const overridePrefix = "CLEARML__"

// normalizeEnvOverrides lowercases the path after CLEARML__ like Python's _read_extra_env_config_values.
// Keys are applied in sorted order, so the last one wins as in the Python merge.
func normalizeEnvOverrides(environ []string) map[string]string {
	keys := make([]string, 0, len(environ))
	values := make(map[string]string, len(environ))
	for _, entry := range environ {
		name, value, ok := strings.Cut(entry, "=")
		if !ok || !strings.HasPrefix(name, overridePrefix) {
			continue
		}
		keys = append(keys, name)
		values[name] = value
	}
	sort.Strings(keys)
	out := make(map[string]string, len(keys))
	for _, name := range keys {
		out[overridePrefix+strings.ToLower(name[len(overridePrefix):])] = values[name]
	}
	return out
}

func applyEnvOverrideCase() error {
	for name, value := range normalizeEnvOverrides(os.Environ()) {
		if current, set := os.LookupEnv(name); set && current == value {
			continue
		}
		if err := os.Setenv(name, value); err != nil {
			return fmt.Errorf("set %s: %w", name, err)
		}
	}
	return nil
}
