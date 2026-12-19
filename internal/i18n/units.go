package i18n

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/currency"
)

// Units are a reader's display units (Constitution 3.0.0, "Metric storage").
// Values stay metric everywhere else; these only shape printed text. Each
// empty field means the metric unit. Distances on a vehicle use its own
// odometer unit (Distance).
type Units struct {
	Volume       string // "l" or "qt"
	Torque       string // "nm" or "lbft"
	Pressure     string // "bar", "psi" or "kpa"
	Displacement string // "cc", "l" or "ci"
	Power        string // "kw", "ps" or "hp"
	Length       string // "mm" or "in": valve clearance, spark plug gap, sag
}

// unitSpec mirrors web/src/lib/units.ts: stored metric units per display
// unit, decimals shown, and the label key.
type unitSpec struct {
	factor   float64
	decimals int
	label    string
}

var (
	volumeUnits = map[string]unitSpec{
		"l": {1000, 3, "l"}, "qt": {946.352946, 2, "qt"},
	}
	quantityUnits = map[string]unitSpec{
		"L": {1000, 3, "l"}, "mL": {1, 0, "ml"}, "qt": {946.352946, 2, "qt"},
		"gal": {3785.411784, 2, "gal"}, "fl_oz": {29.5735295625, 1, "fl_oz"},
	}
	torqueUnits = map[string]unitSpec{
		"nm": {1, 1, "nm"}, "lbft": {1.3558179483, 1, "lbft"},
	}
	pressureUnits = map[string]unitSpec{
		"bar": {1, 2, "bar"}, "psi": {0.0689475729, 1, "psi"}, "kpa": {0.01, 0, "kpa"},
	}
	displacementUnits = map[string]unitSpec{
		"cc": {1, 0, "cc"}, "l": {1000, 1, "l"}, "ci": {16.387064, 0, "ci"},
	}
	powerUnits = map[string]unitSpec{
		"kw": {1000, 0, "kw"}, "ps": {735.49875, 0, "ps"}, "hp": {745.69987158, 0, "hp"},
	}
	// lengthUnits are small lengths stored in mm, per kind: "fine" for valve
	// clearance and spark plug gap (shown with all decimals), "sag" for
	// suspension sag, and "tread" for tyre tread depth.
	lengthUnits = map[string]map[string]unitSpec{
		"fine":  {"mm": {1, 2, "mm"}, "in": {25.4, 3, "in"}},
		"sag":   {"mm": {1, 1, "mm"}, "in": {25.4, 2, "in"}},
		"tread": {"mm": {1, 1, "mm"}, "in": {25.4, 2, "in"}},
	}
)

func spec(table map[string]unitSpec, unit, fallback string) unitSpec {
	if s, ok := table[unit]; ok {
		return s
	}
	return table[fallback]
}

// Decimal formats v like the web app's Intl.NumberFormat: rounded half away
// from zero at maxFrac decimals of its shortest decimal form, trailing zeros
// dropped down to minFrac, digits grouped by thousands.
func (l Locale) Decimal(v float64, minFrac, maxFrac int) string {
	maxFrac = max(minFrac, maxFrac)
	neg := v < 0 || (v == 0 && 1/v < 0)
	if neg {
		v = -v
	}
	// Round the shortest decimal form of v, as V8's Intl does (1.005 → 1.01).
	s := strconv.FormatFloat(v, 'f', -1, 64)
	intPart, frac, _ := strings.Cut(s, ".")
	frac += strings.Repeat("0", maxFrac+1)
	digits := []byte(intPart + frac[:maxFrac])
	if frac[maxFrac] >= '5' {
		i := len(digits) - 1
		for ; i >= 0; i-- {
			if digits[i] < '9' {
				digits[i]++
				break
			}
			digits[i] = '0'
		}
		if i < 0 {
			digits = append([]byte{'1'}, digits...)
		}
	}
	intDigits := string(digits[:len(digits)-maxFrac])
	fracDigits := strings.TrimRight(string(digits[len(digits)-maxFrac:]), "0")
	for len(fracDigits) < minFrac {
		fracDigits += "0"
	}
	group, point := ",", "."
	if l.NumberFormat == "comma" {
		group, point = ".", ","
	}
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	for i, c := range intDigits {
		if i > 0 && (len(intDigits)-i)%3 == 0 {
			b.WriteString(group)
		}
		b.WriteRune(c)
	}
	if fracDigits != "" {
		b.WriteString(point)
		b.WriteString(fracDigits)
	}
	return b.String()
}

// UnitLabel returns a unit's short label, e.g. "L" or "lb-ft".
func (l Locale) UnitLabel(key string) string { return l.T("unit."+key, nil) }

func (l Locale) inUnit(metric float64, s unitSpec) string {
	return l.Decimal(metric/s.factor, 0, s.decimals) + " " + l.UnitLabel(s.label)
}

// Volume formats a capacity stored in mL, e.g. "6.5 L" or "6.87 qt".
func (l Locale) Volume(ml float64) string {
	return l.inUnit(ml, spec(volumeUnits, l.Units.Volume, "l"))
}

// Quantity formats a service item's amount stored in mL in the unit it was
// entered in ("L", "mL", "qt", "gal", "fl_oz").
func (l Locale) Quantity(ml float64, unit string) string {
	return l.inUnit(ml, spec(quantityUnits, unit, "mL"))
}

