package phone

import "testing"

func TestNormalize(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"(11) 98765-4321", "11987654321", false},
		{"11987654321", "11987654321", false},
		{"(99) 99999-9999", "99999999999", false},
		{" 21 99876-5432 ", "21998765432", false},
		{"(11) 9876-5432", "1198765432", false},
		{"", "", true},
		{"12345", "", true},
		{"(11) 98765-4321 0", "", true}, // 12 digits
		{"abc123", "", true},            // too short after stripping
		{"(00) 12345-6789", "", true},   // starts with 0
	}
	for _, c := range cases {
		got, err := Normalize(c.in)
		if c.wantErr {
			if err == nil {
				t.Fatalf("Normalize(%q): expected error, got %q", c.in, got)
			}
			continue
		}
		if err != nil {
			t.Fatalf("Normalize(%q): unexpected error %v", c.in, err)
		}
		if got != c.want {
			t.Fatalf("Normalize(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestNormalizeForCountry(t *testing.T) {
	cases := []struct {
		country string
		in      string
		want    string
		wantErr bool
	}{
		{"br", "(11) 98765-4321", "11987654321", false},
		{"brasil", "+55 (11) 98765-4321", "11987654321", false},
		{"/BR/", "2198765432", "2198765432", false},
		{"mx", "55 1234 5678", "525512345678", false},
		{"mexico", "+52 55 1234 5678", "525512345678", false},
		{"méxico", "525512345678", "525512345678", false},
		{"mx", "55123456789", "", true}, // 11 local digits invalid for MX
		{"co", "300 123 4567", "573001234567", false},
		{"colombia", "+57 300 123 4567", "573001234567", false},
		{"colômbia", "573001234567", "573001234567", false},
		{"co", "0001234567", "", true}, // starts with 0
		{"", "+52 55 1234 5678", "525512345678", false},
		{"", "+57 300 123 4567", "573001234567", false},
		{"", "11987654321", "11987654321", false},
		{"ar", "11 1234 5678", "", true}, // retired catalog
		{"cl", "9 1234 5678", "", true},  // retired catalog
		{"pe", "999 999 999", "", true},  // retired catalog
	}

	for _, c := range cases {
		got, err := NormalizeForCountry(c.country, c.in)
		if c.wantErr {
			if err == nil {
				t.Fatalf("NormalizeForCountry(%q, %q): expected error, got %q", c.country, c.in, got)
			}
			continue
		}
		if err != nil {
			t.Fatalf("NormalizeForCountry(%q, %q): unexpected error %v", c.country, c.in, err)
		}
		if got != c.want {
			t.Fatalf("NormalizeForCountry(%q, %q) = %q, want %q", c.country, c.in, got, c.want)
		}
	}
}

func TestFormat(t *testing.T) {
	if got := Format("11987654321"); got != "(11) 98765-4321" {
		t.Fatalf("Format 11 = %q", got)
	}
	if got := Format("2198765432"); got != "(21) 9876-5432" {
		t.Fatalf("Format 10 = %q", got)
	}
	if got := Format("525512345678"); got != "+52 55 1234 5678" {
		t.Fatalf("Format MX = %q", got)
	}
	if got := Format("573001234567"); got != "+57 300 123 4567" {
		t.Fatalf("Format CO = %q", got)
	}
	if got := FormatForCountry("573001234567", "co"); got != "+57 300 123 4567" {
		t.Fatalf("Format CO = %q", got)
	}
}

func TestRetiredCountriesRejected(t *testing.T) {
	for _, slug := range []string{"ar", "argentina", "cl", "chile", "pe", "peru", "perú"} {
		if _, ok := ResolveCountry(slug); ok {
			t.Fatalf("ResolveCountry(%q) still supported", slug)
		}
		if _, err := NormalizeCountryCode(slug); err != ErrUnsupportedCountry {
			t.Fatalf("NormalizeCountryCode(%q) err = %v, want ErrUnsupportedCountry", slug, err)
		}
		if _, err := NormalizeSongCountry(slug); err != ErrUnsupportedCountry {
			t.Fatalf("NormalizeSongCountry(%q) err = %v, want ErrUnsupportedCountry", slug, err)
		}
	}
}

func TestNormalizeSongCountry(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"", "all", false},
		{"all", "all", false},
		{"Global", "all", false},
		{"todos", "all", false},
		{"br", "br", false},
		{"Brasil", "br", false},
		{"mx", "mx", false},
		{"México", "mx", false},
		{"co", "co", false},
		{"Colômbia", "co", false},
		{"ar", "", true},
		{"cl", "", true},
		{"pe", "", true},
	}
	for _, c := range cases {
		got, err := NormalizeSongCountry(c.in)
		if c.wantErr {
			if err == nil {
				t.Fatalf("NormalizeSongCountry(%q): expected error, got %q", c.in, got)
			}
			continue
		}
		if err != nil {
			t.Fatalf("NormalizeSongCountry(%q): unexpected error %v", c.in, err)
		}
		if got != c.want {
			t.Fatalf("NormalizeSongCountry(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCountryCodeForInput(t *testing.T) {
	if got, err := CountryCodeForInput("", "+57 300 123 4567"); err != nil || got != "co" {
		t.Fatalf("explicit Colombia number: got=%q err=%v", got, err)
	}
	if got, err := CountryCodeForInput("", "56912345678"); err != nil || got != "br" {
		t.Fatalf("local number must keep legacy Brazil default: got=%q err=%v", got, err)
	}
	if got, err := CountryCodeForInput("colombia", "3001234567"); err != nil || got != "co" {
		t.Fatalf("country name: got=%q err=%v", got, err)
	}
	if _, err := CountryCodeForInput("xx", "11987654321"); err == nil {
		t.Fatal("unsupported slug should be rejected")
	}
	if _, err := CountryCodeForInput("chile", "912345678"); err == nil {
		t.Fatal("retired country slug should be rejected")
	}
}

func TestCountryOf(t *testing.T) {
	cases := []struct {
		phone string
		want  string
	}{
		{"", ""},
		{"11987654321", "br"},
		{"2198765432", "br"},
		{"525512345678", "mx"},
		{"+52 55 1234 5678", "mx"},
		{"573001234567", "co"},
		{"+57 300 123 4567", "co"},
		// Retired countries no longer resolve; a migrated +54/+56/+51 number
		// falls back to the Brazil default instead of a catalog that is gone.
		{"541112345678", "br"},
		{"56912345678", "br"},
		{"51999999999", "br"},
	}
	for _, c := range cases {
		if got := CountryOf(c.phone); got != c.want {
			t.Fatalf("CountryOf(%q) = %q, want %q", c.phone, got, c.want)
		}
	}
}
