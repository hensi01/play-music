package server

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// gzip must compress the HTML shell and JSON, leave artwork/media alone and
// never touch a range request.
func TestGzipMiddleware(t *testing.T) {
	h := gzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/text":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
		case "/json":
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
		case "/image":
			w.Header().Set("Content-Type", "image/jpeg")
		default:
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("Content-Range", "bytes 0-9/100")
		}
		w.Write([]byte(strings.Repeat("mi ritmo ", 100)))
	}))

	call := func(path string, hdr map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	for _, path := range []string{"/text", "/json"} {
		rec := call(path, nil)
		if rec.Header().Get("Content-Encoding") != "gzip" {
			t.Fatalf("%s: Content-Encoding = %q, want gzip", path, rec.Header().Get("Content-Encoding"))
		}
		if !strings.Contains(rec.Header().Get("Vary"), "Accept-Encoding") {
			t.Fatalf("%s: missing Vary: Accept-Encoding", path)
		}
		zr, err := gzip.NewReader(rec.Body)
		if err != nil {
			t.Fatalf("%s: body is not gzip: %v", path, err)
		}
		body, err := io.ReadAll(zr)
		if err != nil {
			t.Fatalf("%s: gunzip: %v", path, err)
		}
		if !strings.Contains(string(body), "mi ritmo") {
			t.Fatalf("%s: body lost its content", path)
		}
	}

	for _, path := range []string{"/image", "/range"} {
		rec := call(path, nil)
		if rec.Header().Get("Content-Encoding") != "" {
			t.Fatalf("%s: must not be compressed", path)
		}
	}

	// A range request must pass through even for a text type.
	rec := call("/text", map[string]string{"Range": "bytes=0-10"})
	if rec.Header().Get("Content-Encoding") != "" {
		t.Fatal("range request must not be compressed")
	}
	// A client that does not accept gzip gets the plain body.
	req := httptest.NewRequest(http.MethodGet, "/text", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "" {
		t.Fatal("client without Accept-Encoding must not receive gzip")
	}
}

// A q=0 for gzip means "don't send it", even alongside other encodings.
func TestAcceptsGzip(t *testing.T) {
	for _, tc := range []struct {
		header string
		want   bool
	}{
		{"gzip", true},
		{"deflate, gzip;q=0.8", true},
		{"gzip;q=0", false},
		{"gzip;q=0.0", false},
		{"br", false},
		{"", false},
	} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		if tc.header != "" {
			req.Header.Set("Accept-Encoding", tc.header)
		}
		if got := acceptsGzip(req); got != tc.want {
			t.Fatalf("acceptsGzip(%q) = %v, want %v", tc.header, got, tc.want)
		}
	}
}

// The whole handler must serve the discovery files compressed and keep the
// per-page head inside the compressed HTML shell.
func TestFullHandlerDiscovery(t *testing.T) {
	s := seoTestServer()
	h := s.Handler()
	for _, p := range []string{"/robots.txt", "/llms.txt"} {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status=%d", p, rec.Code)
		}
		if rec.Header().Get("Content-Encoding") != "gzip" {
			t.Fatalf("%s: not compressed", p)
		}
		zr, err := gzip.NewReader(rec.Body)
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		body, _ := io.ReadAll(zr)
		if p == "/robots.txt" && !strings.Contains(string(body), "Sitemap: https://example.test/sitemap.xml") {
			t.Fatalf("%s: bad body %q", p, string(body))
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/br", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(zr)
	if !strings.Contains(string(body), `rel="canonical" href="https://example.test/br"`) {
		t.Fatal("compressed shell lost its canonical")
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("security headers missing from the full handler")
	}
}
