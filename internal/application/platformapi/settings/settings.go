// Package settings resolves the platform API options from Python defaults and CLEARML__* overrides.
package settings

import (
	"os"
	"strconv"
	"strings"
	"time"
)

const defaultVersion = "2.4.0"

type Settings struct {
	SessionCookieName    string
	DefaultExpirationSec int64
	CookieSecure         bool
	CookieDomain         string

	FixedUsersEnabled bool
	Guest             Guest

	WorkersAutoRegister          bool
	WorkersAutoUnregister        bool
	WorkersDefaultTimeout        int
	WorkersDefaultTimeoutSec     int
	WorkersMinChartIntervalSec   int
	WorkersMaxMetricsConcurrency int

	ServingDefaultTimeoutSec int
	ServingAutoRegister      bool
	ServingAutoUnregister    bool
	ServingMinChartInterval  int

	StatisticsSupported        bool
	StatisticsReportHours      int
	AgentRelevantThresholdDays int

	Storage StorageDefaults

	Version        string
	Build          string
	Commit         string
	DeploymentType string

	MissedESUpgrade   bool
	ESConnectionError bool

	APIServer APIServer
}

// APIServer carries the apiserver options resolved from the process configuration.
type APIServer struct {
	ListenIP          string
	ListenPort        int
	MaxVersion        string
	DefaultCompany    string
	SessionCookieName string
	CORSOrigins       string
	ReturnStack       bool
}

type Guest struct {
	Enabled  bool
	Username string
	Password string
	Name     string
}

// StorageDefaults are the default credentials used when a company has no stored settings.
type StorageDefaults struct {
	AWSKey, AWSSecret, AWSToken, AWSRegion string
	AWSUseCredentialsChain                 bool
	GoogleProject, GoogleCredentials       string
}

// Load merges the Go config with the CLEARML__* overrides read through getenv (os.Getenv when nil).
func Load(api APIServer, getenv func(string) string) Settings {
	if getenv == nil {
		getenv = os.Getenv
	}
	e := envReader{getenv: getenv}
	s := Settings{
		SessionCookieName:    api.SessionCookieName,
		DefaultExpirationSec: int64(e.intv(2592000, "apiserver", "auth", "default_expiration_sec")),
		CookieSecure:         e.boolv(false, "apiserver", "auth", "cookies", "secure"),
		CookieDomain:         e.str("", "apiserver", "auth", "cookies", "domain"),

		FixedUsersEnabled: e.boolv(false, "apiserver", "auth", "fixed_users", "enabled"),
		Guest: Guest{
			Enabled:  e.boolv(false, "services", "auth", "fixed_users", "guest", "enabled"),
			Username: e.str("guest", "services", "auth", "fixed_users", "guest", "username"),
			Password: e.str("guest", "services", "auth", "fixed_users", "guest", "password"),
			Name:     e.str("Guest", "services", "auth", "fixed_users", "guest", "name"),
		},

		WorkersAutoRegister:          e.boolv(true, "apiserver", "workers", "auto_register"),
		WorkersAutoUnregister:        e.boolv(true, "apiserver", "workers", "auto_unregister"),
		WorkersDefaultTimeout:        e.intv(600, "apiserver", "workers", "default_timeout"),
		WorkersDefaultTimeoutSec:     e.intv(600, "services", "workers", "default_worker_timeout_sec"),
		WorkersMinChartIntervalSec:   e.intv(40, "services", "workers", "min_chart_interval_sec"),
		WorkersMaxMetricsConcurrency: e.intv(4, "services", "events", "events_retrieval", "max_metrics_concurrency"),

		ServingDefaultTimeoutSec: e.intv(600, "services", "serving", "default_container_timeout_sec"),
		ServingAutoRegister:      e.boolv(true, "services", "serving", "container_auto_register"),
		ServingAutoUnregister:    e.boolv(true, "services", "serving", "container_auto_unregister"),
		ServingMinChartInterval:  e.intv(40, "services", "serving", "min_chart_interval_sec"),

		StatisticsSupported:        e.boolv(true, "apiserver", "statistics", "supported"),
		StatisticsReportHours:      e.intv(24, "apiserver", "statistics", "report_interval_hours"),
		AgentRelevantThresholdDays: e.intv(30, "apiserver", "statistics", "agent_relevant_threshold_days"),

		Storage: StorageDefaults{
			AWSKey:                 firstNonEmpty(e.str("", "services", "storage_credentials", "aws", "s3", "key"), getenv("AWS_ACCESS_KEY_ID")),
			AWSSecret:              firstNonEmpty(e.str("", "services", "storage_credentials", "aws", "s3", "secret"), getenv("AWS_SECRET_ACCESS_KEY")),
			AWSToken:               firstNonEmpty(e.str("", "services", "storage_credentials", "aws", "s3", "token"), getenv("AWS_SESSION_TOKEN")),
			AWSRegion:              firstNonEmpty(e.str("", "services", "storage_credentials", "aws", "s3", "region"), getenv("AWS_DEFAULT_REGION")),
			AWSUseCredentialsChain: e.boolv(false, "services", "storage_credentials", "aws", "s3", "use_credentials_chain"),
			GoogleProject:          e.str("", "services", "storage_credentials", "google", "storage", "project"),
			GoogleCredentials: firstNonEmpty(
				e.str("", "services", "storage_credentials", "google", "storage", "credentials_json"),
				getenv("GOOGLE_APPLICATION_CREDENTIALS"),
			),
		},

		Version:        firstNonEmpty(getenv("CLEARML_SERVER_VERSION"), getenv("TRAINS_SERVER_VERSION"), defaultVersion),
		Build:          firstNonEmpty(getenv("CLEARML_SERVER_BUILD"), getenv("TRAINS_SERVER_BUILD")),
		Commit:         firstNonEmpty(getenv("CLEARML_SERVER_COMMIT"), getenv("TRAINS_SERVER_COMMIT")),
		DeploymentType: firstNonEmpty(getenv("CLEARML_SERVER_DEPLOYMENT_TYPE"), getenv("TRAINS_SERVER_DEPLOYMENT_TYPE"), "manual"),

		APIServer: api,
	}
	if s.SessionCookieName == "" {
		s.SessionCookieName = "clearml_token_basic"
	}
	return s
}

