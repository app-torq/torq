package i18n

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"
)

// formatCase mirrors web/testdata/format-cases.json, which the web app's
// format.cases.test.ts checks against the same expected values.
type formatCase struct {
	Prefs string `json:"prefs"`
	Fn    string `json:"fn"`
	Args  []any  `json:"args"`
	Want  string `json:"want"`
}

type formatPrefs struct {
	DateFormat       string  `json:"dateFormat"`
	NumberFormat     string  `json:"numberFormat"`
	CurrencyCode     string  `json:"currencyCode"`
	CurrencySymbol   *string `json:"currencySymbol"`
	VolumeUnit       string  `json:"volumeUnit"`
	TorqueUnit       string  `json:"torqueUnit"`
	PressureUnit     string  `json:"pressureUnit"`
	DisplacementUnit string  `json:"displacementUnit"`
	PowerUnit        string  `json:"powerUnit"`
	LengthUnit       string  `json:"lengthUnit"`
}

func (p formatPrefs) locale() Locale {
	l := Locale{Lang: "en", DateFormat: p.DateFormat, NumberFormat: p.NumberFormat, CurrencyCode: p.CurrencyCode,
		Units: Units{Volume: p.VolumeUnit, Torque: p.TorqueUnit, Pressure: p.PressureUnit, Displacement: p.DisplacementUnit, Power: p.PowerUnit, Length: p.LengthUnit}}
	if p.CurrencySymbol != nil {
		l.CurrencySymbol = *p.CurrencySymbol
	}
	return l
}

func str(a any) string {
	if a == nil {
		return ""
	}
	return a.(string)
}

func run(l Locale, c formatCase) string {
	f := func(i int) float64 { return c.Args[i].(float64) }
	switch c.Fn {
	case "money":
		return l.Money(int64(f(0)))
	case "distance":
		return l.DistanceIn(f(0), str(c.Args[1]))
	case "volume":
		return l.Volume(f(0))
	case "quantity":
		return l.Quantity(f(0), str(c.Args[1]))
	case "torque":
		return l.Torque(f(0))
	case "pressure":
		return l.Pressure(f(0))
	case "pressureRange":
		var hi *float64
		if c.Args[1] != nil {
			v := f(1)
			hi = &v
		}
		return l.PressureRange(f(0), hi)
	case "displacement":
		return l.Displacement(f(0), str(c.Args[1]))
	case "power":
		return l.Power(f(0), str(c.Args[1]))
	case "hours":
		return l.HoursValue(f(0))
	case "lengthRange":
		var hi *float64
		if c.Args[1] != nil {
			v := f(1)
			hi = &v
		}
		return l.LengthRange(f(0), hi, str(c.Args[2]))
	case "date":
		return l.Date(str(c.Args[0]))
	case "number":
		return l.Decimal(f(0), int(f(1)), int(f(2)))
	}
	panic("unknown fn " + c.Fn)
}

func TestSharedFormatCases(t *testing.T) {
	b, err := os.ReadFile("../../web/testdata/format-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		Prefs map[string]formatPrefs `json:"prefs"`
		Cases []formatCase           `json:"cases"`
	}
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	if len(fx.Cases) < 40 {
		t.Fatalf("only %d cases", len(fx.Cases))
	}
	for _, c := range fx.Cases {
		if got := run(fx.Prefs[c.Prefs].locale(), c); got != c.Want {
			t.Errorf("%s %s(%v) = %q, want %q", c.Prefs, c.Fn, fmt.Sprint(c.Args...), got, c.Want)
		}
	}
}

// TestSpeed formats a speed in km/h in a vehicle's odometer unit (#236).
func TestSpeed(t *testing.T) {
	l := Locale{Lang: "en"}
	if got := l.Speed(80, "km"); got != "80 km/h" {
		t.Errorf("Speed(80, km) = %q", got)
	}
	if got := l.Speed(80, "mi"); got != "50 mph" {
		t.Errorf("Speed(80, mi) = %q", got)
	}
}
