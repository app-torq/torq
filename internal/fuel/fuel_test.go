package fuel

import (
	"context"
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/testutil"
	"github.com/app-torq/torq/internal/vehicles"
)

func setup(t *testing.T) (*Service, int64, context.Context) {
	t.Helper()
	ctx := context.Background()
	d := testutil.NewDB(t)
	clk := testutil.FixedClock(t, "2026-10-30")
	veh := &vehicles.Service{DB: d, Clock: clk}
	v, err := veh.Create(ctx, vehicles.Profile{Make: "VW", Model: "Golf"}, 50000, 0)
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{DB: d, Clock: clk, Vehicles: veh}
	if err := s.SetLogging(ctx, v.ID, true); err != nil {
		t.Fatal(err)
	}
	return s, v.ID, ctx
}

func i64(v int64) *int64     { return &v }
func f64(v float64) *float64 { return &v }

func code(t *testing.T, err error) string {
	t.Helper()
	e, ok := apperr.As(err)
	if !ok {
		t.Fatalf("want apperr.Error, got %v", err)
	}
	return e.Code
}

func fields(t *testing.T, err error) map[string]string {
	t.Helper()
	e, ok := apperr.As(err)
	if !ok || e.Code != "validation.failed" {
		t.Fatalf("want validation.failed, got %v", err)
	}
	return e.Fields
}

func odometer(t *testing.T, s *Service, ctx context.Context, vid int64) int64 {
	t.Helper()
	v, err := s.Vehicles.Get(ctx, vid)
	if err != nil {
		t.Fatal(err)
	}
	return v.CurrentOdometerKm
}

