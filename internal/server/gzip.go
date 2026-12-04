package server

import (
	"compress/gzip"
	"net/http"
	"strings"
)

// gzipResponseWriter compresses text responses only. The decision is made when
// the handler writes the header, so audio streams, artwork and range requests
// pass through untouched: a compressed byte range would corrupt playback.
type gzipResponseWriter struct {
	http.ResponseWriter
	gz          *gzip.Writer
	passthrough bool
	wroteHeader bool
}

func (w *gzipResponseWriter) WriteHeader(status int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	if !compressible(w.Header()) {
		w.passthrough = true
		w.ResponseWriter.WriteHeader(status)
		return
	}
	w.Header().Del("Content-Length")
	w.Header().Set("Content-Encoding", "gzip")
	w.ResponseWriter.WriteHeader(status)
}

func (w *gzipResponseWriter) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	if w.passthrough {
		return w.ResponseWriter.Write(p)
	}
	if w.gz == nil {
		w.gz = gzip.NewWriter(w.ResponseWriter)
	}
	return w.gz.Write(p)
}

// Flush keeps streaming responses (server-sent events, chunked HTML) working
// when they are compressed.
func (w *gzipResponseWriter) Flush() {
	if w.gz != nil {
		_ = w.gz.Flush()
	}
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *gzipResponseWriter) close() {
	if w.gz != nil {
		_ = w.gz.Close()
		w.gz = nil
	}
}

// compressible reports whether the response type benefits from gzip. Media and
// already-compressed binaries never do, and Content-Range means a partial
// response that must not be re-encoded.
func compressible(h http.Header) bool {
	if h.Get("Content-Range") != "" {
		return false
	}
	ct := strings.ToLower(h.Get("Content-Type"))
	switch {
	case strings.HasPrefix(ct, "text/"):
		return true
	case strings.HasPrefix(ct, "application/json"),
		strings.HasPrefix(ct, "application/xml"),
		strings.HasPrefix(ct, "application/javascript"),
		strings.HasPrefix(ct, "application/manifest+json"),
		strings.HasPrefix(ct, "application/ld+json"),
		strings.HasPrefix(ct, "image/svg+xml"):
		return true
	}
	return false
}

// acceptsGzip matches the token list, including a wildcard, without trusting a
// q-value of zero.
func acceptsGzip(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		token, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if !strings.EqualFold(strings.TrimSpace(token), "gzip") {
			continue
		}
		if strings.Contains(strings.ReplaceAll(params, " ", ""), "q=0") {
			// q=0 (or q=0.0 / 0.000) means "not acceptable". A q=0.8 is a
			// preference, not a refusal.
			value := strings.TrimPrefix(strings.ReplaceAll(params, " ", ""), "q=")
			if strings.HasPrefix(value, "0") && strings.Trim(value[1:], "0.") == "" {
				return false
			}
		}
		return true
	}
	return false
}

// gzipMiddleware compresses eligible responses. It sits below the security
// headers and above the mux, so it sees the handler's final Content-Type.
func gzipMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Every response varies on the encoding, compressed or not: a shared
		// cache that saw one plain response must not replay it to a client that
		// accepts gzip (or the reverse).
		w.Header().Add("Vary", "Accept-Encoding")
		if r.Method == http.MethodHead || r.Header.Get("Range") != "" || !acceptsGzip(r) {
			next.ServeHTTP(w, r)
			return
		}
		gw := &gzipResponseWriter{ResponseWriter: w}
		defer gw.close()
		next.ServeHTTP(gw, r)
	})
}
