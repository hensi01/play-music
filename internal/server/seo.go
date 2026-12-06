package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"

	"play-music/internal/config"
	"play-music/internal/model"
	"play-music/internal/phone"
	"play-music/internal/store"
)

// This file renders the SEO surface of the single-page app. The UI routes in
// the browser, but every public page also has a real path (/br/album/<id>) so
// crawlers get server-rendered titles, descriptions, canonical links and
// JSON-LD in the initial HTML instead of waiting for JavaScript.
//
// The canonical routes are:
//
//	/{country}                     home of one catalogue
//	/{country}/{song|album|artist|category}/{id}
//
// Everything else is either a browser-only route (search, library, settings)
// or an unknown path. Both render the shell with noindex, so the crawler does
// not index a page whose content depends on client state.

const seoAppName = "Mi Ritmo"

// seoLink is one crawlable link rendered inside <noscript>, so crawlers that do
// not execute JavaScript still find the catalogue.
type seoLink struct {
	URL   string
	Label string
}

// seoAlternate is one hreflang alternate of the current page.
type seoAlternate struct {
	Lang string
	Href string
}

// seoMeta is an extra Open Graph property (music:duration, music:album, ...).
type seoMeta struct {
	Property string
	Content  string
}

// seoPage is the indexable description of one URL. It is rendered into the
// static index.html shell by handleStatic.
type seoPage struct {
	Country     string
	Lang        string
	Locale      string
	Path        string // canonical path, always starting with /{country}
	Title       string
	Description string
	OGType      string
	ImagePath   string
	ImageAlt    string
	ImageW      int
	ImageH      int
	NoIndex     bool
	Music       []seoMeta
	Alternates  []seoAlternate
	Graph       []any
	Heading     string
	Intro       string
	Links       []seoLink
}

// siteURL is the public origin used for absolute URLs (canonical, Open Graph,
// sitemap, robots). It never has a trailing slash.
func (s *Server) siteURL() string {
	if s.cfg != nil && s.cfg.SiteURL != "" {
		return strings.TrimRight(s.cfg.SiteURL, "/")
	}
	return config.DefaultSiteURL
}

func (s *Server) absURL(p string) string {
	return s.siteURL() + p
}

func (s *Server) multiHost() bool {
	return s.cfg != nil && s.cfg.MultiHostEnabled()
}

func (s *Server) countryOrigin(country string) string {
	if country != "" && s.multiHost() {
		return s.cfg.OriginForCountry(country)
	}
	return s.siteURL()
}

func (s *Server) countryHomePath(country string) string {
	if s.multiHost() || country == "" {
		return "/"
	}
	return "/" + country
}

func (s *Server) countryHomeURL(country string) string {
	return s.countryOrigin(country) + s.countryHomePath(country)
}

func (s *Server) countryDetailPath(country, kind, id string) string {
	if s.multiHost() {
		return "/" + kind + "/" + url.PathEscape(id)
	}
	return "/" + country + "/" + kind + "/" + url.PathEscape(id)
}

func (s *Server) countryDetailURL(country, kind, id string) string {
	return s.countryOrigin(country) + s.countryDetailPath(country, kind, id)
}

func (s *Server) countryAbsURL(country, p string) string {
	return s.countryOrigin(country) + p
}

func (s *Server) pageAbsURL(p seoPage) string {
	return s.countryAbsURL(p.Country, p.Path)
}

func (s *Server) websiteID(country string) string {
	return s.countryOrigin(country) + "/#website"
}

// countryLang is the value of <html lang>, matching what app.js sets after the
// first render: the UI language, not the regional variant.
func countryLang(code string) string {
	if code == "mx" || code == "co" {
		return "es"
	}
	return "pt-BR"
}

// countryLocale is the Open Graph locale (territory-specific).
func countryLocale(code string) string {
	switch code {
	case "mx":
		return "es_MX"
	case "co":
		return "es_CO"
	default:
		return "pt_BR"
	}
}

// countryHreflang is the regional tag used in rel=alternate hreflang. It is
// more specific than <html lang>: a Mexican and a Colombian catalogue are
// different URLs with different content.
func countryHreflang(code string) string {
	switch code {
	case "mx":
		return "es-MX"
	case "co":
		return "es-CO"
	default:
		return "pt-BR"
	}
}

// countryMeta returns the pair used by every page descriptor.
func countryMeta(code string) (lang, locale string) {
	return countryLang(code), countryLocale(code)
}

func countryName(code string) string {
	if code == "co" {
		return "Colombia"
	}
	if c, ok := phone.ResolveCountry(code); ok {
		return c.Name
	}
	return phone.Countries()[0].Name
}

// countryArticle is the Portuguese preposition a country name takes ("no
// Brasil", "na Colômbia"), so a generated sentence does not read as "de
// México".
func countryArticle(code string) string {
	if countryLang(code) == "es" {
		return "en"
	}
	if code == "co" {
		return "na"
	}
	return "no"
}

