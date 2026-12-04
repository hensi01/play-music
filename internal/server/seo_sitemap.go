package server

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"play-music/internal/phone"
	"play-music/internal/store"
)

// This file serves the discovery files: robots.txt, the sitemap index and its
// per-country children, and llms.txt. They are generated from the catalogue at
// request time, so a rescan never leaves the sitemap pointing at deleted songs.

// sitemapMaxURLs stays below the protocol limit of 50,000 URLs per file: the
// generator also emits the catalogue home, and the margin keeps a growing
// catalogue from crossing the limit between two slices of the same index.
const sitemapMaxURLs = 45000

// sitemapFilePattern is the /sitemaps/{country}/{page}.xml name. The extension
// makes the file look like a document (not a client-side route) and keeps the
// URL stable for the sitemap index that points at it.
var sitemapFilePattern = regexp.MustCompile(`^sitemaps/([a-zA-Z]{2})/([0-9]+)\.xml$`)

// handleSitemapFile parses /sitemaps/{country}/{page}.xml and delegates to the
// generator.
func (s *Server) handleSitemapFile(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	match := sitemapFilePattern.FindStringSubmatch(p)
	if match == nil {
		http.NotFound(w, r)
		return
	}
	r.SetPathValue("country", match[1])
	r.SetPathValue("page", match[2])
	s.handleSitemapCountry(w, r)
}

// sitemapEntry is one <url> element. Only loc and lastmod are emitted: Google
// ignores changefreq and priority, and an invented lastmod teaches the crawler
// to distrust the file.
type sitemapEntry struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

type urlSet struct {
	XMLName xml.Name       `xml:"urlset"`
	Xmlns   string         `xml:"xmlns,attr"`
	URLs    []sitemapEntry `xml:"url"`
}

type sitemapIndex struct {
	XMLName  xml.Name          `xml:"sitemapindex"`
	Xmlns    string            `xml:"xmlns,attr"`
	Sitemaps []sitemapLocation `xml:"sitemap"`
}

type sitemapLocation struct {
	Loc string `xml:"loc"`
}

// handleRobots serves /robots.txt.
func (s *Server) handleRobots(w http.ResponseWriter, r *http.Request) {
	site := s.siteURL()
	var b strings.Builder
	b.WriteString("# Mi Ritmo — player web de música por categorias\n")
	b.WriteString("User-agent: *\n")
	b.WriteString("Allow: /\n")
	// The API and the admin panel carry no indexable content. Artwork is the
	// exception: og:image and the pages point at /api/artwork, so crawlers must
	// be able to fetch it.
	b.WriteString("Allow: /api/artwork/\n")
	b.WriteString("Disallow: /api/\n")
	b.WriteString("Disallow: /auth/\n")
	b.WriteString("Disallow: /admin\n")
	b.WriteString("Disallow: /admin/\n")
	b.WriteString("\n")
	b.WriteString("Sitemap: " + site + "/sitemap.xml\n")
	writeText(w, "text/plain; charset=utf-8", b.String())
}

// handleLlmsTxt serves /llms.txt: a short, curated map of the site for AI
// systems that choose to read it. Google ignores the file, so it is published
// as low-cost optionality, not as a ranking lever.
func (s *Server) handleLlmsTxt(w http.ResponseWriter, r *http.Request) {
	site := s.siteURL()
	var b strings.Builder
	b.WriteString("# " + seoAppName + "\n\n")
	b.WriteString("> Player web de música por categorias: catálogo completo, playlists, curtidas, histórico e recomendações.\n\n")
	b.WriteString("Mi Ritmo é um player de música self-hosted em português (Brasil) e espanhol (México e Colômbia). ")
	b.WriteString("O catálogo é gratuito para quem entra com o telefone; a audição sem conta também é liberada.\n\n")
	b.WriteString("## Catálogos\n\n")
	for _, c := range phone.Countries() {
		b.WriteString(fmt.Sprintf("- [%s](%s/%s): catálogo de %s (%s)\n", c.Name, site, c.Code, c.Name, countryHreflang(c.Code)))
	}
	b.WriteString("\n## Documentação\n\n")
	b.WriteString("- [Sitemap](" + site + "/sitemap.xml)\n")
	b.WriteString("- [API](" + site + "/docs/): referência OpenAPI dos endpoints públicos\n")
	b.WriteString("\n## Notas\n\n")
	b.WriteString("- Páginas de música, álbum, artista e categoria são renderizadas no servidor com dados estruturados schema.org (MusicRecording, MusicAlbum, MusicGroup, BreadcrumbList).\n")
	b.WriteString("- Busca, biblioteca, configurações e painel administrativo não são indexáveis.\n")
	writeText(w, "text/plain; charset=utf-8", b.String())
}

