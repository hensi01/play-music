package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"play-music/internal/auth"
	"play-music/internal/config"
	"play-music/internal/db"
	"play-music/internal/model"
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
	globalID, mxID, sharedID := store.NewID(), store.NewID(), store.NewID()
	if _, err := pool.Exec(ctx,
		`INSERT INTO songs(id, path, title, artist, artist_id, genre, duration, format, country)
		 VALUES ($1, $2, 'Global Track', 'Mariachi Guest', $3, 'Pop', 120, 'mp3', 'all'),
		        ($4, $5, 'Mexico Only Track', 'Mariachi Guest', $3, 'Regional', 150, 'mp3', 'mx'),
		        ($6, $7, 'Argentina and Peru Track', 'Mariachi Guest', $3, 'Regional', 150, 'mp3', 'all')`,
		globalID, "guest/"+globalID+".mp3", artistID,
		mxID, "guest/"+mxID+".mp3", sharedID, "guest/"+sharedID+".mp3",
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

	admin, adminToken, err := authsvc.LoginUsername(ctx, cfg.AdminUsername, cfg.AdminPassword)
	if err != nil || !admin.IsAdmin {
		t.Fatalf("admin login: admin=%v err=%v", admin.IsAdmin, err)
	}
	adminCall := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set(auth.HeaderName, "Bearer "+adminToken)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	registerReq := httptest.NewRequest(http.MethodPost, "/api/register", strings.NewReader(`{"phone":"11 1234 5678","country":"ar"}`))
	registerRec := httptest.NewRecorder()
	handler.ServeHTTP(registerRec, registerReq)
	var registered struct {
		Token   string `json:"token"`
		Country string `json:"country"`
		Phone   string `json:"phone"`
	}
	if err := json.Unmarshal(registerRec.Body.Bytes(), &registered); err != nil || registerRec.Code != http.StatusOK || registered.Country != "ar" || registered.Token == "" || !strings.HasPrefix(registered.Phone, "+54") {
		t.Fatalf("Argentina registration: status=%d result=%+v err=%v (%s)", registerRec.Code, registered, err, registerRec.Body.String())
	}
	legacyLogin := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(`{"phone":"+54 11 1234 5678"}`))
	legacyLogin.Header.Set("Content-Type", "application/json")
	legacyLoginRec := httptest.NewRecorder()
	handler.ServeHTTP(legacyLoginRec, legacyLogin)
	if legacyLoginRec.Code != http.StatusOK {
		t.Fatalf("Argentina international login without country field: %d %s", legacyLoginRec.Code, legacyLoginRec.Body.String())
	}
	for _, body := range []string{
		`{"phone":"56912345678","country":"br"}`,
		`{"phone":"912345678","country":"cl"}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/register", strings.NewReader(body))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("same digits in separate country registrations: body=%s status=%d %s", body, rec.Code, rec.Body.String())
		}
	}
	if rec := adminCall(http.MethodPut, "/api/admin/songs/"+sharedID+"/country", `{"countries":["ar","pe"],"global":false}`); rec.Code != http.StatusNoContent {
		t.Fatalf("admin assigns multiple countries: %d %s", rec.Code, rec.Body.String())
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
	for _, country := range []string{"ar", "pe"} {
		rec := callGuest("/api/songs", country)
		var songs []struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &songs); err != nil || len(songs) != 2 || songs[0].ID != sharedID {
			t.Fatalf("guest %s songs = %+v err=%v (%s)", country, songs, err, rec.Body.String())
		}
	}
	if rec := callGuest("/api/songs/"+sharedID, "cl"); rec.Code != http.StatusNotFound {
		t.Fatalf("guest Chile reading Argentina/Peru song: status = %d, want 404", rec.Code)
	}

	// The country slug/header still selects the catalog for an authenticated
	// client whose account was created under a different country.
	brUser := &model.User{ID: store.NewID(), Phone: "11987654321", Country: "br", Name: "Brazil client"}
	if err := st.CreateUser(ctx, brUser, "unused-password-hash", nil); err != nil {
		t.Fatal(err)
	}
	brToken, err := authsvc.Sign(*brUser)
	if err != nil {
		t.Fatal(err)
	}
	loggedReq := httptest.NewRequest(http.MethodGet, "/api/songs", nil)
	loggedReq.Header.Set(auth.HeaderName, "Bearer "+brToken)
	loggedReq.Header.Set("X-Country", "mx")
	loggedRec := httptest.NewRecorder()
	handler.ServeHTTP(loggedRec, loggedReq)
	var loggedSongs []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(loggedRec.Body.Bytes(), &loggedSongs); err != nil || loggedRec.Code != http.StatusOK || len(loggedSongs) != 2 {
		t.Fatalf("logged MX catalog: status=%d songs=%+v err=%v (%s)", loggedRec.Code, loggedSongs, err, loggedRec.Body.String())
	}

	adminSongs := adminCall(http.MethodGet, "/api/admin/songs?page=1", "")
	var adminPayload struct {
		Songs []struct {
			ID        string   `json:"id"`
			Countries []string `json:"countries"`
			Global    bool     `json:"global"`
		} `json:"songs"`
	}
	if json.Unmarshal(adminSongs.Body.Bytes(), &adminPayload) != nil || adminSongs.Code != http.StatusOK {
		t.Fatalf("admin songs response: %d %s", adminSongs.Code, adminSongs.Body.String())
	}
	foundAssignments := false
	for _, song := range adminPayload.Songs {
		if song.ID == sharedID {
			foundAssignments = len(song.Countries) == 2 && !song.Global
		}
	}
	if !foundAssignments {
		t.Fatalf("admin song assignments not returned: %+v", adminPayload.Songs)
	}
	if rec := adminCall(http.MethodPut, "/api/admin/songs/"+sharedID+"/country", `{"countries":[],"global":true}`); rec.Code != http.StatusNoContent {
		t.Fatalf("admin makes song global: %d %s", rec.Code, rec.Body.String())
	}
	clRec := callGuest("/api/songs", "cl")
	var clSongs []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(clRec.Body.Bytes(), &clSongs); err != nil || len(clSongs) != 2 || clSongs[0].ID != sharedID {
		t.Fatalf("global song missing from Chile catalog: %+v err=%v (%s)", clSongs, err, clRec.Body.String())
	}
	globalAdminSongs := adminCall(http.MethodGet, "/api/admin/songs?page=1", "")
	adminPayload.Songs = nil
	if json.Unmarshal(globalAdminSongs.Body.Bytes(), &adminPayload) != nil || globalAdminSongs.Code != http.StatusOK {
		t.Fatalf("admin global assignment response: %d %s", globalAdminSongs.Code, globalAdminSongs.Body.String())
	}
	foundGlobal := false
	for _, song := range adminPayload.Songs {
		if song.ID == sharedID {
			foundGlobal = song.Global && len(song.Countries) == 0
		}
	}
	if !foundGlobal {
		t.Fatalf("admin did not return global assignment: %+v", adminPayload.Songs)
	}

	// Account-scoped routes stay protected.
	if rec := callGuest("/api/recommendations", "ar"); rec.Code != http.StatusOK {
		t.Fatalf("guest recommendations: status = %d, want 200", rec.Code)
	}
	for _, protected := range []string{"/api/me", "/api/playlists", "/api/me/liked"} {
		if rec := callGuest(protected, "mx"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("guest protected %s: status = %d, want 401", protected, rec.Code)
		}
	}
}
