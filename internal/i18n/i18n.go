// Package i18n renders the few server-side strings (webhook notification text)
// in the user's language and number/date format (Constitution V, research R16).
package i18n

import (
	"embed"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"time"

	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"golang.org/x/text/number"
)

// Every <lang>.json file in this directory is a language: adding one needs no
// code change here (the web app's locales are picked up the same way).
//
//go:embed *.json
var files embed.FS

var catalogs = map[string]map[string]string{}

// languages lists the codes of the embedded catalogs, sorted.
var languages []string

func init() {
	entries, err := files.ReadDir(".")
	if err != nil {
		panic(err)
	}
	for _, e := range entries {
		lang := strings.TrimSuffix(e.Name(), ".json")
		b, err := files.ReadFile(e.Name())
		if err != nil {
			panic(err)
		}
		m := map[string]string{}
		if err := json.Unmarshal(b, &m); err != nil {
			panic(err)
		}
		catalogs[lang] = m
		languages = append(languages, lang)
	}
}

// Languages returns the codes of all supported languages, sorted.
func Languages() []string { return slices.Clone(languages) }

// Supported reports whether lang is a supported language.
func Supported(lang string) bool {
	_, ok := catalogs[lang]
	return ok
}

// FromAcceptLanguage returns the first supported language of an
// Accept-Language header value (regional variants match their language), or
// "en" when none is supported.
func FromAcceptLanguage(header string) string {
	for part := range strings.SplitSeq(header, ",") {
		tag := strings.ToLower(strings.TrimSpace(strings.SplitN(part, ";", 2)[0]))
		if Supported(tag) {
			return tag
		}
		if base, _, ok := strings.Cut(tag, "-"); ok && Supported(base) {
			return base
		}
	}
	return "en"
}

// Translations returns key in every language that has it, e.g. to stop a
// custom name from taking a built-in's name in any language.
func Translations(key string) []string {
	var out []string
	for _, lang := range languages {
		if s, ok := catalogs[lang][key]; ok {
			out = append(out, s)
		}
	}
	return out
}

// Keys returns all keys of a locale (for tests).
func Keys(locale string) []string {
	out := make([]string, 0, len(catalogs[locale]))
	for k := range catalogs[locale] {
		out = append(out, k)
	}
	return out
}

// Locale formats text, numbers and dates for one user.
type Locale struct {
	Lang         string // a code from Languages()
	DateFormat   string // "DD.MM.YYYY", "YYYY-MM-DD" or "MM/DD/YYYY"
	NumberFormat string // "point" or "comma"
	// Units, CurrencyCode and CurrencySymbol shape printed values (units.go);
	// webhook and email text doesn't use them.
	Units          Units
	CurrencyCode   string // ISO 4217; EUR when empty or unknown
	CurrencySymbol string // replaces the currency's symbol when set
}

// Default is English with ISO dates and point decimals, used when no owner is known.
var Default = Locale{Lang: "en", DateFormat: "YYYY-MM-DD", NumberFormat: "point"}

// T translates key, substituting {name} placeholders. Missing keys fall back
// to English, then to the key itself.
func (l Locale) T(key string, params map[string]string) string {
	s, ok := catalogs[l.Lang][key]
	if !ok {
		if s, ok = catalogs["en"][key]; !ok {
			s = key
		}
	}
	for k, v := range params {
		s = strings.ReplaceAll(s, "{"+k+"}", v)
	}
	return s
}

func (l Locale) printer() *message.Printer {
	if l.NumberFormat == "comma" {
		return message.NewPrinter(language.German)
	}
	return message.NewPrinter(language.English)
}

// Number formats an integer with locale-aware grouping.
func (l Locale) Number(n int64) string {
	return l.printer().Sprint(number.Decimal(n))
}

// Km formats a distance, e.g. "215,000 km" or "215.000 km".
func (l Locale) Km(n int64) string { return l.Number(n) + " km" }

// kmPerMile is the international mile.
const kmPerMile = 1.609344

// Distance formats a distance stored in km in the given unit ("km" or "mi"),
// e.g. "133,595 mi". Distances are only converted for display.
func (l Locale) Distance(km int64, unit string) string {
	if unit != "mi" {
		return l.Km(km)
	}
	return l.Number(int64(math.Round(float64(km)/kmPerMile))) + " " + l.T("unit.mi", nil)
}

// Hours formats an hour meter value stored in tenths of an hour, e.g.
// "1,250.4 h" or "1.250,4 h"; whole hours show no decimal ("1,262 h").
func (l Locale) Hours(tenths int64) string {
	if tenths%10 == 0 {
		return l.Number(tenths/10) + " h"
	}
	return l.printer().Sprint(number.Decimal(float64(tenths)/10, number.Scale(1))) + " h"
}

// Duration formats a duration stored in whole minutes, e.g. "45 min",
// "2 h", or "2 h 30 min". Negative values are clamped to 0.
func (l Locale) Duration(minutes int64) string {
	if minutes < 0 {
		minutes = 0
	}
	h, m := minutes/60, minutes%60
	switch {
	case h == 0:
		return l.Number(m) + " " + l.T("unit.min", nil)
	case m == 0:
		return l.Number(h) + " " + l.T("unit.h", nil)
	default:
		return l.Number(h) + " " + l.T("unit.h", nil) + " " + l.Number(m) + " " + l.T("unit.min", nil)
	}
}

// Date formats a YYYY-MM-DD date per the chosen pattern.
func (l Locale) Date(iso string) string {
	t, err := time.Parse("2006-01-02", iso)
	if err != nil {
		return iso
	}
	switch l.DateFormat {
	case "DD.MM.YYYY":
		return t.Format("02.01.2006")
	case "MM/DD/YYYY":
		return t.Format("01/02/2006")
	}
	return t.Format("2006-01-02")
}
