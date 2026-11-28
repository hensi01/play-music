package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"play-music/internal/artwork"
	"play-music/internal/auth"
	"play-music/internal/config"
	"play-music/internal/db"
	"play-music/internal/model"
	"play-music/internal/scanner"
	"play-music/internal/storage"
	"play-music/internal/store"
)

func TestAdminCatalogPaginationAndDeletion(t *testing.T) {
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(testDisposableDB(t))
	if err != nil {
		t.Fatal(err)
	}
	base, err := pgxpool.NewWithConfig(ctx, cfg.Copy())
	if err != nil {
		t.Fatal(err)
	}
	defer base.Close()
	schema := "admin_catalog_" + store.NewID()
	if _, err := base.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer base.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := db.Migrate(ctx, pool, log); err != nil {
		t.Fatal(err)
	}

	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users(id, name, password_hash, is_admin)
		VALUES ('admin', 'Admin', 'unused', true), ('owner', 'Dona', 'unused', false)`)
	exec(`INSERT INTO songs(id, path, title, duration, created_at, country)
		SELECT 'song-' || lpad(n::text, 2, '0'), 'track-' || lpad(n::text, 2, '0') || '.mp3',
		       'Faixa ' || n, n % 5, now() + n * interval '1 second', 'mx'
		FROM generate_series(1, 26) AS n`)
	exec(`INSERT INTO categories(id, name) VALUES ('cat', 'Teste');
		INSERT INTO category_songs(category_id, song_id) VALUES ('cat', 'song-01'), ('cat', 'song-26');
		INSERT INTO artworks(entity_type, entity_id, data) VALUES ('song', 'song-26', 'cover')`)

	st := store.New(pool)
	playlist, err := st.CreatePlaylist(ctx, "owner", "Favoritas", "", []string{"song-26", "song-01"})
	if err != nil {
		t.Fatal(err)
	}
	var bucketMu sync.Mutex
	bucket := map[string]bool{"track-01.mp3": true, "track-26.mp3": true}
	failFirst := true
	s3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bucketMu.Lock()
		defer bucketMu.Unlock()
		key := strings.TrimPrefix(r.URL.Path, "/test-catalog/")
		switch r.Method {
		case http.MethodDelete:
			if key == "track-01.mp3" && failFirst {
				w.Header().Set("Content-Type", "application/xml")
				w.WriteHeader(http.StatusForbidden)
				io.WriteString(w, "<Error><Code>AccessDenied</Code></Error>")
				return
			}
			delete(bucket, key)
			w.WriteHeader(http.StatusNoContent)
		case http.MethodHead:
			if !bucket[key] {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", "42")
			w.Header().Set("Last-Modified", "Wed, 01 Jan 2025 00:00:00 GMT")
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			if r.URL.Path != "/test-catalog/" && r.URL.Path != "/test-catalog" {
				t.Errorf("scanner read an unexpected object: %s", r.URL.Path)
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/xml")
			io.WriteString(w, `<ListBucketResult><IsTruncated>false</IsTruncated><Contents>
			  <Key>old.m3u</Key><Size>12</Size><LastModified>2025-01-01T00:00:00Z</LastModified>
			  </Contents></ListBucketResult>`)
		default:
			t.Errorf("unexpected storage method: %s", r.Method)
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer s3.Close()
	strg, err := storage.New(config.S3Config{
		Endpoint: strings.TrimPrefix(s3.URL, "http://"), Bucket: "test-catalog",
		AccessKey: "test-access", SecretKey: "test-secret", Region: "us-east-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	serverCfg := &config.Config{}
	authSvc, err := auth.New(ctx, serverCfg, st)
	if err != nil {
		t.Fatal(err)
	}
	art, err := artwork.New(serverCfg, st, strg, log)
	if err != nil {
		t.Fatal(err)
	}
	sc := scanner.New(serverCfg, strg, st, art, log)
	handler := New(serverCfg, st, authSvc, nil, strg, art, sc, log).Handler()
	admin, err := authSvc.Sign(model.User{ID: "admin", IsAdmin: true})
	if err != nil {
		t.Fatal(err)
	}
	owner, err := authSvc.Sign(model.User{ID: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path, token, body string, expected int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set(auth.HeaderName, "Bearer "+token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != expected {
			t.Fatalf("%s %s: status %d, want %d (%s)", method, path, rec.Code, expected, rec.Body)
		}
		return rec.Body.Bytes()
	}

	const songsURL = "/api/admin/songs"
	const playlistsURL = "/api/admin/playlists"
	const bulkURL = songsURL + "/bulk-delete"
	const singleURL = songsURL + "/song-01"
	call("GET", playlistsURL, owner, "", 403)
	call("POST", bulkURL, owner, `{"songIds":["song-01"]}`, 403)
	call("DELETE", singleURL, owner, "", 403)
	var integration struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal(call("POST", "/api/admin/api-keys", admin, `{"name":"Fixture"}`, 201), &integration); err != nil || integration.Key == "" {
		t.Fatalf("creating integration key: %v", err)
	}
	keyRequest := httptest.NewRequest(http.MethodDelete, singleURL, nil)
	keyRequest.Header.Set(apiKeyHeader, integration.Key)
	keyResponse := httptest.NewRecorder()
	handler.ServeHTTP(keyResponse, keyRequest)
	if keyResponse.Code != http.StatusUnauthorized {
		t.Fatalf("integration key deletion: status %d, want 401", keyResponse.Code)
	}
	call("POST", bulkURL, admin, `{"songIds":["song-01"," "]}`, 400)
	call("GET", songsURL+"?page=0", admin, "", 400)
	call("GET", songsURL+"?sort=artist", admin, "", 400)

	page := func(query string) (store.AdminSongsPage, map[string][]string) {
		t.Helper()
		var result struct {
			store.AdminSongsPage
			CategoryIDs map[string][]string `json:"categoryIds"`
		}
		if err := json.Unmarshal(call("GET", songsURL+query, admin, "", 200), &result); err != nil {
			t.Fatal(err)
		}
		return result.AdminSongsPage, result.CategoryIDs
	}
	first, _ := page("?page=1")
	if first.Total != 26 || first.PageSize != 25 || len(first.Songs) != 25 || first.Songs[0].ID != "song-26" {
		t.Fatalf("unexpected newest-first page: %+v", first)
	}
	oldest, cats := page("?page=2&sort=createdAt&order=asc&country=mx")
	if oldest.Page != 2 || len(oldest.Songs) != 1 || oldest.Songs[0].ID != "song-26" || len(cats) != 1 || len(cats["song-26"]) != 1 {
		t.Fatalf("unexpected second page or categories: %+v, %v", oldest, cats)
	}
	shortest, _ := page("?sort=duration&order=asc")
	longest, _ := page("?sort=duration&order=desc")
	if shortest.Songs[0].ID != "song-05" || longest.Songs[0].ID != "song-04" {
		t.Fatal("duration ordering or ID tiebreaker incorrect")
	}
	all, _ := page("")
	if len(all.Songs) != 26 || all.Page != 0 {
		t.Fatal("unpaged catalog contract changed")
	}
	otherCountry, _ := page("?page=1&country=br")
	if otherCountry.Total != 0 || len(otherCountry.Songs) != 0 {
		t.Fatal("admin page ignored country filter")
	}

	call("PUT", "/api/playlists/"+playlist.ID, admin, `{"name":"Alterada"}`, 404)
	call("PUT", "/api/playlists/"+playlist.ID, owner, `{"name":"Favoritas da Dona"}`, 204)
	var listed []store.AdminPlaylist
	checkPlaylist := func(count int) {
		t.Helper()
		if err := json.Unmarshal(call("GET", playlistsURL, admin, "", 200), &listed); err != nil {
			t.Fatal(err)
		}
		if len(listed) != 1 || listed[0].Name != "Favoritas da Dona" || listed[0].OwnerName != "Dona" || listed[0].SongCount != count {
			t.Fatalf("unexpected playlist summary: %+v", listed)
		}
	}
	checkPlaylist(2)

	var batch struct {
		Results []songDeletionResult `json:"results"`
	}
	if err := json.Unmarshal(call("POST", bulkURL, admin, `{"songIds":["song-26","song-01","song-26"]}`, 200), &batch); err != nil {
		t.Fatal(err)
	}
	if len(batch.Results) != 2 || batch.Results[0].ID != "song-26" || batch.Results[0].Error != "" || batch.Results[1].ID != "song-01" || batch.Results[1].Error == "" {
		t.Fatalf("unexpected bulk result: %+v", batch.Results)
	}
	call("GET", "/api/songs/song-26", admin, "", 404)
	call("GET", "/api/songs/song-01", admin, "", 200)
	if exists, err := strg.ObjectExists(ctx, "track-26.mp3"); err != nil || exists {
		t.Fatalf("deleted audio still present: exists=%t err=%v", exists, err)
	}
	if _, exists, err := st.GetArt(ctx, store.EntitySong, "song-26"); err != nil || exists {
		t.Fatalf("deleted artwork still present: exists=%t err=%v", exists, err)
	}
	clamped, cats := page("?page=2")
	if clamped.Page != 1 || clamped.Total != 25 || len(cats["song-26"]) != 0 {
		t.Fatal("last page or category membership was not updated")
	}
	checkPlaylist(1)

	// A storage failure leaves both the song and its object. A database failure
	// leaves the song visible for retry, even when the object is already gone.
	bucketMu.Lock()
	stillPresent := bucket["track-01.mp3"]
	failFirst = false
	bucketMu.Unlock()
	if !stillPresent {
		t.Fatal("storage failure removed the object")
	}
	exec(`CREATE TABLE delete_block (song_id text REFERENCES songs(id) DEFERRABLE INITIALLY DEFERRED);
		INSERT INTO delete_block VALUES ('song-01')`)
	call("DELETE", singleURL, admin, "", 500)
	call("GET", "/api/songs/song-01", admin, "", 200)
	if exists, err := strg.ObjectExists(ctx, "track-01.mp3"); err != nil || exists {
		t.Fatalf("audio before retry: exists=%t err=%v", exists, err)
	}
	exec("DELETE FROM delete_block")
	call("DELETE", singleURL, admin, "", 204)
	call("DELETE", singleURL, admin, "", 204)
	checkPlaylist(0)

	sc.Run(ctx)
	if _, err := st.GetSong(ctx, "song-01"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted song after rescan: %v", err)
	}
	checkPlaylist(0)
}
