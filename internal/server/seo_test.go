package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"play-music/internal/config"
	"play-music/internal/model"
)

// seoTestServer builds a Server with the production site URL, so canonical and
// Open Graph assertions are absolute and independent of the machine.
func seoTestServer() *Server {
	return &Server{
		cfg: &config.Config{SiteURL: "https://example.test"},
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func getHTML(t *testing.T, s *Server, path string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	s.handleStatic().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec.Code, rec.Body.String()
}

// The bare domain receives brand links and is the PWA start_url, so it must be
// indexable and canonicalize to the default catalogue instead of being a
// noindex alias. Country-name slugs are resolved the same way.
func TestSEORootCanonicalizesToDefaultCatalogue(t *testing.T) {
	s := seoTestServer()
	for _, p := range []string{"/", "/index.html", "/brasil"} {
		code, body := getHTML(t, s, p)
		if code != http.StatusOK {
			t.Fatalf("%s: status = %d", p, code)
		}
		if strings.Contains(body, `content="noindex`) {
			t.Fatalf("%s: root must be indexable", p)
		}
		if !strings.Contains(body, `<link rel="canonical" href="https://example.test/br"`) {
			t.Fatalf("%s: canonical must point at /br", p)
		}
	}
}

// A public path with a trailing slash is the same document as without it: the
// canonical has no trailing slash, so a crawler does not see two URLs.
func TestSEOTrailingSlashCanonical(t *testing.T) {
	s := seoTestServer()
	_, body := getHTML(t, s, "/br/")
	if !strings.Contains(body, `<link rel="canonical" href="https://example.test/br"`) {
		t.Fatal("/br/ must canonicalize to /br")
	}
	_, body = getHTML(t, s, "/mx/")
	if !strings.Contains(body, `<link rel="canonical" href="https://example.test/mx"`) {
		t.Fatal("/mx/ must canonicalize to /mx")
	}
}

// The home page of each country is indexable, canonical and carries the site
// structured data. Checking all three countries also proves the path split
// resolves the country instead of defaulting to Brazil.
func TestSEOHomePages(t *testing.T) {
	s := seoTestServer()
	for _, tc := range []struct {
		path, lang, canonical string
	}{
		{"/br", "pt-BR", `href="https://example.test/br"`},
		{"/mx", "es", `href="https://example.test/mx"`},
		{"/co", "es", `href="https://example.test/co"`},
	} {
		code, body := getHTML(t, s, tc.path)
		if code != http.StatusOK {
			t.Fatalf("%s: status = %d", tc.path, code)
		}
		if !strings.Contains(body, `<html lang="`+tc.lang+`"`) {
			t.Fatalf("%s: missing lang=%s", tc.path, tc.lang)
		}
		if !strings.Contains(body, `<link rel="canonical" `+tc.canonical) {
			t.Fatalf("%s: missing canonical %s", tc.path, tc.canonical)
		}
		if !strings.Contains(body, `content="index, follow`) {
			t.Fatalf("%s: robots must allow indexing", tc.path)
		}
		if !strings.Contains(body, `"@type":"WebSite"`) {
			t.Fatalf("%s: missing WebSite JSON-LD", tc.path)
		}
	}
}

// A detail path for an id that does not exist must be a 404 with noindex: a
// 200 shell would let search engines index a page with no content.
func TestSEODetailMissingIs404(t *testing.T) {
	s := seoTestServer()
	for _, p := range []string{"/br/song/nao-existe", "/mx/album/nao-existe", "/br/artist/x", "/br/category/y", "/br/album"} {
		code, body := getHTML(t, s, p)
		if code != http.StatusNotFound {
			t.Fatalf("%s: status = %d, want 404", p, code)
		}
		if !strings.Contains(body, `content="noindex, follow"`) {
			t.Fatalf("%s: missing noindex", p)
		}
		if !strings.Contains(body, "<title>") {
			t.Fatalf("%s: 404 must still render the shell", p)
		}
	}
}

// Browser-only routes have no content of their own, so they must not be
// indexed, but the shell has to render exactly as before.
func TestSEOClientOnlyRoutesNoIndex(t *testing.T) {
	s := seoTestServer()
	for _, p := range []string{"/br/search", "/br/library", "/admin/login", "/anything"} {
		code, body := getHTML(t, s, p)
		if code != http.StatusOK {
			t.Fatalf("%s: status = %d", p, code)
		}
		if !strings.Contains(body, `content="noindex, follow"`) {
			t.Fatalf("%s: missing noindex", p)
		}
		if strings.Contains(body, `rel="canonical"`) {
			t.Fatalf("%s: a noindex page must not advertise a canonical", p)
		}
		if strings.Contains(body, `rel="alternate" hreflang`) {
			t.Fatalf("%s: a noindex page must not advertise hreflang alternates", p)
		}
		// Sharing a client-only route must still produce a preview card; only
		// the indexing signals are dropped.
		for _, want := range []string{`property="og:title"`, `name="twitter:card"`} {
			if !strings.Contains(body, want) {
				t.Fatalf("%s: missing %s", p, want)
			}
		}
		if strings.Contains(body, `property="og:url"`) {
			t.Fatalf("%s: og:url would name the catalogue home, not this URL", p)
		}
	}
}

// The head block is replaced exactly once and the template markers never leak
// into the response.
func TestSEOPlaceholdersReplaced(t *testing.T) {
	s := seoTestServer()
	_, body := getHTML(t, s, "/br")
	for _, marker := range []string{"SEO_HEAD_START", "SEO_HEAD_END", "SEO_BODY_START", "SEO_BODY_END"} {
		if strings.Contains(body, marker) {
			t.Fatalf("template marker %s leaked into the response", marker)
		}
	}
	if strings.Count(body, "<title>") != 1 {
		t.Fatalf("expected exactly one <title>, got %d", strings.Count(body, "<title>"))
	}
	if strings.Count(body, `<link rel="canonical"`) != 1 {
		t.Fatalf("expected exactly one canonical, got %d", strings.Count(body, `<link rel="canonical"`))
	}
}

// The noscript block is the only content a JavaScript-less crawler sees, so it
// must carry the heading and crawlable links.
func TestSEONoscriptFallback(t *testing.T) {
	s := seoTestServer()
	_, body := getHTML(t, s, "/br")
	if !strings.Contains(body, "<noscript>") {
		t.Fatal("missing noscript block")
	}
	if !strings.Contains(body, "<h1>Mi Ritmo</h1>") {
		t.Fatal("noscript block is missing the page heading")
	}
	if !strings.Contains(body, `<a href="https://example.test/br">`) {
		t.Fatal("noscript block is missing catalogue links")
	}
}

// robots.txt must point at the sitemap and keep the API and admin out, while
// leaving artwork crawlable for og:image.
func TestRobotsTxt(t *testing.T) {
	s := seoTestServer()
	rec := httptest.NewRecorder()
	s.handleRobots(rec, httptest.NewRequest(http.MethodGet, "/robots.txt", nil))
	body := rec.Body.String()
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("Content-Type = %q", ct)
	}
	for _, want := range []string{
		"Sitemap: https://example.test/sitemap.xml",
		"Allow: /api/artwork/",
		"Disallow: /api/",
		"Disallow: /admin/",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("robots.txt missing %q:\n%s", want, body)
		}
	}
}

