package server

import (
	"net/http"

	"play-music/internal/store"
)

// handleNotificationInbox returns the notifications of the caller's catalog.
// requireAuth puts the account country in the context, so a signed-in client
// only sees their own country's notices plus the ones sent to every country.
func (s *Server) handleNotificationInbox(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.NotificationInbox(r.Context(), store.CountryFromContext(r.Context()))
	if err != nil {
		handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}
