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
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"play-music/internal/auth"
	"play-music/internal/config"
	"play-music/internal/db"
	"play-music/internal/model"
	"play-music/internal/store"
)

// pushTestConfig enables the relay-gated endpoints without contacting it: the
// campaign handlers only need pushEnabled() to be true.
func pushTestConfig() *config.Config {
	return &config.Config{PushProvider: "relay", RelayAppID: "test", RelayAppSecret: "test", RelayVapidPublicKey: "test"}
}

// adsTestConfig is pushTestConfig plus the ad settings the fixture needs: the
// partner probe is disabled because the fixture saves synthetic creatives that
// do not exist on the real host.
func adsTestConfig() *config.Config {
	cfg := pushTestConfig()
	cfg.AdsHost = "ads.nuvexaia.online"
	cfg.AdsVerifyDisabled = true
	return cfg
}

// adminCountryFixture is a migrated schema plus an admin and one client per
// country, so a country-filtered query can be checked against known rows.
type adminCountryFixture struct {
	ctx     context.Context
	pool    *pgxpool.Pool
	handler http.Handler
	admin   string
	adminID string
	clients map[string]string
}

func newAdminCountryFixture(t *testing.T) *adminCountryFixture {
	t.Helper()
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(testDisposableDB(t))
	if err != nil {
		t.Fatal(err)
	}
	base, err := pgxpool.NewWithConfig(ctx, cfg.Copy())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(base.Close)
	schema := "admin_country_" + store.NewID()
	if _, err := base.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { base.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE") })
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := db.Migrate(ctx, pool, log); err != nil {
		t.Fatal(err)
	}
	st := store.New(pool)
	authSvc, err := auth.New(ctx, &config.Config{AdminUsername: "admin", AdminPassword: "admin-pass"}, st)
	if err != nil {
		t.Fatal(err)
	}
	// auth.New bootstraps the first admin; reuse it instead of adding a second.
	var adminID string
	if err := pool.QueryRow(ctx, "SELECT id FROM users WHERE is_admin LIMIT 1").Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	f := &adminCountryFixture{
		ctx:     ctx,
		pool:    pool,
		handler: New(adsTestConfig(), st, authSvc, nil, nil, nil, nil, log).Handler(),
		clients: map[string]string{},
		adminID: adminID,
	}
	adminToken, err := authSvc.Sign(model.User{ID: adminID, IsAdmin: true})
	if err != nil {
		t.Fatal(err)
	}
	f.admin = adminToken
	// One client per catalog, plus one admin account that must never be hidden.
	for _, c := range []string{"br", "mx", "co"} {
		id := "user-" + c
		if _, err := pool.Exec(ctx, `INSERT INTO users(id,phone,country_code,name,password_hash)
			VALUES ($1,$2,$3,$4,'x')`, id, "phone-"+c, c, "Cliente "+strings.ToUpper(c)); err != nil {
			t.Fatal(err)
		}
		token, err := authSvc.Sign(model.User{ID: id, Country: c, Phone: "phone-" + c})
		if err != nil {
			t.Fatal(err)
		}
		f.clients[c] = token
	}
	return f
}

// call issues one authenticated request and returns the decoded body.
func (f *adminCountryFixture) call(t *testing.T, method, path, token, body string, want int) []byte {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set(auth.HeaderName, "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	if rec.Code != want {
		t.Fatalf("%s %s: status %d, want %d (%s)", method, path, rec.Code, want, rec.Body)
	}
	return rec.Body.Bytes()
}

// TestAdminCountryFilters checks the seven admin listings honour ?country=.
func TestAdminCountryFilters(t *testing.T) {
	f := newAdminCountryFixture(t)
	exec := func(sql string) {
		t.Helper()
		if _, err := f.pool.Exec(f.ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO songs(id,path,title,duration,country) VALUES
		('s-br','br.mp3','BR Song',10,'br'),
		('s-mx','mx.mp3','MX Song',10,'mx'),
		('s-co','co.mp3','CO Song',10,'co'),
		('s-all','all.mp3','Global Song',10,'all');
		INSERT INTO song_countries(song_id,country) VALUES ('s-mx','mx'),('s-co','co');
		INSERT INTO artists(id,name) VALUES ('a-br','Artista BR'),('a-mx','Artista MX'),('a-empty','Artista Vazio');
		UPDATE songs SET artist_id='a-br' WHERE id='s-br';
		UPDATE songs SET artist_id='a-mx' WHERE id='s-mx';
		INSERT INTO categories(id,name) VALUES ('cat-br','Cat BR'),('cat-mx','Cat MX');
		INSERT INTO category_songs(category_id,song_id) VALUES ('cat-br','s-br'),('cat-mx','s-mx')`)

	brPlaylist, err := store.New(f.pool).CreatePlaylist(f.ctx, "user-br", "Playlist BR", "", []string{"s-br"})
	if err != nil {
		t.Fatal(err)
	}
	mxPlaylist, err := store.New(f.pool).CreatePlaylist(f.ctx, "user-mx", "Playlist MX", "", []string{"s-mx"})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("users", func(t *testing.T) {
		var br []model.User
		if err := json.Unmarshal(f.call(t, "GET", "/api/admin/users?country=br", f.admin, "", 200), &br); err != nil {
			t.Fatal(err)
		}
		names := map[string]bool{}
		for _, u := range br {
			names[u.ID] = true
		}
		if !names["user-br"] || names["user-mx"] || names["user-co"] {
			t.Fatalf("br user listing leaked other countries: %v", names)
		}
		// Admins have no country and stay visible, or the list looks empty.
		if !names[f.adminID] {
			t.Fatal("admin account disappeared from a country-filtered list")
		}
		var all []model.User
		if err := json.Unmarshal(f.call(t, "GET", "/api/admin/users", f.admin, "", 200), &all); err != nil {
			t.Fatal(err)
		}
		if len(all) != 4 {
			t.Fatalf("unfiltered user listing: got %d, want 4 (admin + one client per country)", len(all))
		}
		// Clients always belong to one catalog, so "all" must list every
		// account instead of only the global bucket (which would be just admins).
		var explicitAll []model.User
		if err := json.Unmarshal(f.call(t, "GET", "/api/admin/users?country=all", f.admin, "", 200), &explicitAll); err != nil {
			t.Fatal(err)
		}
		if len(explicitAll) != len(all) {
			t.Fatalf("country=all listing: got %d, want %d", len(explicitAll), len(all))
		}
	})

	t.Run("songs", func(t *testing.T) {
		// Both the paged and the legacy listing answer with an object that
		// carries a songs array, so the helper accepts that shape.
		ids := func(path string) []string {
			t.Helper()
			var payload struct {
				Songs []model.Song `json:"songs"`
			}
			if err := json.Unmarshal(f.call(t, "GET", path, f.admin, "", 200), &payload); err != nil {
				t.Fatal(err)
			}
			out := make([]string, 0, len(payload.Songs))
			for _, s := range payload.Songs {
				out = append(out, s.ID)
			}
			return out
		}
		br := ids("/api/admin/songs?country=br")
		// A BR listing is the global song plus the BR one, never MX or CO.
		if len(br) != 2 || !contains(br, "s-br") || !contains(br, "s-all") {
			t.Fatalf("br song listing: %v", br)
		}
		mxPaged := ids("/api/admin/songs?country=mx&page=1")
		if len(mxPaged) != 2 || !contains(mxPaged, "s-mx") || !contains(mxPaged, "s-all") {
			t.Fatalf("mx paged listing: %v", mxPaged)
		}
		if all := ids("/api/admin/songs"); len(all) != 4 {
			t.Fatalf("unfiltered song listing: %v", all)
		}
	})

	t.Run("artists", func(t *testing.T) {
		counts := func(path string) map[string]int {
			t.Helper()
			var artists []model.Artist
			if err := json.Unmarshal(f.call(t, "GET", path, f.admin, "", 200), &artists); err != nil {
				t.Fatal(err)
			}
			out := map[string]int{}
			for _, a := range artists {
				out[a.ID] = a.SongCount
			}
			return out
		}
		br := counts("/api/admin/artists?includeEmpty=true&country=br")
		if br["a-br"] != 1 || br["a-mx"] != 0 {
			t.Fatalf("br artist counts: %v", br)
		}
		if _, found := br["a-empty"]; !found {
			t.Fatal("includeEmpty lost the empty artist")
		}
		all := counts("/api/admin/artists?includeEmpty=true")
		if all["a-br"] != 1 || all["a-mx"] != 1 {
			t.Fatalf("unfiltered artist counts: %v", all)
		}
	})

	t.Run("categories", func(t *testing.T) {
		var br []model.Category
		if err := json.Unmarshal(f.call(t, "GET", "/api/admin/categories?country=br", f.admin, "", 200), &br); err != nil {
			t.Fatal(err)
		}
		if len(br) != 1 || br[0].ID != "cat-br" || br[0].SongCount != 1 {
			t.Fatalf("br categories: %+v", br)
		}
	})

	t.Run("playlists", func(t *testing.T) {
		list := func(path string) map[string]int {
			t.Helper()
			var out []store.AdminPlaylist
			if err := json.Unmarshal(f.call(t, "GET", path, f.admin, "", 200), &out); err != nil {
				t.Fatal(err)
			}
			counts := map[string]int{}
			for _, p := range out {
				counts[p.ID] = p.SongCount
			}
			return counts
		}
		br := list("/api/admin/playlists?country=br")
		if len(br) != 1 || br[brPlaylist.ID] != 1 {
			t.Fatalf("br playlists: %v", br)
		}
		both := list("/api/admin/playlists")
		if len(both) != 2 || both[mxPlaylist.ID] != 1 {
			t.Fatalf("unfiltered playlists: %v", both)
		}
	})

	t.Run("invalid country", func(t *testing.T) {
		for _, path := range []string{
			"/api/admin/users?country=zz",
			"/api/admin/songs?country=ar",
			"/api/admin/artists?country=pe",
			"/api/admin/categories?country=cl",
			"/api/admin/playlists?country=zz",
		} {
			f.call(t, "GET", path, f.admin, "", 400)
		}
	})
}

// TestAdsArePerCountry proves each catalog gets its own creative list and that
// the player endpoint follows the listener's country.
func TestAdsArePerCountry(t *testing.T) {
	f := newAdminCountryFixture(t)
	brAd := `{"frequency":2,"ads":[{"name":"BR Ad","embedUrl":"https://ads.nuvexaia.online/embed/br-ad","duration":30,"active":true}]}`
	mxAd := `{"frequency":3,"ads":[{"name":"MX Ad","embedUrl":"https://ads.nuvexaia.online/embed/mx-ad","duration":20,"active":true}]}`

	f.call(t, "PUT", "/api/admin/ads?country=br", f.admin, brAd, 200)
	f.call(t, "PUT", "/api/admin/ads?country=mx", f.admin, mxAd, 200)

	// The admin read echoes which catalog it is editing.
	for country, want := range map[string]string{"br": "BR Ad", "mx": "MX Ad", "co": ""} {
		var got struct {
			adConfig
			Country string `json:"country"`
		}
		body := f.call(t, "GET", "/api/admin/ads?country="+country, f.admin, "", 200)
		if err := json.Unmarshal(body, &got); err != nil {
			t.Fatal(err)
		}
		if got.Country != country {
			t.Fatalf("%s: echoed country %q", country, got.Country)
		}
		if want == "" {
			if len(got.Ads) != 0 {
				t.Fatalf("%s should have no ads yet: %+v", country, got.Ads)
			}
			continue
		}
		if len(got.Ads) != 1 || got.Ads[0].Name != want {
			t.Fatalf("%s ads: %+v", country, got.Ads)
		}
	}

	// A signed-in client only receives the ads of their account country.
	for country, want := range map[string]string{"br": "BR Ad", "mx": "MX Ad"} {
		var got adConfig
		body := f.call(t, "GET", "/api/ads", f.clients[country], "", 200)
		if err := json.Unmarshal(body, &got); err != nil {
			t.Fatal(err)
		}
		if len(got.Ads) != 1 || got.Ads[0].Name != want {
			t.Fatalf("client %s received %+v", country, got.Ads)
		}
	}
	// A guest uses X-Country, and Colombia has no ad yet.
	var guest adConfig
	req := httptest.NewRequest("GET", "/api/ads", nil)
	req.Header.Set("X-Country", "co")
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("guest ads: %d %s", rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &guest); err != nil {
		t.Fatal(err)
	}
	if len(guest.Ads) != 0 {
		t.Fatalf("co guest received another country's ads: %+v", guest.Ads)
	}

	// A bogus slug must not silently fall back to a country's creatives.
	f.call(t, "GET", "/api/admin/ads?country=zz", f.admin, "", 400)
	// Ads are per country, so "every country" is not a valid admin target.
	f.call(t, "GET", "/api/admin/ads?country=all", f.admin, "", 400)
	f.call(t, "PUT", "/api/admin/ads?country=all", f.admin, mxAd, 400)
}

// TestAdEventsCountOncePerPlayback covers the local delivery counter: the player
// mirrors every impression/click here, and a retry of the same playback must
// not inflate the number the admin sees.
func TestAdEventsCountOncePerPlayback(t *testing.T) {
	f := newAdminCountryFixture(t)
	brAd := `{"frequency":2,"ads":[
		{"name":"BR Ad","embedUrl":"https://ads.nuvexaia.online/embed/br-ad","duration":30,"active":true},
		{"name":"BR Ad 2","embedUrl":"https://ads.nuvexaia.online/embed/br-ad-2","duration":20,"active":true}]}`
	f.call(t, "PUT", "/api/admin/ads?country=br", f.admin, brAd, 200)
	mxAd := `{"frequency":2,"ads":[{"name":"MX Ad","embedUrl":"https://ads.nuvexaia.online/embed/mx-ad","duration":30,"active":true}]}`
	f.call(t, "PUT", "/api/admin/ads?country=mx", f.admin, mxAd, 200)

	record := func(adID, eventType, instance string, want int) {
		t.Helper()
		body := fmt.Sprintf(`{"adId":%q,"type":%q,"instanceId":%q}`, adID, eventType, instance)
		f.call(t, "POST", "/api/ads/events", f.clients["br"], body, want)
	}
	record("br-ad", "impression", "play-1", 204)
	// The same playback retried is deduped, not counted twice.
	record("br-ad", "impression", "play-1", 204)
	record("br-ad", "impression", "play-2", 204)
	record("br-ad", "click", "play-1", 204)
	record("br-ad-2", "impression", "play-1", 204)
	// A creative that is not part of this catalog is refused instead of written:
	// otherwise any client could grow the table with arbitrary ids.
	record("removed-creative", "impression", "play-1", 400)
	// Nor may one country's creative be counted under another country.
	record("mx-ad", "impression", "play-1", 400)

	// A malformed event is rejected instead of written.
	record("br-ad", "view", "play-1", 400)
	record("br-ad", "impression", "", 400)

	var got adminAdConfig
	if err := json.Unmarshal(f.call(t, "GET", "/api/admin/ads?country=br", f.admin, "", 200), &got); err != nil {
		t.Fatal(err)
	}
	stats := map[string]adStats{}
	for _, ad := range got.Ads {
		stats[ad.Name] = ad.Stats
	}
	if s := stats["BR Ad"]; s.Impressions != 2 || s.Clicks != 1 {
		t.Fatalf("br-ad stats: %+v", s)
	}
	if s := stats["BR Ad 2"]; s.Impressions != 1 || s.Clicks != 0 {
		t.Fatalf("br-ad-2 stats: %+v", s)
	}
	if got.Totals.Impressions != 3 || got.Totals.Clicks != 1 {
		t.Fatalf("country totals: %+v", got.Totals)
	}
	// Mexico must not inherit Brazil's delivery numbers.
	mx := f.call(t, "GET", "/api/admin/ads?country=mx", f.admin, "", 200)
	if err := json.Unmarshal(mx, &got); err != nil {
		t.Fatal(err)
	}
	if got.Totals.Impressions != 0 || got.Totals.Clicks != 0 {
		t.Fatalf("mx totals leaked from br: %+v", got.Totals)
	}
}

// TestAdsUnconfiguredReportsNoFrequency covers the "0 means not configured"
// contract: a country with no settings row, and a country whose creatives are
// all inactive, must both tell the player to show no ads.
func TestAdsUnconfiguredReportsNoFrequency(t *testing.T) {
	f := newAdminCountryFixture(t)
	var got adConfig
	if err := json.Unmarshal(f.call(t, "GET", "/api/ads", f.clients["co"], "", 200), &got); err != nil {
		t.Fatal(err)
	}
	if got.Frequency != 0 || len(got.Ads) != 0 {
		t.Fatalf("unconfigured country: %+v", got)
	}

	// A saved frequency with every creative inactive still means "nothing to
	// show": advertising a paused campaign would gate the listener for nothing.
	inactive := `{"frequency":5,"ads":[{"name":"Pausado","embedUrl":"https://ads.nuvexaia.online/embed/paused","duration":30,"active":false}]}`
	f.call(t, "PUT", "/api/admin/ads?country=mx", f.admin, inactive, 200)
	if err := json.Unmarshal(f.call(t, "GET", "/api/ads", f.clients["mx"], "", 200), &got); err != nil {
		t.Fatal(err)
	}
	if got.Frequency != 0 || len(got.Ads) != 0 {
		t.Fatalf("all-inactive country: %+v", got)
	}
	// The admin still sees the saved configuration, including the paused ad.
	var admin adminAdConfig
	if err := json.Unmarshal(f.call(t, "GET", "/api/admin/ads?country=mx", f.admin, "", 200), &admin); err != nil {
		t.Fatal(err)
	}
	if !admin.Configured || admin.Frequency != 5 || len(admin.Ads) != 1 || admin.Ads[0].Active {
		t.Fatalf("admin lost the saved config: %+v", admin)
	}
}

// TestNotificationsArePerCountry proves a campaign targets one audience and
// only that audience sees it in the inbox.
func TestNotificationsArePerCountry(t *testing.T) {
	f := newAdminCountryFixture(t)
	create := func(country, title string) model.PushCampaign {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"title": title, "body": "Mensagem", "country": country})
		var c model.PushCampaign
		if err := json.Unmarshal(f.call(t, "POST", "/api/admin/notifications", f.admin, string(body), 201), &c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	brCampaign := create("br", "Aviso BR")
	mxCampaign := create("mx", "Aviso MX")
	if brCampaign.Country != "br" || mxCampaign.Country != "mx" {
		t.Fatalf("campaign countries: %q %q", brCampaign.Country, mxCampaign.Country)
	}

	// The admin history filters by country.
	listed := func(path string) []model.PushCampaign {
		t.Helper()
		var out []model.PushCampaign
		if err := json.Unmarshal(f.call(t, "GET", path, f.admin, "", 200), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := listed("/api/admin/notifications?country=br"); len(got) != 1 || got[0].ID != brCampaign.ID {
		t.Fatalf("br campaign history: %+v", got)
	}
	if got := listed("/api/admin/notifications?country=co"); len(got) != 0 {
		t.Fatalf("co campaign history should be empty: %+v", got)
	}
	if got := listed("/api/admin/notifications"); len(got) != 2 {
		t.Fatalf("unfiltered history: %+v", got)
	}

	// Publish them the way the scheduler does, then read the inbox as a client.
	if _, err := f.pool.Exec(f.ctx,
		`UPDATE push_campaigns SET status='pending', scheduled_at=now()`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := f.pool.Exec(f.ctx, `
			WITH claimed AS (
				UPDATE push_campaigns SET status='sending'
				WHERE id=(SELECT id FROM push_campaigns WHERE status='pending' ORDER BY id LIMIT 1)
				RETURNING id,title,body,url,country
			)
			INSERT INTO notification_inbox(id,title,body,url,country)
			SELECT 'inbox-'||id,title,body,url,country FROM claimed`); err != nil {
			t.Fatal(err)
		}
	}
	inbox := func(token string) []model.Notification {
		t.Helper()
		var out []model.Notification
		if err := json.Unmarshal(f.call(t, "GET", "/api/notifications", token, "", 200), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	brInbox := inbox(f.clients["br"])
	if len(brInbox) != 1 || brInbox[0].Title != "Aviso BR" {
		t.Fatalf("br inbox: %+v", brInbox)
	}
	mxInbox := inbox(f.clients["mx"])
	if len(mxInbox) != 1 || mxInbox[0].Title != "Aviso MX" {
		t.Fatalf("mx inbox: %+v", mxInbox)
	}
	if coInbox := inbox(f.clients["co"]); len(coInbox) != 0 {
		t.Fatalf("co inbox received other countries' notices: %+v", coInbox)
	}

	// "all" reaches everyone.
	create("all", "Aviso Geral")
	if _, err := f.pool.Exec(f.ctx, `
		WITH claimed AS (
			UPDATE push_campaigns SET status='sending' WHERE title='Aviso Geral'
			RETURNING id,title,body,url,country
		)
		INSERT INTO notification_inbox(id,title,body,url,country)
		SELECT 'inbox-'||id,title,body,url,country FROM claimed`); err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"br", "mx", "co"} {
		if got := inbox(f.clients[c]); !containsNotification(got, "Aviso Geral") {
			t.Fatalf("global notice missing from %s inbox: %+v", c, got)
		}
	}
}

// The audience of a campaign is the subscriptions of the accounts it targets,
// so a BR send never queues a device that only serves MX users.
func TestCampaignAudienceFollowsCountry(t *testing.T) {
	f := newAdminCountryFixture(t)
	for _, c := range []string{"br", "mx"} {
		endpoint := "endpoint-" + c
		if _, err := f.pool.Exec(f.ctx, `
			INSERT INTO push_subscriptions(endpoint,user_id,relay_id,management_token,subscription_data,active)
			VALUES ($1,$2,$3,'','{"keys":{}}',true)`,
			endpoint, "user-"+c, "relay-"+c); err != nil {
			t.Fatal(err)
		}
		if _, err := f.pool.Exec(f.ctx, `INSERT INTO push_subscription_users(endpoint,user_id) VALUES ($1,$2)`,
			endpoint, "user-"+c); err != nil {
			t.Fatal(err)
		}
	}
	ids := func(country string) []string {
		t.Helper()
		got, err := store.New(f.pool).ActivePushRelayIDs(f.ctx, country)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if br := ids("br"); len(br) != 1 || br[0] != "relay-br" {
		t.Fatalf("br audience: %v", br)
	}
	if mx := ids("mx"); len(mx) != 1 || mx[0] != "relay-mx" {
		t.Fatalf("mx audience: %v", mx)
	}
	if all := ids("all"); len(all) != 2 {
		t.Fatalf("all audience: %v", all)
	}
}

func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

func containsNotification(list []model.Notification, title string) bool {
	for _, n := range list {
		if n.Title == title {
			return true
		}
	}
	return false
}
