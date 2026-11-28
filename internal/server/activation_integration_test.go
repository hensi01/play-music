package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"play-music/internal/auth"
	"play-music/internal/config"
	"play-music/internal/db"
	"play-music/internal/model"
	"play-music/internal/store"
)

func TestActivationAfterTenDifferentSongsPostgres(t *testing.T) {
	ctx := context.Background()
	pool, err := db.Connect(ctx, testDisposableDB(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := db.Migrate(ctx, pool, logger); err != nil {
		t.Fatal(err)
	}
	client, other := store.NewID(), store.NewID()
	phone := "11987650001"
	if _, err := pool.Exec(ctx, "INSERT INTO users(id,password_hash,phone) VALUES($1,'',$3),($2,'',NULL)", client, other, phone); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, "DELETE FROM users WHERE id IN ($1,$2)", client, other)
	var songs []string
	for i := 0; i < 11; i++ {
		id := store.NewID()
		if _, err := pool.Exec(ctx, "INSERT INTO songs(id,path,title) VALUES($1,$2,'Test')", id, "test/"+id); err != nil {
			t.Fatal(err)
		}
		songs = append(songs, id)
	}
	defer pool.Exec(ctx, "DELETE FROM songs WHERE id = ANY($1)", songs)
	st := store.New(pool)
	cfg := &config.Config{AdminUsername: "activation-test-admin", AdminPassword: "activation-test-admin"}
	authService, err := auth.New(ctx, cfg, st)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{store: st, auth: authService, cfg: cfg, log: logger}
	handler := s.Handler()
	tokenFor := func(userID string) string {
		token, err := authService.Sign(model.User{ID: userID})
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	token := tokenFor(client)
	call := func(method, path, bearer, body string, chatGPT bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set(auth.HeaderName, "Bearer "+bearer)
		if chatGPT {
			req.Header.Set(pushUnavailableHeader, "1")
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	assertRequired := func(rec *httptest.ResponseRecorder, want bool) {
		t.Helper()
		var result struct {
			ActivationRequired *bool `json:"activationRequired"`
		}
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &result) != nil ||
			result.ActivationRequired == nil || *result.ActivationRequired != want {
			t.Fatalf("activationRequired want %v: %d %s", want, rec.Code, rec.Body.String())
		}
	}
	postListen := func(songID, playID string) {
		t.Helper()
		body := fmt.Sprintf(`{"songId":%q,"playId":%q}`, songID, playID)
		if rec := call("POST", "/api/me/listens", token, body, false); rec.Code != http.StatusNoContent {
			t.Fatalf("listen: %d %s", rec.Code, rec.Body.String())
		}
	}
	assertRequired(call("GET", "/api/me", token, "", false), false)
	for _, id := range songs[:9] {
		postListen(id, store.NewID())
	}
	alreadyUsed := store.NewID()
	postListen(songs[0], alreadyUsed)
	postListen(songs[9], alreadyUsed)
	assertRequired(call("GET", "/api/me", token, "", false), false)
	if rec := call("GET", "/api/settings", token, "", false); rec.Code != http.StatusOK {
		t.Fatalf("account with nine songs: %d %s", rec.Code, rec.Body.String())
	}

	// These writes can cross the limit together, but only one slot remains.
	var wg sync.WaitGroup
	for _, songID := range songs[9:] {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := st.RegisterQualifiedListen(ctx, client, songID, store.NewID()); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	var count int
	if err := pool.QueryRow(ctx, "SELECT cardinality(activation_song_ids) FROM users WHERE id=$1", client).Scan(&count); err != nil || count != 10 {
		t.Fatalf("distinct songs count=%d err=%v", count, err)
	}
	assertRequired(call("GET", "/api/me", token, "", false), false)
	assertRequired(call("POST", "/auth/login", "", fmt.Sprintf(`{"phone":%q}`, phone), false), false)
	assertRequired(call("GET", "/api/me", tokenFor(other), "", false), false)
	if rec := call("GET", "/api/settings", token, "", false); rec.Code != http.StatusOK {
		t.Fatalf("account with ten songs should remain unblocked: %d %s", rec.Code, rec.Body.String())
	}
	if rec := call("GET", "/api/settings", token, "", true); rec.Code != http.StatusOK {
		t.Fatalf("ChatGPT mode: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := pool.Exec(ctx, "DELETE FROM songs WHERE id = ANY($1)", songs); err != nil {
		t.Fatal(err)
	}
	assertRequired(call("GET", "/api/me", token, "", false), false)

	endpoint := "https://example.com/" + store.NewID()
	if _, err := pool.Exec(ctx, "INSERT INTO push_subscriptions(endpoint,user_id,relay_id,management_token,subscription_data,active) VALUES($1,$2,$1,'','{}',true)", endpoint, client); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, "DELETE FROM push_subscriptions WHERE endpoint=$1", endpoint)
	if _, err := pool.Exec(ctx, "INSERT INTO push_subscription_users(endpoint,user_id) VALUES($1,$2)", endpoint, client); err != nil {
		t.Fatal(err)
	}
	if rec := call("GET", "/api/settings", token, "", false); rec.Code != http.StatusOK {
		t.Fatalf("account with active push: %d %s", rec.Code, rec.Body.String())
	}
}
