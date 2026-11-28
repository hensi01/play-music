// Package phone normalizes, validates and formats phone numbers
// used as the client login credential for Brazil (br), Mexico (mx) and Colombia (co).
package phone

import (
	"errors"
	"strings"
)

var (
	ErrInvalid            = errors.New("telefone inválido")
	ErrUnsupportedCountry = errors.New("país não suportado")
)

type Country struct {
	Code       string
	DialCode   string
	Name       string
	LocalLens  []int
	StoreWithDDI bool
}

var countries = map[string]Country{
	"br": {
		Code:         "br",
		DialCode:     "55",
		Name:         "Brasil",
		LocalLens:    []int{10, 11},
		StoreWithDDI: false,
	},
	"mx": {
		Code:         "mx",
		DialCode:     "52",
		Name:         "México",
		LocalLens:    []int{10},
		StoreWithDDI: true,
	},
	"co": {
		Code:         "co",
		DialCode:     "57",
		Name:         "Colômbia",
		LocalLens:    []int{10},
		StoreWithDDI: true,
	},
}

var countryAliases = map[string]string{
	"br":       "br",
	"brasil":   "br",
	"brazil":   "br",
	"mx":       "mx",
	"mexico":   "mx",
	"méxico":   "mx",
	"co":       "co",
	"colombia": "co",
	"colômbia": "co",
}

func ResolveCountry(slug string) (Country, bool) {
	key := strings.TrimSpace(strings.ToLower(slug))
	key = strings.Trim(key, "/")
	code, ok := countryAliases[key]
	if !ok {
		return Country{}, false
	}
	c, exists := countries[code]
	return c, exists
}

func onlyDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func hasLen(n int, allowed []int) bool {
	for _, a := range allowed {
		if n == a {
			return true
		}
	}
	return false
}

// Normalize preserves the original Brazilian phone validation (10 or 11 digits).
func Normalize(s string) (string, error) {
	d := onlyDigits(s)
	if len(d) != 10 && len(d) != 11 {
		return "", ErrInvalid
	}
	if d[0] == '0' {
		return "", ErrInvalid
	}
	return d, nil
}

func NormalizeForCountry(countrySlug, raw string) (string, error) {
	trimmedSlug := strings.TrimSpace(countrySlug)
	trimmedRaw := strings.TrimSpace(raw)
	d := onlyDigits(trimmedRaw)

	if trimmedSlug == "" {
		if strings.HasPrefix(trimmedRaw, "+") {
			if strings.HasPrefix(d, "52") && len(d) == 12 {
				return normalizeCountryDigits(countries["mx"], d)
			}
			if strings.HasPrefix(d, "57") && len(d) == 12 {
				return normalizeCountryDigits(countries["co"], d)
			}
			if strings.HasPrefix(d, "55") && (len(d) == 12 || len(d) == 13) {
				return normalizeCountryDigits(countries["br"], d)
			}
		}
		return Normalize(trimmedRaw)
	}

	c, ok := ResolveCountry(trimmedSlug)
	if !ok {
		return "", ErrUnsupportedCountry
	}
	return normalizeCountryDigits(c, d)
}

func normalizeCountryDigits(c Country, d string) (string, error) {
	if d == "" {
		return "", ErrInvalid
	}

	local := d
	if strings.HasPrefix(d, c.DialCode) {
		afterPrefix := d[len(c.DialCode):]
		if hasLen(len(afterPrefix), c.LocalLens) {
			local = afterPrefix
		}
	}

	if !hasLen(len(local), c.LocalLens) {
		return "", ErrInvalid
	}
	if local[0] == '0' {
		return "", ErrInvalid
	}
	if c.StoreWithDDI {
		return c.DialCode + local, nil
	}
	return local, nil
}

func Format(digits string) string {
	if len(digits) == 12 && strings.HasPrefix(digits, "52") {
		return "+52 " + digits[2:4] + " " + digits[4:8] + " " + digits[8:12]
	}
	if len(digits) == 12 && strings.HasPrefix(digits, "57") {
		return "+57 " + digits[2:5] + " " + digits[5:8] + " " + digits[8:12]
	}
	if len(digits) == 11 {
		return "(" + digits[0:2] + ") " + digits[2:7] + "-" + digits[7:11]
	}
	if len(digits) == 10 {
		return "(" + digits[0:2] + ") " + digits[2:6] + "-" + digits[6:10]
	}
	return digits
}

// NormalizeSongCountry validates and normalizes a catalog target country
// ("all", "br", "mx", "co"). Empty values and global aliases map to "all".
func NormalizeSongCountry(raw string) (string, error) {
	key := strings.Trim(strings.ToLower(strings.TrimSpace(raw)), "/")
	switch key {
	case "", "all", "todos", "global":
		return "all", nil
	}
	c, ok := ResolveCountry(key)
	if !ok {
		return "", ErrUnsupportedCountry
	}
	return c.Code, nil
}

// CountryOf infers the client's country code ("mx", "co", "br") from a stored
// phone number. An empty phone (e.g. admin) returns "".
func CountryOf(storedPhone string) string {
	d := onlyDigits(storedPhone)
	if d == "" {
		return ""
	}
	if len(d) == 12 && strings.HasPrefix(d, "52") {
		return "mx"
	}
	if len(d) == 12 && strings.HasPrefix(d, "57") {
		return "co"
	}
	return "br"
}
