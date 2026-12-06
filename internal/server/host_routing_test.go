package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"play-music/internal/auth"
	"play-music/internal/config"
	"play-music/internal/model"
	"play-music/internal/store"
)

func multiHostTestServer() *Server {
	return &Server{
		cfg: &config.Config{
			SiteURL: "https://miritmo.nuvexaia.online",
			CountryURLs: map[string]string{
				"br": "https://brmiritmo.nuvexaia.online",
				"mx": "https://mxmiritmo.nuvexaia.online",
				"co": "https://comiritmo.nuvexaia.online",
			},
		},
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func hostReq(method, host, path, body string) *http.Request {
	var rBody io.Reader
	if body != "" {
		rBody = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rBody)
	req.Host = host
	return req
}

func TestResolveHostAndSpoofProtection(t *testing.T) {
	s := multiHostTestServer()

	if got := s.resolveHost(hostReq(http.MethodGet, "mxmiritmo.nuvexaia.online", "/", "")); got.Kind != scopeCountry || got.Country != "mx" {
		t.Fatalf("expected scopeCountry(mx), got %+v", got)
	}
	if got := s.resolveHost(hostReq(http.MethodGet, "miritmo.nuvexaia.online:443", "/", "")); got.Kind != scopeMain {
		t.Fatalf("expected scopeMain for :443, got %+v", got)
	}

	// If r.Host is already a valid allowlisted host, X-Forwarded-Host must not override it.
	spoofed := hostReq(http.MethodGet, "mxmiritmo.nuvexaia.online", "/", "")
	spoofed.Header.Set("X-Forwarded-Host", "miritmo.nuvexaia.online")
	if got := s.resolveHost(spoofed); got.Kind != scopeCountry || got.Country != "mx" {
		t.Fatalf("X-Forwarded-Host overrode trusted Host: %+v", got)
	}

	// When a proxy rewrites Host to an internal service name, X-Forwarded-Host resolves against allowlist.
	proxied := hostReq(http.MethodGet, "play-music:4533", "/", "")
	proxied.Header.Set("X-Forwarded-Host", "comiritmo.nuvexaia.online, internal.local")
	if got := s.resolveHost(proxied); got.Kind != scopeCountry || got.Country != "co" {
		t.Fatalf("proxied X-Forwarded-Host failed: %+v", got)
	}

	// Unknown external hosts must never match.
	evil := hostReq(http.MethodGet, "evil.example.com", "/", "")
	evil.Header.Set("X-Forwarded-Host", "attacker.example.com")
	if got := s.resolveHost(evil); got.Kind != scopeUnknown {
		t.Fatalf("expected scopeUnknown, got %+v", got)
	}
}

func TestMultiHostStaticSEOAndIsolation(t *testing.T) {
	s := multiHostTestServer()
	h := s.Handler()

	// 1. Country subdomain home: MX gets lang="es", canonical "/", hreflang alternates, and config mode="country".
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, hostReq(http.MethodGet, "mxmiritmo.nuvexaia.online", "/", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("mx home status = %d", rec.Code)
	}
	mxHTML := rec.Body.String()
	for _, want := range []string{
		`<html lang="es"`,
		`<title>Mi Ritmo — música por categorías en México</title>`,
		`Necesitas activar JavaScript para usar Mi Ritmo.`,
		`<link rel="canonical" href="https://mxmiritmo.nuvexaia.online/"`,
		`hreflang="pt-BR" href="https://brmiritmo.nuvexaia.online/"`,
		`hreflang="es-MX" href="https://mxmiritmo.nuvexaia.online/"`,
		`hreflang="es-CO" href="https://comiritmo.nuvexaia.online/"`,
		`hreflang="x-default" href="https://miritmo.nuvexaia.online/"`,
		`mode: "country"`,
		`country: "mx"`,
	} {
		if !strings.Contains(mxHTML, want) {
			t.Fatalf("mx home missing %q", want)
		}
	}

	// CO and BR home titles respect each host's UI language.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, hostReq(http.MethodGet, "comiritmo.nuvexaia.online", "/", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `<title>Mi Ritmo — música por categorías en Colombia</title>`) {
		t.Fatalf("co home title unexpected (%d): %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, hostReq(http.MethodGet, "brmiritmo.nuvexaia.online", "/", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `<title>Mi Ritmo — player de música por categorias</title>`) {
		t.Fatalf("br home title unexpected (%d): %s", rec.Code, rec.Body.String())
	}

	// 2. Country manifest is localized for MX.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, hostReq(http.MethodGet, "mxmiritmo.nuvexaia.online", "/manifest.webmanifest", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"lang": "es"`) {
		t.Fatalf("mx manifest unexpected (%d): %s", rec.Code, rec.Body.String())
	}

	// 3. Country subdomain blocks admin UI, docs, and admin APIs.
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/admin"},
		{http.MethodGet, "/admin/login"},
		{http.MethodGet, "/docs/"},
		{http.MethodPost, "/auth/admin/login"},
		{http.MethodGet, "/api/admin/songs"},
		{http.MethodPost, "/api/scan"},
	} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, hostReq(tc.method, "mxmiritmo.nuvexaia.online", tc.path, `{}`))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("mx %s %s: status = %d, want 404", tc.method, tc.path, rec.Code)
		}
	}

	// Legacy admin fallback on /auth/login is blocked on country subdomains.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, hostReq(http.MethodPost, "mxmiritmo.nuvexaia.online", "/auth/login", `{"username":"admin","password":"secret"}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("legacy admin login on country host: status = %d, want 400", rec.Code)
	}

	// Mismatched country code on /auth/login or /api/register is rejected on country subdomains.
	for _, p := range []string{"/auth/login", "/api/register"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, hostReq(http.MethodPost, "mxmiritmo.nuvexaia.online", p, `{"phone":"11987654321","country":"br"}`))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("mismatched country %s on mx host: status = %d, want 400 (%s)", p, rec.Code, rec.Body.String())
		}
	}

	// 4. Main domain serves country selector on /, allows /admin/login and /docs/, blocks client login/catalog.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, hostReq(http.MethodGet, "miritmo.nuvexaia.online", "/", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("main home status = %d", rec.Code)
	}
	mainHTML := rec.Body.String()
	for _, want := range []string{
		`<link rel="canonical" href="https://miritmo.nuvexaia.online/"`,
		`mode: "main"`,
		`"br":"https://brmiritmo.nuvexaia.online/"`,
		`"mx":"https://mxmiritmo.nuvexaia.online/"`,
		`"co":"https://comiritmo.nuvexaia.online/"`,
		`href="https://mxmiritmo.nuvexaia.online/"`,
	} {
		if !strings.Contains(mainHTML, want) {
			t.Fatalf("main home missing %q", want)
		}
	}

	for _, p := range []string{"/admin/login", "/docs/", "/api/settings"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, hostReq(http.MethodGet, "miritmo.nuvexaia.online", p, ""))
		if rec.Code != http.StatusOK {
			t.Fatalf("main %s status = %d, want 200", p, rec.Code)
		}
	}
	if !strings.Contains(rec.Body.String(), "audioExtensions") {
		t.Fatalf("unexpected /api/settings body: %s", rec.Body.String())
	}

	// Client register/login and guest catalog are forbidden on main domain.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, hostReq(http.MethodPost, "miritmo.nuvexaia.online", "/api/register", `{"phone":"11987654321","country":"br"}`))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("main register status = %d, want 403", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, hostReq(http.MethodPost, "miritmo.nuvexaia.online", "/auth/login", `{"phone":"11987654321","country":"br"}`))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("main phone login status = %d, want 403", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, hostReq(http.MethodGet, "miritmo.nuvexaia.online", "/api/songs", ""))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("main guest /api/songs status = %d, want 403", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, hostReq(http.MethodGet, "miritmo.nuvexaia.online", "/song/abc", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("main /song/abc status = %d, want 404", rec.Code)
	}

	// 5. Legacy prefixed URLs 301 redirect to dedicated country subdomain without prefix.
	for _, tc := range []struct{ host, path, wantLoc string }{
		{"miritmo.nuvexaia.online", "/mx/song/abc?from=home", "https://mxmiritmo.nuvexaia.online/song/abc?from=home"},
		{"miritmo.nuvexaia.online", "/br", "https://brmiritmo.nuvexaia.online/"},
		{"brmiritmo.nuvexaia.online", "/co/login", "https://comiritmo.nuvexaia.online/login"},
	} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, hostReq(http.MethodGet, tc.host, tc.path, ""))
		if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != tc.wantLoc {
			t.Fatalf("%s %s: status=%d loc=%q, want 301 %q", tc.host, tc.path, rec.Code, rec.Header().Get("Location"), tc.wantLoc)
		}
	}

	// 6. Discovery files & healthcheck.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, hostReq(http.MethodGet, "mxmiritmo.nuvexaia.online", "/robots.txt", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Sitemap: https://mxmiritmo.nuvexaia.online/sitemap.xml") {
		t.Fatalf("mx robots.txt unexpected (%d): %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, hostReq(http.MethodGet, "mxmiritmo.nuvexaia.online", "/sitemaps/br/1.xml", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-country sitemap on mx host: status = %d, want 404", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, hostReq(http.MethodGet, "miritmo.nuvexaia.online", "/sitemap.xml", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<loc>https://miritmo.nuvexaia.online/</loc>") {
		t.Fatalf("main sitemap unexpected (%d): %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, hostReq(http.MethodGet, "127.0.0.1:4533", "/healthz", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("/healthz loopback status = %d, want 200", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, hostReq(http.MethodGet, "127.0.0.1:4533", "/", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("loopback / healthcheck status = %d, want 200", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, hostReq(http.MethodGet, "unknown.example.com", "/", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown external host status = %d, want 404", rec.Code)
	}
}