type seoCopy struct {
	homeLabel      string
	homeTitle      string
	homeCountryFmt string
	homeDescBr     string
	homeDescFmt    string
	songInFmt      string
	songByFmt      string
	songAlbumFmt   string
	albumInFmt     string
	albumByFmt     string
	albumWord      string
	artistWord     string
	artistTitleFmt string
	artistInFmt    string
	catTitleFmt    string
	catDescFmt     string
	catDescEnd     string
	appDesc        string
	notFoundTitle  string
	notFoundDesc   string
	notFoundHead   string
	notFoundIntro  string
	noscriptNotice string
	trackSingular  string
	trackPlural    string
	songSingular   string
	songPlural     string
	albumSingular  string
	albumPlural    string
	andWord        string
}

var (
	seoCopyPT = seoCopy{
		homeLabel:      "Início",
		homeTitle:      "%s — player de música por categorias",
		homeCountryFmt: "%s — música por categorias %s %s",
		homeDescBr:     "Ouça o catálogo completo por categorias, monte playlists, curta faixas e continue de onde parou. Player web gratuito, sem instalação.",
		homeDescFmt:    "Ouça o catálogo completo de %s por categorias, monte playlists, curta faixas e continue de onde parou. Player web gratuito.",
		songInFmt:      "Ouça %q no %s.",
		songByFmt:      "Ouça %q de %s no %s.",
		songAlbumFmt:   " Do álbum %s",
		albumInFmt:     "Ouça o álbum %q no %s",
		albumByFmt:     "Ouça o álbum %q de %s no %s",
		albumWord:      "Álbum ",
		artistWord:     "Artista ",
		artistTitleFmt: "%s — músicas e álbuns | %s",
		artistInFmt:    "Ouça %s no %s",
		catTitleFmt:    "%s — músicas por categoria | %s",
		catDescFmt:     "Músicas de %s no %s",
		catDescEnd:     " para ouvir de graça.",
		appDesc:        "Player web de música por categorias. Ouça o catálogo, monte playlists e recupere o que já tocou.",
		notFoundTitle:  "Página não encontrada | " + seoAppName,
		notFoundDesc:   "Esta página não existe mais no Mi Ritmo. Volte ao início para ouvir o catálogo.",
		notFoundHead:   "Página não encontrada",
		notFoundIntro:  "Esta página não existe mais. Volte ao início para ouvir o catálogo.",
		noscriptNotice: "Você precisa habilitar o JavaScript para usar o Mi Ritmo.",
		trackSingular:  "faixa",
		trackPlural:    "faixas",
		songSingular:   "música",
		songPlural:     "músicas",
		albumSingular:  "álbum",
		albumPlural:    "álbuns",
		andWord:        " e ",
	}
	seoCopyES = seoCopy{
		homeLabel:      "Inicio",
		homeTitle:      "%s — reproductor de música por categorías",
		homeCountryFmt: "%s — música por categorías %s %s",
		homeDescBr:     "Escucha el catálogo completo por categorías, crea listas de reproducción, dale me gusta a canciones y continúa donde lo dejaste.",
		homeDescFmt:    "Escucha el catálogo completo de %s por categorías, crea listas de reproducción, dale me gusta a canciones y continúa donde lo dejaste.",
		songInFmt:      "Escucha %q en %s.",
		songByFmt:      "Escucha %q de %s en %s.",
		songAlbumFmt:   " Del álbum %s",
		albumInFmt:     "Escucha el álbum %q en %s",
		albumByFmt:     "Escucha el álbum %q de %s en %s",
		albumWord:      "Álbum ",
		artistWord:     "Artista ",
		artistTitleFmt: "%s — canciones y álbumes | %s",
		artistInFmt:    "Escucha a %s en %s",
		catTitleFmt:    "%s — canciones por categoría | %s",
		catDescFmt:     "Canciones de %s en %s",
		catDescEnd:     " para escuchar gratis.",
		appDesc:        "Reproductor web de música por categorías. Escucha el catálogo, crea listas y retoma lo que ya escuchaste.",
		notFoundTitle:  "Página no encontrada | " + seoAppName,
		notFoundDesc:   "Esta página ya no existe en Mi Ritmo. Vuelve al inicio para escuchar el catálogo.",
		notFoundHead:   "Página no encontrada",
		notFoundIntro:  "Esta página ya no existe. Vuelve al inicio para escuchar el catálogo.",
		noscriptNotice: "Necesitas activar JavaScript para usar Mi Ritmo.",
		trackSingular:  "pista",
		trackPlural:    "pistas",
		songSingular:   "canción",
		songPlural:     "canciones",
		albumSingular:  "álbum",
		albumPlural:    "álbumes",
		andWord:        " y ",
	}
)

func seoText(country string) seoCopy {
	if countryLang(country) == "es" {
		return seoCopyES
	}
	return seoCopyPT
}

