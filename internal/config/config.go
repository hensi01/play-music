package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"play-music/internal/phone"
)

type S3Config struct {
	Endpoint  string
	AccessKey string
	SecretKey string
	Bucket    string
	Region    string
	Secure    bool
}

// Config is the runtime configuration, loaded exclusively from the
// environment variables defined in .env (ND_* prefix + DATABASE_URL).
type Config struct {
	PushProvider, RelayBaseURL, RelayAppID, RelayAppSecret, RelayVapidPublicKey string
	AdminUsername                                                               string
	AdminPassword                                                               string

	S3 S3Config

	RedisEnabled bool
	RedisURL     string

	StreamURLTTL time.Duration

	DatabaseURL string

	FfmpegPath string

	// FrontendBaseURL é a URL base da API vista pelo navegador
	// (injetada em index.html -> window.__APP_CONFIG__.baseURL).
	// Vazia = mesmo domínio do frontend.
	FrontendBaseURL string

	// SiteURL é a URL pública canônica do app. Ela alimenta <link rel=canonical>,
	// Open Graph, sitemap.xml, robots.txt e llms.txt; todas as URLs publicadas
	// são absolutas. Sem ND_SITE_URL, usa o domínio de produção.
	// Quando ND_COUNTRY_URLS está definida, SiteURL representa o domínio principal
	// (painel administrativo + seletor de países).
	SiteURL string

	// CountryURLs mapeia código de país ("br", "mx", "co") para sua URL pública
	// dedicada (ex.: "https://mxmiritmo.nuvexaia.online"). Quando não vazio,
	// habilita o isolamento por subdomínio/host.
	CountryURLs    map[string]string
	CountryHosts   map[string]string
	MainHost       string
	CountryURLsErr error

	// AdsHost é o host dos embeds de anúncio (o parceiro que serve as mídias).
	// Fica no ambiente para trocar de parceiro sem alterar código; os embeds
	// salvos no painel são validados e normalizados contra ele.
	AdsHost string

	// AdsVerifyDisabled desliga a conferência "este anúncio ainda existe?"
	// feita ao salvar. Útil em testes e em instalações que entram em rede
	// fechada, onde o parceiro não responde.
	AdsVerifyDisabled bool

	Port                 int
	Address              string
	LogLevel             string
	ScannerSchedule      string
	ScannerDeleteMissing bool

	TranscodingCacheSize int64
	ImageCacheSize       int64
}

func getenv(key string) string {
	return strings.TrimSpace(os.Getenv(key))
}

// defaultAdsHost is the partner that serves ad creatives. ND_ADS_HOST overrides
// it; the value is also the only origin the admin may save an embed from.
const defaultAdsHost = "ads.nuvexaia.online"

// DefaultSiteURL is the public origin used in canonical links, the sitemap and
// robots.txt when ND_SITE_URL is not set. Keeping the production host here means
// a plain `go run .` still emits absolute URLs instead of leaking localhost.
const DefaultSiteURL = "https://miritmo.nuvexaia.online"