// handleSitemapIndex serves /sitemap.xml.
func (s *Server) handleSitemapIndex(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.Error(w, "indisponível", http.StatusServiceUnavailable)
		return
	}
	idx := sitemapIndex{Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	for _, c := range phone.Countries() {
		list, err := s.sitemapEntries(r, c.Code)
		if err != nil {
			s.log.Error("sitemap", "err", err, "country", c.Code)
			// 503 rather than 500: a crawler retries an unavailable sitemap
			// instead of recording a failed fetch against the whole site.
			http.Error(w, "indisponível", http.StatusServiceUnavailable)
			return
		}
		if len(list) == 0 {
			continue
		}
		pages := (len(list) + sitemapMaxURLs - 1) / sitemapMaxURLs
		for p := 1; p <= pages; p++ {
			idx.Sitemaps = append(idx.Sitemaps, sitemapLocation{
				Loc: s.absURL(fmt.Sprintf("/sitemaps/%s/%d.xml", c.Code, p)),
			})
		}
	}
	writeXML(w, idx)
}

// handleSitemapCountry serves /sitemaps/{country}/{page}.xml: one catalogue
// sliced into 45k-URL files, well under the protocol ceiling of 50k URLs and
// 50 MB per file.
func (s *Server) handleSitemapCountry(w http.ResponseWriter, r *http.Request) {
	country := r.PathValue("country")
	page, pageErr := strconv.Atoi(r.PathValue("page"))
	// An unknown country or page is a 404: an empty sitemap would read as "this
	// catalogue has no URLs" and invite deindexing.
	if _, ok := phone.ResolveCountry(country); !ok || pageErr != nil || page < 1 {
		http.NotFound(w, r)
		return
	}
	if s.store == nil {
		http.Error(w, "indisponível", http.StatusServiceUnavailable)
		return
	}
	list, err := s.sitemapEntries(r, country)
	if err != nil {
		s.log.Error("sitemap", "err", err, "country", country)
		http.Error(w, "indisponível", http.StatusServiceUnavailable)
		return
	}
	start := (page - 1) * sitemapMaxURLs
	if start >= len(list) {
		http.NotFound(w, r)
		return
	}
	end := min(start+sitemapMaxURLs, len(list))
	writeXML(w, urlSet{
		Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9",
		URLs:  list[start:end],
	})
}

// sitemapEntries builds every public URL of one catalogue. The order is the
// store's own (name/title ascending), so the pages of a split sitemap stay
// stable between the index and the children.
func (s *Server) sitemapEntries(r *http.Request, country string) ([]sitemapEntry, error) {
	ctx := store.WithCountry(r.Context(), country)
	entries := []sitemapEntry{{Loc: s.absURL("/" + country)}}
	mod := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.UTC().Format("2006-01-02")
	}

	cats, err := s.store.GetCategories(ctx)
	if err != nil {
		return nil, err
	}
	albums, err := s.store.GetAlbums(ctx)
	if err != nil {
		return nil, err
	}
	artists, err := s.store.GetArtists(ctx)
	if err != nil {
		return nil, err
	}
	songs, err := s.store.AllSongs(ctx)
	if err != nil {
		return nil, err
	}

	for _, c := range cats {
		// A category with no song in this catalogue renders an empty page, so
		// it stays out of the sitemap.
		if c.SongCount == 0 {
			continue
		}
		entries = append(entries, sitemapEntry{Loc: s.absURL(detailPath(country, "category", c.ID))})
	}
	for _, a := range albums {
		if a.SongCount == 0 {
			continue
		}
		entries = append(entries, sitemapEntry{
			Loc:     s.absURL(detailPath(country, "album", a.ID)),
			LastMod: mod(a.CreatedAt),
		})
	}
	for _, a := range artists {
		if a.SongCount == 0 {
			continue
		}
		entries = append(entries, sitemapEntry{Loc: s.absURL(detailPath(country, "artist", a.ID))})
	}
	for _, song := range songs {
		entries = append(entries, sitemapEntry{
			Loc:     s.absURL(detailPath(country, "song", song.ID)),
			LastMod: mod(song.UpdatedAt),
		})
	}
	return entries, nil
}

func writeXML(w http.ResponseWriter, v any) {
	body, err := xml.MarshalIndent(v, "", "  ")
	if err != nil {
		http.Error(w, "erro interno", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=600")
	w.Write([]byte(xml.Header))
	w.Write(body)
}

func writeText(w http.ResponseWriter, contentType, body string) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "public, max-age=600")
	w.Write([]byte(body))
}
