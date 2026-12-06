package server

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"play-music/internal/artwork"
	"play-music/internal/auth"
	"play-music/internal/config"
	"play-music/internal/phone"
	"play-music/internal/scanner"
	"play-music/internal/storage"
	"play-music/internal/store"
	"play-music/internal/stream"
)

type Server struct {
	cfg     *config.Config
	store   *store.Store
	auth    *auth.Auth
	stream  *stream.Service
	storage *storage.Storage
	artwork *artwork.Service
	scanner *scanner.Scanner
	log     *slog.Logger
}

func New(cfg *config.Config, st *store.Store, a *auth.Auth, strm *stream.Service, strg *storage.Storage, art *artwork.Service, sc *scanner.Scanner, log *slog.Logger) *Server {
	return &Server{
		cfg:     cfg,
		store:   st,
		auth:    a,
		stream:  strm,
		storage: strg,
		artwork: art,
		scanner: sc,
		log:     log,
	}
}

// route is one HTTP route: the "METHOD /path" pattern the mux registers and its
// handler.
type route struct {
	Pattern string
	Handler http.HandlerFunc
}

func (s *Server) routes() []route {
	requireAuth := s.requireAuth
	optionalAuth := s.optionalAuth
	requireAdmin := s.requireAdmin
	return []route{
		// Auth (public).
		{"POST /auth/login", s.handleLogin},
		{"POST /auth/admin/login", s.handleAdminLogin},
		{"POST /api/register", s.handleRegister},

		// Push.
		{"POST /api/push/status", requireAuth(s.handlePushStatus)},
		{"GET /api/notifications", requireAuth(s.handleNotificationInbox)},
		{"GET /api/push/config", requireAuth(s.handlePushConfig)},
		{"POST /api/push/subscriptions", requireAuth(s.handlePushSubscribe)},
		{"DELETE /api/push/subscriptions", requireAuth(s.handlePushUnsubscribe)},
		{"POST /api/admin/notifications", requireAdmin(s.handleCreateCampaign)},
		{"GET /api/admin/notifications", requireAdmin(s.handleListCampaigns)},
		{"DELETE /api/admin/notifications/{id}", requireAdmin(s.handleCancelCampaign)},

		// Account.
		{"GET /api/me", requireAuth(s.handleMe)},
		{"GET /api/settings", s.optionalAuthScope(s.handleSettings, true)},
		{"GET /api/recommendations", optionalAuth(s.handleRecommendations)},
		{"POST /api/me/listens", requireAuth(s.handleQualifiedListen)},
		{"GET /api/queue", requireAuth(s.handleGetQueue)},
		{"PUT /api/queue", requireAuth(s.handleSaveQueue)},

		// Ads.
		{"GET /api/ads", optionalAuth(s.handleAds)},
		{"POST /api/ads/events", optionalAuth(s.handleAdEvent)},
		{"GET /api/admin/ads", requireAdmin(s.handleAdminAds)},
		{"PUT /api/admin/ads", requireAdmin(s.handleSaveAds)},

		// Catalogue (public for guest listening, scoped by user or ?country=).
		{"GET /api/home", optionalAuth(s.handleHome)},
		{"GET /api/search", optionalAuth(s.handleSearch)},
		{"GET /api/categories", optionalAuth(s.handleCategories)},
		{"GET /api/categories/{id}", optionalAuth(s.handleCategory)},
		{"GET /api/albums", optionalAuth(s.handleAlbums)},
		{"GET /api/albums/{id}", optionalAuth(s.handleAlbum)},
		{"GET /api/artists", optionalAuth(s.handleArtists)},
		{"GET /api/artists/{id}", optionalAuth(s.handleArtist)},
		{"GET /api/songs", optionalAuth(s.handleSongs)},
		{"GET /api/songs/{id}", optionalAuth(s.handleSong)},

		// Playlists (owner-scoped).
		{"GET /api/playlists", requireAuth(s.handlePlaylists)},
		{"POST /api/playlists", requireAuth(s.handleCreatePlaylist)},
		{"GET /api/playlists/{id}", requireAuth(s.handlePlaylist)},
		{"PUT /api/playlists/{id}", requireAuth(s.handleUpdatePlaylist)},
		{"DELETE /api/playlists/{id}", requireAuth(s.handleDeletePlaylist)},
		{"POST /api/playlists/{id}/tracks", requireAuth(s.handleAddPlaylistTracks)},
		{"DELETE /api/playlists/{id}/tracks/{entryId}", requireAuth(s.handleRemovePlaylistTrack)},
		{"PUT /api/playlists/{id}/tracks", requireAuth(s.handleReorderPlaylistTracks)},

		// Likes, history, downloads (owner-scoped).
		{"GET /api/me/liked", requireAuth(s.handleLiked)},
		{"PUT /api/me/liked/{id}", requireAuth(s.handleLikeSong)},
		{"DELETE /api/me/liked/{id}", requireAuth(s.handleUnlikeSong)},
		{"GET /api/me/liked/albums", requireAuth(s.handleLikedAlbums)},
		{"PUT /api/me/liked/albums/{id}", requireAuth(s.handleLikeAlbum)},
		{"DELETE /api/me/liked/albums/{id}", requireAuth(s.handleUnlikeAlbum)},
		{"GET /api/me/history", requireAuth(s.handleHistory)},
		{"POST /api/me/history/{id}", requireAuth(s.handleRegisterPlay)},
		{"GET /api/me/downloads", requireAuth(s.handleDownloads)},
		{"POST /api/songs/{id}/download", requireAuth(s.handleDownload)},

		// Media (public for guest playback, scoped by user or ?country=).
		{"GET /api/artwork/{id}", optionalAuth(s.handleArtwork)},
		{"GET /api/stream/{id}", optionalAuth(s.handleStream)},

		// API keys.
		{"GET /api/admin/api-keys", requireAdmin(s.handleListAPIKeys)},
		{"POST /api/admin/api-keys", requireAdmin(s.handleCreateAPIKey)},
		{"DELETE /api/admin/api-keys/{id}", requireAdmin(s.handleRevokeAPIKey)},

		// Admin users.
		{"GET /api/admin/users", requireAdmin(s.handleAdminListUsers)},
		{"POST /api/admin/users", requireAdmin(s.handleAdminCreateUser)},
		{"PUT /api/admin/users/{id}", requireAdmin(s.handleAdminUpdateUser)},
		{"DELETE /api/admin/users/{id}", requireAdmin(s.handleAdminDeleteUser)},

		// Admin catalogue.
		{"GET /api/admin/categories", requireAdmin(s.handleAdminCategories)},
		{"POST /api/admin/categories", requireAdmin(s.handleAdminCreateCategory)},
		{"GET /api/admin/categories/{id}", requireAdmin(s.handleAdminCategoryDetail)},
		{"PUT /api/admin/categories/{id}", requireAdmin(s.handleAdminUpdateCategory)},
		{"DELETE /api/admin/categories/{id}", requireAdmin(s.handleAdminDeleteCategory)},
		{"GET /api/admin/albums", requireAdmin(s.handleAlbums)},
		{"GET /api/admin/artists", requireAdmin(s.handleAdminArtists)},
		{"DELETE /api/admin/artists/{id}", s.requireAdminSession(s.handleAdminDeleteArtist)},
		{"GET /api/admin/songs", requireAdmin(s.handleAdminSongs)},
		{"POST /api/admin/songs", requireAdmin(s.handleAdminUploadSong)},
		{"DELETE /api/admin/songs/{id}", s.requireAdminSession(s.handleAdminDeleteSong)},
		{"POST /api/admin/songs/bulk-delete", s.requireAdminSession(s.handleAdminDeleteSongs)},
		{"GET /api/admin/playlists", s.requireAdminSession(s.handleAdminPlaylists)},
		{"DELETE /api/admin/playlists/{id}", s.requireAdminSession(s.handleAdminDeletePlaylist)},
		{"PUT /api/admin/songs/{id}/country", requireAdmin(s.handleAdminUpdateSongCountry)},
		{"POST /api/admin/albums/{id}/photo", requireAdmin(s.uploadPhoto(store.EntityAlbum))},
		{"DELETE /api/admin/albums/{id}/photo", requireAdmin(s.deletePhoto(store.EntityAlbum))},
		{"POST /api/admin/songs/{id}/photo", requireAdmin(s.uploadPhoto(store.EntitySong))},
		{"DELETE /api/admin/songs/{id}/photo", requireAdmin(s.deletePhoto(store.EntitySong))},
		{"POST /api/admin/categories/{id}/photo", requireAdmin(s.uploadPhoto(store.EntityCategory))},
		{"DELETE /api/admin/categories/{id}/photo", requireAdmin(s.deletePhoto(store.EntityCategory))},
		{"POST /api/scan", requireAdmin(s.handleScan)},
	}
}