// seoPageFor resolves the request path into the page a crawler should see and
// the HTTP status the response must carry. A recognized detail page with an
// unknown id is a real 404, never a 200 shell.
func (s *Server) seoPageFor(r *http.Request) (seoPage, int) {
	scope := s.resolveHost(r)
	raw := r.URL.Path
	// /index.html is the same document as the root, so it is described as the
	// catalogue home instead of as an unindexable alias of it.
	if raw == "/index.html" {
		raw = "/"
	}

	switch scope.Kind {
	case scopeUnknown:
		return s.seoNotFound("", raw), http.StatusNotFound
	case scopeMain:
		segments := splitSegments(raw)
		if len(segments) == 0 {
			return s.seoMainSelector(), http.StatusOK
		}
		if segments[0] == "admin" && len(segments) <= 2 {
			return s.seoAppPage("", raw), http.StatusOK
		}
		return s.seoNotFound("", raw), http.StatusNotFound
	case scopeCountry:
		country := scope.Country
		segments := splitSegments(raw)
		if len(segments) == 0 {
			return s.seoHome(r, country, "/"), http.StatusOK
		}
		kind := segments[0]
		if kind == "admin" {
			return s.seoNotFound(country, raw), http.StatusNotFound
		}
		path := "/" + strings.Join(segments, "/")
		if len(segments) != 2 {
			if isPublicKind(kind) {
				return s.seoNotFound(country, path), http.StatusNotFound
			}
			return s.seoAppPage(country, path), http.StatusOK
		}
		if !isPublicKind(kind) {
			return s.seoAppPage(country, path), http.StatusOK
		}
		return s.seoDetail(r, country, kind, segments[1], path)
	}

	country, rest := splitCountryPath(raw)
	if country == "" {
		country = phone.DefaultCountry
	}
	path := "/" + country
	if len(rest) > 0 {
		path += "/" + strings.Join(rest, "/")
	}

	if len(rest) == 0 {
		return s.seoHome(r, country, path), http.StatusOK
	}
	kind := rest[0]
	if len(rest) != 2 {
		// A partial public path (/br/album) is a 404, not the home page.
		if isPublicKind(kind) {
			return s.seoNotFound(country, path), http.StatusNotFound
		}
		return s.seoAppPage(country, path), http.StatusOK
	}
	if !isPublicKind(kind) {
		return s.seoAppPage(country, path), http.StatusOK
	}
	return s.seoDetail(r, country, kind, rest[1], path)
}

func isPublicKind(kind string) bool {
	switch kind {
	case "song", "album", "artist", "category":
		return true
	}
	return false
}

// splitCountryPath strips a leading country segment. "/mx/album/x" becomes
// ("mx", ["album","x"]); "/qualquer" becomes ("", ["qualquer"]).
func splitCountryPath(raw string) (string, []string) {
	segments := splitSegments(raw)
	if len(segments) == 0 {
		return "", nil
	}
	if c, ok := phone.ResolveCountry(segments[0]); ok {
		return c.Code, segments[1:]
	}
	return "", segments
}

func splitSegments(raw string) []string {
	var out []string
	for _, seg := range strings.Split(raw, "/") {
		if seg != "" {
			out = append(out, seg)
		}
	}
	return out
}

// seoDetail loads the entity behind a public detail page. A database failure is
// reported as 503 so a crawler retries instead of dropping the URL.
func (s *Server) seoDetail(r *http.Request, country, kind, id, path string) (seoPage, int) {
	if s.store == nil {
		return s.seoNotFound(country, path), http.StatusNotFound
	}
	ctx := store.WithCountry(r.Context(), country)
	switch kind {
	case "song":
		song, err := s.store.GetSong(ctx, id)
		if err != nil {
			return s.seoDetailError(country, path, err)
		}
		return s.seoSong(country, path, song), http.StatusOK
	case "album":
		album, err := s.store.GetAlbum(ctx, id)
		if err != nil {
			return s.seoDetailError(country, path, err)
		}
		songs, err := s.store.SongsByAlbum(ctx, album.ID)
		if err != nil {
			return s.seoDetailError(country, path, err)
		}
		return s.seoAlbum(country, path, album, songs), http.StatusOK
	case "artist":
		artist, err := s.store.GetArtist(ctx, id)
		if err != nil {
			return s.seoDetailError(country, path, err)
		}
		songs, err := s.store.SongsByArtist(ctx, artist.ID)
		if err != nil {
			return s.seoDetailError(country, path, err)
		}
		return s.seoArtist(country, path, artist, songs), http.StatusOK
	default: // category
		cat, err := s.store.GetCategory(ctx, id)
		if err != nil {
			return s.seoDetailError(country, path, err)
		}
		songs, err := s.store.CategorySongs(ctx, cat.ID)
		if err != nil {
			return s.seoDetailError(country, path, err)
		}
		return s.seoCategory(country, path, cat, songs), http.StatusOK
	}
}

func (s *Server) seoDetailError(country, path string, err error) (seoPage, int) {
	if errors.Is(err, store.ErrNotFound) {
		return s.seoNotFound(country, path), http.StatusNotFound
	}
	if s.log != nil {
		s.log.Error("seo page lookup", "err", err, "path", path)
	}
	page := s.seoAppPage(country, path)
	page.NoIndex = true
	return page, http.StatusServiceUnavailable
}

