package server

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strings"

	"play-music/internal/phone"
	"play-music/internal/version"
	"play-music/web"
)

type versionedAsset struct {
	body        []byte
	contentType string
}

const (
	seoHeadStart = "    <!-- SEO_HEAD_START -->"
	seoHeadEnd   = "    <!-- SEO_HEAD_END -->"
	seoBodyStart = "    <!-- SEO_BODY_START -->"
	seoBodyEnd   = "    <!-- SEO_BODY_END -->"
)

// htmlLangPattern accepts only a BCP 47-shaped tag, so a catalogue value can
// never break out of the lang attribute.
var htmlLangPattern = regexp.MustCompile(`^[a-zA-Z]{2,3}(-[a-zA-Z0-9]{2,8})*$`)

// handleStatic serves the embedded web UI at / with SPA fallback to index.html.
// Asset URLs carry a version query (?v=...) so browsers and CDNs fetch the
// current build; every static response revalidates.
func (s *Server) handleStatic() http.Handler {
	fsys, err := fs.Sub(web.Assets, "assets")
	if err != nil {
		panic(err)
	}
	fileServer := http.FileServerFS(fsys)
	// The web UI self-hosts its two faces, so the binary works offline and the
	// PWA never waits on a third-party font host. Windows does not know the
	// woff2 MIME type from the registry, so declare it instead of serving the
	// files as octet-stream.
	mime.AddExtensionType(".woff2", "font/woff2")
	index, err := fs.ReadFile(fsys, "index.html")
	if err != nil {
		panic(err)
	}
	baseURL, _ := json.Marshal(s.cfg.FrontendBaseURL)
	index = bytes.ReplaceAll(index, []byte("__ASSET_VERSION__"), []byte(version.Version))
	index = bytes.ReplaceAll(index, []byte("__FRONTEND_BASEURL__"), baseURL)
	// The head and body blocks are replaced per request: title, canonical,
	// Open Graph and JSON-LD must be in the HTML a crawler receives, not
	// injected later by app.js.
	headOpen, headClose := bytes.Index(index, []byte(seoHeadStart)), bytes.Index(index, []byte(seoHeadEnd))
	bodyOpen, bodyClose := bytes.Index(index, []byte(seoBodyStart)), bytes.Index(index, []byte(seoBodyEnd))
	if headOpen < 0 || headClose < headOpen || bodyOpen < 0 || bodyClose < bodyOpen {
		panic("index.html is missing the SEO_HEAD/SEO_BODY markers")
	}
	shellPrefix := index[:headOpen]
	afterHead := index[headClose+len(seoHeadEnd):]
	between := afterHead[:bodyOpen-(headClose+len(seoHeadEnd))]
	shellSuffix := index[bodyClose+len(seoBodyEnd):]

	substituted := func(name string) []byte {
		body, err := fs.ReadFile(fsys, name)
		if err != nil {
			panic(err)
		}
		return bytes.ReplaceAll(body, []byte("__ASSET_VERSION__"), []byte(version.Version))
	}

	manifestDefault := substituted("manifest.webmanifest")
	manifestES := localizedManifest(manifestDefault, "es",
		"Mi Ritmo — música por categorías",
		"Escucha el catálogo completo por categorías, crea listas de reproducción, da me gusta y continúa donde lo dejaste. Player web gratuito, sin instalación.")

	// The service worker and the manifest also name assets by version, so they
	// get the same substitution instead of a copy of the number. The content
	// type travels with the name: these are its only two users.
	versioned := map[string]versionedAsset{
		"sw.js":                {body: substituted("sw.js"), contentType: "text/javascript; charset=utf-8"},
		"manifest.webmanifest": {body: manifestDefault, contentType: "application/manifest+json"},
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "." || p == "" {
			p = "index.html"
		}
		w.Header().Set("Cache-Control", "no-cache")
		if p == "healthz" {
			writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
			return
		}

		scope := s.resolveHost(r)
		if scope.Kind == scopeUnknown {
			if p == "index.html" && isLoopbackHost(r.Host) {
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				w.Write([]byte("ok"))
				return
			}
			http.NotFound(w, r)
			return
		}
		if scope.Kind == scopeCountry && (p == "docs" || strings.HasPrefix(p, "docs/")) {
			http.NotFound(w, r)
			return
		}

		// Discovery files are generated from the catalogue and are not part of
		// the API contract, so they are routed here rather than through the mux.
		switch {
		case p == "robots.txt":
			s.handleRobots(w, r)
			return
		case p == "llms.txt":
			s.handleLlmsTxt(w, r)
			return
		case p == "sitemap.xml":
			s.handleSitemapIndex(w, r)
			return
		case strings.HasPrefix(p, "sitemaps/") && strings.HasSuffix(p, ".xml"):
			s.handleSitemapFile(w, r)
			return
		}
		if p == "index.html" {
			s.writeSEOIndex(w, r, shellPrefix, between, shellSuffix)
			return
		}
		if asset, ok := versioned[p]; ok {
			body := asset.body
			if p == "manifest.webmanifest" && scope.Kind == scopeCountry && (scope.Country == "mx" || scope.Country == "co") {
				body = manifestES
			}
			w.Header().Set("Content-Type", asset.contentType)
			w.Write(body)
			return
		}

		if _, err := fs.Stat(fsys, p); err != nil {
			// A JSON 404 for /api/*, never the SPA shell, so a missing endpoint
			// cannot look like a successful HTML page.
			if p == "api" || strings.HasPrefix(p, "api/") {
				writeError(w, http.StatusNotFound, "Não encontrado")
				return
			}
			// A missing document is a 404; only extensionless paths are
			// client-side routes of the SPA.
			if p == "assets" || strings.HasPrefix(p, "assets/") || strings.HasSuffix(p, ".html") {
				http.NotFound(w, r)
				return
			}
			if s.multiHost() {
				if targetCountry, rest := splitCountryPath(r.URL.Path); targetCountry != "" {
					if _, configured := s.cfg.CountryURLs[targetCountry]; configured {
						target := s.cfg.OriginForCountry(targetCountry) + "/"
						if len(rest) > 0 {
							target += strings.Join(rest, "/")
						}
						if r.URL.RawQuery != "" {
							target += "?" + r.URL.RawQuery
						}
						http.Redirect(w, r, target, http.StatusMovedPermanently)
						return
					}
				}
			}
			s.writeSEOIndex(w, r, shellPrefix, between, shellSuffix)
			return
		}
		fileServer.ServeHTTP(w, r)
	})
}