func fuelReadings(t *testing.T, s *Service, ctx context.Context, vid int64) []store.ListOdometerReadingsRow {
	t.Helper()
	rs, err := s.Vehicles.Readings(ctx, vid, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	var out []store.ListOdometerReadingsRow
	for _, r := range rs {
		if r.Source == vehicles.SourceFuelFillUp {
			out = append(out, r)
		}
	}
	return out
}

func TestCreateRaisesOdometerAndLinksReading(t *testing.T) {
	s, vid, ctx := setup(t)
	f, err := s.Create(ctx, Input{VehicleID: vid, FillDate: "2026-10-20", OdometerKm: i64(50500), VolumeMl: 42150,
		PricePerLCents: f64(179.9), FullTank: true, Notes: "  Aral  "}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if f.VehicleID != vid || f.Notes != "Aral" || f.FullTank != 1 || f.MissedPrevious != 0 || f.EconomyDistanceKm != nil {
		t.Fatalf("created: %+v", f)
	}
	if got := odometer(t, s, ctx, vid); got != 50500 {
		t.Fatalf("odometer = %d, want 50500", got)
	}
	rs := fuelReadings(t, s, ctx, vid)
	if len(rs) != 1 || rs[0].FuelFillUpID.Int64 != f.ID || rs[0].OdometerKm != 50500 || rs[0].ReadingDate != "2026-10-20" {
		t.Fatalf("readings: %+v", rs)
	}

	// The reading belongs to the fill-up and can't be corrected on its own.
	if _, err := s.Vehicles.CorrectReading(ctx, vid, rs[0].ID, vehicles.ReadingCorrection{Value: i64(50600)}); code(t, err) != "odometer.reading_linked" {
		t.Fatalf("correcting a fill-up reading: %v", err)
	}
	if _, err := s.Vehicles.DeleteReading(ctx, vid, rs[0].ID, false); code(t, err) != "odometer.reading_linked" {
		t.Fatalf("deleting a fill-up reading: %v", err)
	}

	// A lower odometer doesn't lower the vehicle's.
	if _, err := s.Create(ctx, Input{VehicleID: vid, FillDate: "2026-10-01", OdometerKm: i64(50100), VolumeMl: 30000, FullTank: true}, 0); err != nil {
		t.Fatal(err)
	}
	if got := odometer(t, s, ctx, vid); got != 50500 {
		t.Fatalf("odometer after lower fill-up = %d", got)
	}

	// Without an odometer there is no reading.
	if _, err := s.Create(ctx, Input{VehicleID: vid, FillDate: "2026-10-25", VolumeMl: 10000}, 0); err != nil {
		t.Fatal(err)
	}
	if rs := fuelReadings(t, s, ctx, vid); len(rs) != 2 {
		t.Fatalf("readings after fill-up without odometer: %d", len(rs))
	}
}

func TestReplaceRelinksReadingAndDeleteRemovesIt(t *testing.T) {
	s, vid, ctx := setup(t)
	f, err := s.Create(ctx, Input{VehicleID: vid, FillDate: "2026-10-20", OdometerKm: i64(50500), VolumeMl: 40000, FullTank: true}, 0)
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.Vehicles.Create(ctx, vehicles.Profile{Make: "BMW", Model: "E46"}, 1000, 0)
	if err != nil {
		t.Fatal(err)
	}

	// Replace moves the reading; a vehicle ID in the input is ignored.
	f, err = s.Replace(ctx, f.ID, Input{VehicleID: other.ID, FillDate: "2026-10-21", OdometerKm: i64(50800), VolumeMl: 41000, FullTank: true})
	if err != nil {
		t.Fatal(err)
	}
	if f.VehicleID != vid || f.FillDate != "2026-10-21" || f.VolumeMl != 41000 {
		t.Fatalf("replaced: %+v", f)
	}
	rs := fuelReadings(t, s, ctx, vid)
	if len(rs) != 1 || rs[0].OdometerKm != 50800 || rs[0].ReadingDate != "2026-10-21" || rs[0].FuelFillUpID.Int64 != f.ID {
		t.Fatalf("readings after replace: %+v", rs)
	}
	if got := odometer(t, s, ctx, vid); got != 50800 {
		t.Fatalf("odometer after replace = %d", got)
	}

	// Removing the odometer removes the reading.
	if _, err := s.Replace(ctx, f.ID, Input{FillDate: "2026-10-21", VolumeMl: 41000, FullTank: true}); err != nil {
		t.Fatal(err)
	}
	if rs := fuelReadings(t, s, ctx, vid); len(rs) != 0 {
		t.Fatalf("readings after dropping the odometer: %+v", rs)
	}
	if _, err := s.Replace(ctx, f.ID, Input{FillDate: "2026-10-21", OdometerKm: i64(50900), VolumeMl: 41000, FullTank: true}); err != nil {
		t.Fatal(err)
	}

	got, err := s.Delete(ctx, f.ID)
	if err != nil || got != vid {
		t.Fatalf("delete: %d %v", got, err)
	}
	if rs := fuelReadings(t, s, ctx, vid); len(rs) != 0 {
		t.Fatalf("readings after delete: %+v", rs)
	}
	if got := odometer(t, s, ctx, vid); got != 50900 {
		t.Fatalf("odometer after delete = %d, must not be lowered", got)
	}
	if _, err := s.Get(ctx, f.ID); code(t, err) != "not_found" {
		t.Fatalf("get after delete: %v", err)
	}
	if _, err := s.Delete(ctx, f.ID); code(t, err) != "not_found" {
		t.Fatalf("second delete: %v", err)
	}
}

func TestLoggingOff(t *testing.T) {
	s, vid, ctx := setup(t)
	f, err := s.Create(ctx, Input{VehicleID: vid, FillDate: "2026-10-20", VolumeMl: 40000, FullTank: true}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetLogging(ctx, vid, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, Input{VehicleID: vid, FillDate: "2026-10-20", VolumeMl: 1000}, 0); code(t, err) != CodeLoggingOff {
		t.Fatalf("create while off: %v", err)
	}
	if _, err := s.Replace(ctx, f.ID, Input{FillDate: "2026-10-20", VolumeMl: 1000}); code(t, err) != CodeLoggingOff {
		t.Fatalf("replace while off: %v", err)
	}
	if _, err := s.Delete(ctx, f.ID); code(t, err) != CodeLoggingOff {
		t.Fatalf("delete while off: %v", err)
	}
	// Fill-ups are kept and still listed.
	list, sum, err := s.List(ctx, vid)
	if err != nil || len(list) != 1 || sum.Count != 1 {
		t.Fatalf("list while off: %+v %+v %v", list, sum, err)
	}
	if err := s.SetLogging(ctx, 999999, true); code(t, err) != "not_found" {
		t.Fatalf("switch unknown vehicle: %v", err)
	}
}

func TestPriceAndTotal(t *testing.T) {
	s, vid, ctx := setup(t)
	create := func(in Input) FillUp {
		t.Helper()
		in.VehicleID, in.FillDate = vid, "2026-10-20"
		f, err := s.Create(ctx, in, 0)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}

	// Price only: total = round(179.9 × 42.15) = round(7582.785).
	f := create(Input{VolumeMl: 42150, PricePerLCents: f64(179.9)})
	if f.TotalCostCents.Int64 != 7583 || f.PricePerLCents.Float64 != 179.9 {
		t.Fatalf("price only: %+v", f)
	}
	// Exact half rounds away from zero.
	if f := create(Input{VolumeMl: 1000, PricePerLCents: f64(0.5)}); f.TotalCostCents.Int64 != 1 {
		t.Fatalf("half cent: %+v", f.TotalCostCents)
	}
	// Total only: price derived.
	f = create(Input{VolumeMl: 40000, TotalCostCents: i64(7000)})
	if f.PricePerLCents.Float64 != 175 || f.TotalCostCents.Int64 != 7000 {
		t.Fatalf("total only: %+v", f)
	}
	// Both: stored as given.
	f = create(Input{VolumeMl: 40000, PricePerLCents: f64(180), TotalCostCents: i64(7100)})
	if f.PricePerLCents.Float64 != 180 || f.TotalCostCents.Int64 != 7100 {
		t.Fatalf("both: %+v", f)
	}
	// Neither: no cost.
	f = create(Input{VolumeMl: 40000})
	if f.PricePerLCents.Valid || f.TotalCostCents.Valid {
		t.Fatalf("neither: %+v", f)
	}

	if got := TotalFromPrice(199.9, 1500); got != 300 {
		t.Fatalf("TotalFromPrice(199.9, 1500) = %d", got)
	}
}

func TestValidation(t *testing.T) {
	s, vid, ctx := setup(t)
	cases := []struct {
		in    Input
		field string
		code  string
	}{
		{Input{VolumeMl: 1000}, "fill_date", "validation.required"},
		{Input{FillDate: "2026-13-01", VolumeMl: 1000}, "fill_date", "validation.date"},
		{Input{FillDate: "2026-10-31", VolumeMl: 1000}, "fill_date", "validation.future_date"},
		{Input{FillDate: "2026-10-01"}, "volume_ml", "validation.positive"},
		{Input{FillDate: "2026-10-01", VolumeMl: -5}, "volume_ml", "validation.positive"},
		{Input{FillDate: "2026-10-01", VolumeMl: MaxVolumeMl + 1}, "volume_ml", "validation.range"},
		{Input{FillDate: "2026-10-01", VolumeMl: 1000, OdometerKm: i64(-1)}, "odometer_km", "validation.non_negative"},
		{Input{FillDate: "2026-10-01", VolumeMl: 1000, PricePerLCents: f64(-1)}, "price_per_l_cents", "validation.non_negative"},
		{Input{FillDate: "2026-10-01", VolumeMl: 1000, PricePerLCents: f64(MaxPricePerLCents + 1)}, "price_per_l_cents", "validation.range"},
		{Input{FillDate: "2026-10-01", VolumeMl: 1000, TotalCostCents: i64(-1)}, "total_cost_cents", "validation.non_negative"},
		{Input{FillDate: "2026-10-01", VolumeMl: 1000, TotalCostCents: i64(MaxTotalCostCents + 1)}, "total_cost_cents", "validation.range"},
		{Input{FillDate: "2026-10-01", VolumeMl: 1000, Notes: strings.Repeat("x", MaxNotesLength+1)}, "notes", "validation.length"},
		// Derived values out of range.
		{Input{FillDate: "2026-10-01", VolumeMl: MaxVolumeMl, PricePerLCents: f64(MaxPricePerLCents)}, "price_per_l_cents", "validation.range"},
		{Input{FillDate: "2026-10-01", VolumeMl: 1, TotalCostCents: i64(1000)}, "total_cost_cents", "validation.range"},
	}
	for _, tc := range cases {
		tc.in.VehicleID = vid
		_, err := s.Create(ctx, tc.in, 0)
		if got := fields(t, err)[tc.field]; got != tc.code {
			t.Errorf("%+v: %s = %q, want %q", tc.in, tc.field, got, tc.code)
		}
	}
	if _, err := s.Create(ctx, Input{VehicleID: vid, FillDate: "2026-10-01", VolumeMl: MaxVolumeMl, Notes: strings.Repeat("ü", MaxNotesLength)}, 0); err != nil {
		t.Fatalf("values at the limits: %v", err)
	}
}

func TestListEconomy(t *testing.T) {
	s, vid, ctx := setup(t)
	for _, in := range []Input{
		{FillDate: "2026-10-01", OdometerKm: i64(50000), VolumeMl: 40000, FullTank: true, TotalCostCents: i64(7000)},
		{FillDate: "2026-10-05", OdometerKm: i64(50200), VolumeMl: 20000, TotalCostCents: i64(3500)},
		{FillDate: "2026-10-10", OdometerKm: i64(50500), VolumeMl: 15000, FullTank: true},
	} {
		in.VehicleID = vid
		if _, err := s.Create(ctx, in, 0); err != nil {
			t.Fatal(err)
		}
	}
	list, sum, err := s.List(ctx, vid)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || list[0].FillDate != "2026-10-10" || list[2].FillDate != "2026-10-01" {
		t.Fatalf("order: %+v", list)
	}
	if list[0].EconomyDistanceKm == nil || *list[0].EconomyDistanceKm != 500 || *list[0].EconomyVolumeMl != 35000 ||
		list[1].EconomyDistanceKm != nil || list[2].EconomyDistanceKm != nil {
		t.Fatalf("economy: %+v", list)
	}
	if sum != (Summary{Count: 3, TotalVolumeMl: 75000, TotalCostCents: 10500, MeasuredDistanceKm: 500, MeasuredVolumeMl: 35000}) {
		t.Fatalf("summary: %+v", sum)
	}
	got, err := s.Get(ctx, list[0].ID)
	if err != nil || got.EconomyVolumeMl == nil || *got.EconomyVolumeMl != 35000 {
		t.Fatalf("get with economy: %+v %v", got, err)
	}
	if _, _, err := s.List(ctx, 999999); code(t, err) != "not_found" {
		t.Fatalf("list unknown vehicle: %v", err)
	}
}

func TestHourMeterVehicleHasNoOdometerOrEconomy(t *testing.T) {
	s, _, ctx := setup(t)
	v, err := s.Vehicles.Create(ctx, vehicles.Profile{Make: "Kubota", Model: "B2650", NoOdometer: true,
		InitialMeter: &vehicles.MeterInput{Name: "Engine", HoursTenths: 100}}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetLogging(ctx, v.ID, true); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"2026-10-01", "2026-10-10"} {
		if _, err := s.Create(ctx, Input{VehicleID: v.ID, FillDate: d, OdometerKm: i64(500), VolumeMl: 20000, FullTank: true}, 0); err != nil {
			t.Fatal(err)
		}
	}
	list, sum, err := s.List(ctx, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range list {
		if f.OdometerKm.Valid || f.EconomyDistanceKm != nil {
			t.Fatalf("hour meter vehicle fill-up: %+v", f)
		}
	}
	if sum.Count != 2 || sum.MeasuredDistanceKm != 0 {
		t.Fatalf("summary: %+v", sum)
	}
}
