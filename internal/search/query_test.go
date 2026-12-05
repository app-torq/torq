package search

import (
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/apperr"
)

func TestNormalizePartNumber(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"1K0 698 151", "1k0698151"},
		{"1K0-698-151", "1k0698151"},
		{"1K0.698.151", "1k0698151"},
		{"1K0698151", "1k0698151"},
		{"W 719/30", "w719/30"},
		{"--- . ", ""},
	}
	for _, tc := range cases {
		if got := NormalizePartNumber(tc.in); got != tc.want {
			t.Errorf("NormalizePartNumber(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestEscapeLike(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"plain", "plain"},
		{"100%", `100\%`},
		{"engine_oil", `engine\_oil`},
		{`a\b`, `a\\b`},
		{`%_\`, `\%\_\\`},
	}
	for _, tc := range cases {
		if got := EscapeLike(tc.in); got != tc.want {
			t.Errorf("EscapeLike(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestParseQueryValidation(t *testing.T) {
	bad := []string{
		"",
		"   ",
		"a",
		" a ",
		`""`,
		`"" ""`,
		strings.Repeat("a", 201),
		strings.Repeat("ä", 201),
	}
	for _, raw := range bad {
		_, err := ParseQuery(raw)
		if err == nil {
			t.Errorf("ParseQuery(%q): expected error, got nil", raw)
			continue
		}
		ae, ok := apperr.As(err)
		if !ok || ae.Code != "validation.failed" || ae.Fields["q"] != "validation.length" {
			t.Errorf("ParseQuery(%q): got %#v, want validation.failed q=validation.length", raw, err)
		}
	}

	// Exactly 2 runes and 200 multi-byte runes are valid.
	for _, raw := range []string{"ab", "öä", strings.Repeat("ä", 200)} {
		if _, err := ParseQuery(raw); err != nil {
			t.Errorf("ParseQuery(%q): unexpected error: %v", raw, err)
		}
	}
}

func TestParseQueryTokenizationAndPatterns(t *testing.T) {
	t.Run("trims and splits multi-word query", func(t *testing.T) {
		p, err := ParseQuery("  Bosch   1K0-698-151  ")
		if err != nil {
			t.Fatal(err)
		}
		if p.Trimmed != "Bosch   1K0-698-151" {
			t.Errorf("Trimmed = %q", p.Trimmed)
		}
		if len(p.Terms) != 2 {
			t.Fatalf("len(Terms) = %d, want 2: %#v", len(p.Terms), p.Terms)
		}
		if p.Terms[0] != (Term{Raw: "bosch", Norm: "bosch"}) {
			t.Errorf("Terms[0] = %#v", p.Terms[0])
		}
		if p.Terms[1] != (Term{Raw: "1k0-698-151", Norm: "1k0698151"}) {
			t.Errorf("Terms[1] = %#v", p.Terms[1])
		}
		if p.NormalizedFull != "bosch1k0698151" {
			t.Errorf("NormalizedFull = %q", p.NormalizedFull)
		}
		if p.TextPattern != "%1k0-698-151%" || p.NormPattern != "%1k0698151%" {
			t.Errorf("patterns = %q / %q", p.TextPattern, p.NormPattern)
		}
	})

	t.Run("quoted phrase stays single term", func(t *testing.T) {
		p, err := ParseQuery(`"brake pads"  front`)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Terms) != 2 {
			t.Fatalf("len(Terms) = %d, want 2", len(p.Terms))
		}
		if p.Terms[0].Raw != "brake pads" || p.Terms[0].Norm != "brakepads" {
			t.Errorf("Terms[0] = %#v", p.Terms[0])
		}
		if p.Terms[1].Raw != "front" {
			t.Errorf("Terms[1] = %#v", p.Terms[1])
		}
		if p.TextPattern != "%brake pads%" {
			t.Errorf("TextPattern = %q", p.TextPattern)
		}
	})

	t.Run("unclosed quote extends to end", func(t *testing.T) {
		p, err := ParseQuery(`"brake fluid flush`)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Terms) != 1 || p.Terms[0].Raw != "brake fluid flush" {
			t.Errorf("Terms = %#v", p.Terms)
		}
		if p.NormalizedFull != "brakefluidflush" {
			t.Errorf("NormalizedFull = %q", p.NormalizedFull)
		}
	})

	t.Run("part number spaces normalize together", func(t *testing.T) {
		p, err := ParseQuery("1K0 698 151")
		if err != nil {
			t.Fatal(err)
		}
		if p.NormalizedFull != "1k0698151" {
			t.Errorf("NormalizedFull = %q", p.NormalizedFull)
		}
		if p.NormPattern != "%1k0%" {
			t.Errorf("NormPattern = %q", p.NormPattern)
		}
	})

	t.Run("like wildcards escaped in patterns", func(t *testing.T) {
		p, err := ParseQuery(`100%_test\ok`)
		if err != nil {
			t.Fatal(err)
		}
		want := `%100\%\_test\\ok%`
		if p.TextPattern != want || p.NormPattern != want {
			t.Errorf("patterns = %q / %q, want %q", p.TextPattern, p.NormPattern, want)
		}
	})

	t.Run("empty normalized longest term falls back to raw", func(t *testing.T) {
		p, err := ParseQuery("--- ab")
		if err != nil {
			t.Fatal(err)
		}
		if p.TextPattern != "%---%" || p.NormPattern != "%---%" {
			t.Errorf("patterns = %q / %q, want %%---%%", p.TextPattern, p.NormPattern)
		}
	})
}
