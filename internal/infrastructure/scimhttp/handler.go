// Package scimhttp serves the SCIM 2.0 endpoints under /scim/v2.
package scimhttp

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/clearml/clearml-server/internal/application/scim"
)

const (
	// PathPrefix is where the SCIM API is mounted.
	PathPrefix  = "/scim/v2"
	contentType = "application/scim+json"
	maxBody     = 1 << 20
)

// Token is a bearer token of one provisioning client and the company it manages.
type Token struct {
	Name    string
	Company string
	sum     [sha256.Size]byte
}

// NewToken hashes the secret so that it is never compared in clear text.
func NewToken(name, secret, company string) Token {
	return Token{Name: name, Company: company, sum: sha256.Sum256([]byte(secret))}
}

// Handler is the SCIM HTTP handler.
type Handler struct {
	Service *scim.Service
	Tokens  []Token
	Logger  *slog.Logger
	// TrustForwarded builds links from X-Forwarded-Proto and X-Forwarded-Host. Enable it only behind a proxy
	// that overwrites them; otherwise a client chooses the host in the links.
	TrustForwarded bool
}

func (h *Handler) logger() *slog.Logger {
	if h.Logger != nil {
		return h.Logger
	}
	return slog.Default()
}

// authenticate returns the token whose secret matches the bearer credentials.
func (h *Handler) authenticate(r *http.Request) (*Token, bool) {
	scheme, value, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Bearer") || strings.TrimSpace(value) == "" {
		return nil, false
	}
	sum := sha256.Sum256([]byte(strings.TrimSpace(value)))
	var found *Token
	for i := range h.Tokens {
		if subtle.ConstantTimeCompare(sum[:], h.Tokens[i].sum[:]) == 1 {
			found = &h.Tokens[i]
		}
	}
	return found, found != nil
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, e *scim.Error) {
	if e.Status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", `Bearer realm="scim"`)
	}
	writeJSON(w, e.Status, e.Body())
}

// baseURL is the externally visible URL of the SCIM root, derived from the request and proxy headers.
func (h *Handler) baseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if v := r.Header.Get("X-Forwarded-Proto"); h.TrustForwarded && v != "" {
		scheme, _, _ = strings.Cut(v, ",")
	}
	host := r.Host
	if v := r.Header.Get("X-Forwarded-Host"); h.TrustForwarded && v != "" {
		host, _, _ = strings.Cut(v, ",")
	}
	prefix := ""
	if i := strings.Index(r.URL.Path, PathPrefix); i > 0 {
		prefix = r.URL.Path[:i]
	}
	return strings.TrimSpace(scheme) + "://" + strings.TrimSpace(host) + prefix + PathPrefix
}

// ServeHTTP authenticates the client and dispatches by resource.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token, ok := h.authenticate(r)
	if !ok {
		writeError(w, &scim.Error{Status: http.StatusUnauthorized, Detail: "invalid or missing bearer token"})
		return
	}
	i := strings.Index(r.URL.Path, PathPrefix)
	if i < 0 {
		writeError(w, &scim.Error{Status: http.StatusNotFound, Detail: "unknown path"})
		return
	}
	rest := strings.Trim(r.URL.Path[i+len(PathPrefix):], "/")
	parts := strings.Split(rest, "/")
	base := h.baseURL(r)
	var err error
	switch strings.ToLower(parts[0]) {
	case "serviceproviderconfig":
		err = h.discovery(w, r, parts, base)
	case "resourcetypes", "schemas":
		err = h.discovery(w, r, parts, base)
	case "users":
		err = h.users(w, r, parts[1:], token.Company, base)
	case "groups":
		err = h.groups(w, r, parts[1:], token.Company, base)
	default:
		err = &scim.Error{Status: http.StatusNotFound, Detail: "unknown resource " + rest}
	}
	if err == nil {
		return
	}
	if se, ok := errors.AsType[*scim.Error](err); ok {
		writeError(w, se)
		return
	}
	h.logger().Error("scim request failed", "method", r.Method, "path", r.URL.Path, "error", err)
	writeError(w, &scim.Error{Status: http.StatusInternalServerError, Detail: "internal server error"})
}

func methodNotAllowed(r *http.Request) *scim.Error {
	return &scim.Error{Status: http.StatusMethodNotAllowed, Detail: r.Method + " is not supported on this resource"}
}

func (h *Handler) discovery(w http.ResponseWriter, r *http.Request, parts []string, base string) error {
	if r.Method != http.MethodGet {
		return methodNotAllowed(r)
	}
	svc := h.Service
	switch strings.ToLower(parts[0]) {
	case "serviceproviderconfig":
		writeJSON(w, http.StatusOK, svc.ServiceProviderConfig(base))
		return nil
	case "resourcetypes":
		return listOrOne(w, svc.ResourceTypes(base), parts, "id")
	}
	return listOrOne(w, svc.Schemas(base), parts, "id")
}

