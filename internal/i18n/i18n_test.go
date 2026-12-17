package i18n

import (
	"sort"
	"testing"
)

func TestCatalogParity(t *testing.T) {
	en := Keys("en")
	sort.Strings(en)
	for _, lang := range Languages() {
		other := Keys(lang)
		sort.Strings(other)
		if len(en) != len(other) {
			t.Fatalf("en has %d keys, %s has %d", len(en), lang, len(other))
		}
		for i := range en {
			if en[i] != other[i] {
				t.Fatalf("key mismatch: %s vs %s (%s)", en[i], other[i], lang)
			}
		}
	}
}

func TestFromAcceptLanguage(t *testing.T) {
	for header, want := range map[string]string{
		"de-DE,de;q=0.9,en;q=0.8": "de", "ca-ES": "ca", "fr, ca;q=0.5": "ca", "fr": "en", "": "en",
	} {
		if got := FromAcceptLanguage(header); got != want {
			t.Errorf("FromAcceptLanguage(%q) = %q, want %q", header, got, want)
		}
	}
}

func TestFormatting(t *testing.T) {
	de := Locale{Lang: "de", DateFormat: "DD.MM.YYYY", NumberFormat: "comma"}
	if got := de.Km(215000); got != "215.000 km" {
		t.Fatalf("km %q", got)
	}
	if got := de.Date("2026-10-15"); got != "15.10.2026" {
		t.Fatalf("date %q", got)
	}
	if got := Default.Km(215000); got != "215,000 km" {
		t.Fatalf("km %q", got)
	}
	if got := Default.Distance(215000, "mi"); got != "133,595 mi" {
		t.Fatalf("mi %q", got)
	}
	if got := de.Distance(215000, "km"); got != "215.000 km" {
		t.Fatalf("distance km %q", got)
	}
	for tenths, want := range map[int64]string{12504: "1,250.4 h", 12620: "1,262 h", 3: "0.3 h", 0: "0 h"} {
		if got := Default.Hours(tenths); got != want {
			t.Errorf("hours %d: %q, want %q", tenths, got, want)
		}
	}
	if got := de.Hours(12504); got != "1.250,4 h" {
		t.Fatalf("de hours %q", got)
	}
	us := Locale{Lang: "en", DateFormat: "MM/DD/YYYY", NumberFormat: "point"}
	if got := us.Date("2026-10-15"); got != "10/15/2026" {
		t.Fatalf("us date %q", got)
	}
	if got := de.T("notify.overdue.title", map[string]string{"reminder": "Öl", "vehicle": "S203"}); got != "Überfällig: Öl — S203" {
		t.Fatalf("t %q", got)
	}
	if got := (Locale{Lang: "fr"}).T("notify.test.title", nil); got != "torq test notification" {
		t.Fatalf("fallback %q", got)
	}
}

func TestDuration(t *testing.T) {
	en := Default
	de := Locale{Lang: "de", DateFormat: "DD.MM.YYYY", NumberFormat: "comma"}
	cases := []struct {
		minutes int64
		enWant  string
		deWant  string
	}{
		{-10, "0 min", "0 min"},
		{0, "0 min", "0 min"},
		{45, "45 min", "45 min"},
		{60, "1 h", "1 h"},
		{120, "2 h", "2 h"},
		{150, "2 h 30 min", "2 h 30 min"},
		{60000, "1,000 h", "1.000 h"},
		{60015, "1,000 h 15 min", "1.000 h 15 min"},
	}
	for _, tc := range cases {
		if got := en.Duration(tc.minutes); got != tc.enWant {
			t.Errorf("en.Duration(%d) = %q, want %q", tc.minutes, got, tc.enWant)
		}
		if got := de.Duration(tc.minutes); got != tc.deWant {
			t.Errorf("de.Duration(%d) = %q, want %q", tc.minutes, got, tc.deWant)
		}
	}
}
