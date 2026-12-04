package compat

// SeedCases returns the built-in compatibility cases; append to extend.
func SeedCases() []Case {
	empty := map[string]any{}
	return []Case{
		{Name: "debug.ping post", Method: "POST", Path: "/debug.ping", Body: empty},
		{Name: "debug.ping get", Method: "GET", Path: "/debug.ping"},
		{Name: "debug.ping versioned", Method: "POST", Path: "/v2.1/debug.ping", Body: empty},
		{Name: "debug.ping bearer auth", Method: "POST", Path: "/debug.ping", Body: empty,
			Headers: map[string]string{"Authorization": "Bearer invalid-token"}},
		{Name: "debug.ping basic auth", Method: "POST", Path: "/debug.ping", Body: empty,
			Headers: map[string]string{"Authorization": "Basic YTpi"}},
		{Name: "debug.ping cookie", Method: "POST", Path: "/debug.ping", Body: empty,
			Cookies: map[string]string{"clearml_token_basic": "invalid"}},
		{Name: "debug.ping malformed json", Method: "POST", Path: "/debug.ping", RawBody: "{not json"},
		{Name: "unknown endpoint", Method: "POST", Path: "/no_such.endpoint", Body: empty},
		{Name: "unknown service", Method: "POST", Path: "/nosuch.ping", Body: empty},
		{Name: "malformed double slash", Method: "POST", Path: "//debug.ping", Body: empty},
		{Name: "malformed trailing slash", Method: "POST", Path: "/debug.ping/", Body: empty},
		{Name: "malformed empty path", Method: "GET", Path: "/"},
		{Name: "malformed percent encoding", Method: "POST", Path: "/debug%2Eping", Body: empty},
		{Name: "malformed dot segments", Method: "POST", Path: "/v2.1/../debug.ping", Body: empty},
		{Name: "version too new", Method: "POST", Path: "/v99.0/debug.ping", Body: empty},
		{Name: "version invalid", Method: "POST", Path: "/vX.Y/debug.ping", Body: empty},
		{Name: "version old", Method: "POST", Path: "/v1.0/debug.ping", Body: empty},
		{Name: "version major only", Method: "POST", Path: "/v2/debug.ping", Body: empty},
	}
}