func listOrOne(w http.ResponseWriter, items []map[string]any, parts []string, key string) error {
	if len(parts) == 1 {
		writeJSON(w, http.StatusOK, map[string]any{
			"schemas": []string{scim.SchemaListResponse}, "totalResults": len(items), "startIndex": 1,
			"itemsPerPage": len(items), "Resources": items,
		})
		return nil
	}
	for _, it := range items {
		if it[key] == parts[1] {
			writeJSON(w, http.StatusOK, it)
			return nil
		}
	}
	return &scim.Error{Status: http.StatusNotFound, Detail: parts[1] + " not found"}
}

func readBody(r *http.Request) (map[string]any, error) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil {
		return nil, &scim.Error{Status: http.StatusBadRequest, ScimType: "invalidSyntax", Detail: "cannot read the request body"}
	}
	if len(raw) > maxBody {
		return nil, &scim.Error{Status: http.StatusRequestEntityTooLarge, Detail: "request body is too large"}
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil || body == nil {
		return nil, &scim.Error{Status: http.StatusBadRequest, ScimType: "invalidSyntax", Detail: "the body must be a JSON object"}
	}
	return body, nil
}

func pageOf(r *http.Request) (string, scim.Page, error) {
	q := r.URL.Query()
	page := scim.Page{StartIndex: 1}
	parse := func(name string) (int, bool, error) {
		raw := q.Get(name)
		if raw == "" {
			return 0, false, nil
		}
		n, err := strconv.Atoi(raw)
		if err != nil {
			return 0, false, &scim.Error{Status: http.StatusBadRequest, ScimType: "invalidValue", Detail: name + " must be an integer"}
		}
		return n, true, nil
	}
	var err error
	if page.StartIndex, _, err = parse("startIndex"); err != nil {
		return "", page, err
	}
	if page.StartIndex == 0 {
		page.StartIndex = 1
	}
	if page.Count, page.CountSet, err = parse("count"); err != nil {
		return "", page, err
	}
	return q.Get("filter"), page, nil
}

func (h *Handler) users(w http.ResponseWriter, r *http.Request, rest []string, company, base string) error {
	svc := h.Service
	if len(rest) == 0 {
		switch r.Method {
		case http.MethodGet:
			f, page, err := pageOf(r)
			if err != nil {
				return err
			}
			res, err := svc.ListUsers(r.Context(), company, base, f, page)
			return respond(w, http.StatusOK, res, err)
		case http.MethodPost:
			body, err := readBody(r)
			if err != nil {
				return err
			}
			res, err := svc.CreateUser(r.Context(), company, base, body)
			return respondCreated(w, res, err)
		}
		return methodNotAllowed(r)
	}
	id := rest[0]
	switch r.Method {
	case http.MethodGet:
		res, err := svc.GetUser(r.Context(), company, base, id)
		return respond(w, http.StatusOK, res, err)
	case http.MethodPut, http.MethodPatch:
		body, err := readBody(r)
		if err != nil {
			return err
		}
		if r.Method == http.MethodPut {
			res, err := svc.ReplaceUser(r.Context(), company, base, id, body)
			return respond(w, http.StatusOK, res, err)
		}
		res, err := svc.PatchUser(r.Context(), company, base, id, body)
		return respond(w, http.StatusOK, res, err)
	case http.MethodDelete:
		if err := svc.DeleteUser(r.Context(), company, id); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	return methodNotAllowed(r)
}

func (h *Handler) groups(w http.ResponseWriter, r *http.Request, rest []string, company, base string) error {
	svc := h.Service
	if len(rest) == 0 {
		switch r.Method {
		case http.MethodGet:
			f, page, err := pageOf(r)
			if err != nil {
				return err
			}
			res, err := svc.ListGroups(r.Context(), company, base, f, page)
			return respond(w, http.StatusOK, res, err)
		case http.MethodPost:
			body, err := readBody(r)
			if err != nil {
				return err
			}
			res, err := svc.CreateGroup(r.Context(), company, base, body)
			return respondCreated(w, res, err)
		}
		return methodNotAllowed(r)
	}
	id := rest[0]
	switch r.Method {
	case http.MethodGet:
		res, err := svc.GetGroup(r.Context(), company, base, id)
		return respond(w, http.StatusOK, res, err)
	case http.MethodPut, http.MethodPatch:
		body, err := readBody(r)
		if err != nil {
			return err
		}
		if r.Method == http.MethodPut {
			res, err := svc.ReplaceGroup(r.Context(), company, base, id, body)
			return respond(w, http.StatusOK, res, err)
		}
		res, err := svc.PatchGroup(r.Context(), company, base, id, body)
		return respond(w, http.StatusOK, res, err)
	case http.MethodDelete:
		if err := svc.DeleteGroup(r.Context(), company, id); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	return methodNotAllowed(r)
}

func respond(w http.ResponseWriter, status int, res map[string]any, err error) error {
	if err != nil {
		return err
	}
	writeJSON(w, status, res)
	return nil
}

func respondCreated(w http.ResponseWriter, res map[string]any, err error) error {
	if err != nil {
		return err
	}
	if meta, ok := res["meta"].(map[string]any); ok {
		if loc, ok := meta["location"].(string); ok {
			w.Header().Set("Location", loc)
		}
	}
	writeJSON(w, http.StatusCreated, res)
	return nil
}