func TestMultiHostCatalogAuthAndSitemapIntegration(t *testing.T) {
	ctx := context.Background()
	pool := testSchemaPool(t, "multihost")
	st := store.New(pool)
	cfg := &config.Config{
		AdminUsername: "mh-admin",
		AdminPassword: "mh-password",
		SiteURL:       "https://miritmo.nuvexaia.online",
		CountryURLs: map[string]string{
			"br": "https://brmiritmo.nuvexaia.online",
			"mx": "https://mxmiritmo.nuvexaia.online",
			"co": "https://comiritmo.nuvexaia.online",
		},
	}
	authSvc, err := auth.New(ctx, cfg, st)
	if err != nil {
		t.Fatal(err)
	}
	s := New(cfg, st, authSvc, nil, nil, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	h := s.Handler()

	brSong, mxSong, allSong := store.NewID(), store.NewID(), store.NewID()
	if _, err := pool.Exec(ctx,
		`INSERT INTO songs(id, path, title, artist, duration, format, country)
		 VALUES ($1, $2, 'BR Only', 'A', 120, 'mp3', 'br'),
		        ($3, $4, 'MX Only', 'A', 120, 'mp3', 'mx'),
		        ($5, $6, 'All Countries', 'A', 120, 'mp3', 'all')`,
		brSong, "mh/"+brSong+".mp3", mxSong, "mh/"+mxSong+".mp3", allSong, "mh/"+allSong+".mp3",
	); err != nil {
		t.Fatal(err)
	}

	// Register MX user on MX subdomain without sending country in JSON.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, hostReq(http.MethodPost, "mxmiritmo.nuvexaia.online", "/api/register", `{"phone":"5512345678"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("mx register: status=%d body=%s", rec.Code, rec.Body.String())
	}
	var mxSession struct {
		Token   string `json:"token"`
		Country string `json:"country"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &mxSession); err != nil || mxSession.Country != "mx" || mxSession.Token == "" {
		t.Fatalf("unexpected mx register payload: %+v err=%v", mxSession, err)
	}

	// Guest on MX subdomain cannot spoof BR via ?country=br or X-Country: br.
	req := hostReq(http.MethodGet, "mxmiritmo.nuvexaia.online", "/api/songs?country=br", "")
	req.Header.Set("X-Country", "br")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("mx guest /api/songs: %d %s", rec.Code, rec.Body.String())
	}
	var songs []model.Song
	if err := json.Unmarshal(rec.Body.Bytes(), &songs); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, item := range songs {
		ids = append(ids, item.ID)
	}
	if slices.Contains(ids, brSong) || !slices.Contains(ids, mxSong) || !slices.Contains(ids, allSong) {
		t.Fatalf("mx guest leaked or missed songs: %v", ids)
	}

	// Cross-country JWT (MX token sent to BR subdomain) is rejected with 401.
	for _, path := range []string{"/api/me", "/api/songs"} {
		crossReq := hostReq(http.MethodGet, "brmiritmo.nuvexaia.online", path, "")
		crossReq.Header.Set(auth.HeaderName, "Bearer "+mxSession.Token)
		crossRec := httptest.NewRecorder()
		h.ServeHTTP(crossRec, crossReq)
		if crossRec.Code != http.StatusUnauthorized {
			t.Fatalf("cross-country JWT on %s: status=%d, want 401", path, crossRec.Code)
		}
	}

	// Client JWT sent to main domain is rejected with 403.
	mainClientReq := hostReq(http.MethodGet, "miritmo.nuvexaia.online", "/api/me", "")
	mainClientReq.Header.Set(auth.HeaderName, "Bearer "+mxSession.Token)
	mainClientRec := httptest.NewRecorder()
	h.ServeHTTP(mainClientRec, mainClientReq)
	if mainClientRec.Code != http.StatusForbidden {
		t.Fatalf("client JWT on main domain: status=%d, want 403", mainClientRec.Code)
	}

	// Admin logs in on main domain and accesses admin + music-down-play APIs.
	adminLoginRec := httptest.NewRecorder()
	h.ServeHTTP(adminLoginRec, hostReq(http.MethodPost, "miritmo.nuvexaia.online", "/auth/admin/login", `{"username":"mh-admin","password":"mh-password"}`))
	if adminLoginRec.Code != http.StatusOK {
		t.Fatalf("main admin login: %d %s", adminLoginRec.Code, adminLoginRec.Body.String())
	}
	var adminSession struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(adminLoginRec.Body.Bytes(), &adminSession); err != nil || adminSession.Token == "" {
		t.Fatalf("admin token decode: %v", err)
	}
	for _, p := range []string{"/api/admin/songs", "/api/songs"} {
		adminReq := hostReq(http.MethodGet, "miritmo.nuvexaia.online", p, "")
		adminReq.Header.Set(auth.HeaderName, "Bearer "+adminSession.Token)
		adminRec := httptest.NewRecorder()
		h.ServeHTTP(adminRec, adminReq)
		if adminRec.Code != http.StatusOK {
			t.Fatalf("admin on main %s: status=%d, want 200", p, adminRec.Code)
		}
	}

	// Admin token cannot be used on country subdomain.
	subAdminReq := hostReq(http.MethodGet, "mxmiritmo.nuvexaia.online", "/api/me", "")
	subAdminReq.Header.Set(auth.HeaderName, "Bearer "+adminSession.Token)
	subAdminRec := httptest.NewRecorder()
	h.ServeHTTP(subAdminRec, subAdminReq)
	if subAdminRec.Code != http.StatusUnauthorized {
		t.Fatalf("admin JWT on country host: status=%d, want 401", subAdminRec.Code)
	}

	// MX sitemap index and child sitemap contain only MX URLs without /mx prefix.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, hostReq(http.MethodGet, "mxmiritmo.nuvexaia.online", "/sitemap.xml", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "https://mxmiritmo.nuvexaia.online/sitemaps/mx/1.xml") || strings.Contains(rec.Body.String(), "/br/") {
		t.Fatalf("mx sitemap index unexpected (%d): %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, hostReq(http.MethodGet, "mxmiritmo.nuvexaia.online", "/sitemaps/mx/1.xml", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("mx sitemap child status = %d", rec.Code)
	}
	sm := rec.Body.String()
	if !strings.Contains(sm, "https://mxmiritmo.nuvexaia.online/song/"+mxSong) ||
		!strings.Contains(sm, "https://mxmiritmo.nuvexaia.online/song/"+allSong) ||
		strings.Contains(sm, brSong) ||
		strings.Contains(sm, "/mx/song/") {
		t.Fatalf("mx sitemap child unexpected:\n%s", sm)
	}

	// SEO song detail page on MX subdomain works for MX song and 404s for BR song.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, hostReq(http.MethodGet, "mxmiritmo.nuvexaia.online", "/song/"+mxSong, ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `rel="canonical" href="https://mxmiritmo.nuvexaia.online/song/`+mxSong+`"`) {
		t.Fatalf("mx detail page unexpected (%d): %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, hostReq(http.MethodGet, "mxmiritmo.nuvexaia.online", "/song/"+brSong, ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("br song on mx host: status=%d, want 404", rec.Code)
	}
}
