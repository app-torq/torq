package catalogsync

import (
	"cmp"
	_ "embed"
	"fmt"
	"io"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/app-torq/torq/internal/catalog"
)

// Vans are the light commercial vehicles (N1) of the RDW open data, read from
// the same datasets as the motorcycles. N1 also contains pickups, off-roaders
// and body builders' own names, so unlike motorcycles only the trade names
// listed in vans.txt are kept.

// Thresholds of the van build. The groups are split by year, so each stands
// for one real version in one year.
const (
	vanMinModelRegistrations = 50 // models with fewer registrations are left out
	vanMinGroupRegistrations = 5  // smaller groups are oddities or wrong entries
)

// RDWVanSelect and RDWVanGroup are the SODA query of the van aggregate; its
// filter comes from rdwVanWhere. The year is part of the group because the
// power-to-mass ratio is rounded to 0.01: one sample per year finds the power
// variants the ratio hides.
const (
	RDWVanSelect = "merk,handelsbenaming,cilinderinhoud,vermogen_massarijklaar," +
		"date_trunc_y(datum_eerste_toelating_dt) as y,count(*) as n,min(kenteken) as k"
	RDWVanGroup = "merk,handelsbenaming,cilinderinhoud,vermogen_massarijklaar,y"
)

// rdwVanWhere limits the aggregate to vans of the makes vans.txt covers.
func rdwVanWhere(rules vanRules) string {
	quoted := make([]string, 0, len(rules.makes))
	for _, mk := range rules.makes {
		quoted = append(quoted, "'"+rdwMakeSpelling(mk)+"'")
	}
	return "voertuigsoort='Bedrijfsauto' and europese_voertuigcategorie='N1' and merk in(" + strings.Join(quoted, ",") + ")"
}

// rdwMakeSpelling is RDW's spelling of a make: upper case without accents.
func rdwMakeSpelling(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return unicode.ToUpper(r)
	}, norm.NFKD.String(name))
}

// readRDWVans parses the van aggregate; it may be several pages concatenated.
func readRDWVans(r io.Reader) ([]rdwGroup, error) {
	return readRDWGroups(r, "y", "y")
}

// prepareVans names the groups by vans.txt and drops the rest and the models
// with too few registrations.
func prepareVans(groups []rdwGroup, rules vanRules, rep *Report) []rdwCandidate {
	var cands []rdwCandidate
	count := map[[2]string]int64{}
	for _, g := range groups {
		mk := catalog.Key(g.Make)
		makeName, model, ok := rules.match(mk, g.TradeName)
		if !ok {
			rep.vanUnmatched[[2]string{cmp.Or(makeName, g.Make), g.TradeName}] += g.Count
			continue
		}
		if model == "" {
			continue
		}
		n := localizeModel(makeName, model).names
		c := rdwCandidate{rdwGroup: g, MakeName: makeName, ModelName: n.en, ModelDE: deOnly(n), makeKey: mk, modelKey: catalog.Key(n.en)}
		count[[2]string{mk, c.modelKey}] += g.Count
		cands = append(cands, c)
	}
	out := cands[:0]
	reported := map[[2]string]bool{}
	for _, c := range cands {
		key := [2]string{c.makeKey, c.modelKey}
		if count[key] < vanMinModelRegistrations {
			continue
		}
		if !reported[key] {
			reported[key] = true
			rep.vanModels = append(rep.vanModels, rdwModelStat{Make: c.MakeName, Model: c.ModelName, Count: count[key]})
		}
		out = append(out, c)
	}
	return out
}

// buildVans merges the groups into versions. Versions without displacement
// and power say nothing, so they are left out; a model that has no other gets
// one bare row, so it can still be picked.
func buildVans(cands []rdwCandidate, fuel map[string]rdwFuel) []catalog.VehicleRow {
	var out []catalog.VehicleRow
	has := map[[2]string]bool{}
	for _, r := range buildVersions(cands, fuel, catalog.TypeVan, vanMinGroupRegistrations) {
		if r.DisplacementCC == nil && r.PowerKW == nil {
			continue
		}
		has[[2]string{r.Make, r.Model}] = true
		out = append(out, r)
	}
	bare := map[[2]string]int{}
	for _, c := range cands {
		key := [2]string{c.MakeName, c.ModelName}
		if has[key] {
			continue
		}
		i, ok := bare[key]
		if !ok {
			i = len(out)
			bare[key] = i
			out = append(out, catalog.VehicleRow{Make: c.MakeName, Model: c.ModelName, ModelDE: c.ModelDE,
				Engine: c.ModelName, VehicleType: catalog.TypeVan})
		}
		out[i].YearFrom = minYear(out[i].YearFrom, c.FromYear)
		out[i].YearTo = maxYear(out[i].YearTo, c.ToYear)
	}
	return out
}