// Handler builds the HTTP handler with all routes and middleware.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	for _, rt := range s.routes() {
		mux.Handle(rt.Pattern, rt.Handler)
	}
	// Static UI: everything the API did not claim.
	mux.Handle("/", s.handleStatic())
	return s.middleware(gzipMiddleware(mux))
}

// authenticate resolves the bearer token of a request. ok is false when the
// response is already written (missing/invalid token); adminOnly turns a
// valid non-admin token into a 403.
func (s *Server) authenticate(w http.ResponseWriter, r *http.Request, adminOnly bool) (*auth.Claims, bool) {
	token := s.auth.TokenFromRequest(r)
	if token == "" {
		writeError(w, http.StatusUnauthorized, "NÃ£o autenticado")
		return nil, false
	}
	claims, err := s.auth.Parse(token)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "NÃ£o autenticado")
		return nil, false
	}
	if adminOnly && !claims.IsAdmin {
		writeError(w, http.StatusForbidden, "Sem permissÃ£o")
		return nil, false
	}
	if s.auth.NeedsRefresh(claims) {
		if fresh, err := s.auth.Sign(modelUserFromClaims(claims)); err == nil {
			w.Header().Set(auth.HeaderName, fresh)
		}
	}
	return claims, true
}

// optionalAuth allows anonymous guest requests (filtered by optional ?country=
// or X-Country) while enriching requests that carry a valid JWT.
//
// Admins are deliberately left unscoped: they need every catalog, and binding
// the account country would also pin their own listening session to it, making
// ?country= useless when they test another country's ads. Their requests fall
// through to the guest branch, where an explicit ?country= wins.
func (s *Server) optionalAuth(next http.HandlerFunc) http.HandlerFunc {
	return s.optionalAuthScope(next, false)
}

