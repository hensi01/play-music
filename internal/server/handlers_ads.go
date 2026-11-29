package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"play-music/internal/phone"
	"play-music/internal/store"
)

// errAdsNeedCountry rejects "every country" on the admin ad endpoints: there is
// one configuration per country, so the caller must name exactly one.
var errAdsNeedCountry = errors.New("informe o país dos anúncios")

// adHost is the only origin an ad embed may come from: the partner serves the
// embeds, so this is an external contract, not our routing.
const adHost = "ads.nuvexaia.online"

type adEntry struct {
	Name     string `json:"name"`
	EmbedURL string `json:"embedUrl"`
	Duration int    `json:"duration"`
	Active   bool   `json:"active"`
}

type adConfig struct {
	Frequency int       `json:"frequency"`
	Ads       []adEntry `json:"ads"`
}

var adID = regexp.MustCompile(`^[a-zA-Z0-9-]{1,80}$`)

func validateAds(c *adConfig) bool {
	if c.Frequency < 1 || c.Frequency > 100 || len(c.Ads) > 100 {
		return false
	}
	seen := map[string]bool{}
	for i := range c.Ads {
		a := &c.Ads[i]
		a.Name = strings.TrimSpace(a.Name)
		u, err := url.Parse(strings.TrimSpace(a.EmbedURL))
		if err != nil || u.Scheme != "https" || u.Host != adHost || u.User != nil ||
			u.RawQuery != "" || u.Fragment != "" || !strings.HasPrefix(u.Path, "/embed/") {
			return false
		}
		id := strings.TrimPrefix(u.Path, "/embed/")
		if !adID.MatchString(id) || seen[id] || a.Name == "" || len(a.Name) > 120 ||
			a.Duration < 1 || a.Duration > 3600 {
			return false
		}
		seen[id] = true
		a.EmbedURL = "https://" + adHost + "/embed/" + id
	}
	if c.Ads == nil {
		c.Ads = []adEntry{}
	}
	return true
}

// adsSettingKey is the settings row one country's ad configuration lives in.
// Each country has its own row, so editing Brazil never changes Mexico.
func adsSettingKey(country string) string {
	return "ads_config_" + country
}

// adCountry resolves the country an ad request belongs to. Admin calls name it
// explicitly through ?country=. Player calls inherit the catalog country the
// auth middleware already resolved, which locks a signed-in client to their own
// account country; a guest without a country falls back to the default.
func adCountry(r *http.Request, admin bool) (string, error) {
	raw := ""
	if admin {
		raw = strings.TrimSpace(r.URL.Query().Get("country"))
	} else {
		raw = store.CountryFromContext(r.Context())
		if raw == "" {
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

func (s *Server) readAds(r *http.Request, country string) (adConfig, error) {
	c := adConfig{Frequency: 1, Ads: []adEntry{}}
	raw, ok, err := s.store.GetSetting(r.Context(), adsSettingKey(country))
	if err != nil || !ok {
		return c, err
	}
	err = json.Unmarshal([]byte(raw), &c)
	return c, err
}

// handleAdminAds returns the ad configuration of one country. The response
// echoes the country so the admin screen can show which catalog it is editing.
func (s *Server) handleAdminAds(w http.ResponseWriter, r *http.Request) {
	country, err := adCountry(r, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	c, err := s.readAds(r, country)
	if err != nil {
		handleStoreError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, struct {
		adConfig
		Country string `json:"country"`
	}{adConfig: c, Country: country})
}

// handleAds serves the active ads of the listener's own catalog. Guests carry
// the country through X-Country; signed-in clients inherit the account country.
func (s *Server) handleAds(w http.ResponseWriter, r *http.Request) {
	country, err := adCountry(r, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	c, err := s.readAds(r, country)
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
	c.Ads = active
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleSaveAds(w http.ResponseWriter, r *http.Request) {
	country, err := adCountry(r, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var c adConfig
	if !decodeJSON(w, r, &c) {
		return
	}
	if !validateAds(&c) {
		writeError(w, http.StatusBadRequest, "Configuração de anúncios inválida")
		return
	}
	b, _ := json.Marshal(c)
	if err := s.store.SetSetting(r.Context(), adsSettingKey(country), string(b)); err != nil {
		handleStoreError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, struct {
		adConfig
		Country string `json:"country"`
	}{adConfig: c, Country: country})
}
