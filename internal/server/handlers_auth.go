package server

import (
	"errors"
	"net/http"

	"play-music/internal/model"
	"play-music/internal/phone"
)

type loginRequest struct {
	Username string `json:"username"`
	Phone    string `json:"phone"`
	Country  string `json:"country"`
	Password string `json:"password"`
}

// handleLogin serves POST /auth/login: phone login for clients, and the legacy
// administrator login when only username/password are sent.
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Phone == "" {
		if s.resolveHost(r).Kind == scopeCountry {
			writeError(w, http.StatusBadRequest, "Use o acesso de clientes com seu telefone")
			return
		}
		if !s.requireAdminHost(w, r) {
			return
		}
		s.loginAdmin(w, r, req)
		return
	}
	countryInput, ok := s.enforceClientAuthCountry(w, r, req.Country)
	if !ok {
		return
	}
	if req.Username != "" || req.Password != "" {
		writeError(w, http.StatusBadRequest, "Use o acesso de clientes com seu telefone")
		return
	}
	normalized, err := phone.NormalizeForCountry(countryInput, req.Phone)
	if err != nil {
		if errors.Is(err, phone.ErrUnsupportedCountry) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusUnauthorized, "Telefone não cadastrado")
		return
	}
	country, err := phone.CountryCodeForInput(countryInput, req.Phone)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	u, token, err := s.auth.LoginPhone(r.Context(), normalized, country)
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	writeLoginResponse(w, u, false, token, false)
}

func (s *Server) handleAdminLogin(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdminHost(w, r) {
		return
	}
	var req loginRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	s.loginAdmin(w, r, req)
}

func (s *Server) loginAdmin(w http.ResponseWriter, r *http.Request, req loginRequest) {
	if req.Phone != "" || req.Username == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "Informe usuário e senha de administrador")
		return
	}
	u, token, err := s.auth.LoginUsername(r.Context(), req.Username, req.Password)
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	writeLoginResponse(w, u, true, token, false)
}

// session is the identity a login or registration returns: the token plus the
// fields the client needs to start a session.
type session struct {
	Token              string `json:"token"`
	ID                 string `json:"id"`
	Username           string `json:"username,omitempty"`
	Name               string `json:"name"`
	Phone              string `json:"phone,omitempty"`
	Country            string `json:"country,omitempty"`
	IsAdmin            bool   `json:"isAdmin"`
	ActivationRequired bool   `json:"activationRequired"`
}

func writeLoginResponse(w http.ResponseWriter, u model.User, isAdmin bool, token string, activationRequired bool) {
	formatPhone(&u)
	writeJSON(w, http.StatusOK, session{
		Token:              token,
		ID:                 u.ID,
		Username:           u.Username,
		Name:               u.Name,
		Phone:              u.Phone,
		Country:            u.Country,
		IsAdmin:            isAdmin,
		ActivationRequired: activationRequired,
	})
}