func (s *Server) optionalAuthScope(next http.HandlerFunc, allowMainGuest bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		scope := s.resolveHost(r)
		if scope.Kind == scopeUnknown {
			writeError(w, http.StatusNotFound, "Não encontrado")
			return
		}
		ctx := r.Context()
		if token := s.auth.TokenFromRequest(r); token != "" {
			if claims, err := s.auth.Parse(token); err == nil {
				if scope.Kind == scopeCountry && (claims.IsAdmin || accountCountry(claims) != scope.Country) {
					writeError(w, http.StatusUnauthorized, "Não autenticado")
					return
				}
				if scope.Kind == scopeMain && !claims.IsAdmin {
					writeError(w, http.StatusForbidden, "Acesse pelo endereço do seu país")
					return
				}
				if s.auth.NeedsRefresh(claims) {
					if fresh, rerr := s.auth.Sign(modelUserFromClaims(claims)); rerr == nil {
						w.Header().Set(auth.HeaderName, fresh)
					}
				}
				ctx = context.WithValue(ctx, ctxUserID, claims.UserID)
				if !claims.IsAdmin {
					if country := accountCountry(claims); country != "" {
						ctx = store.WithCountry(ctx, country)
					}
					next(w, r.WithContext(ctx))
					return
				}
				next(w, r.WithContext(ctx))
				return
			}
		}
		if scope.Kind == scopeMain && !allowMainGuest {
			writeError(w, http.StatusForbidden, "Acesse pelo endereço do seu país")
			return
		}
		if scope.Kind == scopeCountry {
			ctx = store.WithCountry(ctx, scope.Country)
		} else if country := guestCountryFromRequest(r); country != "" {
			ctx = store.WithCountry(ctx, country)
		}
		next(w, r.WithContext(ctx))
	}
}

