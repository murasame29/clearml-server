// Package fileserver serves the ClearML fileserver HTTP API.
package fileserver

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"hash/adler32"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	app "github.com/clearml/clearml-server/internal/application/fileserver"
)

// defaultMaxUploadBytes applies when no upload limit is configured.
const defaultMaxUploadBytes int64 = 2 << 30

const roleSystem = "system"

const corsMethods = "GET, HEAD, POST, OPTIONS, PUT, PATCH, DELETE"

// Handler implements the fileserver routes.
type Handler struct {
	Settings app.Settings
	Storage  Storage
	Auth     *app.Authenticator
	Logger   *slog.Logger
}

// NewHandler wraps h with the response header, CORS and optional compression layers.
func NewHandler(h *Handler) http.Handler {
	if h.Logger == nil {
		h.Logger = slog.Default()
	}
	h.Storage = Storage{Root: h.Settings.Root}
	var next http.Handler = http.HandlerFunc(h.route)
	if h.Settings.Compress {
		next = compress(next)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Server", h.Settings.ServerHeader)
		if h.applyCORS(w, r) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

// applyCORS sets CORS headers and answers preflight requests; it reports whether the request is done.
func (h *Handler) applyCORS(w http.ResponseWriter, r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	allowed := ""
	for _, o := range h.Settings.CORSOrigins {
		if o == "*" {
			allowed = "*"
			break
		}
		if o == origin {
			allowed = origin
		}
	}
	if allowed == "" {
		return false
	}
	hd := w.Header()
	hd.Set("Access-Control-Allow-Origin", allowed)
	if allowed != "*" {
		hd.Add("Vary", "Origin")
	}
	if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
		hd.Set("Access-Control-Allow-Methods", corsMethods)
		if reqHeaders := r.Header.Get("Access-Control-Request-Headers"); reqHeaders != "" {
			hd.Set("Access-Control-Allow-Headers", reqHeaders)
		}
		w.WriteHeader(http.StatusOK)
		return true
	}
	return false
}

func (h *Handler) route(w http.ResponseWriter, r *http.Request) {
	if enc := r.Header.Get("Content-Encoding"); enc != "" {
		writeText(w, http.StatusUnsupportedMediaType, fmt.Sprintf("Content encoding is not supported (%s)", enc))
		return
	}
	p := r.URL.Path
	switch {
	case p == "/" || p == "":
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			h.ping(w, r)
		case http.MethodPost:
			h.upload(w, r)
		case http.MethodOptions:
			w.Header().Set("Allow", "GET, HEAD, OPTIONS, POST")
			w.WriteHeader(http.StatusOK)
		default:
			methodNotAllowed(w, "GET, HEAD, OPTIONS, POST")
		}
	case p == "/delete_many" && h.Settings.AllowBatchDelete && r.Method == http.MethodPost:
		h.batchDelete(w, r)
	default:
		rel := strings.TrimPrefix(p, "/")
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			h.download(w, r, rel)
		case http.MethodDelete:
			h.delete(w, r, rel)
		case http.MethodOptions:
			w.Header().Set("Allow", "DELETE, GET, HEAD, OPTIONS")
			w.WriteHeader(http.StatusOK)
		default:
			methodNotAllowed(w, "DELETE, GET, HEAD, OPTIONS")
		}
	}
}

