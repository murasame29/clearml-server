package config

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/o3co/go.hocon"
)

func loadHOCONEnvironment() error {
	if err := applyEnvOverrideCase(); err != nil {
		return fmt.Errorf("normalize CLEARML__ overrides: %w", err)
	}
	values := make(map[string]any)
	for _, dir := range hoconDirectories() {
		if err := mergeHOCONDirectory(values, dir); err != nil {
			return err
		}
	}
	flattenHOCONEnv(values, nil)
	applyDirectHOCONAliases(values)
	return nil
}

func hoconDirectories() []string {
	var dirs []string
	if value := firstEnv("CLEARML_DEFAULT_CONFIG_DIR", "TRAINS_DEFAULT_CONFIG_DIR"); value != "" {
		dirs = append(dirs, filepath.SplitList(value)...)
	} else {
		candidates := []string{
			"apiserver/config/default",
			"/opt/clearml/apiserver/config/default",
		}
		if _, file, _, ok := runtime.Caller(0); ok {
			candidates = append(candidates,
				filepath.Join(filepath.Dir(file), "..", "..", "apiserver", "config", "default"),
				filepath.Join(filepath.Dir(file), "..", "..", "fileserver", "config", "default"),
			)
		}
		candidates = append(candidates, "fileserver/config/default", "/opt/clearml/fileserver/config/default")
		for _, candidate := range candidates {
			if info, err := os.Stat(candidate); err == nil && info.IsDir() {
				dirs = append(dirs, candidate)
			}
		}
	}
	if value := firstEnv("CLEARML_CONFIG_DIR", "TRAINS_CONFIG_DIR"); value != "" {
		dirs = append(dirs, filepath.SplitList(value)...)
	} else {
		dirs = append(dirs, "/opt/clearml/config", "/opt/trains/config")
	}
	return dirs
}

func mergeHOCONDirectory(target map[string]any, dir string) error {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return nil
	}
	var files []string
	if err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".conf") {
			files = append(files, path)
		}
		return nil
	}); err != nil {
		return fmt.Errorf("walk config directory %s: %w", dir, err)
	}
	sort.Strings(files)
	for _, path := range files {
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		key := strings.TrimSuffix(filepath.ToSlash(rel), ".conf")
		cfg, err := hocon.ParseFile(path)
		if err != nil {
			return fmt.Errorf("parse config %s: %w", path, err)
		}
		var values map[string]any
		if err := cfg.Unmarshal(&values); err != nil {
			return fmt.Errorf("decode config %s: %w", path, err)
		}
		setNestedMap(target, strings.Split(key, "."), values)
	}
	return nil
}

func setNestedMap(target map[string]any, path []string, value any) {
	current := target
	for _, part := range path[:len(path)-1] {
		next, ok := current[part].(map[string]any)
		if !ok {
			next = make(map[string]any)
			current[part] = next
		}
		current = next
	}
	key := path[len(path)-1]
	if existing, ok := current[key].(map[string]any); ok {
		if incoming, ok := value.(map[string]any); ok {
			mergeMaps(existing, incoming)
			return
		}
	}
	current[key] = value
}

func mergeMaps(dst, src map[string]any) {
	for key, value := range src {
		if existing, ok := dst[key].(map[string]any); ok {
			if incoming, ok := value.(map[string]any); ok {
				mergeMaps(existing, incoming)
				continue
			}
		}
		dst[key] = value
	}
}

func flattenHOCONEnv(values map[string]any, prefix []string) {
	for key, value := range values {
		path := append(append([]string{}, prefix...), key)
		switch typed := value.(type) {
		case map[string]any:
			flattenHOCONEnv(typed, path)
		case []any:
			setEnvDefault(envKey(path), listEnvValue(typed))
		default:
			if text, ok := scalarString(value); ok {
				setEnvDefault(envKey(path), text)
			}
		}
	}
}

func envKey(path []string) string {
	return "CLEARML__" + strings.ToLower(strings.ReplaceAll(strings.Join(path, "."), ".", "__"))
}

// listEnvValue joins scalar lists with commas and encodes lists holding objects as JSON.
func listEnvValue(items []any) string {
	parts := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := scalarString(item)
		if !ok {
			encoded, err := json.Marshal(items)
			if err != nil {
				return ""
			}
			return string(encoded)
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, ",")
}

