package fileserver

import (
	"compress/gzip"
	"net/http"
	"strconv"
	"strings"
)

const gzipMinSize = 500

var compressibleTypes = map[string]bool{
	"text/html": true, "text/css": true, "text/xml": true, "application/json": true,
	"application/javascript": true, "application/manifest+json": true,
	"application/vnd.api+json": true, "image/svg+xml": true, "text/markdown": true, "text/csv": true,
}

// compress gzips eligible responses, mirroring the Flask-Compress defaults.
func compress(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") || r.Header.Get("Range") != "" {
			next.ServeHTTP(w, r)
			return
		}
		gw := &gzipWriter{ResponseWriter: w}
		defer gw.close()
		next.ServeHTTP(gw, r)
	})
}

type gzipWriter struct {
	http.ResponseWriter
	zw          *gzip.Writer
	wroteHeader bool
}

func (g *gzipWriter) WriteHeader(code int) {
	if g.wroteHeader {
		return
	}
	g.wroteHeader = true
	h := g.Header()
	ct := strings.TrimSpace(strings.SplitN(h.Get("Content-Type"), ";", 2)[0])
	if code >= 200 && code < 300 && code != http.StatusNoContent && compressibleTypes[ct] {
		h.Add("Vary", "Accept-Encoding")
		size, _ := strconv.Atoi(h.Get("Content-Length"))
		if h.Get("Content-Encoding") == "" && (h.Get("Content-Length") == "" || size >= gzipMinSize) {
			h.Del("Content-Length")
			h.Set("Content-Encoding", "gzip")
			if etag := h.Get("ETag"); etag != "" && !strings.HasPrefix(etag, "W/") {
				h.Set("ETag", "W/"+etag)
			}
			g.zw = gzip.NewWriter(g.ResponseWriter)
		}
	}
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzipWriter) Write(p []byte) (int, error) {
	if !g.wroteHeader {
		g.WriteHeader(http.StatusOK)
	}
	if g.zw != nil {
		return g.zw.Write(p)
	}
	return g.ResponseWriter.Write(p)
}

func (g *gzipWriter) close() {
	if g.zw != nil {
		_ = g.zw.Close()
	}
}

func (g *gzipWriter) Unwrap() http.ResponseWriter { return g.ResponseWriter }