// accountCountry is the catalog country of a signed-in client. It is the only
// source for authenticated requests: a logged-in user is locked to the country
// of their account and cannot switch catalogs through ?country= or X-Country.
func accountCountry(claims *auth.Claims) string {
	if country := claims.Country; country != "" {
		return country
	}
	return phone.CountryOf(claims.Phone)
}

func guestCountryFromRequest(r *http.Request) string {
	raw := strings.TrimSpace(r.URL.Query().Get("country"))
	if raw == "" {
		raw = strings.TrimSpace(r.Header.Get("X-Country"))
	}
	if raw == "" {
		// No catalog requested: every song is visible, as before.
		return ""
	}
	normalized, err := phone.NormalizeSongCountry(raw)
	if err != nil || normalized == "all" {
		// A retired/unknown slug, or the admin-only "all" wildcard, must not
		// widen a guest catalog to everything: fall back to the default country.
		return phone.DefaultCountry
	}
	return normalized
}

// requireAuth validates the JWT (header or ?jwt=), stores the user in the
// context and refreshes the token when past half its lifetime.
func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		scope := s.resolveHost(r)
		if scope.Kind == scopeUnknown {
			writeError(w, http.StatusNotFound, "Não encontrado")
			return
		}
		claims, ok := s.authenticate(w, r, false)
		if !ok {
			return
		}
		if scope.Kind == scopeCountry && (claims.IsAdmin || accountCountry(claims) != scope.Country) {
			writeError(w, http.StatusUnauthorized, "Não autenticado")
			return
		}
		if scope.Kind == scopeMain && !claims.IsAdmin {
			writeError(w, http.StatusForbidden, "Acesse pelo endereço do seu país")
			return
		}
		ctx := context.WithValue(r.Context(), ctxUserID, claims.UserID)
		if !claims.IsAdmin {
			if country := accountCountry(claims); country != "" {
				ctx = store.WithCountry(ctx, country)
			}
		}
		next(w, r.WithContext(ctx))
	}
}

func (s *Server) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	apiKey := s.requireAdminAPIKey(next)
	session := s.requireAdminSession(next)
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.requireAdminHost(w, r) {
			return
		}
		if r.Header.Get(apiKeyHeader) != "" {
			apiKey(w, r)
			return
		}
		session(w, r)
	}
}

func (s *Server) requireAdminSession(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.requireAdminHost(w, r) {
			return
		}
		claims, ok := s.authenticate(w, r, true)
		if !ok {
			return
		}
		ctx := context.WithValue(r.Context(), ctxUserID, claims.UserID)
		next(w, r.WithContext(ctx))
	}
}

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", strings.Join([]string{
			"Content-Type", auth.HeaderName, "Authorization", apiKeyHeader, pushUnavailableHeader, "X-Country",
		}, ", "))
		w.Header().Set("Access-Control-Expose-Headers", auth.HeaderName)
		// Baseline hardening. HSTS is sent only when the request arrived over
		// TLS (directly or through the reverse proxy): over plain HTTP a browser
		// ignores it, and behind a proxy the flag records the public scheme.
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			if p := recover(); p != nil {
				s.log.Error("panic", "err", p, "path", r.URL.Path)
				if rec.status == http.StatusOK {
					writeError(rec, http.StatusInternalServerError, "Erro interno")
				}
			}
			s.log.Info("request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", rec.status,
				"duration", time.Since(start).Round(time.Millisecond).String(),
			)
		}()

		next.ServeHTTP(rec, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// Flush forwards the flush signal so a compressed streaming response still
// reaches the client incrementally.
func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