func applyDirectHOCONAliases(values map[string]any) {
	setDirect := func(key string, path ...string) {
		if value, ok := lookupHOCON(values, path...); ok {
			if text, ok := scalarString(value); ok {
				setEnvDefault(key, text)
			}
		}
	}
	setDirect("CLEARML_API_LISTEN_IP", "apiserver", "listen", "ip")
	setDirect("CLEARML_API_LISTEN_PORT", "apiserver", "listen", "port")
	setDirect("CLEARML_API_DEFAULT_COMPANY", "apiserver", "default_company")
	setDirect("CLEARML_API_SESSION_COOKIE_NAME", "apiserver", "auth", "session_auth_cookie_name")
	setDirect("CLEARML_API_CORS_ORIGINS", "apiserver", "cors", "origins")
	setDirect("CLEARML_API_RETURN_STACK", "apiserver", "return_stack")
	if !envIsSet("CLEARML_MONGODB_SERVICE_HOST") {
		setDirect("CLEARML_MONGODB_BACKEND_URI", "hosts", "mongo", "backend", "host")
		setDirect("CLEARML_MONGODB_AUTH_URI", "hosts", "mongo", "auth", "host")
	}
	setDirect("CLEARML_REDIS_SERVICE_HOST", "hosts", "redis", "apiserver", "host")
	setDirect("CLEARML_REDIS_SERVICE_PORT", "hosts", "redis", "apiserver", "port")
	setDirect("CLEARML_REDIS_APISERVER_DB", "hosts", "redis", "apiserver", "db")
	setDirect("CLEARML_REDIS_WORKERS_DB", "hosts", "redis", "workers", "db")
	setDirect("CLEARML_FILESERVER_LISTEN_IP", "fileserver", "listen", "ip")
	setDirect("CLEARML_FILESERVER_LISTEN_PORT", "fileserver", "listen", "port")
	setDirect("CLEARML_UPLOAD_FOLDER", "fileserver", "upload", "folder")
	setDirect("CLEARML_FILESERVER_MAX_UPLOAD_MB", "fileserver", "upload", "max_upload_size_mb")
	setDirect("CLEARML_FILESERVER_CACHE_TIMEOUT", "fileserver", "download", "cache_timeout_sec")
	setDirect("CLEARML_ELASTIC_AUTH_MODE", "hosts", "elastic", "auth", "mode")
	setDirect("CLEARML_ELASTIC_USERNAME", "hosts", "elastic", "auth", "username")
	setDirect("CLEARML_ELASTIC_PASSWORD", "hosts", "elastic", "auth", "password")
	setDirect("CLEARML_ELASTIC_AWS_REGION", "hosts", "elastic", "auth", "region")
	setDirect("CLEARML_ELASTIC_AWS_SERVICE", "hosts", "elastic", "auth", "service")
	if !envIsSet("CLEARML_ELASTIC_SERVICE_HOST") {
		setDirect("CLEARML_ELASTIC_EVENTS_URL", "hosts", "elastic", "events", "url")
		setDirect("CLEARML_ELASTIC_WORKERS_URL", "hosts", "elastic", "workers", "url")
		if hosts, ok := lookupHOCON(values, "hosts", "elastic", "events", "hosts"); ok {
			if url := elasticURL(hosts); url != "" {
				setEnvDefault("CLEARML_ELASTIC_EVENTS_URL", url)
			}
		}
		if hosts, ok := lookupHOCON(values, "hosts", "elastic", "workers", "hosts"); ok {
			if url := elasticURL(hosts); url != "" {
				setEnvDefault("CLEARML_ELASTIC_WORKERS_URL", url)
			}
		}
	}
}

func lookupHOCON(values map[string]any, path ...string) (any, bool) {
	var current any = values
	for _, part := range path {
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = object[part]
		if !ok {
			return nil, false
		}
	}
	return current, true
}

func elasticURL(value any) string {
	hosts, ok := value.([]any)
	if !ok || len(hosts) == 0 {
		return ""
	}
	first, ok := hosts[0].(map[string]any)
	if !ok {
		return ""
	}
	host, _ := first["host"].(string)
	if host == "" {
		return ""
	}
	scheme, _ := first["scheme"].(string)
	if scheme == "" {
		scheme = "http"
	}
	port := 0
	switch v := first["port"].(type) {
	case int:
		port = v
	case int64:
		port = int(v)
	case float64:
		port = int(v)
	}
	if port == 0 {
		return scheme + "://" + host
	}
	return fmt.Sprintf("%s://%s:%d", scheme, host, port)
}

func scalarString(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		return typed, true
	case bool:
		return strconv.FormatBool(typed), true
	case int:
		return strconv.Itoa(typed), true
	case int64:
		return strconv.FormatInt(typed, 10), true
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	}
	return "", false
}

func setEnvDefault(key, value string) {
	if key == "" || value == "" {
		return
	}
	if _, exists := os.LookupEnv(key); exists {
		return
	}
	_ = os.Setenv(key, value)
}

func firstEnv(keys ...string) string {
	for _, key := range keys {
		if value := os.Getenv(key); value != "" {
			return value
		}
	}
	return ""
}
