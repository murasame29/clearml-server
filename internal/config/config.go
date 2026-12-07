package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
	"github.com/joho/godotenv"
)

type Config struct {
	APIServer  APIServer
	Fileserver Fileserver
	Webserver  Webserver
	Mongo      Mongo
	Redis      Redis
	Elastic    Elastic
	Featured   FeaturedProjects
	AsyncDel   AsyncURLsDelete

	// EventsIgnoreIterationMetrics lists metrics that must not advance task last_iteration.
	EventsIgnoreIterationMetrics string `env:"CLEARML__services__events__ignore_iteration__metrics"`
}

type APIServer struct {
	ListenIP          string      `env:"CLEARML_API_LISTEN_IP" envDefault:"0.0.0.0"`
	ListenPort        int         `env:"CLEARML_API_LISTEN_PORT" envDefault:"8008"`
	MaxVersion        string      `env:"CLEARML_API_MAX_VERSION" envDefault:"2.35"`
	StripPrefix       string      `env:"CLEARML_API_STRIP_PREFIX"`
	DefaultCompany    string      `env:"CLEARML_API_DEFAULT_COMPANY" envDefault:"d1bd92a3b039400cbafc60a7a5b1e52b"`
	SessionCookieName string      `env:"CLEARML_API_SESSION_COOKIE_NAME" envDefault:"clearml_token_basic"`
	CORSOrigins       string      `env:"CLEARML_API_CORS_ORIGINS" envDefault:"*"`
	ReturnStack       bool        `env:"CLEARML_API_RETURN_STACK" envDefault:"false"`
	DBInitTimeoutSec  int         `env:"CLEARML__apiserver__db_init_timout" envDefault:"120"`
	PprofListen       string      `env:"CLEARML_API_PPROF_LISTEN"`
	PrePopulate       PrePopulate `envPrefix:"CLEARML__apiserver__pre_populate__"`
}

// PrePopulate configures the initial data import that runs once on an empty database.
type PrePopulate struct {
	Enabled       bool   `env:"enabled" envDefault:"false"`
	ZipFiles      string `env:"zip_files"`
	ArtifactsPath string `env:"artifacts_path"`
	FailOnError   bool   `env:"fail_on_error" envDefault:"false"`
}

// AsyncURLsDelete is services.async_urls_delete; the URL prefixes use the list syntax of ParseStringList.
type AsyncURLsDelete struct {
	// Enabled is services.async_urls_delete.enabled; when false no external urls are scheduled.
	Enabled               bool   `env:"CLEARML__services__async_urls_delete__enabled" envDefault:"true"`
	FileserverURLPrefixes string `env:"CLEARML__services__async_urls_delete__fileserver__url_prefixes"`
}

// FileserverPrefixes returns the configured prefixes; nil means the setting is absent.
func (a AsyncURLsDelete) FileserverPrefixes() []string {
	if strings.TrimSpace(a.FileserverURLPrefixes) == "" {
		return nil
	}
	return ParseStringList(a.FileserverURLPrefixes)
}

// ParseStringList splits "[a,b]" or "a,b" into trimmed, unquoted items; the result is never nil.
func ParseStringList(raw string) []string {
	raw = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(raw), "["), "]")
	res := []string{}
	for p := range strings.SplitSeq(raw, ",") {
		if p = strings.Trim(strings.TrimSpace(p), `"'`); p != "" {
			res = append(res, p)
		}
	}
	return res
}

// FeaturedProjects is services.projects.featured; Order holds a JSON list of id/name/name_regex entries.
type FeaturedProjects struct {
	Order         string `env:"CLEARML__services__projects__featured__order"`
	PublicDefault int    `env:"CLEARML__services__projects__featured__public_default" envDefault:"9999"`
}

type Fileserver struct {
	ListenIP      string `env:"CLEARML_FILESERVER_LISTEN_IP" envDefault:"0.0.0.0"`
	ListenPort    int    `env:"CLEARML_FILESERVER_LISTEN_PORT" envDefault:"8081"`
	Root          string `env:"CLEARML_UPLOAD_FOLDER" envDefault:"/mnt/fileserver"`
	MaxUploadMB   int    `env:"CLEARML_FILESERVER_MAX_UPLOAD_MB" envDefault:"0"`
	CacheTimeout  int    `env:"CLEARML_FILESERVER_CACHE_TIMEOUT" envDefault:"300"`
	AllowBatchDel bool   `env:"CLEARML__fileserver__delete__allow_batch" envDefault:"false"`
}

type Webserver struct {
	ListenAddress string `env:"CLEARML_WEB_LISTEN_ADDRESS" envDefault:"0.0.0.0:80"`
	StaticRoot    string `env:"CLEARML_WEB_STATIC_ROOT" envDefault:"/usr/share/clearml/web"`
	WidgetsRoot   string `env:"CLEARML_WEB_WIDGETS_ROOT" envDefault:"/usr/share/clearml/widgets"`
}

