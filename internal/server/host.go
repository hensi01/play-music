package server

import (
	"net"
	"net/http"
	"strings"

	"play-music/internal/phone"
)

type scopeKind uint8

const (
	// scopeLegacy preserves path-based country routing (/br, /mx, /co) when
	// ND_COUNTRY_URLS is not set.
	scopeLegacy scopeKind = iota
	// scopeMain is the primary domain (admin panel + country selector landing).
	scopeMain
	// scopeCountry is a dedicated country subdomain/host.
	scopeCountry
	// scopeUnknown is an unrecognized Host in multi-host mode (e.g., loopback healthcheck).
	scopeUnknown
)

type hostScope struct {
	Kind    scopeKind
	Country string
}

func (s *Server) resolveHost(r *http.Request) hostScope {
	if s == nil || !s.cfg.MultiHostEnabled() {
		return hostScope{Kind: scopeLegacy}
	}
	if r == nil {
		return hostScope{Kind: scopeUnknown}
	}
	mainHost := s.cfg.ResolvedMainHost()
	countryHosts := s.cfg.CountryHostsMap()

	if scope, ok := matchHostCandidate(r.Host, mainHost, countryHosts); ok {
		return scope
	}
	if fwd := firstForwardedHost(r.Header.Get("X-Forwarded-Host")); fwd != "" {
		if scope, ok := matchHostCandidate(fwd, mainHost, countryHosts); ok {
			return scope
		}
	}
	return hostScope{Kind: scopeUnknown}
}

func firstForwardedHost(header string) string {
	if header == "" {
		return ""
	}
	first, _, _ := strings.Cut(header, ",")
	return strings.TrimSpace(first)
}

func matchHostCandidate(raw, mainHost string, countryHosts map[string]string) (hostScope, bool) {
	cand := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
	if cand == "" {
		return hostScope{}, false
	}
	if code, ok := countryHosts[cand]; ok {
		return hostScope{Kind: scopeCountry, Country: code}, true
	}
	if cand == mainHost {
		return hostScope{Kind: scopeMain}, true
	}

	candName, _ := splitHostPort(cand)
	for cfgHost, code := range countryHosts {
		cfgName, cfgHasPort := splitHostPort(cfgHost)
		if !cfgHasPort && candName == cfgName {
			return hostScope{Kind: scopeCountry, Country: code}, true
		}
	}
	mainName, mainHasPort := splitHostPort(mainHost)
	if !mainHasPort && candName == mainName {
		return hostScope{Kind: scopeMain}, true
	}
	return hostScope{}, false
}

func splitHostPort(host string) (name string, hasPort bool) {
	if h, port, err := net.SplitHostPort(host); err == nil && port != "" {
		return h, true
	}
	return host, false
}

func isLoopbackHost(raw string) bool {
	name, _ := splitHostPort(strings.ToLower(strings.TrimSpace(raw)))
	return name == "localhost" || name == "127.0.0.1" || name == "::1"
}

func (s *Server) requireAdminHost(w http.ResponseWriter, r *http.Request) bool {
	scope := s.resolveHost(r)
	if scope.Kind == scopeCountry || scope.Kind == scopeUnknown {
		writeError(w, http.StatusNotFound, "Não encontrado")
		return false
	}
	return true
}

// enforceClientAuthCountry checks whether client login/registration is allowed
// on the request host and pins the country code when served from a country host.
func (s *Server) enforceClientAuthCountry(w http.ResponseWriter, r *http.Request, rawCountry string) (string, bool) {
	scope := s.resolveHost(r)
	switch scope.Kind {
	case scopeUnknown:
		writeError(w, http.StatusNotFound, "Não encontrado")
		return "", false
	case scopeMain:
		writeError(w, http.StatusForbidden, "Acesse pelo endereço do seu país")
		return "", false
	case scopeCountry:
		if strings.TrimSpace(rawCountry) != "" {
			norm, err := phone.NormalizeCountryCode(rawCountry)
			if err != nil || norm != scope.Country {
				writeError(w, http.StatusBadRequest, "Este endereço é exclusivo para outro país")
				return "", false
			}
		}
		return scope.Country, true
	default:
		return rawCountry, true
	}
}
