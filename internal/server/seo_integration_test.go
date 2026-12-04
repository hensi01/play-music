package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"play-music/internal/config"
	"play-music/internal/store"
)

// seedSEOCatalog inserts one artist, one album, three songs and one category,
// with a song that only belongs to the Colombian catalogue. The sitemap and the
// detail pages must agree with that scoping.
func seedSEOCatalog(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	exec(`INSERT INTO artists(id, name) VALUES ('seo-artist', 'Artista SEO')`)
	exec(`INSERT INTO albums(id, name, artist, artist_id, year) VALUES ('seo-album', 'Álbum SEO', 'Artista SEO', 'seo-artist', 2024)`)
	exec(`INSERT INTO songs(id, path, title, artist, artist_id, album, album_id, year, duration, format, country, created_at, updated_at)
		VALUES ('seo-song-1', 'seo/1.mp3', 'Faixa Um', 'Artista SEO', 'seo-artist', 'Álbum SEO', 'seo-album', 2024, 215.4, 'mp3', 'br', now(), now()),
		       ('seo-song-2', 'seo/2.mp3', 'Faixa Dois', 'Artista SEO', 'seo-artist', 'Álbum SEO', 'seo-album', 2024, 180, 'mp3', 'co', now(), now()),
		       ('seo-song-3', 'seo/3.mp3', 'Faixa Global', '', '', '', '', 0, 90, 'mp3', 'all', now(), now())`)
	exec(`INSERT INTO categories(id, name) VALUES ('seo-cat', 'Categoria SEO')`)
	exec(`INSERT INTO category_songs(category_id, song_id) VALUES ('seo-cat', 'seo-song-1')`)
}

func seoIntegrationServer(t *testing.T) *Server {
	t.Helper()
	pool := testSchemaPool(t, "seo")
	seedSEOCatalog(t, pool)
	return &Server{
		cfg:   &config.Config{SiteURL: "https://example.test"},
		store: store.New(pool),
		log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func TestSEOSitemapIntegration(t *testing.T) {
	s := seoIntegrationServer(t)
	h := s.handleStatic()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("sitemap index: status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/xml") {
		t.Fatalf("sitemap index: Content-Type = %q", ct)
	}
	index := rec.Body.String()
	for _, want := range []string{
		"https://example.test/sitemaps/br/1.xml",
		"https://example.test/sitemaps/co/1.xml",
	} {
		if !strings.Contains(index, want) {
			t.Fatalf("sitemap index missing %s:\n%s", want, index)
		}
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sitemaps/br/1.xml", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("br sitemap: status = %d", rec.Code)
	}
	br := rec.Body.String()
	for _, want := range []string{
		"https://example.test/br",
		"https://example.test/br/song/seo-song-1",
		"https://example.test/br/song/seo-song-3", // country=all is in every catalogue
		"https://example.test/br/album/seo-album",
		"https://example.test/br/artist/seo-artist",
		"https://example.test/br/category/seo-cat",
	} {
		if !strings.Contains(br, want) {
			t.Fatalf("br sitemap missing %s:\n%s", want, br)
		}
	}
	if strings.Contains(br, "seo-song-2") {
		t.Fatal("Colombian-only song leaked into the Brazilian sitemap")
	}
	if strings.Contains(br, "<changefreq>") || strings.Contains(br, "<priority>") {
		t.Fatal("sitemap must not emit values Google ignores")
	}

	// The Colombian catalogue is the mirror image.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sitemaps/co/1.xml", nil))
	co := rec.Body.String()
	if !strings.Contains(co, "seo-song-2") {
		t.Fatalf("co sitemap missing its own song:\n%s", co)
	}
	if strings.Contains(co, "seo-song-1") {
		t.Fatal("Brazilian-only song leaked into the Colombian sitemap")
	}
}

func TestSEODetailPageIntegration(t *testing.T) {
	s := seoIntegrationServer(t)
	h := s.handleStatic()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/br/song/seo-song-1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("song page: status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`<title>Faixa Um — Artista SEO | Mi Ritmo</title>`,
		`rel="canonical" href="https://example.test/br/song/seo-song-1"`,
		`property="og:type" content="music.song"`,
		`"@type":"MusicRecording"`,
		`"duration":"PT3M35S"`,
		`"@type":"MusicAlbum"`,
		`"@type":"MusicGroup"`,
		`"@type":"BreadcrumbList"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("song page missing %s:\n%s", want, body)
		}
	}

	// The album page lists its tracks and links to them.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/br/album/seo-album", nil))
	album := rec.Body.String()
	if !strings.Contains(album, `"@type":"MusicAlbum"`) {
		t.Fatalf("album page missing MusicAlbum:\n%s", album)
	}
	// Only the Brazilian and global tracks belong to the Brazilian album page.
	if !strings.Contains(album, "/br/song/seo-song-1") || strings.Contains(album, "/br/song/seo-song-2") {
		t.Fatalf("album page track list is not country-scoped:\n%s", album)
	}

	// A song from another catalogue is a 404 in this one.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/br/song/seo-song-2", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-country song: status = %d, want 404", rec.Code)
	}

	// The artist page is reachable and structured.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/br/artist/seo-artist", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"@type":"MusicGroup"`) {
		t.Fatalf("artist page: status = %d", rec.Code)
	}
}