func (s *Server) seoHome(r *http.Request, country, path string) seoPage {
	lang, locale := countryMeta(country)
	name := countryName(country)
	cp := seoText(country)
	title := fmt.Sprintf(cp.homeTitle, seoAppName)
	description := cp.homeDescBr
	if country != phone.DefaultCountry {
		title = fmt.Sprintf(cp.homeCountryFmt, seoAppName, countryArticle(country), name)
		description = fmt.Sprintf(cp.homeDescFmt, name)
	}
	page := seoPage{
		Country:     country,
		Lang:        lang,
		Locale:      locale,
		Path:        path,
		Title:       title,
		Description: description,
		OGType:      "website",
		Heading:     seoAppName,
		Intro:       description,
	}
	if country != phone.DefaultCountry {
		page.Heading = seoAppName + " — " + name
	}
	page.ImagePath, page.ImageAlt, page.ImageW, page.ImageH = "/icon-512.png", seoAppName, 512, 512
	if s.multiHost() {
		for _, c := range phone.Countries() {
			if _, ok := s.cfg.CountryURLs[c.Code]; ok {
				page.Alternates = append(page.Alternates, seoAlternate{Lang: countryHreflang(c.Code), Href: s.countryHomeURL(c.Code)})
			}
		}
		page.Alternates = append(page.Alternates, seoAlternate{Lang: "x-default", Href: s.absURL("/")})
	} else {
		for _, c := range phone.Countries() {
			page.Alternates = append(page.Alternates, seoAlternate{Lang: countryHreflang(c.Code), Href: s.absURL("/" + c.Code)})
		}
		page.Alternates = append(page.Alternates, seoAlternate{Lang: "x-default", Href: s.absURL("/" + phone.DefaultCountry)})
	}

	homeURL := s.countryHomeURL(country)
	orgURL := s.absURL("/" + phone.DefaultCountry)
	if s.multiHost() {
		orgURL = s.absURL("/")
	}
	page.Graph = []any{
		map[string]any{
			"@type":       "WebSite",
			"@id":         s.websiteID(country),
			"url":         homeURL,
			"name":        seoAppName,
			"description": description,
			"inLanguage":  lang,
			"publisher":   map[string]any{"@id": s.absURL("/#organization")},
		},
		map[string]any{
			"@type": "Organization",
			"@id":   s.absURL("/#organization"),
			"name":  seoAppName,
			"url":   orgURL,
			"logo":  map[string]any{"@type": "ImageObject", "url": s.absURL("/icon-512.png")},
		},
		map[string]any{
			"@type":      "WebPage",
			"@id":        s.countryAbsURL(country, path) + "#page",
			"url":        s.countryAbsURL(country, path),
			"name":       title,
			"isPartOf":   map[string]any{"@id": s.websiteID(country)},
			"inLanguage": lang,
		},
	}
	page.Links = s.seoHomeLinks(r, country)
	return page
}

func (s *Server) seoMainSelector() seoPage {
	description := "Escolha seu país para ouvir o catálogo completo do Mi Ritmo: Brasil, México ou Colômbia."
	page := seoPage{
		Lang:        "pt-BR",
		Locale:      "pt_BR",
		Path:        "/",
		Title:       seoAppName + " — Escolha seu país",
		Description: description,
		OGType:      "website",
		ImagePath:   "/icon-512.png",
		ImageAlt:    seoAppName,
		ImageW:      512,
		ImageH:      512,
		Heading:     seoAppName,
		Intro:       description,
	}
	for _, c := range phone.Countries() {
		if _, ok := s.cfg.CountryURLs[c.Code]; !ok {
			continue
		}
		href := s.countryHomeURL(c.Code)
		page.Alternates = append(page.Alternates, seoAlternate{Lang: countryHreflang(c.Code), Href: href})
		page.Links = append(page.Links, seoLink{URL: href, Label: c.Name})
	}
	page.Alternates = append(page.Alternates, seoAlternate{Lang: "x-default", Href: s.absURL("/")})
	page.Graph = []any{
		map[string]any{
			"@type":       "WebSite",
			"@id":         s.absURL("/#website"),
			"url":         s.absURL("/"),
			"name":        seoAppName,
			"description": description,
			"inLanguage":  "pt-BR",
		},
	}
	return page
}

// seoHomeLinks lists the catalogue sections a non-JavaScript crawler can follow.
func (s *Server) seoHomeLinks(r *http.Request, country string) []seoLink {
	links := []seoLink{
		{URL: s.countryHomeURL(country), Label: seoText(country).homeLabel},
	}
	if s.store == nil {
		return links
	}
	ctx := store.WithCountry(r.Context(), country)
	if cats, err := s.store.GetCategories(ctx); err == nil {
		for i, c := range cats {
			if i >= seoMaxLinks/2 {
				break
			}
			if c.SongCount == 0 {
				continue
			}
			links = append(links, seoLink{URL: s.countryDetailURL(country, "category", c.ID), Label: c.Name})
		}
	}
	if albums, err := s.store.GetAlbums(ctx); err == nil {
		for i, a := range albums {
			if i >= seoMaxLinks/2 {
				break
			}
			if a.SongCount == 0 {
				continue
			}
			links = append(links, seoLink{URL: s.countryDetailURL(country, "album", a.ID), Label: albumLabel(a)})
		}
	}
	return links
}

