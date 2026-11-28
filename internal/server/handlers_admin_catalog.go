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

func (s *Server) handleAdminPlaylists(w http.ResponseWriter, r *http.Request) {
	playlists, err := s.store.ListAdminPlaylists(r.Context())
	if err != nil {
		handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, playlists)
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
	var err error
	s.scanner.WithCatalogLock(func() {
		err = s.deleteAdminSong(r.Context(), id)
	})
	if err != nil {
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
	s.scanner.WithCatalogLock(func() {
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
	})
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}
