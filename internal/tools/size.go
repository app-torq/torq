package tools

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Millimetres per unit a size may be written in.
const (
	mmPerInch = 25.4
	mmPerFoot = 304.8
)

// sizeUnits are the unit suffixes ParseSize understands, longest first so
// that "mm" wins over "m".
var sizeUnits = []struct {
	suffix string
	mm     float64
	metric bool
}{
	{"inches", mmPerInch, false},
	{"inch", mmPerInch, false},
	{"feet", mmPerFoot, false},
	{"foot", mmPerFoot, false},
	{"mm", 1, true},
	{"cm", 10, true},
	{"in", mmPerInch, false},
	{"ft", mmPerFoot, false},
	{"m", 1000, true},
	{`"`, mmPerInch, false},
	{"″", mmPerInch, false},
	{"”", mmPerInch, false},
	{"'", mmPerFoot, false},
	{"′", mmPerFoot, false},
}

var (
	decimalRe  = regexp.MustCompile(`^(\d+(?:[.,]\d+)?|[.,]\d+)$`)
	fractionRe = regexp.MustCompile(`^(?:(\d+)[ -])?(\d+)/(\d+)$`)
)

// ParseSize reads a search query as a size and returns it in mm: a number
// with a unit (10mm, 1.5 cm, 2 m, 0.375in, 2 ft, 3/8"), or a fraction of
// inches with or without a unit (3/8, 1-1/4, 1 1/4 in). A plain number
// without a unit is not a size, so "10" doesn't match every 10 mm tool.
func ParseSize(s string) (float64, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	factor, metric, hasUnit := mmPerInch, false, false
	for _, u := range sizeUnits {
		if rest, ok := strings.CutSuffix(s, u.suffix); ok {
			s, factor, metric, hasUnit = strings.TrimSpace(rest), u.mm, u.metric, true
			break
		}
	}
	var n float64
	switch {
	case decimalRe.MatchString(s):
		if !hasUnit {
			return 0, false
		}
		v, err := strconv.ParseFloat(strings.Replace(s, ",", ".", 1), 64)
		if err != nil {
			return 0, false
		}
		n = v
	case fractionRe.MatchString(s):
		if metric {
			return 0, false
		}
		m := fractionRe.FindStringSubmatch(s)
		num, _ := strconv.ParseFloat(m[2], 64)
		den, _ := strconv.ParseFloat(m[3], 64)
		if den == 0 {
			return 0, false
		}
		n = num / den
		if m[1] != "" {
			whole, _ := strconv.ParseFloat(m[1], 64)
			n += whole
		}
	default:
		return 0, false
	}
	mm := n * factor
	if mm <= 0 || math.IsInf(mm, 0) || math.IsNaN(mm) {
		return 0, false
	}
	return mm, true
}