func (s *Server) seoSong(country, path string, song *model.Song) seoPage {
	artist := strings.TrimSpace(song.Artist)
	cp := seoText(country)
	title := fmt.Sprintf("%s — %s | %s", song.Title, artist, seoAppName)
	if artist == "" {
		title = fmt.Sprintf("%s | %s", song.Title, seoAppName)
	}
	description := fmt.Sprintf(cp.songInFmt, song.Title, seoAppName)
	if artist != "" {
		description = fmt.Sprintf(cp.songByFmt, song.Title, artist, seoAppName)
	}
	if song.Album != "" {
		description += fmt.Sprintf(cp.songAlbumFmt, song.Album)
		if song.Year > 0 {
			description += fmt.Sprintf(" (%d)", song.Year)
		}
		description += "."
	}
	lang, locale := countryMeta(country)
	page := seoPage{
		Country:     country,
		Lang:        lang,
		Locale:      locale,
		Path:        path,
		Title:       trimTo(title, 70),
		Description: trimDescription(description),
		OGType:      "music.song",
		ImagePath:   artworkPath(song.ID),
		ImageAlt:    song.Title,
		ImageW:      1024,
		ImageH:      1024,
		Heading:     song.Title,
		Intro:       description,
		Links: []seoLink{
			{URL: s.countryHomeURL(country), Label: cp.homeLabel},
		},
	}
	if song.AlbumID != "" {
		page.Links = append(page.Links, seoLink{URL: s.countryDetailURL(country, "album", song.AlbumID), Label: cp.albumWord + song.Album})
	}
	if song.ArtistID != "" {
		page.Links = append(page.Links, seoLink{URL: s.countryDetailURL(country, "artist", song.ArtistID), Label: cp.artistWord + artist})
	}

	recording := map[string]any{
		"@type":      "MusicRecording",
		"@id":        s.countryAbsURL(country, path) + "#recording",
		"name":       song.Title,
		"url":        s.countryAbsURL(country, path),
		"inLanguage": lang,
	}
	if artist != "" && artist != store.UnknownArtist {
		group := map[string]any{"@type": "MusicGroup", "name": artist}
		if song.ArtistID != "" {
			group["@id"] = s.countryDetailURL(country, "artist", song.ArtistID) + "#artist"
			group["url"] = s.countryDetailURL(country, "artist", song.ArtistID)
		}
		recording["byArtist"] = group
	}
	if song.Album != "" {
		album := map[string]any{"@type": "MusicAlbum", "name": song.Album}
		if song.Year > 0 {
			album["datePublished"] = fmt.Sprintf("%d", song.Year)
		}
		if song.AlbumID != "" {
			album["@id"] = s.countryDetailURL(country, "album", song.AlbumID) + "#album"
			album["url"] = s.countryDetailURL(country, "album", song.AlbumID)
		}
		recording["inAlbum"] = album
	}
	if dur := isoDuration(song.Duration); dur != "" {
		recording["duration"] = dur
		page.Music = append(page.Music, seoMeta{Property: "music:duration", Content: fmt.Sprint(int(song.Duration + 0.5))})
	}
	if artist != "" && artist != store.UnknownArtist {
		page.Music = append(page.Music, seoMeta{Property: "music:musician", Content: artist})
	}

	crumbs := []any{
		listItem(1, seoAppName, s.countryHomeURL(country)),
		listItem(2, song.Title, s.countryAbsURL(country, path)),
	}
	page.Graph = []any{
		recording,
		breadcrumbs(s.countryAbsURL(country, path), crumbs),
	}
	return page
}

