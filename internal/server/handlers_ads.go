package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"play-music/internal/phone"
	"play-music/internal/store"
)

// errAdsNeedCountry rejects "every country" on the admin ad endpoints: there is
// one configuration per country, so the caller must name exactly one.
var errAdsNeedCountry = errors.New("informe o país dos anúncios")

// adValidationError carries the field that failed so the admin screen can point
// at the offending input instead of showing one generic message.
type adValidationError struct {
	Field string
	Msg   string
}

func (e *adValidationError) Error() string { return e.Msg }

type adEntry struct {
	// ID is the creative's stable identifier. For a partner creative it is the
	// id in /embed/<id>; for a direct image it is derived from the file URL.
	// The player echoes it back so the local counter can attribute the view.
	ID string `json:"id,omitempty"`
	// Kind is "image" for a direct image file on the partner's host, and empty
	// (or "embed") for a creative played through the partner's /embed/ page.
	Kind     string `json:"kind,omitempty"`
	Name     string `json:"name"`
	EmbedURL string `json:"embedUrl"`
	Duration int    `json:"duration"`
	Active   bool   `json:"active"`
}

const (
	adKindEmbed = "embed"
	adKindImage = "image"
)

// adImageExt are the formats a browser renders inside <img>. The extension is
// checked because the partner's host also serves HTML routes: pointing an
// <img> at /embed/<id> would load a page, not a picture.
var adImageExt = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".webp": true,
	".gif": true, ".avif": true,
}

// creativeID is the id under which a creative is counted and reported. Older
// configurations predate the id field, so the embed URL still answers for them.
func (a adEntry) creativeID() string {
	if a.ID != "" {
		return a.ID
	}
	return adEmbedID(a.EmbedURL)
}

type adConfig struct {
	// Frequency is "how many songs between ads". Zero means the country has
	// never been configured; readAds reports that through configured.
	Frequency int       `json:"frequency"`
	Ads       []adEntry `json:"ads"`
}

// adStats is the local delivery counter of one creative, filled from ad_events.
type adStats struct {
	Impressions int64 `json:"impressions"`
	Clicks      int64 `json:"clicks"`
}

type adminAdEntry struct {
	adEntry
	Stats adStats `json:"stats"`
}

type adminAdConfig struct {
	Country    string         `json:"country"`
	Frequency  int            `json:"frequency"`
	Configured bool           `json:"configured"`
	Ads        []adminAdEntry `json:"ads"`
	Totals     adStats        `json:"totals"`
}

var adID = regexp.MustCompile(`^[a-zA-Z0-9-]{1,80}$`)

// adsHost is the origin an ad embed may come from. It is the partner that
// serves the creatives: an external contract, not our routing. ND_ADS_HOST
// allows swapping partners without touching the validation below.
func (s *Server) adsHost() string {
	if s.cfg != nil && s.cfg.AdsHost != "" {
		return s.cfg.AdsHost
	}
	return "ads.nuvexaia.online"
}

// runeLen counts characters, not bytes. A name with accents is measured the way
// an admin sees it; len() would reject "Canción de verano" twice as fast.
func runeLen(v string) int { return len([]rune(v)) }