// firstSet returns the first non-empty value.
func firstSet(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// firstBool parses the first environment variable that is set; def is used when
// none of them is.
func firstBool(def bool, keys ...string) bool {
	for _, k := range keys {
		if getenv(k) != "" {
			return getenvBool(k, def)
		}
	}
	return def
}

func getenvBool(key string, def bool) bool {
	v := getenv(key)
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}

func getenvInt(key string, def int) int {
	v := getenv(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

// parseSize parses sizes like "500MiB", "100MB", "1GiB" or plain bytes.
func parseSize(v string) int64 {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	lower := strings.ToLower(v)
	mult := int64(1)
	switch {
	case strings.HasSuffix(lower, "kib"):
		mult, lower = 1<<10, strings.TrimSuffix(lower, "kib")
	case strings.HasSuffix(lower, "mib"):
		mult, lower = 1<<20, strings.TrimSuffix(lower, "mib")
	case strings.HasSuffix(lower, "gib"):
		mult, lower = 1<<30, strings.TrimSuffix(lower, "gib")
	case strings.HasSuffix(lower, "kb"):
		mult, lower = 1000, strings.TrimSuffix(lower, "kb")
	case strings.HasSuffix(lower, "mb"):
		mult, lower = 1000_000, strings.TrimSuffix(lower, "mb")
	case strings.HasSuffix(lower, "gb"):
		mult, lower = 1000_000_000, strings.TrimSuffix(lower, "gb")
	case strings.HasSuffix(lower, "b"):
		lower = strings.TrimSuffix(lower, "b")
	}
	n, err := strconv.ParseInt(strings.TrimSpace(lower), 10, 64)
	if err != nil {
		return 0
	}
	return n * mult
}

func s3FromMusicFolder(musicFolder string) S3Config {
	cfg := S3Config{}
	u, err := url.Parse(musicFolder)
	if err == nil && u.Scheme == "s3" && u.Host != "" {
		cfg.Bucket = u.Host
		q := u.Query()
		cfg.Endpoint = q.Get("endpoint")
		cfg.AccessKey = q.Get("accessKey")
		cfg.SecretKey = q.Get("secretKey")
		cfg.Region = q.Get("region")
		cfg.Secure = q.Get("secure") != "false" && q.Get("secure") != "0"
	}
	return cfg
}

func Load() *Config {
	musicFolder := getenv("ND_MUSICFOLDER")

	s3 := s3FromMusicFolder(musicFolder)
	// Each field falls back in order: ND_MUSICFOLDER, the ND_S3_* name, then
	// the MINIO_* name that older deployments still set.
	s3.Endpoint = firstSet(s3.Endpoint, getenv("ND_S3_ENDPOINT"), getenv("MINIO_ENDPOINT"))
	s3.AccessKey = firstSet(s3.AccessKey, getenv("ND_S3_ACCESSKEY"), getenv("MINIO_ACCESS_KEY"))
	s3.SecretKey = firstSet(s3.SecretKey, getenv("ND_S3_SECRETKEY"), getenv("MINIO_SECRET_KEY"))
	s3.Bucket = firstSet(s3.Bucket, getenv("ND_S3_BUCKET"), getenv("MINIO_BUCKET"))
	s3.Region = firstSet(s3.Region, getenv("ND_S3_REGION"), getenv("MINIO_REGION"))
	s3.Secure = firstBool(s3.Secure, "ND_S3_SECURE", "MINIO_USE_SSL")

	ttl, _ := time.ParseDuration(getenv("ND_STREAM_URL_TTL"))
	if ttl < time.Second || ttl > 7*24*time.Hour {
		ttl = time.Hour
	}

	siteURL := normalizeSiteURL(firstSet(getenv("ND_SITE_URL"), DefaultSiteURL))
	mainHost := hostFromOrigin(siteURL)
	countryURLs, countryHosts, countryErr := parseCountryURLs(getenv("ND_COUNTRY_URLS"), mainHost)

	return &Config{
		PushProvider: getenv("PUSH_PROVIDER"), RelayBaseURL: getenv("RELAY_BASE_URL"), RelayAppID: getenv("RELAY_APP_ID"), RelayAppSecret: getenv("RELAY_APP_SECRET"), RelayVapidPublicKey: getenv("RELAY_VAPID_PUBLIC_KEY"),
		AdminUsername: getenv("ND_ADMINUSERNAME"),
		AdminPassword: getenv("ND_ADMINPASSWORD"),

		S3: s3,

		RedisEnabled: getenvBool("ND_REDIS_ENABLED", false),
		RedisURL:     getenv("ND_REDIS_URL"),

		StreamURLTTL: ttl,

		DatabaseURL: getenv("DATABASE_URL"),

		FfmpegPath: getenv("ND_FFMPEGPATH"),

		FrontendBaseURL: getenv("ND_FRONTEND_BASEURL"),

		SiteURL:        siteURL,
		CountryURLs:    countryURLs,
		CountryHosts:   countryHosts,
		MainHost:       mainHost,
		CountryURLsErr: countryErr,

		AdsHost: firstSet(getenv("ND_ADS_HOST"), defaultAdsHost),

		AdsVerifyDisabled: getenvBool("ND_ADS_VERIFY_DISABLED", false),

		Port:                 getenvInt("ND_PORT", 4533),
		Address:              getenv("ND_ADDRESS"),
		LogLevel:             getenv("ND_LOGLEVEL"),
		ScannerSchedule:      getenv("ND_SCANNER_SCHEDULE"),
		ScannerDeleteMissing: getenvBool("ND_SCANNER_DELETE_MISSING", false),

		TranscodingCacheSize: parseSize(getenv("ND_TRANSCODINGCACHESIZE")),
		ImageCacheSize:       parseSize(getenv("ND_IMAGECACHESIZE")),
	}
}

// normalizeSiteURL returns the public origin without a trailing slash. A value
// without an http(s) scheme and host is discarded so canonical links, the
// sitemap and robots.txt can never be built from a malformed base.
func normalizeSiteURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return DefaultSiteURL
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

// MultiHostEnabled reports whether dedicated country origins are configured.
func (c *Config) MultiHostEnabled() bool {
	return c != nil && len(c.CountryURLs) > 0
}

// Validate checks configuration invariants that must fail fast at boot.
func (c *Config) Validate() error {
	if c == nil {
		return errors.New("configuração ausente")
	}
	return c.CountryURLsErr
}

// SiteOrigin returns the configured public main origin without trailing slash.
func (c *Config) SiteOrigin() string {
	if c != nil && c.SiteURL != "" {
		return strings.TrimRight(c.SiteURL, "/")
	}
	return DefaultSiteURL
}

// OriginForCountry returns the dedicated public origin of a country when
// multi-host mode is enabled, falling back to SiteOrigin otherwise.
func (c *Config) OriginForCountry(code string) string {
	if c != nil && len(c.CountryURLs) > 0 {
		if raw, ok := c.CountryURLs[code]; ok {
			if norm, err := normalizeCountryOrigin(raw); err == nil {
				return norm
			}
		}
	}
	return c.SiteOrigin()
}

// CountryHostsMap returns a host->country map built either during Load or
// lazily from CountryURLs (for tests that build Config literals directly).
func (c *Config) CountryHostsMap() map[string]string {
	if c == nil || len(c.CountryURLs) == 0 {
		return nil
	}
	if len(c.CountryHosts) == len(c.CountryURLs) {
		return c.CountryHosts
	}
	out := make(map[string]string, len(c.CountryURLs))
	for code, raw := range c.CountryURLs {
		if norm, err := normalizeCountryOrigin(raw); err == nil {
			if h := hostFromOrigin(norm); h != "" {
				out[h] = code
			}
		}
	}
	return out
}

// ResolvedMainHost returns the lowercased host (plus optional port) of SiteURL.
func (c *Config) ResolvedMainHost() string {
	if c != nil && c.MainHost != "" {
		return c.MainHost
	}
	return hostFromOrigin(c.SiteOrigin())
}

func hostFromOrigin(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(u.Host))
}

func hostOnly(host string) (name string, hasPort bool) {
	h := strings.ToLower(strings.TrimSpace(host))
	if stripped, port, err := net.SplitHostPort(h); err == nil && port != "" {
		return stripped, true
	}
	return h, false
}

func hostsCollide(a, b string) bool {
	if a == b {
		return true
	}
	na, pa := hostOnly(a)
	nb, pb := hostOnly(b)
	// When neither or only one specifies a port, the bare hostname is ambiguous.
	if !pa || !pb {
		return na == nb
	}
	return false
}

func normalizeCountryOrigin(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("URL inválida %q (use http:// ou https:// com domínio)", raw)
	}
	if p := strings.TrimRight(u.Path, "/"); p != "" {
		return "", fmt.Errorf("URL de país %q não deve conter caminho (%q)", raw, p)
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	u.Path = ""
	return u.String(), nil
}

func parseCountryURLs(raw, mainHost string) (map[string]string, map[string]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil, nil
	}
	urls := make(map[string]string)
	hosts := make(map[string]string)
	for _, part := range strings.Split(trimmed, ",") {
		item := strings.TrimSpace(part)
		if item == "" {
			continue
		}
		k, v, ok := strings.Cut(item, "=")
		if !ok {
			return nil, nil, fmt.Errorf("ND_COUNTRY_URLS inválida em %q (esperado país=https://host)", item)
		}
		country, valid := phone.ResolveCountry(k)
		if !valid {
			return nil, nil, fmt.Errorf("país não suportado em ND_COUNTRY_URLS: %q", strings.TrimSpace(k))
		}
		if _, dup := urls[country.Code]; dup {
			return nil, nil, fmt.Errorf("país duplicado em ND_COUNTRY_URLS: %q", country.Code)
		}
		origin, err := normalizeCountryOrigin(v)
		if err != nil {
			return nil, nil, fmt.Errorf("ND_COUNTRY_URLS (%s): %w", country.Code, err)
		}
		h := hostFromOrigin(origin)
		if hostsCollide(h, mainHost) {
			return nil, nil, fmt.Errorf("ND_COUNTRY_URLS (%s): host %q conflita com ND_SITE_URL", country.Code, h)
		}
		if prev, dupHost := hosts[h]; dupHost {
			return nil, nil, fmt.Errorf("ND_COUNTRY_URLS: host %q duplicado entre %s e %s", h, prev, country.Code)
		}
		urls[country.Code] = origin
		hosts[h] = country.Code
	}
	if len(urls) == 0 {
		return nil, nil, nil
	}
	return urls, hosts, nil
}

func (c *Config) ListenAddr() string {
	host := c.Address
	if host == "" {
		host = "0.0.0.0"
	}
	return host + ":" + strconv.Itoa(c.Port)
}
