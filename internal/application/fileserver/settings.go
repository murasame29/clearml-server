// Package fileserver holds the fileserver use cases: settings, storage and token auth.
package fileserver

// Settings is the effective fileserver configuration.
type Settings struct {
	ListenAddress         string
	Root                  string
	MaxUploadBytes        int64
	CacheTimeoutSec       int
	AllowBatchDelete      bool
	DisableBrowserCaching bool
	ServerHeader          string
	CORSOrigins           []string
	Compress              bool
	Auth                  AuthSettings
}

// AuthSettings configures token validation against the API server.
type AuthSettings struct {
	Enabled        bool
	CookieNames    []string
	TokensCacheSec int
	APIServer      string
	UserKey        string
	UserSecret     string
	// InternalDeleteSecret authorizes cross-company delete_many for the async-delete worker only.
	InternalDeleteSecret string
}

// Headers the async-delete worker sends: a shared secret and the auth mode it assumes for path layout.
const (
	HeaderInternalSecret = "X-ClearML-Internal-Secret"
	HeaderAuthMode       = "X-ClearML-Fileserver-Auth"
)