// Defaults returns the settings used when no environment is available.
func Defaults(api APIServer) Settings {
	return Load(api, func(string) string { return "" })
}

// ReportInterval is the statistics report interval.
func (s Settings) ReportInterval() time.Duration {
	return time.Duration(s.StatisticsReportHours) * time.Hour
}

// ConfigTree returns the effective configuration exposed by server.config (without the secure section).
func (s Settings) ConfigTree() map[string]any {
	c := s.APIServer
	return map[string]any{
		"apiserver": map[string]any{
			"listen":          map[string]any{"ip": c.ListenIP, "port": c.ListenPort},
			"default_company": c.DefaultCompany,
			"cors":            map[string]any{"origins": c.CORSOrigins},
			"return_stack":    c.ReturnStack,
			"auth": map[string]any{
				"session_auth_cookie_name": s.SessionCookieName,
				"default_expiration_sec":   s.DefaultExpirationSec,
				"fixed_users":              map[string]any{"enabled": s.FixedUsersEnabled},
			},
			"workers": map[string]any{
				"auto_register":   s.WorkersAutoRegister,
				"auto_unregister": s.WorkersAutoUnregister,
				"default_timeout": s.WorkersDefaultTimeout,
			},
			"statistics": map[string]any{
				"supported":                     s.StatisticsSupported,
				"report_interval_hours":         s.StatisticsReportHours,
				"agent_relevant_threshold_days": s.AgentRelevantThresholdDays,
			},
		},
		"services": map[string]any{
			"workers": map[string]any{
				"default_worker_timeout_sec": s.WorkersDefaultTimeoutSec,
				"min_chart_interval_sec":     s.WorkersMinChartIntervalSec,
			},
			"serving": map[string]any{
				"default_container_timeout_sec": s.ServingDefaultTimeoutSec,
				"container_auto_register":       s.ServingAutoRegister,
				"container_auto_unregister":     s.ServingAutoUnregister,
				"min_chart_interval_sec":        s.ServingMinChartInterval,
			},
		},
	}
}

type envReader struct{ getenv func(string) string }

func (e envReader) lookup(path []string) (string, bool) {
	suffix := strings.Join(path, "__")
	for _, prefix := range []string{"CLEARML__", "TRAINS__"} {
		if v := e.getenv(prefix + suffix); v != "" {
			return v, true
		}
	}
	return "", false
}

func (e envReader) str(def string, path ...string) string {
	if v, ok := e.lookup(path); ok {
		return v
	}
	return def
}

func (e envReader) intv(def int, path ...string) int {
	if v, ok := e.lookup(path); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return n
		}
	}
	return def
}

func (e envReader) boolv(def bool, path ...string) bool {
	v, ok := e.lookup(path)
	if !ok {
		return def
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "y", "yes", "t", "true", "on", "1":
		return true
	case "n", "no", "f", "false", "off", "0":
		return false
	}
	return def
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