// llms.txt is published as a short, honest map of the site.
func TestLlmsTxt(t *testing.T) {
	s := seoTestServer()
	rec := httptest.NewRecorder()
	s.handleLlmsTxt(rec, httptest.NewRequest(http.MethodGet, "/llms.txt", nil))
	body := rec.Body.String()
	if !strings.Contains(body, "# Mi Ritmo") {
		t.Fatalf("llms.txt missing heading: %s", body)
	}
	if !strings.Contains(body, "https://example.test/sitemap.xml") {
		t.Fatal("llms.txt must point at the sitemap")
	}
	if !strings.Contains(body, "https://example.test/mx") {
		t.Fatal("llms.txt must list every catalogue")
	}
}

// Without a store the sitemap must fail loudly (503) rather than serve an
// empty document that would deindex the catalogue.
func TestSitemapWithoutStore(t *testing.T) {
	s := seoTestServer()
	rec := httptest.NewRecorder()
	s.handleSitemapIndex(rec, httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/sitemaps/br/1", nil)
	req.SetPathValue("country", "br")
	req.SetPathValue("page", "1")
	s.handleSitemapCountry(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("country sitemap status = %d, want 503", rec.Code)
	}
}

// The discovery files are served by the static handler, so a crawler reaches
// them without the API or the SPA shell standing in the way.
func TestDiscoveryFilesServedByStatic(t *testing.T) {
	s := seoTestServer()
	for _, tc := range []struct{ path, contentType string }{
		{"/robots.txt", "text/plain"},
		{"/llms.txt", "text/plain"},
	} {
		code, body := getHTML(t, s, tc.path)
		if code != http.StatusOK {
			t.Fatalf("%s: status = %d", tc.path, code)
		}
		rec := httptest.NewRecorder()
		s.handleStatic().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, tc.contentType) {
			t.Fatalf("%s: Content-Type = %q, want %s", tc.path, ct, tc.contentType)
		}
		if strings.Contains(body, "<html") {
			t.Fatalf("%s: served the SPA shell instead of the file", tc.path)
		}
	}
	// The sitemap needs a store; without one it must answer 503, never the
	// shell or an empty document.
	rec := httptest.NewRecorder()
	s.handleStatic().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("/sitemap.xml: status = %d, want 503", rec.Code)
	}
	rec = httptest.NewRecorder()
	s.handleStatic().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sitemaps/br/1.xml", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("/sitemaps/br/1.xml: status = %d, want 503", rec.Code)
	}
	// A malformed sitemap name is a 404, not the shell.
	rec = httptest.NewRecorder()
	s.handleStatic().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sitemaps/br/lixo.xml", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("malformed sitemap: status = %d, want 404", rec.Code)
	}
}