func (s *Server) seoAlbum(country, path string, album *model.Album, songs []model.Song) seoPage {
	artist := strings.TrimSpace(album.Artist)
	cp := seoText(country)
	title := fmt.Sprintf("%s — %s | %s", album.Name, artist, seoAppName)
	if artist == "" {
		title = fmt.Sprintf("%s | %s", album.Name, seoAppName)
	}
	description := fmt.Sprintf(cp.albumInFmt, album.Name, seoAppName)
	if artist != "" {
		description = fmt.Sprintf(cp.albumByFmt, album.Name, artist, seoAppName)
	}
	if album.Year > 0 {
		description += fmt.Sprintf(" (%d)", album.Year)
	}
	if album.SongCount > 0 {
		description += " — " + pluralize(album.SongCount, cp.trackSingular, cp.trackPlural)
	}
	description += "."

	lang, locale := countryMeta(country)
	coverID := album.ID
	if len(songs) > 0 {
		coverID = songs[0].ID
	}
	page := seoPage{
		Country:     country,
		Lang:        lang,
		Locale:      locale,
		Path:        path,
		Title:       trimTo(title, 70),
		Description: trimDescription(description),
		OGType:      "music.album",
		ImagePath:   artworkPath(coverID),
		ImageAlt:    album.Name,
		ImageW:      1024,
		ImageH:      1024,
		Heading:     album.Name,
		Intro:       description,
		Links: []seoLink{
			{URL: s.countryHomeURL(country), Label: cp.homeLabel},
		},
	}
	if album.ArtistID != "" {
		page.Links = append(page.Links, seoLink{URL: s.countryDetailURL(country, "artist", album.ArtistID), Label: cp.artistWord + artist})
	}
	for _, song := range songs {
		if len(page.Links) >= seoMaxLinks {
			break
		}
		page.Links = append(page.Links, seoLink{URL: s.countryDetailURL(country, "song", song.ID), Label: trackLabel(song)})
	}

	musicAlbum := map[string]any{
		"@type":      "MusicAlbum",
		"@id":        s.countryAbsURL(country, path) + "#album",
		"name":       album.Name,
		"url":        s.countryAbsURL(country, path),
		"inLanguage": lang,
	}
	if artist != "" && artist != store.UnknownArtist {
		group := map[string]any{"@type": "MusicGroup", "name": artist}
		if album.ArtistID != "" {
			group["@id"] = s.countryDetailURL(country, "artist", album.ArtistID) + "#artist"
			group["url"] = s.countryDetailURL(country, "artist", album.ArtistID)
		}
		musicAlbum["byArtist"] = group
	}
	if album.Year > 0 {
		musicAlbum["datePublished"] = fmt.Sprintf("%d", album.Year)
	}
	if album.SongCount > 0 {
		musicAlbum["numTracks"] = album.SongCount
	}
	tracks := make([]any, 0, len(songs))
	for i, song := range songs {
		tracks = append(tracks, map[string]any{
			"@type":    "MusicRecording",
			"position": i + 1,
			"name":     song.Title,
			"url":      s.countryDetailURL(country, "song", song.ID),
		})
	}
	if len(tracks) > 0 {
		musicAlbum["track"] = tracks
	}

	page.Graph = []any{
		musicAlbum,
		breadcrumbs(s.countryAbsURL(country, path), []any{
			listItem(1, seoAppName, s.countryHomeURL(country)),
			listItem(2, album.Name, s.countryAbsURL(country, path)),
		}),
	}
	return page
}

func (s *Server) seoArtist(country, path string, artist *model.Artist, songs []model.Song) seoPage {
	cp := seoText(country)
	title := fmt.Sprintf(cp.artistTitleFmt, artist.Name, seoAppName)
	description := fmt.Sprintf(cp.artistInFmt, artist.Name, seoAppName)
	if artist.SongCount > 0 {
		description += ": " + pluralize(artist.SongCount, cp.songSingular, cp.songPlural)
		if artist.AlbumCount > 0 {
			description += cp.andWord + pluralize(artist.AlbumCount, cp.albumSingular, cp.albumPlural)
		}
	}
	description += "."
	lang, locale := countryMeta(country)
	page := seoPage{
		Country:     country,
		Lang:        lang,
		Locale:      locale,
		Path:        path,
		Title:       trimTo(title, 70),
		Description: trimDescription(description),
		OGType:      "profile",
		ImagePath:   artworkPath(artist.ID),
		ImageAlt:    artist.Name,
		ImageW:      1024,
		ImageH:      1024,
		Heading:     artist.Name,
		Intro:       description,
		Links: []seoLink{
			{URL: s.countryHomeURL(country), Label: cp.homeLabel},
		},
	}
	for _, song := range songs {
		if len(page.Links) >= seoMaxLinks {
			break
		}
		page.Links = append(page.Links, seoLink{URL: s.countryDetailURL(country, "song", song.ID), Label: trackLabel(song)})
	}

	group := map[string]any{
		"@type":      "MusicGroup",
		"@id":        s.countryAbsURL(country, path) + "#artist",
		"name":       artist.Name,
		"url":        s.countryAbsURL(country, path),
		"inLanguage": lang,
	}
	page.Graph = []any{
		group,
		breadcrumbs(s.countryAbsURL(country, path), []any{
			listItem(1, seoAppName, s.countryHomeURL(country)),
			listItem(2, artist.Name, s.countryAbsURL(country, path)),
		}),
	}
	return page
}

func (s *Server) seoCategory(country, path string, cat *model.Category, songs []model.Song) seoPage {
	cp := seoText(country)
	title := fmt.Sprintf(cp.catTitleFmt, cat.Name, seoAppName)
	description := fmt.Sprintf(cp.catDescFmt, cat.Name, seoAppName)
	if cat.SongCount > 0 {
		description += ": " + pluralize(cat.SongCount, cp.trackSingular, cp.trackPlural)
	}
	description += cp.catDescEnd
	lang, locale := countryMeta(country)
	page := seoPage{
		Country:     country,
		Lang:        lang,
		Locale:      locale,
		Path:        path,
		Title:       trimTo(title, 70),
		Description: trimDescription(description),
		OGType:      "website",
		ImagePath:   artworkPath(cat.ID),
		ImageAlt:    cat.Name,
		ImageW:      1024,
		ImageH:      1024,
		Heading:     cat.Name,
		Intro:       description,
		Links: []seoLink{
			{URL: s.countryHomeURL(country), Label: cp.homeLabel},
		},
	}
	items := make([]any, 0, len(songs))
	for i, song := range songs {
		if len(page.Links) < seoMaxLinks {
			page.Links = append(page.Links, seoLink{URL: s.countryDetailURL(country, "song", song.ID), Label: trackLabel(song)})
		}
		if i >= seoMaxListItems {
			continue
		}
		items = append(items, map[string]any{
			"@type":    "ListItem",
			"position": i + 1,
			"url":      s.countryDetailURL(country, "song", song.ID),
			"name":     song.Title,
		})
	}
	collection := map[string]any{
		"@type":       "CollectionPage",
		"@id":         s.countryAbsURL(country, path) + "#page",
		"url":         s.countryAbsURL(country, path),
		"name":        title,
		"description": description,
		"inLanguage":  lang,
		"isPartOf":    map[string]any{"@id": s.websiteID(country)},
	}
	if len(items) > 0 {
		collection["mainEntity"] = map[string]any{
			"@type":           "ItemList",
			"numberOfItems":   len(songs),
			"itemListElement": items,
		}
	}
	page.Graph = []any{
		collection,
		breadcrumbs(s.countryAbsURL(country, path), []any{
			listItem(1, seoAppName, s.countryHomeURL(country)),
			listItem(2, cat.Name, s.countryAbsURL(country, path)),
		}),
	}
	return page
}