// Torque formats a torque stored in Nm.
func (l Locale) Torque(nm float64) string {
	return l.inUnit(nm, spec(torqueUnits, l.Units.Torque, "nm"))
}

// Pressure formats a pressure stored in bar.
func (l Locale) Pressure(bar float64) string {
	return l.inUnit(bar, spec(pressureUnits, l.Units.Pressure, "bar"))
}

// PressureRange formats a pressure or a range, e.g. "2,2–2,4 bar".
func (l Locale) PressureRange(lo float64, hi *float64) string {
	s := spec(pressureUnits, l.Units.Pressure, "bar")
	v := func(n float64) string { return l.Decimal(n/s.factor, 0, s.decimals) }
	if hi == nil || *hi == lo {
		return v(lo) + " " + l.UnitLabel(s.label)
	}
	return v(lo) + "–" + v(*hi) + " " + l.UnitLabel(s.label)
}

// LengthRange formats a small length stored in mm, or a range, in the
// reader's length unit, e.g. "0.10–0.15 mm" or "0.004–0.006 in"; kind is
// "fine" (clearances, gaps: fixed decimals), "sag", or "tread".
func (l Locale) LengthRange(lo float64, hi *float64, kind string) string {
	s := spec(lengthUnits[kind], l.Units.Length, "mm")
	minFrac := 0
	if kind == "fine" {
		minFrac = s.decimals
	}
	v := func(n float64) string { return l.Decimal(n/s.factor, minFrac, s.decimals) }
	if hi == nil || *hi == lo {
		return v(lo) + " " + l.UnitLabel(s.label)
	}
	return v(lo) + "–" + v(*hi) + " " + l.UnitLabel(s.label)
}

// Displacement formats engine displacement stored in cm³; unit (a vehicle's
// own) overrides the reader's preference when set.
func (l Locale) Displacement(cc float64, unit string) string {
	if unit == "" {
		unit = l.Units.Displacement
	}
	return l.inUnit(cc, spec(displacementUnits, unit, "cc"))
}

// Power formats power stored in W in the primary unit with kW (or PS, when
// kW is primary) after it, e.g. "110 kW (150 PS)"; unit (a vehicle's own)
// overrides the reader's preference when set.
func (l Locale) Power(w float64, unit string) string {
	if unit == "" {
		unit = l.Units.Power
	}
	if _, ok := powerUnits[unit]; !ok {
		unit = "kw"
	}
	secondary := "kw"
	if unit == "kw" {
		secondary = "ps"
	}
	return l.inUnit(w, powerUnits[unit]) + " (" + l.inUnit(w, powerUnits[secondary]) + ")"
}

// HoursValue formats hour meter hours like the web app, e.g. "1,250.4 h".
func (l Locale) HoursValue(h float64) string {
	return l.Decimal(h, 0, 1) + " " + l.UnitLabel("h")
}

// DistanceIn formats a distance stored in km in unit ("km" or "mi").
func (l Locale) DistanceIn(km float64, unit string) string {
	if unit != "mi" {
		unit = "km"
	}
	f := 1.0
	if unit == "mi" {
		f = kmPerMile
	}
	return l.Decimal(km/f, 0, 0) + " " + l.UnitLabel(unit)
}

// Speed formats a speed stored in km/h in unit, a vehicle's odometer unit:
// mph for "mi", km/h otherwise.
func (l Locale) Speed(kmh float64, unit string) string {
	if unit == "mi" {
		return l.Decimal(kmh/kmPerMile, 0, 0) + " " + l.UnitLabel("mph")
	}
	return l.Decimal(kmh, 0, 0) + " " + l.UnitLabel("kmh")
}

// Money formats cents like the web app's currency format with the narrow
// symbol: "€1,234.50" with point decimals, "1.234,50 €" with comma
// decimals. CurrencySymbol replaces the symbol when set; an unknown currency
// code falls back to EUR.
func (l Locale) Money(cents int64) string {
	narrow := "€"
	if unit, err := currency.ParseISO(l.CurrencyCode); err == nil {
		narrow = fmt.Sprint(currency.NarrowSymbol(unit))
	} else if isCode(l.CurrencyCode) {
		// Intl shows a well-formed code it has no symbol for as the code.
		narrow = l.CurrencyCode
	}
	symbol := narrow
	if l.CurrencySymbol != "" {
		symbol = l.CurrencySymbol
	}
	v := float64(cents) / 100
	neg := v < 0
	if neg {
		v = -v
	}
	n := l.Decimal(v, 2, 2)
	sign := ""
	if neg {
		sign = "-"
	}
	if l.NumberFormat == "comma" {
		return sign + n + " " + symbol
	}
	// en-US puts a space between a symbol ending in a letter and the number.
	last, _ := utf8.DecodeLastRuneInString(narrow)
	if unicode.IsLetter(last) {
		return sign + symbol + " " + n
	}
	return sign + symbol + n
}

func isCode(s string) bool {
	if len(s) != 3 {
		return false
	}
	for _, c := range s {
		if c < 'A' || c > 'Z' {
			return false
		}
	}
	return true
}
