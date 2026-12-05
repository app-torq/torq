// Package search implements whole-garage search across vehicles, service logs,
// repair projects, accessories, and vehicle specifications.
package search

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/apperr"
)

const (
	minQueryRunes = 2
	maxQueryRunes = 200
)

// Term is one parsed search token with its raw lowercased text and its
// part-number-normalized form.
type Term struct {
	Raw  string
	Norm string
}

// ParsedQuery holds a validated, tokenized search query along with SQL LIKE
// patterns for pre-filtering candidate rows.
type ParsedQuery struct {
	Trimmed        string
	Terms          []Term
	NormalizedFull string
	TextPattern    string
	NormPattern    string
}

var (
	partNormReplacer = strings.NewReplacer(" ", "", "-", "", ".", "")
	likeEscaper      = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
)

// NormalizePartNumber lowercases s and removes spaces, hyphens, and periods so
// part numbers like "1K0 698 151", "1K0-698-151", and "1K0698151" compare equal.
func NormalizePartNumber(s string) string {
	return partNormReplacer.Replace(strings.ToLower(s))
}

// EscapeLike escapes \, %, and _ with \ for SQLite LIKE ... ESCAPE '\' clauses.
func EscapeLike(s string) string {
	return likeEscaper.Replace(s)
}

// ParseQuery validates and tokenizes raw into a ParsedQuery.
func ParseQuery(raw string) (ParsedQuery, error) {
	trimmed := strings.TrimSpace(raw)
	n := utf8.RuneCountInString(trimmed)
	if n < minQueryRunes || n > maxQueryRunes {
		var v apperr.Validation
		v.Add("q", "validation.length")
		return ParsedQuery{}, v.Err()
	}

	parts := splitOutsideQuotes(trimmed, unicode.IsSpace)
	terms := make([]Term, 0, len(parts))
	for _, p := range parts {
		unquoted := strings.ReplaceAll(p, `"`, "")
		if unquoted == "" {
			continue
		}
		lower := strings.ToLower(unquoted)
		terms = append(terms, Term{
			Raw:  lower,
			Norm: NormalizePartNumber(lower),
		})
	}
	if len(terms) == 0 {
		var v apperr.Validation
		v.Add("q", "validation.length")
		return ParsedQuery{}, v.Err()
	}

	longest := terms[0]
	longestRunes := utf8.RuneCountInString(longest.Raw)
	for _, t := range terms[1:] {
		if r := utf8.RuneCountInString(t.Raw); r > longestRunes {
			longest = t
			longestRunes = r
		}
	}

	longestNorm := longest.Norm
	if longestNorm == "" {
		longestNorm = longest.Raw
	}

	return ParsedQuery{
		Trimmed:        trimmed,
		Terms:          terms,
		NormalizedFull: NormalizePartNumber(strings.ReplaceAll(trimmed, `"`, "")),
		TextPattern:    "%" + EscapeLike(longest.Raw) + "%",
		NormPattern:    "%" + EscapeLike(longestNorm) + "%",
	}, nil
}

// splitOutsideQuotes splits s at runes for which sep is true, except inside
// double quotes. Unclosed quotes extend to the end of s; quotes remain in
// the parts and empty parts are dropped.
func splitOutsideQuotes(s string, sep func(rune) bool) []string {
	var parts []string
	var cur strings.Builder
	quoted := false
	for _, r := range s {
		switch {
		case r == '"':
			quoted = !quoted
			cur.WriteRune(r)
		case !quoted && sep(r):
			if cur.Len() > 0 {
				parts = append(parts, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		parts = append(parts, cur.String())
	}
	return parts
}