// seoAppPage is the shell for browser-only routes and unknown paths: it must
// never be indexed, because its content depends on client state.
func (s *Server) seoAppPage(country, path string) seoPage {
	lang, locale := countryMeta(country)
	cp := seoText(country)
	return seoPage{
		Country:     country,
		Lang:        lang,
		Locale:      locale,
		Path:        s.countryHomePath(country),
		Title:       seoAppName,
		Description: cp.appDesc,
		OGType:      "website",
		ImagePath:   "/icon-512.png",
		ImageAlt:    seoAppName,
		ImageW:      512,
		ImageH:      512,
		NoIndex:     true,
		Links:       []seoLink{{URL: s.countryHomeURL(country), Label: cp.homeLabel}},
	}
}

func (s *Server) seoNotFound(country, path string) seoPage {
	lang, locale := countryMeta(country)
	cp := seoText(country)
	_ = path // the canonical of a 404 is the catalogue home, never the missing URL
	return seoPage{
		Country:     country,
		Lang:        lang,
		Locale:      locale,
		Path:        s.countryHomePath(country),
		Title:       cp.notFoundTitle,
		Description: cp.notFoundDesc,
		OGType:      "website",
		ImagePath:   "/icon-512.png",
		ImageAlt:    seoAppName,
		ImageW:      512,
		ImageH:      512,
		NoIndex:     true,
		Heading:     cp.notFoundHead,
		Intro:       cp.notFoundIntro,
		Links:       []seoLink{{URL: s.countryHomeURL(country), Label: cp.homeLabel}},
	}
}

const (
	seoMaxLinks     = 60
	seoMaxListItems = 100
)

func detailPath(country, kind, id string) string {
	return "/" + country + "/" + kind + "/" + url.PathEscape(id)
}

func artworkPath(id string) string {
	if id == "" {
		return "/icon-512.png"
	}
	return "/api/artwork/" + url.PathEscape(id) + "?size=1024"
}

func albumLabel(a model.Album) string {
	if a.Artist != "" {
		return a.Name + " — " + a.Artist
	}
	return a.Name
}

// pluralize renders "1 música" / "3 músicas" without a stray plural on one.
func pluralize(n int, singular, plural string) string {
	if n == 1 {
		return "1 " + singular
	}
	return fmt.Sprintf("%d %s", n, plural)
}

func trackLabel(song model.Song) string {
	if song.Artist != "" && song.Artist != store.UnknownArtist {
		return song.Title + " — " + song.Artist
	}
	return song.Title
}

func listItem(pos int, name, itemURL string) map[string]any {
	return map[string]any{
		"@type":    "ListItem",
		"position": pos,
		"name":     name,
		"item":     itemURL,
	}
}

func breadcrumbs(pageURL string, items []any) map[string]any {
	return map[string]any{
		"@type":           "BreadcrumbList",
		"@id":             pageURL + "#breadcrumb",
		"itemListElement": items,
	}
}

// isoDuration formats seconds as an ISO 8601 duration (PT#M#S). Google reads
// this value from MusicRecording.duration.
func isoDuration(seconds float64) string {
	total := int(seconds + 0.5)
	if total <= 0 {
		return ""
	}
	h, m, s := total/3600, (total%3600)/60, total%60
	out := "PT"
	if h > 0 {
		out += fmt.Sprintf("%dH", h)
	}
	if m > 0 {
		out += fmt.Sprintf("%dM", m)
	}
	if s > 0 || out == "PT" {
		out += fmt.Sprintf("%dS", s)
	}
	return out
}

// trimDescription collapses whitespace and cuts a description to the length
// search engines display (about 160 characters).
func trimDescription(s string) string {
	return trimTo(collapseSpace(s), 160)
}

func collapseSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func trimTo(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	cut := string(r[:max-1])
	if i := strings.LastIndexAny(cut, " ,.;:-—"); i > max/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,.;:-—") + "…"
}