// internalSecretOK reports whether the caller proves it is the async-delete worker. The web system
// credentials reach browsers, so the role alone must not grant cross-company deletes.
func (h *Handler) internalSecretOK(r *http.Request) bool {
	want := h.Settings.Auth.InternalDeleteSecret
	got := r.Header.Get(app.HeaderInternalSecret)
	return want != "" && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func isInternalRequest(r *http.Request) bool {
	_, secret := r.Header[http.CanonicalHeaderKey(app.HeaderInternalSecret)]
	_, mode := r.Header[http.CanonicalHeaderKey(app.HeaderAuthMode)]
	return secret || mode
}

func (h *Handler) authEnabled() bool { return h.Settings.Auth.Enabled && h.Auth != nil }

// authorize validates the caller and returns the storage it may touch: its own company directory.
// Internal callers (role system) get the whole root and must name the company in each path.
func (h *Handler) authorize(w http.ResponseWriter, r *http.Request, internalOK bool) (Storage, bool) {
	if !h.authEnabled() {
		return h.Storage, true
	}
	info, aerr := h.Auth.Authenticate(r)
	if aerr != nil {
		writeAuthError(w, aerr)
		return Storage{}, false
	}
	if internalOK && isInternalRequest(r) {
		// Internal-marked requests never fall back to the company area: a bad secret must fail, not delete elsewhere.
		if info.Role != roleSystem || !h.internalSecretOK(r) {
			writeError(w, http.StatusForbidden)
			return Storage{}, false
		}
		return Storage{Root: h.Storage.Root, CompanyPrefixed: true}, true
	}
	if !ValidCompanyID(info.Company) {
		writeError(w, http.StatusForbidden)
		return Storage{}, false
	}
	return Storage{Root: filepath.Join(h.Storage.Root, info.Company)}, true
}

func (h *Handler) ping(w http.ResponseWriter, r *http.Request) {
	if h.authEnabled() {
		token, aerr := h.Auth.Token(r)
		if aerr == nil && token != "" {
			aerr = h.Auth.Validate(r)
		}
		if aerr != nil {
			writeAuthError(w, aerr)
			return
		}
	}
	writeText(w, http.StatusOK, "OK")
}

func (h *Handler) upload(w http.ResponseWriter, r *http.Request) {
	st, ok := h.authorize(w, r, false)
	if !ok {
		return
	}
	limit := h.Settings.MaxUploadBytes
	if limit <= 0 {
		limit = defaultMaxUploadBytes
	}
	if r.ContentLength > limit {
		writeError(w, http.StatusRequestEntityTooLarge)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)

	results := []string{}
	mt, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err == nil && strings.HasPrefix(mt, "multipart/") {
		if params["boundary"] == "" {
			writeError(w, http.StatusBadRequest)
			return
		}
		status := h.saveParts(r, st, &results)
		if status != 0 {
			writeError(w, status)
			return
		}
	}
	h.Logger.Info("uploaded files", slog.Int("count", len(results)))
	writeText(w, http.StatusOK, pyStringList(results))
}

// saveParts stores every file part (first one per field name); it returns a non-zero status on failure.
func (h *Handler) saveParts(r *http.Request, st Storage, results *[]string) int {
	mr, err := r.MultipartReader()
	if err != nil {
		return http.StatusBadRequest
	}
	seen := map[string]bool{}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return 0
		}
		if err != nil {
			return readStatus(err)
		}
		name := part.FormName()
		_, disp, derr := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		_, hasFile := disp["filename"]
		if derr != nil || !hasFile || name == "" || seen[name] {
			_, _ = io.Copy(io.Discard, part)
			continue
		}
		seen[name] = true
		filePath := strings.TrimLeft(name, "/")
		full, ok := st.SafeJoin(filePath)
		if !ok {
			return http.StatusNotFound
		}
		if status := h.saveFile(full, part); status != 0 {
			return status
		}
		*results = append(*results, filePath)
	}
}

func (h *Handler) saveFile(full string, src io.Reader) int {
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		h.Logger.Error("create upload folder", slog.Any("error", err))
		return http.StatusInternalServerError
	}
	f, err := os.CreateTemp(filepath.Dir(full), ".upload-*")
	if err != nil {
		h.Logger.Error("create upload file", slog.Any("error", err))
		return http.StatusInternalServerError
	}
	_, err = io.Copy(f, src)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	// Rename only on success so a failed upload keeps the existing file.
	if err == nil {
		err = os.Rename(f.Name(), full)
	}
	if err != nil {
		_ = os.Remove(f.Name())
		if status := readStatus(err); status != http.StatusBadRequest {
			return status
		}
		h.Logger.Error("write upload file", slog.Any("error", err))
		return http.StatusInternalServerError
	}
	return 0
}

func readStatus(err error) int {
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return http.StatusRequestEntityTooLarge
	}
	return http.StatusBadRequest
}

func (h *Handler) download(w http.ResponseWriter, r *http.Request, rel string) {
	scope, ok := h.authorize(w, r, false)
	if !ok {
		return
	}
	full, ok := scope.SafeJoin(rel)
	if !ok || !IsFile(full) {
		writeError(w, http.StatusNotFound)
		return
	}
	f, err := os.Open(full)
	if err != nil {
		writeError(w, http.StatusNotFound)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError)
		return
	}

	hd := w.Header()
	hd.Set("Content-Type", contentType(path.Base(rel)))
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	_, forceDownload := r.URL.Query()["download"]
	if isActiveContent(path.Base(rel)) {
		hd.Set("Content-Type", "application/octet-stream")
		forceDownload = true
	}
	if forceDownload {
		hd.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(rel)}))
	}
	etag := fmt.Sprintf(`"%d-%d-%d"`, st.ModTime().Unix(), st.Size(), adler32.Checksum([]byte(full)))
	hd.Set("ETag", etag)
	if age := h.Settings.CacheTimeoutSec; age > 0 {
		hd.Set("Cache-Control", "public, max-age="+strconv.Itoa(age))
		hd.Set("Expires", time.Now().UTC().Add(time.Duration(age)*time.Second).Format(http.TimeFormat))
	} else {
		hd.Set("Cache-Control", "no-cache")
	}
	if h.Settings.DisableBrowserCaching {
		hd.Set("Pragma-Directive", "no-cache")
		hd.Set("Cache-Directive", "no-cache")
		hd.Set("Cache-Control", "no-cache")
		hd.Set("Pragma", "no-cache")
		hd.Set("Expires", "0")
	}
	http.ServeContent(w, r, "", st.ModTime(), f)
	h.Logger.Info("downloaded file", slog.String("path", rel))
}

