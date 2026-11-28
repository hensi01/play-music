package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	rejectDeleteKey := "track-01.mp3"
	s3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bucketMu.Lock()
		defer bucketMu.Unlock()
		key := strings.TrimPrefix(r.URL.Path, "/test-catalog/")
		switch r.Method {
		case http.MethodDelete:
			if key == rejectDeleteKey {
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
			  </Contents>`)
			for key := range bucket {
				fmt.Fprintf(w, `<Contents><Key>%s</Key><Size>42</Size><LastModified>2025-01-01T00:00:00Z</LastModified></Contents>`, key)
			}
			io.WriteString(w, "</ListBucketResult>")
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
	const artistsURL = "/api/admin/artists"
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
	for _, url := range []string{singleURL, playlistsURL + "/" + playlist.ID, artistsURL + "/target"} {
		call("DELETE", url, "", "", 401)
		call("DELETE", url, owner, "", 403)
		keyRequest := httptest.NewRequest(http.MethodDelete, url, nil)
		keyRequest.Header.Set(apiKeyHeader, integration.Key)
		keyResponse := httptest.NewRecorder()
		handler.ServeHTTP(keyResponse, keyRequest)
		if keyResponse.Code != http.StatusUnauthorized {
			t.Fatalf("integration key deletion of %s: status %d, want 401", url, keyResponse.Code)
		}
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
	rejectDeleteKey = ""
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

	exec(`INSERT INTO artists(id, name) VALUES ('target', 'Alvo'), ('other', 'Outro'), ('empty', 'Vazio');
		INSERT INTO albums(id, name, artist_id) VALUES ('empty-album', 'Solo', 'target'), ('shared-album', 'Coletânea', 'target');
		UPDATE songs SET artist_id='target', album_id='empty-album', country='br' WHERE id='song-02';
		UPDATE songs SET artist_id='target', album_id='shared-album', country='co' WHERE id='song-03';
		UPDATE songs SET artist_id='other', album_id='shared-album' WHERE id='song-04';
		UPDATE songs SET size=42, mtime='2025-01-01T00:00:00Z' WHERE id IN ('song-02','song-03','song-04');
		INSERT INTO category_artists(category_id, artist_id) VALUES ('cat', 'target');
		INSERT INTO category_albums(category_id, album_id) VALUES ('cat','empty-album'), ('cat','shared-album');
		INSERT INTO category_songs(category_id, song_id) VALUES ('cat', 'song-02'), ('cat', 'song-03'), ('cat', 'song-04');
		INSERT INTO history(user_id, song_id) VALUES ('owner', 'song-02'), ('owner', 'song-03'), ('owner', 'song-04');
		INSERT INTO user_likes(user_id, entity_type, entity_id)
		VALUES ('owner','artist','target'), ('owner','album','empty-album'), ('owner','album','shared-album'),
		       ('owner','song','song-02'), ('owner','song','song-03'), ('owner','song','song-04');
		INSERT INTO artworks(entity_type, entity_id, data)
		VALUES ('artist','target','cover'), ('album','empty-album','cover'), ('album','shared-album','cover'),
		       ('song','song-02','cover'), ('song','song-03','cover'), ('song','song-04','cover')`)
	bucketMu.Lock()
	bucket["track-02.mp3"], bucket["track-03.mp3"], bucket["track-04.mp3"] = true, true, true
	rejectDeleteKey = "track-03.mp3"
	bucketMu.Unlock()

	addPlaylist := func(name string, tracks ...string) string {
		t.Helper()
		p, err := st.CreatePlaylist(ctx, "owner", name, "", tracks)
		if err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	deletedPlaylist := addPlaylist("Descartável", "song-02")
	keptPlaylist := addPlaylist("Mista", "song-02", "song-04", "song-03")
	call("DELETE", "/api/playlists/"+deletedPlaylist, admin, "", 404)
	call("DELETE", playlistsURL+"/"+deletedPlaylist, admin, "", 204)
	call("DELETE", playlistsURL+"/"+deletedPlaylist, admin, "", 204)
	call("GET", "/api/playlists/"+deletedPlaylist, owner, "", 404)
	call("GET", "/api/songs/song-02", admin, "", 200)
	checkObject := func(key string, want bool) {
		t.Helper()
		if exists, err := strg.ObjectExists(ctx, key); err != nil || exists != want {
			t.Fatalf("object %s exists=%t, want %t: %v", key, exists, want, err)
		}
	}
	checkObject("track-02.mp3", true)

	listArtists := func(url string) map[string]int {
		t.Helper()
		var artists []model.Artist
		if err := json.Unmarshal(call("GET", url, admin, "", 200), &artists); err != nil {
			t.Fatal(err)
		}
		counts := make(map[string]int, len(artists))
		for _, artist := range artists {
			counts[artist.ID] = artist.SongCount
		}
		return counts
	}
	if _, found := listArtists(artistsURL)["empty"]; found {
		t.Fatal("the existing artist list should still omit artists with no tracks")
	}
	if counts := listArtists(artistsURL + "?includeEmpty=true"); counts["target"] != 2 || counts["empty"] != 0 || len(counts) != 3 {
		t.Fatalf("unexpected administrative artist counts: %v", counts)
	}
	call("DELETE", artistsURL+"/empty", admin, "", 204)
	call("DELETE", artistsURL+"/target", admin, "", 500)
	if counts := listArtists(artistsURL + "?includeEmpty=true"); counts["target"] != 1 {
		t.Fatalf("artist and failed track should remain available for retry: %v", counts)
	}
	checkObject("track-02.mp3", false)
	checkObject("track-03.mp3", true)
	bucketMu.Lock()
	rejectDeleteKey = ""
	bucketMu.Unlock()

	call("DELETE", artistsURL+"/target", admin, "", 204)
	call("DELETE", artistsURL+"/target", admin, "", 204)
	call("GET", "/api/artists/target", admin, "", 404)
	call("GET", "/api/songs/song-02", admin, "", 404)
	call("GET", "/api/songs/song-03", admin, "", 404)
	call("GET", "/api/songs/song-04", admin, "", 200)
	checkObject("track-03.mp3", false)
	checkObject("track-04.mp3", true)
	p, err := st.GetPlaylist(ctx, "owner", keptPlaylist)
	if err != nil || len(p.Songs) != 1 || p.Songs[0].Song.ID != "song-04" {
		t.Fatalf("playlist should retain the other artist's track: %+v, %v", p, err)
	}
	assertCount := func(sql string, want int) {
		t.Helper()
		var got int
		if err := pool.QueryRow(ctx, sql).Scan(&got); err != nil || got != want {
			t.Fatalf("%s: count %d, want %d (%v)", sql, got, want, err)
		}
	}
	assertCount("SELECT count(*) FROM albums WHERE id='empty-album'", 0)
	assertCount("SELECT count(*) FROM albums WHERE id='shared-album' AND artist_id IS NULL", 1)
	assertCount("SELECT count(*) FROM category_artists WHERE artist_id='target'", 0)
	assertCount("SELECT count(*) FROM category_albums WHERE category_id='cat'", 1)
	assertCount("SELECT count(*) FROM category_songs WHERE category_id='cat'", 1)
	assertCount("SELECT count(*) FROM history WHERE user_id='owner'", 1)
	assertCount("SELECT count(*) FROM artworks", 2)
	assertCount("SELECT count(*) FROM user_likes WHERE user_id='owner'", 2)
	sc.Run(ctx)
	call("GET", "/api/artists/target", admin, "", 404)
	call("GET", "/api/songs/song-04", admin, "", 200)
}
