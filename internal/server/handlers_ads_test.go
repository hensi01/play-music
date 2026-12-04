package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"play-music/internal/config"
)

const testAdHost = "ads.nuvexaia.online"

func validAdConfig() adConfig {
	return adConfig{Frequency: 2, Ads: []adEntry{{
		Name:     "Teste",
		EmbedURL: "https://" + testAdHost + "/embed/7896f085-9598-4fc0-9013-6f3dcc809535",
		Duration: 30,
		Active:   true,
	}}}
}

func TestValidateAds(t *testing.T) {
	valid := validAdConfig()
	if err := validateAds(&valid, testAdHost); err != nil {
		t.Fatalf("valid ad rejected: %v", err)
	}
	tests := []struct {
		name, url           string
		duration, frequency int
	}{
		{"wrong host", "https://ads.nuvexaia.online.evil.example/embed/a", 30, 1},
		{"http", "http://ads.nuvexaia.online/embed/a", 30, 1},
		{"path", "https://ads.nuvexaia.online/embed/a/b", 30, 1},
		{"query", "https://ads.nuvexaia.online/embed/a?x=1", 30, 1},
		{"duration", "https://ads.nuvexaia.online/embed/a", 0, 1},
		{"frequency", "https://ads.nuvexaia.online/embed/a", 30, 101},
		{"html on the host", "https://ads.nuvexaia.online/", 30, 1},
		{"image on another host", "https://cdn.example.com/banner.png", 30, 1},
		{"file without an image extension", "https://ads.nuvexaia.online/uploads/banner", 30, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := adConfig{Frequency: tt.frequency, Ads: []adEntry{{Name: "A", EmbedURL: tt.url, Duration: tt.duration}}}
			if err := validateAds(&c, testAdHost); err == nil {
				t.Fatal("invalid ad accepted")
			}
		})
	}
	valid.Ads = append(valid.Ads, valid.Ads[0])
	if err := validateAds(&valid, testAdHost); err == nil {
		t.Fatal("duplicate ad accepted")
	}
}

// TestValidateAdsAcceptsDirectImage covers the second accepted shape: a plain
// image file on the partner's host, which the player shows without asking the
// partner for a creative.
func TestValidateAdsAcceptsDirectImage(t *testing.T) {
	for _, u := range []string{
		"https://" + testAdHost + "/uploads/banner.png",
		"https://" + testAdHost + "/api-anuncios/ads/foto.webp?X-Amz-Signature=abc",
		"https://" + testAdHost + "/media/campanha.JPG",
	} {
		c := adConfig{Frequency: 1, Ads: []adEntry{{Name: "Imagem", EmbedURL: u, Duration: 10}}}
		if err := validateAds(&c, testAdHost); err != nil {
			t.Fatalf("%s rejected: %v", u, err)
		}
		a := c.Ads[0]
		if a.Kind != adKindImage {
			t.Fatalf("%s kind = %q", u, a.Kind)
		}
		if !strings.HasPrefix(a.ID, "img-") || !adID.MatchString(a.ID) {
			t.Fatalf("%s id = %q, not a valid counter id", u, a.ID)
		}
		if a.EmbedURL != u {
			t.Fatalf("%s rewritten to %q; a signed image must keep its query", u, a.EmbedURL)
		}
	}
}

// TestValidateAdsImageIDsAreDistinct proves two different files never share a
// counter, which would merge their delivery numbers.
func TestValidateAdsImageIDsAreDistinct(t *testing.T) {
	first := adConfig{Frequency: 1, Ads: []adEntry{{Name: "A", EmbedURL: "https://" + testAdHost + "/a.png", Duration: 5}}}
	second := adConfig{Frequency: 1, Ads: []adEntry{{Name: "B", EmbedURL: "https://" + testAdHost + "/b.png", Duration: 5}}}
	if err := validateAds(&first, testAdHost); err != nil {
		t.Fatal(err)
	}
	if err := validateAds(&second, testAdHost); err != nil {
		t.Fatal(err)
	}
	if first.Ads[0].ID == second.Ads[0].ID {
		t.Fatal("two images share a counter id")
	}
}

