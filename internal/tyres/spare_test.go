package tyres

import (
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/apperr"
)

func notFound(err error) bool {
	e, ok := apperr.As(err)
	return ok && e.Code == "not_found"
}

func TestSpareCRUD(t *testing.T) {
	s, vid, ctx := setup(t)

	got, err := s.GetSpare(ctx, vid)
	if err != nil || got != nil {
		t.Fatalf("GetSpare before any = %+v, %v", got, err)
	}

	sp, created, err := s.PutSpare(ctx, vid, SpareInput{
		Kind:              " " + SpareSpaceSaver + " ",
		Brand:             " Continental ",
		Size:              "T125/70 R17",
		Dot:               " 1219 ",
		TreadMM:           f64(4.5),
		WheelType:         str(SpareWheelSteel),
		WheelSize:         " 4Bx17 ET30 ",
		Location:          str(SpareLocationTrunk),
		PressureBar:       f64(4.2),
		MaxSpeedKmh:       i64(80),
		PurchaseDate:      str("2025-04-01"),
		PurchaseCostCents: i64(15000),
		LastCheckedOn:     str("2026-10-01"),
		Notes:             " under the floor ",
	}, 0)
	if err != nil || !created {
		t.Fatalf("PutSpare create: %+v created=%v err=%v", sp, created, err)
	}
	if sp.Kind != SpareSpaceSaver || sp.Brand != "Continental" || sp.Dot != "1219" || sp.WheelSize != "4Bx17 ET30" ||
		sp.Notes != "under the floor" || sp.MaxSpeedKmh.Int64 != 80 || sp.WheelType.String != SpareWheelSteel ||
		sp.Location.String != SpareLocationTrunk || sp.PressureBar.Float64 != 4.2 || sp.TreadMm.Float64 != 4.5 {
		t.Fatalf("created spare = %+v", sp)
	}

	// Replace: full size drops the speed limit; created_at is kept.
	rep, created, err := s.PutSpare(ctx, vid, SpareInput{
		Kind: SpareFullSize, Brand: "Michelin", MaxSpeedKmh: i64(80), WheelType: str(""), Location: str(SpareLocationUnderneath),
	}, 0)
	if err != nil || created {
		t.Fatalf("PutSpare replace: created=%v err=%v", created, err)
	}
	if rep.ID != sp.ID || rep.CreatedAt != sp.CreatedAt || rep.Kind != SpareFullSize || rep.MaxSpeedKmh.Valid ||
		rep.WheelType.Valid || rep.PurchaseCostCents.Valid || rep.Location.String != SpareLocationUnderneath || rep.Notes != "" {
		t.Fatalf("replaced spare = %+v", rep)
	}

	// No spare: tyre and wheel details are cleared, cost, check date and notes stay.
	none, _, err := s.PutSpare(ctx, vid, SpareInput{
		Kind: SpareNone, Brand: "Michelin", Model: "X", Size: "205/55 R16", Dot: "1224", TreadMM: f64(8),
		WheelType: str(SpareWheelAlloy), WheelSize: "6.5Jx16", Location: str(SpareLocationTrunk), PressureBar: f64(2.5),
		MaxSpeedKmh: i64(80), PurchaseDate: str("2026-01-01"), PurchaseCostCents: i64(2500), LastCheckedOn: str("2026-10-01"),
		Notes: "repair kit",
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if none.Brand != "" || none.Model != "" || none.Size != "" || none.Dot != "" || none.TreadMm.Valid || none.WheelType.Valid ||
		none.WheelSize != "" || none.Location.Valid || none.PressureBar.Valid || none.MaxSpeedKmh.Valid ||
		none.PurchaseCostCents.Int64 != 2500 || none.PurchaseDate.String != "2026-01-01" ||
		none.LastCheckedOn.String != "2026-10-01" || none.Notes != "repair kit" {
		t.Fatalf("none spare = %+v", none)
	}

	got, err = s.GetSpare(ctx, vid)
	if err != nil || got == nil || got.Kind != SpareNone {
		t.Fatalf("GetSpare = %+v, %v", got, err)
	}

	if err := s.DeleteSpare(ctx, vid); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteSpare(ctx, vid); !notFound(err) {
		t.Fatalf("second delete = %v", err)
	}
	if got, err := s.GetSpare(ctx, vid); err != nil || got != nil {
		t.Fatalf("GetSpare after delete = %+v, %v", got, err)
	}

	// Unknown vehicle.
	if _, err := s.GetSpare(ctx, 9999); !notFound(err) {
		t.Fatalf("GetSpare unknown vehicle = %v", err)
	}
	if _, _, err := s.PutSpare(ctx, 9999, SpareInput{Kind: SpareFullSize}, 0); !notFound(err) {
		t.Fatalf("PutSpare unknown vehicle = %v", err)
	}
}

func TestSpareValidation(t *testing.T) {
	s, vid, ctx := setup(t)
	cases := []struct {
		name  string
		in    SpareInput
		field string
		code  string
	}{
		{"missing kind", SpareInput{}, "kind", "validation.required"},
		{"bad kind", SpareInput{Kind: "donut"}, "kind", "validation.invalid_choice"},
		{"bad location", SpareInput{Kind: SpareFullSize, Location: str("glovebox")}, "location", "validation.invalid_choice"},
		{"bad wheel type", SpareInput{Kind: SpareFullSize, WheelType: str("carbon")}, "wheel_type", "validation.invalid_choice"},
		{"bad dot", SpareInput{Kind: SpareFullSize, Dot: "5424"}, "dot", "tyres.dot_invalid"},
		{"tread too deep", SpareInput{Kind: SpareFullSize, TreadMM: f64(50.1)}, "tread_mm", "validation.range"},
		{"zero pressure", SpareInput{Kind: SpareFullSize, PressureBar: f64(0)}, "pressure_bar", "validation.range"},
		{"pressure too high", SpareInput{Kind: SpareFullSize, PressureBar: f64(10.5)}, "pressure_bar", "validation.range"},
		{"zero speed", SpareInput{Kind: SpareSpaceSaver, MaxSpeedKmh: i64(0)}, "max_speed_kmh", "validation.range"},
		{"speed too high", SpareInput{Kind: SpareSpaceSaver, MaxSpeedKmh: i64(500)}, "max_speed_kmh", "validation.range"},
		{"negative cost", SpareInput{Kind: SpareNone, PurchaseCostCents: i64(-1)}, "purchase_cost_cents", "validation.non_negative"},
		{"future check", SpareInput{Kind: SpareNone, LastCheckedOn: str("2027-01-01")}, "last_checked_on", "validation.future_date"},
		{"bad purchase date", SpareInput{Kind: SpareNone, PurchaseDate: str("01.01.2026")}, "purchase_date", "validation.date"},
		{"wheel size too long", SpareInput{Kind: SpareFullSize, WheelSize: strings.Repeat("x", 61)}, "wheel_size", "validation.length"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := s.PutSpare(ctx, vid, tc.in, 0)
			if got := fields(t, err)[tc.field]; got != tc.code {
				t.Fatalf("%s = %q, want %q (err %v)", tc.field, got, tc.code, err)
			}
		})
	}

	// A speed limit on a full-size spare is dropped rather than rejected.
	sp, _, err := s.PutSpare(ctx, vid, SpareInput{Kind: SpareFullSize, MaxSpeedKmh: i64(500)}, 0)
	if err != nil || sp.MaxSpeedKmh.Valid {
		t.Fatalf("full size with speed = %+v, %v", sp, err)
	}
}