func validateAds(c *adConfig, host string) error {
	if c.Frequency < 0 || c.Frequency > 100 {
		return &adValidationError{Field: "frequency", Msg: "A frequência precisa ficar entre 0 e 100 músicas."}
	}
	if len(c.Ads) > 100 {
		return &adValidationError{Field: "ads", Msg: "Um país aceita no máximo 100 anúncios."}
	}
	seen := map[string]bool{}
	for i := range c.Ads {
		a := &c.Ads[i]
		a.Name = strings.TrimSpace(a.Name)
		raw := strings.TrimSpace(a.EmbedURL)
		u, err := url.Parse(raw)
		badURL := &adValidationError{
			Field: fmt.Sprintf("ads.%d.embedUrl", i),
			Msg:   fmt.Sprintf("Anúncio %d: use o endereço do anúncio em https://%s/embed/… ou o endereço de uma imagem no mesmo host (JPG, PNG, WebP, GIF ou AVIF).", i+1, host),
		}
		if err != nil || u.Scheme != "https" || u.Host != host || u.User != nil || u.Fragment != "" {
			return badURL
		}
		// Two shapes are accepted: the partner's player page, or a direct image
		// file. The /embed/ page is the creative's own player; an <img> needs a
		// file, and the extension is how we tell the two apart — the host also
		// answers HTML routes, and an <img> pointed at one would show nothing.
		if strings.HasPrefix(u.Path, "/embed/") {
			if u.RawQuery != "" {
				return badURL
			}
			id := strings.TrimPrefix(u.Path, "/embed/")
			if !adID.MatchString(id) {
				return &adValidationError{
					Field: fmt.Sprintf("ads.%d.embedUrl", i),
					Msg:   fmt.Sprintf("Anúncio %d: identificador do anúncio inválido.", i+1),
				}
			}
			a.Kind = adKindEmbed
			a.ID = id
			a.EmbedURL = "https://" + host + "/embed/" + id
		} else if adImageExt[strings.ToLower(path.Ext(u.Path))] {
			// A direct image keeps its query: the partner's managed media comes
			// as a signed URL, and the signature is part of the address.
			a.Kind = adKindImage
			a.ID = imageID(raw)
			a.EmbedURL = raw
		} else {
			return badURL
		}
		seenKey := a.ID
		switch {
		case seen[seenKey]:
			return &adValidationError{
				Field: fmt.Sprintf("ads.%d.embedUrl", i),
				Msg:   fmt.Sprintf("Anúncio %d: este anúncio já está na lista.", i+1),
			}
		case a.Name == "":
			return &adValidationError{Field: fmt.Sprintf("ads.%d.name", i), Msg: fmt.Sprintf("Anúncio %d: informe um nome.", i+1)}
		case runeLen(a.Name) > 120:
			return &adValidationError{Field: fmt.Sprintf("ads.%d.name", i), Msg: fmt.Sprintf("Anúncio %d: o nome aceita até 120 caracteres.", i+1)}
		case a.Duration < 1 || a.Duration > 3600:
			return &adValidationError{Field: fmt.Sprintf("ads.%d.duration", i), Msg: fmt.Sprintf("Anúncio %d: a duração precisa ficar entre 1 e 3600 segundos.", i+1)}
		}
		seen[seenKey] = true
	}
	if c.Ads == nil {
		c.Ads = []adEntry{}
	}
	return nil
}

// imageID is the counter id of a direct image: a short, stable digest of its
// address. Two different files never share it, and saving the same address
// again yields the same id, so the delivery numbers keep pointing at the same
// creative.
func imageID(rawURL string) string {
	sum := sha256.Sum256([]byte(rawURL))
	return "img-" + hex.EncodeToString(sum[:8])
}

// adEmbedID extracts the creative id from a normalized embed URL.
func adEmbedID(embedURL string) string {
	return embedURL[strings.LastIndex(embedURL, "/")+1:]
}

// adsSettingKey is the settings row one country's ad configuration lives in.
// Each country has its own row, so editing Brazil never changes Mexico.
func adsSettingKey(country string) string {
	return "ads_config_" + country
}

// adCountry resolves the country an ad request belongs to. Admin calls name it
// explicitly through ?country=. Player calls inherit the catalog country the
// auth middleware already resolved, which locks a signed-in client to their own
// account country; an admin or a guest without a country may name one through
// ?country= as well (X-Country is already folded into the context).
func (s *Server) adCountry(r *http.Request, admin bool) (string, error) {
	raw := ""
	if admin {
		raw = strings.TrimSpace(r.URL.Query().Get("country"))
	} else {
		if scope := s.resolveHost(r); scope.Kind == scopeCountry {
			return scope.Country, nil
		}
		raw = store.CountryFromContext(r.Context())
		if raw == "" {
			// Admins are not scoped by optionalAuth (they need every catalog),
			// and guests with an empty X-Country arrive here too.
			raw = strings.TrimSpace(r.URL.Query().Get("country"))
		}
	}
	if raw == "" {
		return phone.DefaultCountry, nil
	}
	normalized, err := phone.NormalizeSongCountry(raw)
	if err != nil {
		return "", err
	}
	if normalized == "all" {
		// Ads are always per country: there is no shared creative list. Accept
		// "all" from the player (it means "nothing in particular") but never
		// let an admin edit Brazil by asking for every country.
		if admin {
			return "", errAdsNeedCountry
		}
		return phone.DefaultCountry, nil
	}
	return normalized, nil
}

func (s *Server) readAds(r *http.Request, country string) (adConfig, bool, error) {
	c := adConfig{Frequency: 0, Ads: []adEntry{}}
	raw, ok, err := s.store.GetSetting(r.Context(), adsSettingKey(country))
	if err != nil || !ok {
		return c, false, err
	}
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		// A corrupt row must not take the player down: report "not configured"
		// so handleAds serves no ads instead of a 500 that gates every song.
		s.log.Warn("ads: ignoring unreadable configuration", "country", country, "err", err)
		return adConfig{Frequency: 0, Ads: []adEntry{}}, false, nil
	}
	return c, true, nil
}

