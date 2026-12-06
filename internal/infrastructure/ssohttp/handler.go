// Package ssohttp serves the SAML endpoints under /sso/saml/{provider}.
package ssohttp

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/clearml/clearml-server/internal/application/sso"
)

// PathPrefix is where the SAML endpoints are mounted.
const PathPrefix = "/sso/saml/"

const maxFormBytes = 1 << 20

// Handler is the SAML HTTP handler.
type Handler struct {
	Service *sso.Service
	// WebURL is the browser-visible root of the web UI.
	WebURL string
	// Cookie builds the session cookie; an empty value clears it.
	Cookie     func(value string) *http.Cookie
	CookieName string
	Logger     *slog.Logger
}

func (h *Handler) logger() *slog.Logger {
	if h.Logger != nil {
		return h.Logger
	}
	return slog.Default()
}

func (h *Handler) webURL(path string, query url.Values) string {
	u := strings.TrimRight(h.WebURL, "/") + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	return u
}

func setNoStore(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
}

// ServeHTTP dispatches /sso/saml/{id}/{action}.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	i := strings.Index(r.URL.Path, PathPrefix)
	if i < 0 {
		http.NotFound(w, r)
		return
	}
	id, action, ok := strings.Cut(strings.Trim(r.URL.Path[i+len(PathPrefix):], "/"), "/")
	if !ok || id == "" {
		http.NotFound(w, r)
		return
	}
	setNoStore(w)
	switch {
	case action == "metadata" && r.Method == http.MethodGet:
		h.metadata(w, r, id)
	case action == "login" && r.Method == http.MethodGet:
		h.login(w, r, id)
	case action == "acs" && r.Method == http.MethodPost:
		h.acs(w, r, id)
	case action == "logout" && r.Method == http.MethodGet:
		h.logout(w, r, id)
	case action == "slo" && (r.Method == http.MethodGet || r.Method == http.MethodPost):
		// The identity provider returns here after single logout; the local session already ended.
		http.Redirect(w, r, h.webURL("/login", nil), http.StatusSeeOther)
	default:
		http.Error(w, "not found", http.StatusNotFound)
	}
}

func (h *Handler) unknown(w http.ResponseWriter, r *http.Request, err error) bool {
	if errors.Is(err, sso.ErrUnknownProvider) {
		http.NotFound(w, r)
		return true
	}
	return false
}

func (h *Handler) metadata(w http.ResponseWriter, r *http.Request, id string) {
	md, err := h.Service.Metadata(r.Context(), id)
	if h.unknown(w, r, err) {
		return
	}
	if err != nil {
		h.logger().Error("saml metadata failed", "provider", id, "error", err)
		http.Error(w, "metadata unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/samlmetadata+xml")
	_, _ = w.Write(md)
}

func writeRedirect(w http.ResponseWriter, r *http.Request, red *sso.Redirect) {
	if len(red.HTML) > 0 {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; form-action *")
		_, _ = w.Write(red.HTML)
		return
	}
	http.Redirect(w, r, red.URL, http.StatusFound)
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request, id string) {
	red, err := h.Service.Start(r.Context(), id, r.URL.Query().Get("next"))
	if h.unknown(w, r, err) {
		return
	}
	if err != nil {
		h.logger().Error("saml login failed to start", "provider", id, "error", err)
		h.fail(w, r, sso.CodeInvalidResponse)
		return
	}
	writeRedirect(w, r, red)
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, code string) {
	http.Redirect(w, r, h.webURL("/login", url.Values{"sso_error": {code}}), http.StatusSeeOther)
}

func (h *Handler) acs(w http.ResponseWriter, r *http.Request, id string) {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		h.logger().Warn("saml acs: unreadable form", "provider", id, "error", err)
		h.fail(w, r, sso.CodeInvalidResponse)
		return
	}
	res, err := h.Service.Complete(r.Context(), id, r.PostForm.Get("SAMLResponse"), r.PostForm.Get("RelayState"))
	if h.unknown(w, r, err) {
		return
	}
	if err != nil {
		code := sso.CodeInvalidResponse
		if f, ok := errors.AsType[*sso.Failure](err); ok {
			code = f.Code
		}
		h.logger().Warn("saml login rejected", "provider", id, "code", code, "error", err)
		h.fail(w, r, code)
		return
	}
	h.logger().Info("saml login", "provider", id)
	http.SetCookie(w, h.Cookie(res.Session.Token))
	http.Redirect(w, r, h.webURL("/sso/callback", url.Values{"next": {res.Next}, "provider": {id}}), http.StatusSeeOther)
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request, id string) {
	token := ""
	if c, err := r.Cookie(h.CookieName); err == nil {
		token = c.Value
	}
	red, err := h.Service.Logout(r.Context(), id, token)
	if h.unknown(w, r, err) {
		return
	}
	http.SetCookie(w, h.Cookie(""))
	if err != nil {
		h.logger().Error("saml logout failed", "provider", id, "error", err)
	}
	if err == nil && red != nil {
		writeRedirect(w, r, red)
		return
	}
	http.Redirect(w, r, h.webURL("/login", nil), http.StatusSeeOther)
}