type Mongo struct {
	Host       string `env:"CLEARML_MONGODB_SERVICE_HOST" envDefault:"127.0.0.1"`
	Port       int    `env:"CLEARML_MONGODB_SERVICE_PORT" envDefault:"27017"`
	BackendURI string `env:"CLEARML_MONGODB_BACKEND_URI"`
	AuthURI    string `env:"CLEARML_MONGODB_AUTH_URI"`
	// DocumentDBCompat switches query shapes DocumentDB lacks; see docs/aws/documentdb.md.
	DocumentDBCompat bool `env:"CLEARML_MONGODB_DOCUMENTDB_COMPAT" envDefault:"false"`
}

type Redis struct {
	Host        string `env:"CLEARML_REDIS_SERVICE_HOST" envDefault:"127.0.0.1"`
	Port        int    `env:"CLEARML_REDIS_SERVICE_PORT" envDefault:"6379"`
	APIServerDB int    `env:"CLEARML_REDIS_APISERVER_DB" envDefault:"0"`
	WorkersDB   int    `env:"CLEARML_REDIS_WORKERS_DB" envDefault:"4"`

	// TLS enables TLS to Redis; TLSCAFile adds a CA bundle and TLSServerName overrides the verified host name.
	TLS           bool   `env:"CLEARML_REDIS_TLS" envDefault:"false"`
	TLSCAFile     string `env:"CLEARML_REDIS_TLS_CA_FILE"`
	TLSServerName string `env:"CLEARML_REDIS_TLS_SERVER_NAME"`
	// ConnMaxLifetime bounds how long a connection is reused; with IAM it defaults to 11h, below the 12h server cut-off.
	ConnMaxLifetime time.Duration `env:"CLEARML_REDIS_CONN_MAX_LIFETIME"`

	// IAM authenticates with an ElastiCache IAM token instead of a password (docs/aws/elasticache.md).
	IAM           bool   `env:"CLEARML_REDIS_IAM_AUTH" envDefault:"false"`
	IAMUser       string `env:"CLEARML_REDIS_IAM_USER"`
	IAMCacheName  string `env:"CLEARML_REDIS_IAM_CACHE_NAME"`
	IAMServerless bool   `env:"CLEARML_REDIS_IAM_SERVERLESS" envDefault:"false"`
	IAMRegion     string `env:"CLEARML_REDIS_IAM_REGION"`
}

type Elastic struct {
	Host       string `env:"CLEARML_ELASTIC_SERVICE_HOST" envDefault:"127.0.0.1"`
	Port       int    `env:"CLEARML_ELASTIC_SERVICE_PORT" envDefault:"9200"`
	EventsURL  string `env:"CLEARML_ELASTIC_EVENTS_URL"`
	WorkersURL string `env:"CLEARML_ELASTIC_WORKERS_URL"`
	// AuthMode is none, basic or sigv4. See docs/aws/opensearch.md.
	AuthMode   string `env:"CLEARML_ELASTIC_AUTH_MODE" envDefault:"none"`
	Username   string `env:"CLEARML_ELASTIC_USERNAME"`
	Password   string `env:"CLEARML_ELASTIC_PASSWORD"`
	AWSRegion  string `env:"CLEARML_ELASTIC_AWS_REGION"`
	AWSService string `env:"CLEARML_ELASTIC_AWS_SERVICE" envDefault:"es"`
}

func Load() (Config, error) {
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Config{}, fmt.Errorf("load .env: %w", err)
	}
	if err := loadHOCONEnvironment(); err != nil {
		return Config{}, err
	}

	var cfg Config
	if err := env.Parse(&cfg); err != nil {
		return Config{}, fmt.Errorf("parse environment: %w", err)
	}
	cfg.applyDefaults()
	switch cfg.Elastic.AuthMode {
	case "none", "basic", "sigv4":
	default:
		return Config{}, fmt.Errorf("CLEARML_ELASTIC_AUTH_MODE must be none, basic or sigv4, got %q", cfg.Elastic.AuthMode)
	}
	return cfg, nil
}

func (c *Config) applyDefaults() {
	if !envIsSet("CLEARML_MONGODB_BACKEND_URI") {
		c.Mongo.BackendURI = fmt.Sprintf("mongodb://%s:%d/backend", c.Mongo.Host, c.Mongo.Port)
	}
	if !envIsSet("CLEARML_MONGODB_AUTH_URI") {
		c.Mongo.AuthURI = fmt.Sprintf("mongodb://%s:%d/auth", c.Mongo.Host, c.Mongo.Port)
	}
	if !envIsSet("CLEARML_ELASTIC_EVENTS_URL") {
		c.Elastic.EventsURL = fmt.Sprintf("http://%s:%d", c.Elastic.Host, c.Elastic.Port)
	}
	if !envIsSet("CLEARML_ELASTIC_WORKERS_URL") {
		c.Elastic.WorkersURL = fmt.Sprintf("http://%s:%d", c.Elastic.Host, c.Elastic.Port)
	}
	if c.EventsIgnoreIterationMetrics == "" {
		c.EventsIgnoreIterationMetrics = ":monitor:machine,:monitor:gpu"
	}
}

func (c Config) APIListenAddress() string {
	return fmt.Sprintf("%s:%d", c.APIServer.ListenIP, c.APIServer.ListenPort)
}

func (c Config) FileserverListenAddress() string {
	return fmt.Sprintf("%s:%d", c.Fileserver.ListenIP, c.Fileserver.ListenPort)
}

func envIsSet(key string) bool {
	value, ok := os.LookupEnv(key)
	return ok && value != ""
}