// TestValidateAdsEmbedKeepsItsID guards the counter across a re-save: the embed
// id is stable, so delivery numbers stay attached to the creative being edited.
func TestValidateAdsEmbedKeepsItsID(t *testing.T) {
	c := adConfig{Frequency: 1, Ads: []adEntry{{Name: "A", EmbedURL: "https://" + testAdHost + "/embed/abc-1", Duration: 5}}}
	if err := validateAds(&c, testAdHost); err != nil {
		t.Fatal(err)
	}
	if c.Ads[0].ID != "abc-1" || c.Ads[0].Kind != adKindEmbed {
		t.Fatalf("id = %q kind = %q", c.Ads[0].ID, c.Ads[0].Kind)
	}
}

// TestValidateAdsFrequencyZero checks that 0 is a legal "never configured"
// value: only out-of-range numbers are rejected.
func TestValidateAdsFrequencyZero(t *testing.T) {
	c := adConfig{Frequency: 0, Ads: []adEntry{}}
	if err := validateAds(&c, testAdHost); err != nil {
		t.Fatalf("frequency 0 rejected: %v", err)
	}
	if c.Ads == nil {
		t.Fatal("nil ads slice not normalized to empty")
	}
}

// TestValidateAdsReportsField proves the admin screen gets the offending field
// so it can highlight the right input.
func TestValidateAdsReportsField(t *testing.T) {
	c := validAdConfig()
	c.Ads[0].Duration = 0
	err := validateAds(&c, testAdHost)
	ve, ok := err.(*adValidationError)
	if !ok {
		t.Fatalf("expected adValidationError, got %v", err)
	}
	if ve.Field != "ads.0.duration" {
		t.Fatalf("field = %q", ve.Field)
	}
}

// TestValidateAdsNameCountsRunes guards the accent fix: a 120-character name
// made of accented letters is 240 bytes and used to be rejected.
func TestValidateAdsNameCountsRunes(t *testing.T) {
	c := validAdConfig()
	c.Ads[0].Name = strings.Repeat("ç", 120)
	if err := validateAds(&c, testAdHost); err != nil {
		t.Fatalf("120-rune name rejected: %v", err)
	}
	c.Ads[0].Name = strings.Repeat("ç", 121)
	if err := validateAds(&c, testAdHost); err == nil {
		t.Fatal("121-rune name accepted")
	}
}

// TestValidateAdsUsesConfiguredHost proves ND_ADS_HOST swaps the accepted
// origin without a code change.
func TestValidateAdsUsesConfiguredHost(t *testing.T) {
	c := validAdConfig()
	if err := validateAds(&c, "ads.example.test"); err == nil {
		t.Fatal("embed from another host accepted after swap")
	}
	c.Ads[0].EmbedURL = "https://ads.example.test/embed/abc"
	if err := validateAds(&c, "ads.example.test"); err != nil {
		t.Fatalf("embed from configured host rejected: %v", err)
	}
	if c.Ads[0].EmbedURL != "https://ads.example.test/embed/abc" {
		t.Fatalf("embed not normalized: %q", c.Ads[0].EmbedURL)
	}
}

// probeStub replaces the partner for a test. It answers `404` for the ids in
// `missing` and `200` otherwise, and records the ids it was asked about.
type probeStub struct {
	missing map[string]bool
	asked   []string
	delay   time.Duration
	mu      sync.Mutex
}

func (p *probeStub) Do(req *http.Request) (*http.Response, error) {
	id := req.URL.Path[strings.LastIndex(req.URL.Path, "/")+1:]
	p.mu.Lock()
	p.asked = append(p.asked, id)
	p.mu.Unlock()
	if p.delay > 0 {
		time.Sleep(p.delay)
	}
	status := http.StatusOK
	if p.missing[id] {
		status = http.StatusNotFound
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("{}")), Header: http.Header{}}, nil
}

