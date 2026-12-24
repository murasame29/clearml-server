package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/clearml/clearml-server/internal/apicompat"
	"github.com/clearml/clearml-server/internal/config"
	"github.com/clearml/clearml-server/internal/model"
	"github.com/clearml/clearml-server/internal/model/apierr"
	"github.com/clearml/clearml-server/pkg/middleware"
)

var endpointNamePattern = regexp.MustCompile(`^[a-zA-Z_]\w*\.[a-zA-Z_]\w*$`)

type Server struct {
	registry   model.Registry
	opts       Options
	maxVersion model.Version
	logger     *slog.Logger
	mux        http.Handler
	api        http.Handler
	handler    http.Handler
}

// Options are the settings and collaborators the API server needs.
type Options struct {
	Config        config.Config
	Logger        *slog.Logger
	Authenticator model.Authenticator
	// Routes mounts plain HTTP handlers (SSO, SCIM) by path prefix, also under StripPrefix when it is set.
	Routes map[string]http.Handler
	// Guard runs the RBAC checks of the endpoints; nil when RBAC is off.
	Guard model.AccessGuard
	// MaxBodyBytes caps authenticated request bodies; zero means DefaultMaxBodyBytes.
	MaxBodyBytes int64
}

func NewServer(registry model.Registry, opts Options) (*Server, error) {
	maxVersion, err := model.ParseVersion(opts.Config.APIServer.MaxVersion)
	if err != nil {
		return nil, fmt.Errorf("parse maximum API version: %w", err)
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	server := &Server{
		registry:   registry,
		opts:       opts,
		maxVersion: maxVersion,
		logger:     logger,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /livez", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	for prefix, handler := range opts.Routes {
		mux.Handle(prefix, handler)
		if strip := strings.TrimRight(opts.Config.APIServer.StripPrefix, "/"); strip != "" {
			mux.Handle(strip+prefix, handler)
		}
	}
	mux.HandleFunc("/", server.handleAPI)

	server.mux = mux
	server.api = middleware.Chain(
		http.HandlerFunc(server.handleAPI),
		middleware.Recovery(logger),
		middleware.RequestID(),
		middleware.Logging(logger),
		server.cors,
	)
	server.handler = middleware.Chain(
		mux,
		middleware.Recovery(logger),
		middleware.RequestID(),
		middleware.Logging(logger),
		server.cors,
	)
	return server, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.Contains(r.URL.Path, "//") || strings.Contains(r.URL.Path, "/../") || strings.HasSuffix(r.URL.Path, "/..") {
		s.api.ServeHTTP(w, r)
		return
	}
	s.handler.ServeHTTP(w, r)
}

func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", s.opts.Config.APIServer.CORSOrigins)
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Clearml-Trx, X-Clearml-Client, X-Clearml-Worker, X-Trains-Trx, X-Trains-Client, X-Trains-Worker")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleAPI(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if prefix := s.opts.Config.APIServer.StripPrefix; prefix != "" && strings.HasPrefix(path, prefix) {
		path = strings.TrimPrefix(path, prefix)
	}

	requested, name, err := s.parseEndpointPath(path)
	if err != nil {
		req := &model.Request{EndpointName: "", RequestedVersion: model.Version{Major: 1}, Headers: r.Header}
		writeResponse(w, req, model.Error(http.StatusBadRequest, 0, err.Error(), nil))
		return
	}

	endpoint, found := s.registry.Resolve(name, requested)
	req := &model.Request{
		EndpointName:     name,
		Method:           r.Method,
		Host:             r.Host,
		RemoteAddr:       r.RemoteAddr,
		Headers:          r.Header,
		RequestedVersion: requested,
		ActualVersion:    requested,
		ContentType:      r.Header.Get("Content-Type"),
	}
	if !found {
		req.ActualVersion = model.Version{}
		writeResponse(w, req, model.Error(
			http.StatusNotFound,
			0,
			fmt.Sprintf("Unable to find endpoint for name %s and version %s", name, requested),
			nil,
		))
		return
	}
	req.ActualVersion = endpoint.MinVersion
	if provider, ok := s.registry.(interface {
		CompatVersion(string, model.Version) (model.Version, bool)
	}); ok {
		if actual, ok := provider.CompatVersion(name, requested); ok {
			req.ActualVersion = actual
		}
	}

	if mutatesState(name) && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		w.Header().Set("Allow", "POST, PUT, PATCH, DELETE")
		writeResponse(w, req, model.Error(http.StatusMethodNotAllowed, 0, "method not allowed for "+name, nil))
		return
	}

	if endpoint.Authorize && !s.originAllowed(r) {
		writeResponse(w, req, model.Error(http.StatusForbidden, 0, "cross-origin request with session cookie is not allowed", nil))
		return
	}
	if resp := s.authenticate(r, endpoint, req); resp != nil {
		writeResponse(w, req, resp)
		return
	}
	if len(endpoint.AllowedRoles) > 0 && req.Identity != nil && !roleAllowed(req.Identity.Role, endpoint.AllowedRoles) {
		msg := fmt.Sprintf(
			"Forbidden (not allowed for role): role=%s, allowed=(%s)",
			req.Identity.Role,
			strings.Join(endpoint.AllowedRoles, ", "),
		)
		writeResponse(w, req, model.Error(http.StatusForbidden, 20, msg, nil))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, s.bodyLimit(endpoint))
	if err := s.readRequestData(r, req); err != nil {
		status := http.StatusBadRequest
		if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
			status = http.StatusRequestEntityTooLarge
		}
		writeResponse(w, req, model.Error(status, 0, err.Error(), nil))
		return
	}

	if resp := apicompat.ValidateRequest(name, req.ActualVersion, req.Data); resp != nil {
		writeResponse(w, req, resp)
		return
	}

	var finish func(*model.Response) *model.Response
	if s.opts.Guard != nil {
		var early *model.Response
		if early, finish = s.opts.Guard.Enter(r.Context(), endpoint, req); early != nil {
			writeResponse(w, req, early)
			return
		}
	}
	resp := endpoint.Handler(r.Context(), req)
	if finish != nil {
		resp = finish(resp)
	}
	writeResponse(w, req, resp)
}

