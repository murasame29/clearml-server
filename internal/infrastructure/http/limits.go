package httpapi

import (
	"strings"

	"github.com/clearml/clearml-server/internal/model"
)

const (
	// DefaultMaxBodyBytes is the request body cap for authenticated endpoints.
	DefaultMaxBodyBytes int64 = 64 << 20
	// anonymousMaxBodyBytes is the cap for endpoints that need no authentication.
	anonymousMaxBodyBytes int64 = 1 << 20
)

func (s *Server) bodyLimit(endpoint model.Endpoint) int64 {
	limit := s.opts.MaxBodyBytes
	if limit <= 0 {
		limit = DefaultMaxBodyBytes
	}
	if !endpoint.Authorize {
		return min(limit, anonymousMaxBodyBytes)
	}
	return limit
}

// mutatingVerbs are the leading words of action names that change state and so must not run on GET or HEAD.
var mutatingVerbs = map[string]bool{
	"add": true, "archive": true, "clear": true, "clone": true, "close": true, "completed": true,
	"create": true, "delete": true, "dequeue": true, "edit": true, "enqueue": true, "failed": true,
	"make": true, "merge": true, "move": true, "ping": true, "publish": true, "reset": true,
	"revoke": true, "set": true, "started": true, "stop": true, "stopped": true, "unarchive": true,
	"update": true, "logout": true,
}

// mutatesState reports whether service.action changes state, judged by the leading word of the action.
func mutatesState(endpoint string) bool {
	if endpoint == "debug.ping" {
		return false
	}
	_, action, _ := strings.Cut(endpoint, ".")
	verb, _, _ := strings.Cut(action, "_")
	return mutatingVerbs[verb]
}