// statsFor returns the delivery counters of the creatives in `ids`, which are
// the ones the admin screen is about to list. The country total is summed from
// those same ids: a creative removed from the configuration (or a row written
// under an id that never belonged to it) must not keep inflating the number the
// admin reads next to the list.
func (s *Server) statsFor(r *http.Request, country string, ids []string) (map[string]adStats, adStats, error) {
	out := map[string]adStats{}
	rows, err := s.store.AdStats(r.Context(), country)
	if err != nil {
		return out, adStats{}, err
	}
	wanted := make(map[string]bool, len(ids))
	for _, id := range ids {
		wanted[id] = true
	}
	var total adStats
	for _, row := range rows {
		if !wanted[row.AdID] {
			continue
		}
		out[row.AdID] = adStats{Impressions: row.Impressions, Clicks: row.Clicks}
		total.Impressions += row.Impressions
		total.Clicks += row.Clicks
	}
	return out, total, nil
}

// handleAdminAds returns the ad configuration of one country. The response
// echoes the country so the admin screen can show which catalog it is editing,
// and merges the local delivery counters so the same screen can show whether a
// creative is running.
func (s *Server) handleAdminAds(w http.ResponseWriter, r *http.Request) {
	country, err := s.adCountry(r, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	c, configured, err := s.readAds(r, country)
	if err != nil {
		handleStoreError(w, err)
		return
	}
	ids := make([]string, 0, len(c.Ads))
	for _, a := range c.Ads {
		ids = append(ids, a.creativeID())
	}
	stats, totals, statsErr := s.statsFor(r, country, ids)
	if statsErr != nil {
		// Metrics are a convenience: a broken counter must not hide the config.
		s.log.Warn("ads: could not read delivery counters", "country", country, "err", statsErr)
	}
	out := adminAdConfig{Country: country, Frequency: c.Frequency, Configured: configured, Ads: make([]adminAdEntry, 0, len(c.Ads)), Totals: totals}
	for i, a := range c.Ads {
		out.Ads = append(out.Ads, adminAdEntry{adEntry: a, Stats: stats[ids[i]]})
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, out)
}

// handleAds serves the active ads of the listener's own catalog. Guests carry
// the country through X-Country; signed-in clients inherit the account country.
func (s *Server) handleAds(w http.ResponseWriter, r *http.Request) {
	country, err := s.adCountry(r, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	c, configured, err := s.readAds(r, country)
	if err != nil {
		handleStoreError(w, err)
		return
	}
	active := []adEntry{}
	for _, a := range c.Ads {
		if a.Active {
			active = append(active, a)
		}
	}
	// An unconfigured country reports frequency 0, which the player reads as
	// "no ads" — never as the old implicit "one ad per song".
	frequency := c.Frequency
	if !configured || len(active) == 0 {
		frequency = 0
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, adConfig{Frequency: frequency, Ads: active})
}

// adProbeTimeout bounds the "is this creative still alive?" check made while
// saving, so a slow partner cannot hang the admin request.
const adProbeTimeout = 4 * time.Second

// adProbeConcurrency caps how many creatives are checked at once. Saving a list
// must not take four seconds per creative: a sequential probe over 100 ads could
// hold the admin request for minutes.
const adProbeConcurrency = 6

// adHTTPClient is the client used to probe the partner. It is a variable so a
// test can answer the probe without the network; production keeps the default.
var adHTTPClient adHTTPDoer = http.DefaultClient

// adHTTPDoer is the single method adIsLive needs, so a test can supply a stub
// instead of an *http.Client.
type adHTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

// adIsLive asks the partner whether the creative exists and is active. It never
// fails the save on a network problem: an unreachable partner says nothing
// about whether the ad is valid, and blocking the admin there would be worse
// than saving something that may be dead.
func (s *Server) adIsLive(ctx context.Context, a adEntry) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, adProbeTimeout)
	defer cancel()
	// A direct image has no partner record to look up: the URL is the creative,
	// so a HEAD against it answers the only question that matters — is the file
	// still there? Only an explicit 404/410 counts as dead.
	if a.Kind == adKindImage {
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, a.EmbedURL, nil)
		if err != nil {
			return false, err
		}
		resp, err := adHTTPClient.Do(req)
		if err != nil {
			return false, err
		}
		defer resp.Body.Close()
		switch resp.StatusCode {
		case http.StatusOK:
			return true, nil
		case http.StatusNotFound, http.StatusGone:
			return false, nil
		default:
			return false, fmt.Errorf("image responded %d", resp.StatusCode)
		}
	}
	host := s.adsHost()
	id := adEmbedID(a.EmbedURL)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+host+"/api/v1/ads/"+url.PathEscape(id), nil)
	if err != nil {
		return false, err
	}
	resp, err := adHTTPClient.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return true, nil
	case http.StatusNotFound:
		return false, nil
	default:
		return false, fmt.Errorf("partner responded %d", resp.StatusCode)
	}
}