func (s *Server) parseEndpointPath(path string) (model.Version, string, error) {
	trimmed := strings.Trim(path, "/")
	if trimmed == "" {
		return model.Version{}, "", fmt.Errorf("Invalid request path %s", path)
	}
	parts := strings.Split(trimmed, "/")
	version := s.maxVersion
	name := ""
	switch len(parts) {
	case 1:
		name = parts[0]
	case 2:
		if !strings.HasPrefix(parts[0], "v") || !strings.Contains(parts[0], ".") {
			return model.Version{}, "", fmt.Errorf("Invalid request path %s", path)
		}
		parsed, err := model.ParseVersion(parts[0])
		if err != nil {
			return model.Version{}, "", fmt.Errorf("Invalid request path %s", path)
		}
		version = parsed
		name = parts[1]
	default:
		return model.Version{}, "", fmt.Errorf("Invalid request path %s", path)
	}
	if !endpointNamePattern.MatchString(name) {
		return model.Version{}, "", fmt.Errorf("Invalid request path %s", path)
	}
	return version, name, nil
}

// originAllowed rejects state-changing cookie-authenticated requests whose Origin is foreign (CSRF).
// Requests with an Authorization header or without an Origin header (non-browser clients) pass.
func (s *Server) originAllowed(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	origin := r.Header.Get("Origin")
	if origin == "" || r.Header.Get("Authorization") != "" {
		return true
	}
	if cookie, err := r.Cookie(s.opts.Config.APIServer.SessionCookieName); err != nil || cookie.Value == "" {
		return true
	}
	for _, allowed := range strings.Split(s.opts.Config.APIServer.CORSOrigins, ",") {
		if allowed = strings.TrimSpace(allowed); allowed != "" && allowed != "*" && allowed == origin {
			return true
		}
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Hostname(), hostOnly(r.Host))
}

func hostOnly(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return h
	}
	return strings.Trim(hostport, "[]")
}

