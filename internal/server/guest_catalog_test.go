package server

import (
	"context"
	"encoding/json"
	"fmt"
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

func TestGuestCatalogAndCountryFiltering(t *testing.T) {
	ctx := context.Background()
	// A private schema keeps this fixture's three tracks from colliding with the
	// songs the other integration tests seed.
	pool := testSchemaPool(t, "guest_catalog")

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
		        ($6, $7, 'Mexico and Colombia Track', 'Mariachi Guest', $3, 'Regional', 150, 'mp3', 'all')`,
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

	// The first test to run bootstraps the only admin account; sign a token for
	// whichever admin exists instead of assuming this test's credentials won.
	var adminID string
	if err := pool.QueryRow(ctx, "SELECT id FROM users WHERE is_admin LIMIT 1").Scan(&adminID); err != nil {
		t.Fatalf("admin account: %v", err)
	}
	adminToken, err := authsvc.Sign(model.User{ID: adminID, IsAdmin: true})
	if err != nil {
		t.Fatal(err)
	}
	adminCall := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set(auth.HeaderName, "Bearer "+adminToken)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	registerReq := httptest.NewRequest(http.MethodPost, "/api/register", strings.NewReader(`{"phone":"300 123 4567","country":"co"}`))
	registerRec := httptest.NewRecorder()
	handler.ServeHTTP(registerRec, registerReq)
	var registered struct {
		Token   string `json:"token"`
		Country string `json:"country"`
		Phone   string `json:"phone"`
	}
	if err := json.Unmarshal(registerRec.Body.Bytes(), &registered); err != nil || registerRec.Code != http.StatusOK || registered.Country != "co" || registered.Token == "" || !strings.HasPrefix(registered.Phone, "+57") {
		t.Fatalf("Colombia registration: status=%d result=%+v err=%v (%s)", registerRec.Code, registered, err, registerRec.Body.String())
	}
	// Retired catalogs are rejected outright instead of silently falling back.
	for _, retired := range []string{"ar", "argentina", "cl", "pe"} {
		body := fmt.Sprintf(`{"phone":"3001234567","country":%q}`, retired)
		req := httptest.NewRequest(http.MethodPost, "/api/register", strings.NewReader(body))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("register with retired country %q: status=%d want 400 (%s)", retired, rec.Code, rec.Body.String())
		}
	}
	// The same local digits may live in two different catalogs.
	for _, body := range []string{
		`{"phone":"3009999999","country":"mx"}`,
		`{"phone":"3009999999","country":"co"}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/register", strings.NewReader(body))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("same digits in separate country registrations: body=%s status=%d %s", body, rec.Code, rec.Body.String())
		}
	}
	if rec := adminCall(http.MethodPut, "/api/admin/songs/"+sharedID+"/country", `{"countries":["mx","co"],"global":false}`); rec.Code != http.StatusNoContent {
		t.Fatalf("admin assigns multiple countries: %d %s", rec.Code, rec.Body.String())
	}

	// Guest endpoints succeed without auth token.
	for _, p := range []string{"/api/home", "/api/songs", "/api/artists", "/api/albums", "/api/categories", "/api/search?q=Global", "/api/ads"} {
		if rec := callGuest(p, "mx"); rec.Code != http.StatusOK {
			t.Fatalf("guest GET %s: status = %d body=%s", p, rec.Code, rec.Body.String())
		}
	}

	if rec := callGuest("/api/songs?country=br", ""); rec.Code != http.StatusOK {
		t.Fatalf("guest br songs: %d", rec.Code)
	}

	// Country isolation for guests via X-Country or ?country=.
	ids := func(rec *httptest.ResponseRecorder) []string {
		var songs []struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &songs); err != nil {
			return nil
		}
		out := make([]string, 0, len(songs))
		for _, s := range songs {
			out = append(out, s.ID)
		}
		return out
	}
	// A retired or unknown slug must never widen the catalog to everything.
	// Asserted on this fixture's own tracks: the shared test schema can hold
	// songs from other tests, so an exact row count is not meaningful here.
	for _, stale := range []string{"ar", "cl", "pe", "zz", "all"} {
		songs := ids(callGuest("/api/songs", stale))
		if !slices.Contains(songs, globalID) || slices.Contains(songs, mxID) || slices.Contains(songs, sharedID) {
			t.Fatalf("guest %q leaked the catalog: %v, want only the default-country song", stale, songs)
		}
	}
	mxSongs := ids(callGuest("/api/songs", "mx"))
	// MX sees the global track, the MX-only track and the MX+CO track.
	if len(mxSongs) != 3 || !slices.Contains(mxSongs, globalID) || !slices.Contains(mxSongs, mxID) || !slices.Contains(mxSongs, sharedID) {
		t.Fatalf("guest mx songs = %v, want global+mx+shared", mxSongs)
	}

	brRec := callGuest("/api/songs?country=br", "")
	brSongs := ids(brRec)
	if !slices.Contains(brSongs, globalID) || slices.Contains(brSongs, mxID) || slices.Contains(brSongs, sharedID) {
		t.Fatalf("guest br songs unexpected: %v (%s)", brSongs, brRec.Body.String())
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
	for _, country := range []string{"mx", "co"} {
		songs := ids(callGuest("/api/songs", country))
		// Both catalogs must expose the shared track that was assigned to mx+co.
		if !slices.Contains(songs, sharedID) {
			t.Fatalf("guest %s songs = %v, want shared track present", country, songs)
		}
		if slices.Contains(songs, "") {
			t.Fatalf("guest %s songs contain an empty id: %v", country, songs)
		}
		if country == "co" && slices.Contains(songs, mxID) {
			t.Fatalf("guest co leaked the MX-only track: %v", songs)
		}
	}
	if rec := callGuest("/api/songs/"+sharedID, "br"); rec.Code != http.StatusNotFound {
		t.Fatalf("guest br reading mx/co song: status = %d, want 404", rec.Code)
	}

	// A signed-in client is locked to the country of its account: the URL and
	// header can no longer select another catalog.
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
	loggedSongs := ids(loggedRec)
	// The BR catalog holds only the global track; the MX-only song stays hidden
	// even though the request asked for MX.
	if len(loggedSongs) != 1 || loggedSongs[0] != globalID {
		t.Fatalf("logged-in BR client escaped to MX catalog: status=%d songs=%v (%s)", loggedRec.Code, loggedSongs, loggedRec.Body.String())
	}

	// Same lock through ?country=.
	queryReq := httptest.NewRequest(http.MethodGet, "/api/songs?country=mx", nil)
	queryReq.Header.Set(auth.HeaderName, "Bearer "+brToken)
	queryRec := httptest.NewRecorder()
	handler.ServeHTTP(queryRec, queryReq)
	loggedSongs = ids(queryRec)
	if len(loggedSongs) != 1 || loggedSongs[0] != globalID {
		t.Fatalf("logged-in BR client switched catalog via ?country=: songs=%v (%s)", loggedSongs, queryRec.Body.String())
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
	brGlobalRec := callGuest("/api/songs", "br")
	brGlobalSongs := ids(brGlobalRec)
	if len(brGlobalSongs) != 2 || !slices.Contains(brGlobalSongs, sharedID) {
		t.Fatalf("global song missing from Brazil catalog: %v (%s)", brGlobalSongs, brGlobalRec.Body.String())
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
	if rec := callGuest("/api/recommendations", "co"); rec.Code != http.StatusOK {
		t.Fatalf("guest recommendations: status = %d, want 200", rec.Code)
	}
	for _, protected := range []string{"/api/me", "/api/playlists", "/api/me/liked"} {
		if rec := callGuest(protected, "mx"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("guest protected %s: status = %d, want 401", protected, rec.Code)
		}
	}
}