func localizedManifest(base []byte, lang, name, description string) []byte {
	var doc map[string]any
	if err := json.Unmarshal(base, &doc); err != nil {
		return base
	}
	doc["lang"] = lang
	doc["name"] = name
	doc["description"] = description
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return base
	}
	return out
}

// writeSEOIndex writes index.html with the per-URL head and noscript block.
// The shell itself is pre-split at boot, so a request only concatenates the
// three parts around the rendered SEO fragments.
func (s *Server) writeSEOIndex(w http.ResponseWriter, r *http.Request, prefix, between, suffix []byte) {
	page, status := s.seoPageFor(r)
	lang := page.Lang
	if lang == "" {
		lang = "pt-BR"
	}
	if !htmlLangPattern.MatchString(lang) {
		lang = "pt-BR"
	}
	scope := s.resolveHost(r)
	mode := "legacy"
	country := ""
	countriesMap := map[string]string{}
	switch scope.Kind {
	case scopeMain:
		mode = "main"
		for _, c := range phone.Countries() {
			if _, ok := s.cfg.CountryURLs[c.Code]; ok {
				countriesMap[c.Code] = s.countryHomeURL(c.Code)
			}
		}
	case scopeCountry:
		mode = "country"
		country = scope.Country
	}
	modeJSON, _ := json.Marshal(mode)
	countryJSON, _ := json.Marshal(country)
	countriesJSON, _ := json.Marshal(countriesMap)

	prefix = bytes.ReplaceAll(prefix, []byte("__SEO_LANG__"), []byte(lang))
	between = bytes.ReplaceAll(between, []byte("__APP_MODE__"), modeJSON)
	between = bytes.ReplaceAll(between, []byte("__APP_COUNTRY__"), countryJSON)
	between = bytes.ReplaceAll(between, []byte("__APP_COUNTRIES__"), countriesJSON)
	var body bytes.Buffer
	body.Grow(len(prefix) + len(between) + len(suffix) + 4096)
	body.Write(prefix)
	body.WriteString("    ")
	body.WriteString(strings.TrimRight(s.renderSEOHead(page), "\n"))
	body.WriteString("\n")
	// The markers only delimit the template; the leading newline after each
	// one is dropped so the assembled document keeps single line breaks.
	body.Write(bytes.TrimLeft(between, "\r\n"))
	body.WriteString("    ")
	body.WriteString(s.renderSEOBody(page))
	body.WriteString("\n")
	body.Write(bytes.TrimLeft(suffix, "\r\n"))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if status != http.StatusOK {
		w.WriteHeader(status)
	}
	w.Write(body.Bytes())
}