// renderSEOHead writes the <head> block for one page. Every value is escaped:
// titles and descriptions come from the catalogue, which is user-supplied data.
func (s *Server) renderSEOHead(p seoPage) string {
	var b strings.Builder
	canonical := s.pageAbsURL(p)
	imageURL := s.countryAbsURL(p.Country, p.ImagePath)
	esc := html.EscapeString

	b.WriteString("<title>")
	b.WriteString(esc(p.Title))
	b.WriteString("</title>\n")
	b.WriteString(`    <meta name="description" content="`)
	b.WriteString(esc(p.Description))
	b.WriteString("\" />\n")
	b.WriteString(`    <meta name="robots" content="`)
	if p.NoIndex {
		b.WriteString("noindex, follow")
	} else {
		b.WriteString("index, follow, max-image-preview:large, max-snippet:-1")
	}
	b.WriteString("\" />\n")

	if !p.NoIndex {
		// A noindex page never advertises a canonical or an hreflang set: those
		// signals would contradict the noindex. Open Graph stays outside this
		// branch, so a shared link to a client-state route still gets a card.
		b.WriteString(`    <link rel="canonical" href="`)
		b.WriteString(esc(canonical))
		b.WriteString("\" />\n")
	}
	writeMeta := func(property, content string) {
		if content == "" {
			return
		}
		b.WriteString(`    <meta property="`)
		b.WriteString(esc(property))
		b.WriteString(`" content="`)
		b.WriteString(esc(content))
		b.WriteString("\" />\n")
	}
	ogType := p.OGType
	if ogType == "" {
		ogType = "website"
	}
	writeMeta("og:type", ogType)
	writeMeta("og:site_name", seoAppName)
	writeMeta("og:locale", p.Locale)
	writeMeta("og:title", p.Title)
	writeMeta("og:description", p.Description)
	if !p.NoIndex {
		// og:url names the page's own URL. For a noindex route the descriptor's
		// Path is the catalogue home, which is not this URL, so it is omitted.
		writeMeta("og:url", canonical)
	}
	if p.ImagePath != "" {
		writeMeta("og:image", imageURL)
		writeMeta("og:image:alt", p.ImageAlt)
		if p.ImageW > 0 {
			writeMeta("og:image:width", fmt.Sprint(p.ImageW))
			writeMeta("og:image:height", fmt.Sprint(p.ImageH))
		}
	}
	for _, m := range p.Music {
		writeMeta(m.Property, m.Content)
	}
	if !p.NoIndex {
		for _, alt := range p.Alternates {
			b.WriteString(`    <link rel="alternate" hreflang="`)
			b.WriteString(esc(alt.Lang))
			b.WriteString(`" href="`)
			b.WriteString(esc(alt.Href))
			b.WriteString("\" />\n")
		}
	}
	b.WriteString(`    <meta name="twitter:card" content="summary_large_image" />`)
	b.WriteString("\n")
	b.WriteString(`    <meta name="twitter:title" content="`)
	b.WriteString(esc(p.Title))
	b.WriteString("\" />\n")
	b.WriteString(`    <meta name="twitter:description" content="`)
	b.WriteString(esc(p.Description))
	b.WriteString("\" />\n")
	if p.ImagePath != "" {
		b.WriteString(`    <meta name="twitter:image" content="`)
		b.WriteString(esc(imageURL))
		b.WriteString("\" />\n")
	}

	if len(p.Graph) > 0 {
		graph := map[string]any{
			"@context": "https://schema.org",
			"@graph":   p.Graph,
		}
		if data, err := json.Marshal(graph); err == nil {
			b.WriteString(`    <script type="application/ld+json">`)
			b.Write(data) // json.Marshal escapes <, > and & into \u003c form
			b.WriteString("</script>\n")
		}
	}
	return b.String()
}

// renderSEOBody writes the <noscript> fallback: crawlers that do not run
// JavaScript still get a heading, a summary and links to the catalogue.
func (s *Server) renderSEOBody(p seoPage) string {
	var b strings.Builder
	notice := seoCopyPT.noscriptNotice
	if p.Lang == "es" {
		notice = seoCopyES.noscriptNotice
	}
	b.WriteString("<noscript>\n")
	b.WriteString("      <p>")
	b.WriteString(html.EscapeString(notice))
	b.WriteString("</p>")
	b.WriteString("\n")
	if p.Heading != "" {
		b.WriteString("      <h1>")
		b.WriteString(html.EscapeString(p.Heading))
		b.WriteString("</h1>\n")
	}
	if p.Intro != "" {
		b.WriteString("      <p>")
		b.WriteString(html.EscapeString(p.Intro))
		b.WriteString("</p>\n")
	}
	if len(p.Links) > 0 {
		b.WriteString("      <ul>\n")
		for _, link := range p.Links {
			b.WriteString(`        <li><a href="`)
			b.WriteString(html.EscapeString(link.URL))
			b.WriteString(`">`)
			b.WriteString(html.EscapeString(link.Label))
			b.WriteString("</a></li>\n")
		}
		b.WriteString("      </ul>\n")
	}
	b.WriteString("    </noscript>")
	return b.String()
}