// --- Curated models (vans.txt) -------------------------------------------

//go:embed vans.txt
var vansTxt string

var vanModels = mustParseVans(vansTxt)

// vanRule names the trade names that contain its words next to each other.
type vanRule struct {
	words []string // a trailing "*" matches any token that starts with the word
	start bool     // the words must be the first of the trade name
	text  string
	model string // display name; empty leaves the trade name out
}

// vanRules are the rules of vans.txt.
type vanRules struct {
	makes  []string             // display names in file order
	names  map[string]string    // make key → display name
	byMake map[string][]vanRule // make key → rules in file order
}

func mustParseVans(src string) vanRules {
	r, err := parseVans(src)
	if err != nil {
		panic(err)
	}
	return r
}

// parseVans reads "Make | words of the trade name | display model" lines; "-"
// as the model leaves the trade names out. # starts a comment.
func parseVans(src string) (vanRules, error) {
	rules := vanRules{names: map[string]string{}, byMake: map[string][]vanRule{}}
	seen := map[string]bool{}
	for i, line := range strings.Split(src, "\n") {
		if j := strings.IndexByte(line, '#'); j >= 0 {
			line = line[:j]
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		f := strings.Split(line, "|")
		if len(f) != 3 {
			return vanRules{}, fmt.Errorf("vans.txt:%d: want 3 fields", i+1)
		}
		name, text, model := strings.TrimSpace(f[0]), strings.TrimSpace(f[1]), strings.TrimSpace(f[2])
		words, start := strings.CutPrefix(text, "^")
		r := vanRule{words: strings.Fields(words), start: start, text: text, model: model}
		mk := catalog.Key(name)
		if mk == "" || len(r.words) == 0 || model == "" {
			return vanRules{}, fmt.Errorf("vans.txt:%d: empty field", i+1)
		}
		if strings.Contains(name, "'") {
			return vanRules{}, fmt.Errorf("vans.txt:%d: bad make %q", i+1, name)
		}
		for _, w := range r.words {
			if t := vanTokens(strings.TrimSuffix(w, "*")); len(t) != 1 || t[0] != strings.TrimSuffix(w, "*") {
				return vanRules{}, fmt.Errorf("vans.txt:%d: bad word %q", i+1, w)
			}
		}
		if model == "-" {
			r.model = ""
		}
		if known, ok := rules.names[mk]; !ok {
			rules.names[mk] = name
			rules.makes = append(rules.makes, name)
		} else if known != name {
			return vanRules{}, fmt.Errorf("vans.txt:%d: make %q is spelled %q above", i+1, name, known)
		}
		dup := mk + "|" + strings.Join(r.words, " ")
		if start {
			dup = mk + "|^" + strings.Join(r.words, " ")
		}
		if seen[dup] {
			return vanRules{}, fmt.Errorf("vans.txt:%d: duplicate %s %s", i+1, name, text)
		}
		seen[dup] = true
		rules.byMake[mk] = append(rules.byMake[mk], r)
	}
	return rules, nil
}

// match returns the make's display name and the model of a trade name; the
// model is empty when vans.txt leaves the name out, and ok is false when no
// rule matches. The rule with the most words wins, then the longest text,
// then the first.
func (v vanRules) match(makeKey, trade string) (makeName, model string, ok bool) {
	makeName = v.names[makeKey]
	tokens := vanTokens(trade)
	// A leading make is no part of the name ("IVECO 35S14").
	if m := vanTokens(rdwMakeSpelling(makeName)); len(m) > 0 && len(tokens) > len(m) && matchWords(m, tokens) {
		tokens = tokens[len(m):]
	}
	var best *vanRule
	for i := range v.byMake[makeKey] {
		r := &v.byMake[makeKey][i]
		if !r.matches(tokens) {
			continue
		}
		if best == nil || cmp.Or(cmp.Compare(len(r.words), len(best.words)), cmp.Compare(len(r.text), len(best.text))) > 0 {
			best = r
		}
	}
	if best == nil {
		return makeName, "", false
	}
	return makeName, best.model, true
}

func (r *vanRule) matches(tokens []string) bool {
	for i := 0; i+len(r.words) <= len(tokens); i++ {
		if matchWords(r.words, tokens[i:]) {
			return true
		}
		if r.start {
			return false
		}
	}
	return false
}

// matchWords reports whether tokens start with words.
func matchWords(words, tokens []string) bool {
	if len(words) > len(tokens) {
		return false
	}
	for i, w := range words {
		prefix, wild := strings.CutSuffix(w, "*")
		if tokens[i] != prefix && (!wild || !strings.HasPrefix(tokens[i], prefix)) {
			return false
		}
	}
	return true
}

// vanTokens splits a trade name into its upper-case words and numbers.
func vanTokens(s string) []string {
	return strings.FieldsFunc(strings.ToUpper(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}