// contentType mirrors the Python lookup: gzip-encoded files are served as octet-stream.
func contentType(name string) string {
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".gz") || strings.HasSuffix(lower, ".tgz") {
		return "application/octet-stream"
	}
	if ct := mime.TypeByExtension(filepath.Ext(name)); ct != "" {
		return ct
	}
	return "application/octet-stream"
}

// isActiveContent reports file types a browser would execute on the file server origin.
func isActiveContent(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".html", ".htm", ".xhtml", ".shtml", ".svg", ".svgz", ".xml", ".xsl", ".js", ".mjs", ".mht", ".mhtml":
		return true
	}
	return false
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request, rel string) {
	st, ok := h.authorize(w, r, false)
	if !ok {
		return
	}
	full, ok := st.SafeJoin(rel)
	if !ok || !IsFile(full) {
		h.Logger.Error("error deleting file: not found or not a file", slog.String("path", rel))
		writeText(w, http.StatusNotFound, fmt.Sprintf("File %s not found", rel))
		return
	}
	if err := os.Remove(full); err != nil {
		h.Logger.Error("error deleting file", slog.Any("error", err))
		writeError(w, http.StatusInternalServerError)
		return
	}
	h.Logger.Info("deleted file", slog.String("path", rel))
	writeText(w, http.StatusOK, pyString(rel))
}

func (h *Handler) batchDelete(w http.ResponseWriter, r *http.Request) {
	if mode := r.Header.Get(app.HeaderAuthMode); (mode != "" || r.Header.Get(app.HeaderInternalSecret) != "") && mode != strconv.FormatBool(h.authEnabled()) {
		writeText(w, http.StatusConflict, "fileserver auth mode does not match the caller")
		return
	}
	st, ok := h.authorize(w, r, true)
	if !ok {
		return
	}
	var body any
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest)
		return
	}
	if isFalsy(body) {
		writeText(w, http.StatusBadRequest, "Json payload is missing")
		return
	}
	obj, ok := body.(map[string]any)
	if !ok {
		writeError(w, http.StatusInternalServerError)
		return
	}
	rawFiles, _ := obj["files"].([]any)
	if _, present := obj["files"]; !present || isFalsy(obj["files"]) {
		writeText(w, http.StatusBadRequest, "files are missing")
		return
	}
	files := make([]string, 0, len(rawFiles))
	for _, f := range rawFiles {
		s, ok := f.(string)
		if !ok {
			writeError(w, http.StatusInternalServerError)
			return
		}
		files = append(files, s)
	}
	res := st.DeleteMany(files)
	for _, g := range res.Errors {
		h.Logger.Error("files/folders cannot be deleted", slog.Int("count", len(g.Files)), slog.String("reason", g.Message))
	}
	h.Logger.Info("deleted files/folders", slog.Int("count", len(res.Deleted)))
	writeText(w, http.StatusOK, pyBatchResult(res))
}

// isFalsy follows Python truthiness for decoded JSON values.
func isFalsy(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case bool:
		return !t
	case float64:
		return t == 0
	case string:
		return t == ""
	case []any:
		return len(t) == 0
	case map[string]any:
		return len(t) == 0
	}
	return false
}

func writeText(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	writeError(w, http.StatusMethodNotAllowed)
}

func writeAuthError(w http.ResponseWriter, e *app.AuthError) {
	if e.Message != "" {
		writeText(w, e.Status, e.Message)
		return
	}
	writeError(w, e.Status)
}

var errorDescriptions = map[int]string{
	http.StatusBadRequest:            "The browser (or proxy) sent a request that this server could not understand.",
	http.StatusUnauthorized:          "The server could not verify that you are authorized to access the URL requested. You either supplied the wrong credentials (e.g. a bad password), or your browser doesn't understand how to supply the credentials required.",
	http.StatusNotFound:              "The requested URL was not found on the server. If you entered the URL manually please check your spelling and try again.",
	http.StatusMethodNotAllowed:      "The method is not allowed for the requested URL.",
	http.StatusRequestEntityTooLarge: "The data value transmitted exceeds the capacity limit.",
	http.StatusInternalServerError:   "The server encountered an internal error and was unable to complete your request. Either the server is overloaded or there is an error in the application.",
}

// writeError renders a werkzeug-style HTML error page.
func writeError(w http.ResponseWriter, status int) {
	name := http.StatusText(status)
	body := fmt.Sprintf("<!doctype html>\n<html lang=en>\n<title>%d %s</title>\n<h1>%s</h1>\n<p>%s</p>\n",
		status, name, name, errorDescriptions[status])
	writeText(w, status, body)
}
