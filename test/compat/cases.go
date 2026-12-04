package compat

// SeedCases returns the built-in compatibility cases; append to extend.
func SeedCases() []Case {
	empty := map[string]any{}
	noAuth := func(c Case) Case { c.NoAuth = true; return c }
	return []Case{
		noAuth(Case{Name: "debug.ping post", Method: "POST", Path: "/debug.ping", Body: empty}),
		noAuth(Case{Name: "debug.ping get", Method: "GET", Path: "/debug.ping"}),
		noAuth(Case{Name: "debug.ping versioned", Method: "POST", Path: "/v2.1/debug.ping", Body: empty}),
		noAuth(Case{Name: "debug.ping bearer auth", Method: "POST", Path: "/debug.ping", Body: empty,
			Headers: map[string]string{"Authorization": "Bearer invalid-token"}}),
		noAuth(Case{Name: "debug.ping basic auth", Method: "POST", Path: "/debug.ping", Body: empty,
			Headers: map[string]string{"Authorization": "Basic YTpi"}}),
		noAuth(Case{Name: "debug.ping cookie", Method: "POST", Path: "/debug.ping", Body: empty,
			Cookies: map[string]string{"clearml_token_basic": "invalid"}}),
		noAuth(Case{Name: "debug.ping malformed json", Method: "POST", Path: "/debug.ping", RawBody: "{not json"}),
		noAuth(Case{Name: "unknown endpoint", Method: "POST", Path: "/no_such.endpoint", Body: empty}),
		noAuth(Case{Name: "unknown service", Method: "POST", Path: "/nosuch.ping", Body: empty}),
		noAuth(Case{Name: "malformed double slash", Method: "POST", Path: "//debug.ping", Body: empty}),
		noAuth(Case{Name: "malformed trailing slash", Method: "POST", Path: "/debug.ping/", Body: empty}),
		noAuth(Case{Name: "malformed empty path", Method: "GET", Path: "/"}),
		noAuth(Case{Name: "malformed percent encoding", Method: "POST", Path: "/debug%2Eping", Body: empty}),
		noAuth(Case{Name: "malformed dot segments", Method: "POST", Path: "/v2.1/../debug.ping", Body: empty}),
		noAuth(Case{Name: "version too new", Method: "POST", Path: "/v99.0/debug.ping", Body: empty}),
		noAuth(Case{Name: "version invalid", Method: "POST", Path: "/vX.Y/debug.ping", Body: empty}),
		noAuth(Case{Name: "version old", Method: "POST", Path: "/v1.0/debug.ping", Body: empty}),
		noAuth(Case{Name: "version major only", Method: "POST", Path: "/v2/debug.ping", Body: empty}),
	}
}