// withProbeClient installs a stub for the duration of a test.
func withProbeClient(t *testing.T, doer adHTTPDoer) {
	t.Helper()
	previous := adHTTPClient
	adHTTPClient = doer
	t.Cleanup(func() { adHTTPClient = previous })
}

// TestProbeAdsReportsFirstDeadIndex proves a dead creative is reported with the
// index the admin form uses, so the highlight lands on that creative's URL and
// not on the frequency field.
func TestProbeAdsReportsFirstDeadIndex(t *testing.T) {
	stub := &probeStub{missing: map[string]bool{"dead": true}}
	withProbeClient(t, stub)
	s := &Server{cfg: &config.Config{AdsHost: testAdHost}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ads := []adEntry{
		{Name: "Vivo", EmbedURL: "https://" + testAdHost + "/embed/live"},
		{Name: "Morto", EmbedURL: "https://" + testAdHost + "/embed/dead"},
	}
	dead := s.probeAds(context.Background(), "br", ads)
	if len(dead) != 1 || dead[0].Index != 1 || dead[0].Name != "Morto" {
		t.Fatalf("dead = %+v", dead)
	}
}

// TestProbeAdsChecksDirectImageWithHead proves a direct image is probed as the
// file it is, not as a partner creative id: the question "is it still there?"
// is answered by the image address itself.
func TestProbeAdsChecksDirectImageWithHead(t *testing.T) {
	stub := &probeStub{missing: map[string]bool{"gone.png": true}}
	withProbeClient(t, stub)
	s := &Server{cfg: &config.Config{AdsHost: testAdHost}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ads := []adEntry{
		{Name: "Arquivo", Kind: adKindImage, EmbedURL: "https://" + testAdHost + "/uploads/foto.png"},
		{Name: "Sumiu", Kind: adKindImage, EmbedURL: "https://" + testAdHost + "/uploads/gone.png"},
	}
	dead := s.probeAds(context.Background(), "br", ads)
	if len(dead) != 1 || dead[0].Index != 1 || dead[0].Name != "Sumiu" {
		t.Fatalf("dead = %+v", dead)
	}
}

// TestProbeAdsIsConcurrent guards the save latency: a partner that answers
// slowly must not be queried one creative at a time (100 ads × 4 s would hold
// the admin request for minutes).
func TestProbeAdsIsConcurrent(t *testing.T) {
	stub := &probeStub{delay: 120 * time.Millisecond}
	withProbeClient(t, stub)
	s := &Server{cfg: &config.Config{AdsHost: testAdHost}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ads := make([]adEntry, 12)
	for i := range ads {
		ads[i] = adEntry{Name: fmt.Sprintf("Ad %d", i), EmbedURL: fmt.Sprintf("https://%s/embed/ad-%d", testAdHost, i)}
	}
	start := time.Now()
	if dead := s.probeAds(context.Background(), "br", ads); len(dead) != 0 {
		t.Fatalf("dead = %+v", dead)
	}
	elapsed := time.Since(start)
	// Sequential would be ~1.4 s; the cap of 6 in flight needs two rounds.
	if elapsed > 700*time.Millisecond {
		t.Fatalf("probe took %s, expected concurrent rounds", elapsed)
	}
	if len(stub.asked) != len(ads) {
		t.Fatalf("asked %d creatives, want %d", len(stub.asked), len(ads))
	}
}

// TestProbeAdsSkipsNetworkFailures proves an unreachable partner never marks a
// creative dead: only an explicit 404 does.
func TestProbeAdsSkipsNetworkFailures(t *testing.T) {
	withProbeClient(t, &failingProbe{})
	s := &Server{cfg: &config.Config{AdsHost: testAdHost}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ads := []adEntry{{Name: "A", EmbedURL: "https://" + testAdHost + "/embed/a"}}
	if dead := s.probeAds(context.Background(), "br", ads); len(dead) != 0 {
		t.Fatalf("network failure treated as dead: %+v", dead)
	}
}

type failingProbe struct{}

func (failingProbe) Do(*http.Request) (*http.Response, error) { return nil, errors.New("offline") }
