package vehicles

import (
	"testing"

	"github.com/app-torq/torq/internal/apperr"
)

func TestMarkSold(t *testing.T) {
	s, ctx := newService(t)
	v := createS203(t, s, 214500)

	cases := []struct {
		in    SaleInput
		field string
		code  string
	}{
		{SaleInput{OdometerKm: i64(214500)}, "sold_on", "validation.required"},
		{SaleInput{SoldOn: "30.10.2026", OdometerKm: i64(214500)}, "sold_on", "validation.date"},
		{SaleInput{SoldOn: "2026-10-31", OdometerKm: i64(214500)}, "sold_on", "validation.future_date"},
		{SaleInput{SoldOn: "2026-10-30"}, "odometer_km", "validation.required"},
		{SaleInput{SoldOn: "2026-10-30", OdometerKm: i64(-1)}, "odometer_km", "validation.non_negative"},
		{SaleInput{SoldOn: "2026-10-30", OdometerKm: i64(214000)}, "odometer_km", "vehicle.sale_odometer_below_current"},
		{SaleInput{SoldOn: "2026-10-30", OdometerKm: i64(214500), PriceCents: i64(-5)}, "price_cents", "validation.non_negative"},
	}
	for _, c := range cases {
		_, err := s.MarkSold(ctx, v.ID, c.in)
		e, ok := apperr.As(err)
		if !ok || e.Code != "validation.failed" || e.Fields[c.field] != c.code {
			t.Fatalf("%+v: got %v", c.in, err)
		}
	}

	_, err := s.MarkSold(ctx, v.ID, SaleInput{SoldOn: "2026-10-28", OdometerKm: i64(400000)})
	if code := conflictCode(t, err); code != "odometer.large_jump_requires_confirmation" {
		t.Fatalf("code %q", code)
	}

	got, err := s.MarkSold(ctx, v.ID, SaleInput{SoldOn: "2026-10-30", OdometerKm: i64(215000), PriceCents: i64(650000)})
	if err != nil {
		t.Fatal(err)
	}
	if !got.ArchivedAt.Valid || got.SoldOn.String != "2026-10-30" || got.SoldOdometerKm.Int64 != 215000 || got.SalePriceCents.Int64 != 650000 || got.CurrentOdometerKm != 215000 {
		t.Fatalf("sold: %+v", got)
	}
	readings, err := s.Readings(ctx, v.ID, "", "", false)
	if err != nil || len(readings) != 2 || readings[0].OdometerKm != 215000 || readings[0].ReadingDate != "2026-10-30" || readings[0].Source != SourceQuickUpdate {
		t.Fatalf("readings: %+v %v", readings, err)
	}

	// Correction with the same odometer adds no reading; KeepPrice keeps it.
	got, err = s.MarkSold(ctx, v.ID, SaleInput{SoldOn: "2026-10-29", OdometerKm: i64(215000), PriceCents: i64(1), KeepPrice: true})
	if err != nil || got.SoldOn.String != "2026-10-29" || got.SalePriceCents.Int64 != 650000 {
		t.Fatalf("correction: %+v %v", got, err)
	}
	if readings, _ := s.Readings(ctx, v.ID, "", "", false); len(readings) != 2 {
		t.Fatalf("correction added a reading: %+v", readings)
	}

	got, err = s.SetArchived(ctx, v.ID, false)
	if err != nil || got.ArchivedAt.Valid || got.SoldOn.Valid || got.SoldOdometerKm.Valid || got.SalePriceCents.Valid || got.CurrentOdometerKm != 215000 {
		t.Fatalf("unarchive: %+v %v", got, err)
	}
}

func TestMarkSoldWithoutOdometer(t *testing.T) {
	s, ctx := newService(t)
	v, err := s.Create(ctx, Profile{Make: "Kubota", Model: "B1610", NoOdometer: true, InitialMeter: &MeterInput{Name: "Engine hours", HoursTenths: 12504}}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.MarkSold(ctx, v.ID, SaleInput{SoldOn: "2026-10-30"})
	if err != nil || !got.ArchivedAt.Valid || got.SoldOn.String != "2026-10-30" || got.SoldOdometerKm.Valid || got.SalePriceCents.Valid {
		t.Fatalf("sold: %+v %v", got, err)
	}
}