func (s *Server) authenticate(r *http.Request, endpoint model.Endpoint, req *model.Request) *model.Response {
	if !endpoint.Authorize {
		return nil
	}
	if s.opts.Authenticator == nil {
		return model.Error(http.StatusUnauthorized, 0, "authentication is not configured", nil)
	}
	cookie, _ := r.Cookie(s.opts.Config.APIServer.SessionCookieName)
	headers := r.Header.Clone()
	if headers.Get("X-Forwarded-For") == "" && headers.Get("X-Real-IP") == "" && r.RemoteAddr != "" {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			host = r.RemoteAddr
		}
		headers.Set("X-Real-IP", host)
	}
	identity, err := s.opts.Authenticator.Authenticate(r.Context(), headers, cookie)
	if err != nil {
		if apiErr, ok := apierr.As(err); ok {
			return apiErr.Response()
		}
		return model.Error(http.StatusInternalServerError, 0, err.Error(), nil)
	}
	req.Identity = identity
	if authorizer, ok := s.opts.Authenticator.(interface {
		AllowEndpoint(*model.Identity, string) bool
	}); ok && !authorizer.AllowEndpoint(identity, endpoint.Name) {
		return model.Error(
			http.StatusUnauthorized,
			22,
			"unauthorized (invalid credentials): endpoint not allowed for guest",
			map[string]any{},
		)
	}
	return nil
}

func (s *Server) readRequestData(r *http.Request, req *model.Request) error {
	data := make(map[string]any)
	mediaType, _, _ := mime.ParseMediaType(req.ContentType)
	if mediaType == "application/x-www-form-urlencoded" || mediaType == "multipart/form-data" {
		var err error
		if mediaType == "multipart/form-data" {
			err = r.ParseMultipartForm(32 << 20)
		} else {
			err = r.ParseForm()
		}
		if err != nil {
			return fmt.Errorf("parse form: %w", err)
		}
		applyValues(data, r.Form)
		req.Data = data
		if len(data) > 0 {
			req.BatchedData = []map[string]any{data}
		}
		return nil
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		return fmt.Errorf("read request body: %w", err)
	}
	req.RawBody = body

	if len(body) > 0 {
		if strings.EqualFold(req.ContentType, "application/json-lines") {
			items, err := parseJSONLines(body)
			if err != nil {
				return err
			}
			req.BatchedData = items
		} else {
			decoder := json.NewDecoder(bytes.NewReader(body))
			decoder.UseNumber()
			if err := decoder.Decode(&data); err != nil {
				return fmt.Errorf("The browser (or proxy) sent a request that this server could not understand.")
			}
			if data == nil {
				data = make(map[string]any)
			}
		}
	}

	if err := r.ParseForm(); err != nil {
		return fmt.Errorf("parse form: %w", err)
	}
	applyValues(data, r.Form)
	req.Data = data
	if len(req.BatchedData) == 0 && len(data) > 0 {
		req.BatchedData = []map[string]any{data}
	}
	return nil
}

func parseJSONLines(body []byte) ([]map[string]any, error) {
	var result []map[string]any
	for index, line := range strings.Split(string(body), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		decoder := json.NewDecoder(strings.NewReader(line))
		decoder.UseNumber()
		var item map[string]any
		if err := decoder.Decode(&item); err != nil {
			return nil, fmt.Errorf("invalid JSON line %d: %w", index, err)
		}
		result = append(result, item)
	}
	return result, nil
}

func applyValues(target map[string]any, values map[string][]string) {
	for key, rawValues := range values {
		if len(rawValues) == 0 {
			continue
		}
		path := strings.Split(strings.TrimSuffix(key, "[]"), ".")
		var value any
		if len(rawValues) > 1 || strings.HasSuffix(key, "[]") {
			items := make([]any, 0, len(rawValues))
			for _, raw := range rawValues {
				items = append(items, convertValue(raw))
			}
			value = items
		} else {
			value = convertValue(rawValues[0])
		}
		setNested(target, path, value)
	}
}

func convertValue(value string) any {
	if isDecimalNumber(value) {
		if strings.Contains(value, ".") {
			number, _ := strconv.ParseFloat(value, 64)
			return number
		}
		number, _ := strconv.ParseInt(value, 10, 64)
		return number
	}
	switch value {
	case "true", "True", "TRUE":
		return true
	case "false", "False", "FALSE":
		return false
	}
	return value
}

func isDecimalNumber(value string) bool {
	if value == "" {
		return false
	}
	dots := 0
	for _, char := range value {
		if char == '.' {
			dots++
			if dots > 1 {
				return false
			}
			continue
		}
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func setNested(target map[string]any, path []string, value any) {
	if len(path) == 0 {
		return
	}
	current := target
	for _, part := range path[:len(path)-1] {
		next, ok := current[part].(map[string]any)
		if !ok {
			next = make(map[string]any)
			current[part] = next
		}
		current = next
	}
	current[path[len(path)-1]] = value
}

func roleAllowed(role string, allowed []string) bool {
	return slices.Contains(allowed, role)
}
