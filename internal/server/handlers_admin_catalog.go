package server

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"play-music/internal/model"
	"play-music/internal/store"
)

// writeAdminSongsPage paginates the admin songs list. The country comes from
// ?country= and is applied by the store's own filter, so "all" (or "") keeps
// the previous "every song" behaviour.
func (s *Server) writeAdminSongsPage(w http.ResponseWriter, r *http.Request, country string) {
	query := r.URL.Query()
	page := 1
	if query.Has("page") {
		n, err := strconv.Atoi(query.Get("page"))
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "Página inválida")
			return
		}
		page = n
	}
	sort, order := query.Get("sort"), query.Get("order")
	if sort != "" && sort != "createdAt" && sort != "duration" {
		writeError(w, http.StatusBadRequest, "Campo de ordenação inválido")
		return
	}
	if order != "" && order != "asc" && order != "desc" {
		writeError(w, http.StatusBadRequest, "Ordem inválida")
		return
	}

	ctx := r.Context()
	result, err := s.store.ListAdminSongsPage(ctx, country, page, sort, order == "asc")
	if err != nil {
		handleStoreError(w, err)
		return
	}
	if err := s.attachSongCountryAssignments(ctx, result.Songs); err != nil {
		handleStoreError(w, err)
		return
	}
	ids := make([]string, 0, len(result.Songs))
	for _, song := range result.Songs {
		ids = append(ids, song.ID)
	}
	categoryIDs, err := s.store.CategorySongIDsForSongs(ctx, ids)
	if err != nil {
		handleStoreError(w, err)
		return
	}
	categories, err := s.store.GetCategories(ctx)
	if err != nil {
		handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		store.AdminSongsPage
		CategoryIDs  map[string][]string `json:"categoryIds"`
		CategoryList []model.Category    `json:"categoryList"`
	}{AdminSongsPage: result, CategoryIDs: categoryIDs, CategoryList: categories})
}

// handleAdminCategories is the admin listing: it honours ?country= so the
// category list and its song counts match the selected catalog.
func (s *Server) handleAdminCategories(w http.ResponseWriter, r *http.Request) {
	country, err := filterCountry(r.URL.Query().Get("country"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	cats, err := s.store.GetCategories(withCatalogCountry(r, country).Context())
	if err != nil {
		handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cats)
}

func (s *Server) handleAdminPlaylists(w http.ResponseWriter, r *http.Request) {
	country, err := filterCountry(r.URL.Query().Get("country"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	playlists, err := s.store.ListAdminPlaylists(withCatalogCountry(r, country).Context())
	if err != nil {
		handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, playlists)
}

func (s *Server) handleAdminDeletePlaylist(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.DeleteAdminPlaylist(r.Context(), id); err != nil {
		s.log.Error("delete playlist", "id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "Não foi possível excluir a playlist. Tente novamente.")
		return
	}
	writeNoContent(w)
}

func (s *Server) handleAdminArtists(w http.ResponseWriter, r *http.Request) {
	country, err := filterCountry(r.URL.Query().Get("country"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	r = withCatalogCountry(r, country)
	if r.URL.Query().Get("includeEmpty") != "true" {
		s.handleArtists(w, r)
		return
	}
	artists, err := s.store.GetAdminArtists(r.Context())
	if err != nil {
		handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, artists)
}

func (s *Server) handleAdminDeleteArtist(w http.ResponseWriter, r *http.Request) {
	ctx, id := r.Context(), r.PathValue("id")
	unlock := s.scanner.LockCatalog()
	defer unlock()
	if err := s.deleteAdminArtist(ctx, id); err != nil {
		s.log.Error("delete artist", "id", id, "err", err)
		if errors.Is(err, store.ErrStale) {
			writeError(w, http.StatusConflict, "O artista ainda tem músicas vinculadas. Tente novamente.")
			return
		}
		writeError(w, http.StatusInternalServerError, "Não foi possível concluir a exclusão do artista. Tente novamente.")
		return
	}
	writeNoContent(w)
}

func (s *Server) deleteAdminArtist(ctx context.Context, id string) error {
	songIDs, err := s.store.ArtistSongIDs(ctx, id)
	if err != nil {
		return err
	}
	for _, songID := range songIDs {
		err := s.store.DeleteArtistSong(ctx, songID, id, s.storage.Remove)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			s.log.Error("delete artist song", "artist", id, "song", songID, "err", err)
			return err
		}
		s.artwork.Invalidate(songID)
	}
	albumIDs, err := s.store.DeleteArtist(ctx, id)
	if err != nil {
		return err
	}
	for _, albumID := range albumIDs {
		s.artwork.Invalidate(albumID)
	}
	s.artwork.Invalidate(id)
	return nil
}

// deleteAdminSong runs with the scanner's catalog lock held. A repeated request
// is successful when the song was already removed.
func (s *Server) deleteAdminSong(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	err := s.store.DeleteSong(ctx, id, s.storage.Remove)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err == nil {
		s.artwork.Invalidate(id)
	}
	return err
}

func (s *Server) handleAdminDeleteSong(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	unlock := s.scanner.LockCatalog()
	defer unlock()
	if err := s.deleteAdminSong(r.Context(), id); err != nil {
		s.log.Error("delete song", "id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "Não foi possível excluir a música. Tente novamente.")
		return
	}
	writeNoContent(w)
}

const maxBulkDeleteSongs = 100

type songDeletionResult struct {
	ID    string `json:"id"`
	Error string `json:"error,omitempty"`
}

func (s *Server) handleAdminDeleteSongs(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SongIDs []string `json:"songIds"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if len(req.SongIDs) == 0 || len(req.SongIDs) > maxBulkDeleteSongs {
		writeError(w, http.StatusBadRequest, "Selecione entre 1 e 100 músicas")
		return
	}
	for _, id := range req.SongIDs {
		if strings.TrimSpace(id) == "" {
			writeError(w, http.StatusBadRequest, "Identificador de música inválido")
			return
		}
	}

	results := make([]songDeletionResult, 0, len(req.SongIDs))
	seen := make(map[string]bool, len(req.SongIDs))
	unlock := s.scanner.LockCatalog()
	defer unlock()
	for _, id := range req.SongIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		result := songDeletionResult{ID: id}
		if err := s.deleteAdminSong(r.Context(), id); err != nil {
			s.log.Error("delete song", "id", id, "err", err)
			result.Error = "Não foi possível excluir a música"
		}
		results = append(results, result)
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}
