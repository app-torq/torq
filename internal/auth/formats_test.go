package auth

import (
	"testing"

	"github.com/app-torq/torq/internal/apperr"
)

func TestFormatsLengthUnit(t *testing.T) {
	base := Formats{DateFormat: "YYYY-MM-DD", NumberFormat: "point", TimeFormat: "24h", CurrencyCode: "EUR", PowerUnit: "kw",
		DistanceUnit: "km", VolumeUnit: "l", TorqueUnit: "nm", PressureUnit: "bar", DisplacementUnit: "cc",
		FuelEconomyUnit: "l_per_100km"}
	for unit, ok := range map[string]bool{"mm": true, "in": true, "cm": false, "": false} {
		f := base
		f.LengthUnit = unit
		var v apperr.Validation
		f.Validate(&v, "default_")
		e, _ := apperr.As(v.Err())
		if got := e == nil; got != ok {
			t.Errorf("%q: valid %v, want %v", unit, got, ok)
		} else if !ok && e.Fields["default_length_unit"] != "validation.invalid_choice" {
			t.Errorf("%q: fields %v", unit, e.Fields)
		}
	}
	// An overlay without the length unit keeps the stored one.
	if got := OverlayFormats(Formats{LengthUnit: "in"}, Formats{DistanceUnit: "mi"}); got.LengthUnit != "in" || got.DistanceUnit != "mi" {
		t.Fatalf("overlay %+v", got)
	}
}
