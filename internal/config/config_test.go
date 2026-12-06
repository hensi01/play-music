package config

import (
	"testing"
	"time"
)

func TestStreamURLTTL(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  time.Duration
	}{{"", time.Hour}, {"1h", time.Hour}, {"168h", 7 * 24 * time.Hour}, {"169h", time.Hour}, {"0", time.Hour}, {"invalid", time.Hour}} {
		t.Run(tc.input, func(t *testing.T) {
			t.Setenv("ND_STREAM_URL_TTL", tc.input)
			if got := Load().StreamURLTTL; got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestScannerPruningRequiresExplicitOptIn(t *testing.T) {
	t.Setenv("ND_SCANNER_DELETE_MISSING", "")
	if Load().ScannerDeleteMissing {
		t.Fatal("missing objects must not be deleted by default")
	}
	t.Setenv("ND_SCANNER_DELETE_MISSING", "true")
	if !Load().ScannerDeleteMissing {
		t.Fatal("explicit opt-in ignored")
	}
}

// The public origin feeds canonical links, the sitemap and robots.txt, so a
// missing or malformed value must fall back to production instead of emitting
// relative or attacker-controlled URLs.
func TestSiteURLNormalization(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"", DefaultSiteURL},
		{"https://miritmo.nuvexaia.online/", "https://miritmo.nuvexaia.online"},
		{"https://miritmo.nuvexaia.online///", "https://miritmo.nuvexaia.online"},
		{"http://localhost:4533", "http://localhost:4533"},
		{"miritmo.nuvexaia.online", DefaultSiteURL},
		{"javascript:alert(1)//x", DefaultSiteURL},
		{"https://exemplo.test/base?x=1#y", "https://exemplo.test/base"},
	} {
		t.Setenv("ND_SITE_URL", tc.input)
		if got := Load().SiteURL; got != tc.want {
			t.Fatalf("SiteURL(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestCountryURLsParsingAndValidation(t *testing.T) {
	t.Setenv("ND_SITE_URL", "https://miritmo.nuvexaia.online")
	t.Setenv("ND_COUNTRY_URLS", "br=https://brmiritmo.nuvexaia.online/, mx=https://mxmiritmo.nuvexaia.online, co=https://comiritmo.nuvexaia.online")

	cfg := Load()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}
	if !cfg.MultiHostEnabled() {
		t.Fatal("expected MultiHostEnabled() to be true")
	}
	if got := cfg.OriginForCountry("mx"); got != "https://mxmiritmo.nuvexaia.online" {
		t.Fatalf("OriginForCountry(mx) = %q", got)
	}
	if got := cfg.CountryHosts["brmiritmo.nuvexaia.online"]; got != "br" {
		t.Fatalf("CountryHosts[brmiritmo] = %q, want br", got)
	}

	// Local distinct ports on localhost are allowed.
	t.Setenv("ND_SITE_URL", "http://localhost:4533")
	t.Setenv("ND_COUNTRY_URLS", "br=http://br.localhost:4533,mx=http://mx.localhost:4533")
	if err := Load().Validate(); err != nil {
		t.Fatalf("local subdomain config failed: %v", err)
	}

	// Invalid cases must fail Validate().
	invalid := []struct {
		name    string
		siteURL string
		raw     string
	}{
		{"missing equals", "https://miritmo.nuvexaia.online", "mxhttps://mx.example.test"},
		{"unsupported country", "https://miritmo.nuvexaia.online", "ar=https://ar.example.test"},
		{"duplicate country", "https://miritmo.nuvexaia.online", "mx=https://mx1.example.test,mexico=https://mx2.example.test"},
		{"path in origin", "https://miritmo.nuvexaia.online", "mx=https://mx.example.test/sub"},
		{"conflicts with main host", "https://miritmo.nuvexaia.online", "br=https://miritmo.nuvexaia.online"},
		{"duplicate host across countries", "https://miritmo.nuvexaia.online", "br=https://same.example.test,mx=https://same.example.test"},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ND_SITE_URL", tc.siteURL)
			t.Setenv("ND_COUNTRY_URLS", tc.raw)
			if err := Load().Validate(); err == nil {
				t.Fatalf("expected error for %s (%q)", tc.name, tc.raw)
			}
		})
	}
}
