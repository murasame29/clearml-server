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
	RedisAddr      string
	RedisDB        int
}
