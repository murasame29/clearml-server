package fileserver

import (
	"os"
	"strconv"
	"strings"

	app "github.com/clearml/clearml-server/internal/application/fileserver"
	"github.com/clearml/clearml-server/internal/config"
)

const (
	defaultAPIServer      = "http://apiserver:8008"
	defaultServerHeader   = "clearml"
	defaultTokensCacheSec = 43200
	defaultRedisDB        = 8
)

// LoadSettings merges config.Config with the remaining CLEARML__* overrides read via getenv.
func LoadSettings(cfg config.Config, getenv func(string) string) app.Settings {
	if getenv == nil {
		getenv = os.Getenv
	}
	s := app.Settings{
		ListenAddress:         cfg.FileserverListenAddress(),
		Root:                  cfg.Fileserver.Root,
		CacheTimeoutSec:       cfg.Fileserver.CacheTimeout,
		AllowBatchDelete:      cfg.Fileserver.AllowBatchDel,
		MaxUploadBytes:        int64(cfg.Fileserver.MaxUploadMB) * 1024 * 1024,
		DisableBrowserCaching: envBool(getenv("CLEARML__fileserver__download__disable_browser_caching"), false),
		ServerHeader:          envString(getenv("CLEARML__fileserver__response__headers__server"), defaultServerHeader),
		CORSOrigins:           splitList(envString(getenv("CLEARML__fileserver__cors__origins"), "*")),
		Compress:              envBool(getenv("CLEARML_COMPRESS_RESP"), true),
		Auth: app.AuthSettings{
			Enabled:        envBool(getenv("CLEARML__fileserver__auth__enabled"), true),
			CookieNames:    splitList(envString(getenv("CLEARML__fileserver__auth__cookie_names"), "clearml_token_basic")),
			TokensCacheSec: envInt(getenv("CLEARML__fileserver__auth__tokens_cache_threshold_sec"), defaultTokensCacheSec),
			APIServer:      strings.TrimRight(envString(getenv("CLEARML__hosts__api_server"), defaultAPIServer), "/"),
			UserKey:        getenv("CLEARML__secure__credentials__fileserver__user_key"),
			UserSecret:     getenv("CLEARML__secure__credentials__fileserver__user_secret"),
			RedisAddr:      cfg.Redis.Host + ":" + strconv.Itoa(cfg.Redis.Port),
			RedisDB:        envInt(getenv("CLEARML__redis__fileserver__db"), defaultRedisDB),
		},
	}
	return s
}

func envString(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func envInt(v string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return def
	}
	return n
}

// envBool follows Python strtobool, falling back to truthiness of a non-empty value.
func envBool(v string, def bool) bool {
	if v == "" {
		return def
	}
	switch strings.ToLower(v) {
	case "y", "yes", "t", "true", "on", "1":
		return true
	case "n", "no", "f", "false", "off", "0":
		return false
	}
	return true
}

func splitList(v string) []string {
	var out []string
	for p := range strings.SplitSeq(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
