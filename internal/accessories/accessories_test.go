package accessories

import (
	"context"
	"testing"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/testutil"
	"github.com/app-torq/torq/internal/vehicles"
)

func setup(t *testing.T) (*Service, int64, context.Context) {
	t.Helper()
	d := testutil.NewDB(t)
	clk := testutil.FixedClock(t, "2026-10-30")
	veh := &vehicles.Service{DB: d, Clock: clk}
	v, err := veh.Create(context.Background(), vehicles.Profile{Make: "Land Rover", Model: "Defender"}, 84000, 0)
	if err != nil {
		t.Fatal(err)
	}
	return &Service{DB: d, Clock: clk, Vehicles: veh}, v.ID, context.Background()
}

func i64(v int64) *int64   { return &v }
func str(v string) *string { return &v }

func fields(t *testing.T, err error) map[string]string {
	t.Helper()
	e, ok := apperr.As(err)
	if !ok {
		t.Fatalf("want validation error, got %v", err)
	}
	return e.Fields
}

func TestCreateReplaceDelete(t *testing.T) {
	s, vid, ctx := setup(t)
	a, err := s.Create(ctx, vid, Input{
		Name: "  Anhängerkupplung ", Manufacturer: "Westfalia", PartNumber: "305-123", InstalledOn: "2026-03-15",
		PurchasedOn: str("2026-03-01"), WarrantyUntil: str("2028-03-15"), InstalledOdometerKm: i64(84000),
		PartCostCents: i64(45000), InstallationCostCents: i64(20000), RemovedOn: str(""),
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if a.Name != "Anhängerkupplung" || a.TotalCents() != 65000 || a.RemovedOn.Valid || a.WarrantyExpired("2026-10-30") {
		t.Fatalf("created %+v", a)
	}
	if !a.WarrantyExpired("2028-03-16") {
		t.Fatal("warranty not expired after its end")
	}
	a, err = s.Replace(ctx, a.ID, Input{Name: "Tow bar", InstalledOn: "2026-03-15", RemovedOn: str("2026-10-01")})
	if err != nil || a.Name != "Tow bar" || a.RemovedOn.String != "2026-10-01" || a.PartCostCents.Valid || a.TotalCents() != 0 {
		t.Fatalf("replaced %+v %v", a, err)
	}
	list, err := s.List(ctx, vid)
	if err != nil || len(list) != 1 {
		t.Fatalf("list %v %v", list, err)
	}
	if err := s.Delete(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, a.ID); err == nil {
		t.Fatal("deleted accessory still found")
	}
}

func TestValidation(t *testing.T) {
	s, vid, ctx := setup(t)
	_, err := s.Create(ctx, vid, Input{
		Name: " ", InstalledOn: "2026-11-01", PurchasedOn: str("2026-13-01"), RemovedOn: str("2026-12-01"),
		WarrantyUntil: str("soon"), InstalledOdometerKm: i64(-1), PartCostCents: i64(-5),
		InstalledHours: &vehicles.HoursReading{MeterID: 99, HoursTenths: 10},
	}, 0)
	want := map[string]string{
		"name": "validation.required", "installed_on": "validation.future_date", "purchased_on": "validation.date",
		"removed_on": "validation.future_date", "warranty_until": "validation.date", "installed_odometer_km": "validation.non_negative",
		"part_cost_cents": "validation.non_negative", "installed_hours": "validation.invalid_choice",
	}
	got := fields(t, err)
	for f, code := range want {
		if got[f] != code {
			t.Errorf("%s: %q, want %q (all %v)", f, got[f], code, got)
		}
	}

	_, err = s.Create(ctx, vid, Input{Name: "Winch", InstalledOn: "2026-05-01", PurchasedOn: str("2026-06-01"), RemovedOn: str("2026-04-01")}, 0)
	got = fields(t, err)
	if got["purchased_on"] != "validation.range" || got["removed_on"] != "validation.range" {
		t.Fatalf("date order %v", got)
	}
	if got := fields(t, func() error { _, err := s.Create(ctx, vid, Input{Name: "Winch"}, 0); return err }()); got["installed_on"] != "validation.required" {
		t.Fatalf("missing installation date %v", got)
	}
	// The warranty end may lie in the future.
	if _, err := s.Create(ctx, vid, Input{Name: "Winch", InstalledOn: "2026-05-01", WarrantyUntil: str("2030-01-01")}, 0); err != nil {
		t.Fatal(err)
	}
}

func TestHoursOnlyVehicle(t *testing.T) {
	s, _, ctx := setup(t)
	v, err := s.Vehicles.Create(ctx, vehicles.Profile{Make: "Yamaha", Model: "Outboard", NoOdometer: true,
		InitialMeter: &vehicles.MeterInput{Name: "Engine", HoursTenths: 1200}}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	meters, err := s.Vehicles.Meters(ctx, []int64{v.ID})
	if err != nil || len(meters[v.ID]) != 1 {
		t.Fatalf("meters: %v %v", meters, err)
	}
	a, err := s.Create(ctx, v.ID, Input{Name: "Front loader", InstalledOn: "2026-05-01", InstalledOdometerKm: i64(500),
		InstalledHours: &vehicles.HoursReading{MeterID: meters[v.ID][0].ID, HoursTenths: 1150}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if a.InstalledOdometerKm.Valid || a.Hours() == nil || a.Hours().HoursTenths != 1150 {
		t.Fatalf("readings %+v", a)
	}
}
