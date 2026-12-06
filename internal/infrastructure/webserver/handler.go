// Package webserver serves the built ClearML Web UI with SPA fallback.
package webserver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const (
	indexFile      = "index.html"
	immutableCache = "public, max-age=31536000, immutable"
	revalidate     = "no-cache"
)

// Handler serves files from a static root; unknown extension-less paths fall back to index.html.
type Handler struct {
	root    *os.Root
	widgets *os.Root
	logger  *slog.Logger
}

// NewHandler opens the static root. The caller must Close the handler.
func NewHandler(staticRoot string, logger *slog.Logger) (*Handler, error) {
	return NewHandlerWithWidgets(staticRoot, "", logger)
}

// NewHandlerWithWidgets also serves /widgets/ from widgetsRoot when it exists.
func NewHandlerWithWidgets(staticRoot, widgetsRoot string, logger *slog.Logger) (*Handler, error) {
	root, err := os.OpenRoot(staticRoot)
	if err != nil {
		return nil, fmt.Errorf("new handler with widgets: open root: %w", err)
	}
	if logger == nil {
		logger = slog.Default()
	}
	handler := &Handler{root: root, logger: logger}
	if widgetsRoot != "" {
		widgets, err := os.OpenRoot(widgetsRoot)
		if err == nil {
			handler.widgets = widgets
		} else if !errors.Is(err, os.ErrNotExist) {
			_ = root.Close()
			return nil, fmt.Errorf("new handler with widgets: open root: %w", err)
		}
	}
	return handler, nil
}

func (h *Handler) Close() error {
	if h.widgets != nil {
		_ = h.widgets.Close()
	}
	if err := h.root.Close(); err != nil {
		return fmt.Errorf("close root: %w", err)
	}
	return nil
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	setSecurityHeaders(w)
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	if h.widgets != nil && strings.HasPrefix(r.URL.Path, "/widgets/") {
		name, ok := cleanName(strings.TrimPrefix(r.URL.Path, "/widgets/"))
		if !ok || name == "" || !h.serveFileFrom(h.widgets, w, r, name) {
			http.NotFound(w, r)
		}
		return
	}

	name, ok := cleanName(r.URL.Path)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if name != "" && h.serveFile(w, r, name) {
		return
	}
	// Missing assets (anything with a file extension) must 404 instead of returning HTML.
	if name != "" && path.Ext(name) != "" {
		http.NotFound(w, r)
		return
	}
	if !h.serveFile(w, r, indexFile) {
		http.Error(w, "index.html not found", http.StatusNotFound)
	}
}

// cleanName turns a URL path into a root-relative name; hidden segments and traversal are rejected.
func cleanName(p string) (string, bool) {
	if strings.ContainsRune(p, 0) || strings.Contains(p, "\\") {
		return "", false
	}
	name := strings.Trim(path.Clean("/"+p), "/")
	for seg := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(seg, ".") && seg != "" {
			return "", false
		}
	}
	return name, true
}

func (h *Handler) serveFile(w http.ResponseWriter, r *http.Request, name string) bool {
	return h.serveFileFrom(h.root, w, r, name)
}

func (h *Handler) serveFileFrom(root *os.Root, w http.ResponseWriter, r *http.Request, name string) bool {
	f, err := root.Open(filepath.FromSlash(name))
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		return false
	}

	hd := w.Header()
	ct := mime.TypeByExtension(path.Ext(name))
	if ct == "" {
		ct = "application/octet-stream"
	}
	hd.Set("Content-Type", ct)
	if name != indexFile && strings.HasPrefix(name, "static/") {
		hd.Set("Cache-Control", immutableCache)
	} else {
		hd.Set("Cache-Control", revalidate)
	}
	http.ServeContent(w, r, "", st.ModTime(), f)
	return true
}

func setSecurityHeaders(w http.ResponseWriter) {
	hd := w.Header()
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("X-Frame-Options", "SAMEORIGIN")
	hd.Set("Referrer-Policy", "strict-origin-when-cross-origin")
}

// Serve runs handler on addr until ctx is cancelled, then shuts down gracefully.
func Serve(ctx context.Context, addr string, handler http.Handler, logger *slog.Logger) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		logger.Info("starting webserver", slog.String("address", addr))
		errCh <- srv.ListenAndServe()
	}()
	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
		logger.Info("stopping webserver")
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("serve: shutdown: %w", err)
	}
	if err := <-errCh; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