// deadAd is a creative the partner no longer serves, with the index it had in
// the submitted list so the error can point at the right form field.
type deadAd struct {
	Index int
	Name  string
}

// probeAds checks every creative concurrently and returns the dead ones in
// list order. A probe that fails for network reasons is skipped: it says
// nothing about the creative.
func (s *Server) probeAds(ctx context.Context, country string, ads []adEntry) []deadAd {
	results := make([]int, len(ads)) // 0 = unknown, 1 = live, 2 = dead
	sem := make(chan struct{}, adProbeConcurrency)
	var wg sync.WaitGroup
	for i, a := range ads {
		wg.Add(1)
		go func(i int, a adEntry) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			live, err := s.adIsLive(ctx, a)
			switch {
			case err != nil:
				s.log.Warn("ads: could not verify creative", "country", country, "name", a.Name, "err", err)
			case live:
				results[i] = 1
			default:
				results[i] = 2
			}
		}(i, a)
	}
	wg.Wait()
	var dead []deadAd
	for i, state := range results {
		if state == 2 {
			dead = append(dead, deadAd{Index: i, Name: ads[i].Name})
		}
	}
	return dead
}

func (s *Server) handleSaveAds(w http.ResponseWriter, r *http.Request) {
	country, err := s.adCountry(r, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var c adConfig
	if !decodeJSON(w, r, &c) {
		return
	}
	if err := validateAds(&c, s.adsHost()); err != nil {
		var ve *adValidationError
		if errors.As(err, &ve) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": ve.Msg, "field": ve.Field})
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Refuse a creative the partner already deleted or deactivated: saving it
	// would leave the player failing on every listener of this country. An
	// unreachable partner says nothing about the creative, so a network error
	// only logs; ND_ADS_VERIFY_DISABLED skips the probe entirely.
	if !(s.cfg != nil && s.cfg.AdsVerifyDisabled) {
		if dead := s.probeAds(r.Context(), country, c.Ads); len(dead) > 0 {
			names := make([]string, len(dead))
			for i, d := range dead {
				names[i] = d.Name
			}
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error": fmt.Sprintf("Anúncio não encontrado no parceiro (excluído ou desativado): %s.", strings.Join(names, ", ")),
				"field": fmt.Sprintf("ads.%d.embedUrl", dead[0].Index),
			})
			return
		}
	}
	b, err := json.Marshal(c)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Erro interno")
		return
	}
	if err := s.store.SetSetting(r.Context(), adsSettingKey(country), string(b)); err != nil {
		handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, adminAdConfig{Country: country, Frequency: c.Frequency, Configured: true, Ads: entriesOf(c.Ads), Totals: adStats{}})
}

func entriesOf(ads []adEntry) []adminAdEntry {
	out := make([]adminAdEntry, 0, len(ads))
	for _, a := range ads {
		out = append(out, adminAdEntry{adEntry: a})
	}
	return out
}

// handleAdEvent records an impression or a click of one playback. The player
// posts here after the partner accepted the same event, so a failure is logged
// and swallowed: the ad already played, and counting must never block it.
func (s *Server) handleAdEvent(w http.ResponseWriter, r *http.Request) {
	country, err := s.adCountry(r, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var in struct {
		AdID       string `json:"adId"`
		Type       string `json:"type"`
		InstanceID string `json:"instanceId"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	in.AdID = strings.TrimSpace(in.AdID)
	in.InstanceID = strings.TrimSpace(in.InstanceID)
	if !adID.MatchString(in.AdID) || (in.Type != "impression" && in.Type != "click") ||
		in.InstanceID == "" || len(in.InstanceID) > 128 {
		writeError(w, http.StatusBadRequest, "Evento inválido")
		return
	}
	// Only a creative of this catalog may be counted: without this check any
	// client could write rows for arbitrary ids with a fresh instanceId each
	// time, growing the table and polluting the admin's numbers.
	c, _, err := s.readAds(r, country)
	if err != nil {
		handleStoreError(w, err)
		return
	}
	known := false
	for _, a := range c.Ads {
		if a.creativeID() == in.AdID {
			known = true
			break
		}
	}
	if !known {
		writeError(w, http.StatusBadRequest, "Evento inválido")
		return
	}
	if err := s.store.RecordAdEvent(r.Context(), in.AdID, country, in.Type, in.InstanceID); err != nil {
		s.log.Warn("ads: could not record event", "country", country, "type", in.Type, "err", err)
	}
	w.WriteHeader(http.StatusNoContent)
}