// An unknown country or page is a 404, not an empty sitemap.
func TestSitemapRejectsUnknownCountryAndPage(t *testing.T) {
	s := seoTestServer()
	for _, tc := range []struct{ country, page string }{
		{"zz", "1"}, {"br", "0"}, {"br", "abc"},
	} {
		req := httptest.NewRequest(http.MethodGet, "/sitemaps/"+tc.country+"/"+tc.page, nil)
		req.SetPathValue("country", tc.country)
		req.SetPathValue("page", tc.page)
		rec := httptest.NewRecorder()
		s.handleSitemapCountry(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s/%s: status = %d, want 404", tc.country, tc.page, rec.Code)
		}
	}
}

// Security headers must be present on every response; HSTS only when the
// request arrived over TLS.
func TestSecurityHeaders(t *testing.T) {
	s := &Server{cfg: &config.Config{}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	h := s.middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	for _, h := range []string{"X-Content-Type-Options", "Referrer-Policy", "X-Frame-Options"} {
		if rec.Header().Get(h) == "" {
			t.Fatalf("missing %s", h)
		}
	}
	if rec.Header().Get("Strict-Transport-Security") != "" {
		t.Fatal("HSTS must not be sent over plain HTTP")
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Strict-Transport-Security") == "" {
		t.Fatal("HSTS must be sent behind a TLS-terminating proxy")
	}
}

// JSON-LD must stay valid JSON after the head is rendered, and must escape a
// catalogue title that tries to close the script tag.
func TestSEOSongJSONLDEscaping(t *testing.T) {
	s := seoTestServer()
	page := s.seoSong("br", "/br/song/abc", &model.Song{
		ID: "abc", Title: "Faixa </script><img src=x>", Artist: "Artista <b>", Album: "Álbum", Duration: 215,
	})
	head := s.renderSEOHead(page)
	start := strings.Index(head, `<script type="application/ld+json">`)
	end := strings.Index(head, "</script>")
	if start < 0 || end < start {
		t.Fatalf("missing JSON-LD block: %s", head)
	}
	raw := head[start+len(`<script type="application/ld+json">`) : end]
	if strings.Contains(raw, "<") {
		t.Fatalf("JSON-LD must escape angle brackets: %s", raw)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		t.Fatalf("JSON-LD is not valid JSON: %v", err)
	}
	if !strings.Contains(head, `content="noindex`) && !strings.Contains(head, `rel="canonical" href="https://example.test/br/song/abc"`) {
		t.Fatalf("missing canonical for the song page: %s", head)
	}
	if !strings.Contains(head, `property="music:duration" content="215"`) {
		t.Fatalf("missing music:duration: %s", head)
	}
}

// isoDuration is the value Google reads from MusicRecording.duration.
func TestISODuration(t *testing.T) {
	for _, tc := range []struct {
		seconds float64
		want    string
	}{
		{0, ""},
		{30, "PT30S"},
		{90, "PT1M30S"},
		{3600, "PT1H"},
		{3725, "PT1H2M5S"},
	} {
		if got := isoDuration(tc.seconds); got != tc.want {
			t.Fatalf("isoDuration(%v) = %q, want %q", tc.seconds, got, tc.want)
		}
	}
}
