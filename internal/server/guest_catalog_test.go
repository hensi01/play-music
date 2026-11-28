package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"play-music/internal/auth"
	"play-music/internal/config"
	"play-music/internal/db"
	"play-music/internal/store"
)

func TestGuestCatalogAndCountryFiltering(t *testing.T) {
	url := testDisposableDB(t)
	ctx := context.Background()
	pool, err := db.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	st := store.New(pool)
	cfg := &config.Config{AdminUsername: "guest-test-admin", AdminPassword: "guest-test-password"}
	authsvc, err := auth.New(ctx, cfg, st)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{store: st, auth: authsvc, cfg: cfg, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	handler := s.Handler()

	artistID, err := st.GetOrCreateArtist(ctx, "Mariachi Guest")
	if err != nil {
		t.Fatal(err)
	}
	globalID, mxID := store.NewID(), store.NewID()
	if _, err := pool.Exec(ctx,
		`INSERT INTO songs(id, path, title, artist, artist_id, genre, duration, format, country)
		 VALUES ($1, $2, 'Global Track', 'Mariachi Guest', $3, 'Pop', 120, 'mp3', 'all'),
		        ($4, $5, 'Mexico Only Track', 'Mariachi Guest', $3, 'Regional', 150, 'mp3', 'mx')`,
		globalID, "guest/"+globalID+".mp3", artistID,
		mxID, "guest/"+mxID+".mp3",
	); err != nil {
		t.Fatal(err)
	}

	callGuest := func(path string, headerCountry string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if headerCountry != "" {
			req.Header.Set("X-Country", headerCountry)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// Guest endpoints succeed without auth token.
	for _, p := range []string{"/api/home", "/api/songs", "/api/artists", "/api/albums", "/api/categories", "/api/search?q=Global", "/api/ads"} {
		if rec := callGuest(p, "mx"); rec.Code != http.StatusOK {
			t.Fatalf("guest GET %s: status = %d body=%s", p, rec.Code, rec.Body.String())
		}
	}

	// Country isolation for guests via X-Country or ?country=.
	mxRec := callGuest("/api/songs", "mx")
	var mxSongs []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(mxRec.Body.Bytes(), &mxSongs); err != nil || len(mxSongs) != 2 {
		t.Fatalf("guest mx songs = %d err=%v (%s)", len(mxSongs), err, mxRec.Body.String())
	}

	brRec := callGuest("/api/songs?country=br", "")
	var brSongs []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(brRec.Body.Bytes(), &brSongs); err != nil || len(brSongs) != 1 || brSongs[0].ID != globalID {
		t.Fatalf("guest br songs unexpected: %+v err=%v", brSongs, err)
	}

	if rec := callGuest("/api/songs/"+mxID+"?country=br", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("guest br reading mx song: status = %d, want 404", rec.Code)
	}
	if rec := callGuest("/api/songs/"+mxID+"?country=mx", ""); rec.Code != http.StatusOK {
		t.Fatalf("guest mx reading mx song: status = %d, want 200", rec.Code)
	}
	if rec := callGuest("/api/stream/"+mxID+"?country=br", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("guest br streaming mx song: status = %d, want 404", rec.Code)
	}

	// Account-scoped routes stay protected.
	for _, protected := range []string{"/api/me", "/api/recommendations", "/api/playlists", "/api/me/liked"} {
		if rec := callGuest(protected, "mx"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("guest protected %s: status = %d, want 401", protected, rec.Code)
		}
	}
}
