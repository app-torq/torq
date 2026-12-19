package tyres

import (
	"context"
	"database/sql"
	"math"
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/testutil"
	"github.com/app-torq/torq/internal/vehicles"
)

func setup(t *testing.T) (*Service, int64, context.Context) {
	t.Helper()
	d := testutil.NewDB(t)
	clk := testutil.FixedClock(t, "2026-10-30")
	veh := &vehicles.Service{DB: d, Clock: clk}
	v, err := veh.Create(context.Background(), vehicles.Profile{Make: "BMW", Model: "330i"}, 50000, 0)
	if err != nil {
		t.Fatal(err)
	}
	return &Service{DB: d, Clock: clk, Vehicles: veh}, v.ID, context.Background()
}

func i64(v int64) *int64     { return &v }
func f64(v float64) *float64 { return &v }
func str(v string) *string   { return &v }

func fields(t *testing.T, err error) map[string]string {
	t.Helper()
	e, ok := apperr.As(err)
	if !ok {
		t.Fatalf("want apperr.Error, got %v", err)
	}
	if e.Code != "validation.failed" {
		t.Fatalf("want validation.failed, got %s (%+v)", e.Code, e)
	}
	return e.Fields
}

func TestSetCRUDAndValidation(t *testing.T) {
	s, vid, ctx := setup(t)

	// Create staggered set with valid DOT codes, purchase info, and whitespace trimming.
	set, err := s.CreateSet(ctx, vid, SetInput{
		Name:              "  Summer Performance  ",
		Season:            SeasonSummer,
		Brand:             " Michelin ",
		Model:             "Pilot Sport 5",
		SizeFront:         "225/40 R18",
		SizeRear:          "255/35 R18",
		DotFront:          " 1224 ",
		DotRear:           "5324",
		WheelDetails:      "BMW Style 791M 18\"",
		StorageLocation:   "Garage rack",
		PurchaseDate:      str("2025-04-01"),
		PurchaseCostCents: i64(120000),
		Notes:             "  balanced ",
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if set.Name != "Summer Performance" || set.Brand != "Michelin" || set.DotFront != "1224" || set.DotRear != "5324" ||
		set.SizeFront != "225/40 R18" || set.SizeRear != "255/35 R18" || set.Notes != "balanced" ||
		set.Mounted || set.DistanceKm == nil || *set.DistanceKm != 0 || set.TreadCount != 0 || set.LatestTread != nil {
		t.Fatalf("unexpected created set: %+v", set)
	}

	// GetSet matches CreateSet.
	got, err := s.GetSet(ctx, set.ID)
	if err != nil || got.Name != set.Name || got.PurchaseCostCents.Int64 != 120000 {
		t.Fatalf("GetSet: %+v %v", got, err)
	}

	// ReplaceSet updates fields and allows retiring when unmounted, then unretiring.
	set, err = s.ReplaceSet(ctx, set.ID, SetInput{
		Name:     "Summer Performance",
		Season:   SeasonAllSeason,
		DotFront: "0100",
		Retired:  true,
	})
	if err != nil || set.Retired != 1 || set.Season != SeasonAllSeason || set.DotFront != "0100" || set.PurchaseCostCents.Valid {
		t.Fatalf("ReplaceSet retire: %+v %v", set, err)
	}
	set, err = s.ReplaceSet(ctx, set.ID, SetInput{
		Name:    "Summer Performance",
		Season:  SeasonSummer,
		Retired: false,
	})
	if err != nil || set.Retired != 0 {
		t.Fatalf("ReplaceSet unretire: %+v %v", set, err)
	}

	// Validation: empty/too-long fields, invalid season, invalid DOTs, negative cost, bad dates.
	_, err = s.CreateSet(ctx, vid, SetInput{
		Name:              " ",
		Season:            "spring",
		DotFront:          "0022",
		DotRear:           "5422",
		PurchaseDate:      str("2026-13-01"),
		PurchaseCostCents: i64(-1),
	}, 0)
	f := fields(t, err)
	want := map[string]string{
		"name":                "validation.required",
		"season":              "validation.invalid_choice",
		"dot_front":           "tyres.dot_invalid",
		"dot_rear":            "tyres.dot_invalid",
		"purchase_date":       "validation.date",
		"purchase_cost_cents": "validation.non_negative",
	}
	for k, w := range want {
		if f[k] != w {
			t.Errorf("field %s = %q, want %q (all: %v)", k, f[k], w, f)
		}
	}

	// More DOT edge cases & length / future date checks.
	for _, badDOT := range []string{"abcd", "123", "12345", "24-22", "٢٤٢٢"} {
		_, err = s.CreateSet(ctx, vid, SetInput{Name: "X", Season: SeasonSummer, DotFront: badDOT}, 0)
		if gotF := fields(t, err); gotF["dot_front"] != "tyres.dot_invalid" {
			t.Errorf("dot %q -> %v, want tyres.dot_invalid", badDOT, gotF)
		}
	}
	_, err = s.CreateSet(ctx, vid, SetInput{
		Name:         strings.Repeat("x", 121),
		Season:       SeasonWinter,
		PurchaseDate: str("2026-11-01"),
	}, 0)
	f = fields(t, err)
	if f["name"] != "validation.length" || f["purchase_date"] != "validation.future_date" {
		t.Fatalf("length/future_date: %v", f)
	}

	// Mount set, then verify retiring while mounted is rejected.
	if _, err := s.CreateSwap(ctx, vid, SwapInput{MountedSetID: &set.ID, SwappedOn: "2026-04-01", OdometerKm: i64(50000)}, 0); err != nil {
		t.Fatal(err)
	}
	_, err = s.ReplaceSet(ctx, set.ID, SetInput{Name: "Summer Performance", Season: SeasonSummer, Retired: true})
	if f := fields(t, err); f["retired"] != "tyres.cannot_retire_mounted" {
		t.Fatalf("retire while mounted: %v", f)
	}
}

func TestSwapsAndMountedStateAndDelete(t *testing.T) {
	s, vid, ctx := setup(t)

	otherVeh, err := s.Vehicles.Create(ctx, vehicles.Profile{Make: "Audi", Model: "A4"}, 10000, 0)
	if err != nil {
		t.Fatal(err)
	}
	otherSet, err := s.CreateSet(ctx, otherVeh.ID, SetInput{Name: "Other", Season: SeasonSummer}, 0)
	if err != nil {
		t.Fatal(err)
	}

	setA, err := s.CreateSet(ctx, vid, SetInput{Name: "Summer A", Season: SeasonSummer}, 0)
	if err != nil {
		t.Fatal(err)
	}
	setB, err := s.CreateSet(ctx, vid, SetInput{Name: "Winter B", Season: SeasonWinter}, 0)
	if err != nil {
		t.Fatal(err)
	}
	retiredSet, err := s.CreateSet(ctx, vid, SetInput{Name: "Old C", Season: SeasonWinter, Retired: true}, 0)
	if err != nil {
		t.Fatal(err)
	}

	// Validation: empty swap, equal sets, retired set, set from another vehicle.
	_, err = s.CreateSwap(ctx, vid, SwapInput{SwappedOn: "2026-04-01"}, 0)
	if f := fields(t, err); f["mounted_set_id"] != "validation.required" {
		t.Fatalf("empty swap: %v", f)
	}
	_, err = s.CreateSwap(ctx, vid, SwapInput{MountedSetID: &setA.ID, UnmountedSetID: &setA.ID, SwappedOn: "2026-04-01"}, 0)
	if f := fields(t, err); f["unmounted_set_id"] != "validation.invalid_choice" {
		t.Fatalf("same set: %v", f)
	}
	_, err = s.CreateSwap(ctx, vid, SwapInput{MountedSetID: &retiredSet.ID, SwappedOn: "2026-04-01"}, 0)
	if f := fields(t, err); f["mounted_set_id"] != "tyres.cannot_mount_retired" {
		t.Fatalf("retired mount: %v", f)
	}
	_, err = s.CreateSwap(ctx, vid, SwapInput{MountedSetID: &otherSet.ID, SwappedOn: "2026-04-01"}, 0)
	if f := fields(t, err); f["mounted_set_id"] != "validation.invalid_choice" {
		t.Fatalf("other vehicle mount: %v", f)
	}

	// 1. Mount A onto empty vehicle.
	sw1, err := s.CreateSwap(ctx, vid, SwapInput{MountedSetID: &setA.ID, SwappedOn: "2026-04-01", OdometerKm: i64(50000)}, 0)
	if err != nil || sw1.UnmountedSetID.Valid || sw1.MountedSetName != "Summer A" {
		t.Fatalf("mount A: %+v %v", sw1, err)
	}

	// Mounting A again without unmounted_set_id is rejected.
	_, err = s.CreateSwap(ctx, vid, SwapInput{MountedSetID: &setA.ID, SwappedOn: "2026-04-15"}, 0)
	if f := fields(t, err); f["mounted_set_id"] != "tyres.already_mounted" {
		t.Fatalf("already mounted: %v", f)
	}

	// 2. Swap A -> B auto-unmounts A.
	sw2, err := s.CreateSwap(ctx, vid, SwapInput{MountedSetID: &setB.ID, SwappedOn: "2026-10-01", OdometerKm: i64(58000)}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !sw2.UnmountedSetID.Valid || sw2.UnmountedSetID.Int64 != setA.ID || sw2.UnmountedSetName != "Summer A" || sw2.MountedSetName != "Winter B" {
		t.Fatalf("auto-unmount A: %+v", sw2)
	}

	// Historical swap prior to latest swap does NOT auto-unmount latest mounted set B.
	swHist, err := s.CreateSwap(ctx, vid, SwapInput{MountedSetID: &setA.ID, SwappedOn: "2026-01-15", OdometerKm: i64(48000)}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if swHist.UnmountedSetID.Valid {
		t.Fatalf("historical swap should not auto-unmount future set: %+v", swHist)
	}
	// Delete the historical swap so timeline is back to [sw1, sw2].
	if err := s.DeleteSwap(ctx, swHist.ID); err != nil {
		t.Fatal(err)
	}

	// Verify B is mounted and A is unmounted.
	sets, err := s.ListSets(ctx, vid)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[int64]Set{}
	for _, st := range sets {
		byID[st.ID] = st
	}
	if byID[setA.ID].Mounted || !byID[setB.ID].Mounted {
		t.Fatalf("mounted state A=%v B=%v", byID[setA.ID].Mounted, byID[setB.ID].Mounted)
	}

	// 3. Edit sw2 to unmount-only B (clears mounted state).
	sw2Edited, err := s.ReplaceSwap(ctx, sw2.ID, SwapInput{
		UnmountedSetID: &setA.ID,
		SwappedOn:      "2026-10-02",
		OdometerKm:     i64(59000),
		Notes:          "jack stands",
	})
	if err != nil || sw2Edited.MountedSetID.Valid || sw2Edited.SwappedOn != "2026-10-02" {
		t.Fatalf("replace swap unmount-only: %+v %v", sw2Edited, err)
	}
	gotA, err := s.GetSet(ctx, setA.ID)
	if err != nil || gotA.Mounted || *gotA.DistanceKm != 9000 {
		t.Fatalf("after unmount-only A: %+v %v", gotA, err)
	}

	// Restore swap A -> B, then mount A back at 64000 (sw3), then delete mounted set A.
	if _, err := s.ReplaceSwap(ctx, sw2.ID, SwapInput{
		MountedSetID:   &setB.ID,
		UnmountedSetID: &setA.ID,
		SwappedOn:      "2026-10-01",
		OdometerKm:     i64(58000),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateSwap(ctx, vid, SwapInput{MountedSetID: &setA.ID, SwappedOn: "2026-10-15", OdometerKm: i64(64000)}, 0); err != nil {
		t.Fatal(err)
	}

	// Delete mounted set A:
	// - sw1 (mounted A, unmounted nil) becomes orphan -> deleted!
	// - sw2 (mounted B, unmounted A -> nil) -> kept!
	// - sw3 (mounted A -> nil, unmounted B) -> kept!
	if err := s.DeleteSet(ctx, setA.ID); err != nil {
		t.Fatal(err)
	}
	swaps, err := s.ListSwaps(ctx, vid)
	if err != nil {
		t.Fatal(err)
	}
	if len(swaps) != 2 {
		t.Fatalf("want 2 remaining swaps after deleting A, got %d: %+v", len(swaps), swaps)
	}
	gotB, err := s.GetSet(ctx, setB.ID)
	if err != nil || gotB.Mounted || *gotB.DistanceKm != 6000 {
		t.Fatalf("after deleting A, B = %+v (dist=%v) err=%v", gotB, gotB.DistanceKm, err)
	}
}

func TestDistanceCalculationAndNegativeIntervals(t *testing.T) {
	s, vid, ctx := setup(t)

	setA, err := s.CreateSet(ctx, vid, SetInput{Name: "Summer", Season: SeasonSummer}, 0)
	if err != nil {
		t.Fatal(err)
	}
	setB, err := s.CreateSet(ctx, vid, SetInput{Name: "Winter", Season: SeasonWinter}, 0)
	if err != nil {
		t.Fatal(err)
	}

	// Spec US2 Scenario 4: A mounted 50,000 -> 58,000 (8,000), B mounted 58,000 -> 64,000 (6,000),
	// A mounted again 64,000 -> current vehicle odometer 67,000 (+3,000 = 11,000 total).
	if _, err := s.CreateSwap(ctx, vid, SwapInput{MountedSetID: &setA.ID, SwappedOn: "2026-04-01", OdometerKm: i64(50000)}, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateSwap(ctx, vid, SwapInput{MountedSetID: &setB.ID, SwappedOn: "2026-06-01", OdometerKm: i64(58000)}, 0); err != nil {
		t.Fatal(err)
	}
	sw3, err := s.CreateSwap(ctx, vid, SwapInput{MountedSetID: &setA.ID, SwappedOn: "2026-09-01", OdometerKm: i64(64000)}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Vehicles.QuickUpdate(ctx, vid, vehicles.QuickUpdateInput{OdometerKm: 67000, ReadingDate: "2026-10-30"}); err != nil {
		t.Fatal(err)
	}

	gotA, err := s.GetSet(ctx, setA.ID)
	if err != nil || gotA.DistanceKm == nil || *gotA.DistanceKm != 11000 || !gotA.Mounted {
		t.Fatalf("set A want 11000 km mounted, got %+v (dist=%v) err=%v", gotA, gotA.DistanceKm, err)
	}
	gotB, err := s.GetSet(ctx, setB.ID)
	if err != nil || gotB.DistanceKm == nil || *gotB.DistanceKm != 6000 || gotB.Mounted {
		t.Fatalf("set B want 6000 km unmounted, got %+v (dist=%v) err=%v", gotB, gotB.DistanceKm, err)
	}

	// Negative odometer interval on sw3 (e.g. typo 55,000 < 58,000): B's stint clamped to 0,
	// A's second stint runs 55,000 -> 67,000 (+12,000 -> 20,000 total).
	if _, err := s.ReplaceSwap(ctx, sw3.ID, SwapInput{
		MountedSetID:   &setA.ID,
		UnmountedSetID: &setB.ID,
		SwappedOn:      "2026-09-01",
		OdometerKm:     i64(55000),
	}); err != nil {
		t.Fatal(err)
	}
	gotA, _ = s.GetSet(ctx, setA.ID)
	gotB, _ = s.GetSet(ctx, setB.ID)
	if *gotA.DistanceKm != 20000 || *gotB.DistanceKm != 0 {
		t.Fatalf("negative interval clamping: A=%d B=%d", *gotA.DistanceKm, *gotB.DistanceKm)
	}
}

func TestHoursOnlyVehicle(t *testing.T) {
	s, _, ctx := setup(t)
	v, err := s.Vehicles.Create(ctx, vehicles.Profile{
		Make: "Kubota", Model: "BX2380", NoOdometer: true,
		InitialMeter: &vehicles.MeterInput{Name: "Engine", HoursTenths: 1200},
	}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	meters, err := s.Vehicles.Meters(ctx, []int64{v.ID})
	if err != nil || len(meters[v.ID]) != 1 {
		t.Fatalf("meters: %v %v", meters, err)
	}
	meterID := meters[v.ID][0].ID

	set, err := s.CreateSet(ctx, v.ID, SetInput{Name: "Turf Tyres", Season: SeasonOther}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if set.DistanceKm != nil {
		t.Fatalf("hours-only vehicle must have nil DistanceKm, got %v", *set.DistanceKm)
	}

	// OdometerKm is cleared; valid hours reading is stored.
	sw, err := s.CreateSwap(ctx, v.ID, SwapInput{
		MountedSetID: &set.ID,
		SwappedOn:    "2026-05-01",
		OdometerKm:   i64(500),
		HourMeterID:  &meterID,
		Hours:        f64(125.5),
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if sw.OdometerKm.Valid || sw.Hours() == nil || *sw.Hours() != 125.5 {
		t.Fatalf("hours-only swap: %+v (hours=%v)", sw, sw.Hours())
	}

	tm, err := s.CreateTread(ctx, set.ID, TreadInput{
		MeasuredOn:  "2026-06-01",
		OdometerKm:  i64(999),
		HourMeterID: &meterID,
		Hours:       f64(140.0),
		FrontLeftMM: f64(12.0),
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if tm.OdometerKm.Valid || tm.Hours() == nil || *tm.Hours() != 140.0 {
		t.Fatalf("hours-only tread: %+v (hours=%v)", tm, tm.Hours())
	}

	// Invalid hour meter ID or missing pair rejected.
	_, err = s.CreateSwap(ctx, v.ID, SwapInput{
		MountedSetID: &set.ID,
		SwappedOn:    "2026-06-01",
		HourMeterID:  i64(99999),
		Hours:        f64(150),
	}, 0)
	if f := fields(t, err); f["hour_meter_id"] != "validation.invalid_choice" {
		t.Fatalf("bad hour meter: %v", f)
	}
}

func TestTreadMeasurements(t *testing.T) {
	s, vid, ctx := setup(t)
	carSet, err := s.CreateSet(ctx, vid, SetInput{Name: "Car Set", Season: SeasonSummer}, 0)
	if err != nil {
		t.Fatal(err)
	}

	// Motorcycle vehicle + set.
	moto, err := s.Vehicles.Create(ctx, vehicles.Profile{
		Make: "Ducati", Model: "Monster", VehicleType: vehicles.TypeMotorcycle,
	}, 5000, 0)
	if err != nil {
		t.Fatal(err)
	}
	motoSet, err := s.CreateSet(ctx, moto.ID, SetInput{Name: "Moto Set", Season: SeasonSummer}, 0)
	if err != nil {
		t.Fatal(err)
	}

	// Empty tread measurement rejected with appropriate field.
	_, err = s.CreateTread(ctx, carSet.ID, TreadInput{MeasuredOn: "2026-05-01"}, 0)
	if f := fields(t, err); f["front_left_mm"] != "validation.required" {
		t.Fatalf("car empty tread: %v", f)
	}
	_, err = s.CreateTread(ctx, motoSet.ID, TreadInput{MeasuredOn: "2026-05-01"}, 0)
	if f := fields(t, err); f["front_mm"] != "validation.required" {
		t.Fatalf("moto empty tread: %v", f)
	}

	// Out-of-range tread depths rejected.
	_, err = s.CreateTread(ctx, carSet.ID, TreadInput{
		MeasuredOn:   "2026-05-01",
		FrontLeftMM:  f64(-0.1),
		FrontRightMM: f64(50.1),
		RearLeftMM:   f64(math.NaN()),
		RearRightMM:  f64(math.Inf(1)),
	}, 0)
	f := fields(t, err)
	for _, field := range []string{"front_left_mm", "front_right_mm", "rear_left_mm", "rear_right_mm"} {
		if f[field] != "validation.range" {
			t.Errorf("%s = %q, want validation.range (all: %v)", field, f[field], f)
		}
	}

	// Car measurements on two dates.
	t1, err := s.CreateTread(ctx, carSet.ID, TreadInput{
		MeasuredOn:   "2026-04-01",
		OdometerKm:   i64(50000),
		FrontLeftMM:  f64(7.2),
		FrontRightMM: f64(7.0),
		RearLeftMM:   f64(7.5),
		RearRightMM:  f64(7.4),
	}, 0)
	if err != nil || t1.VehicleID != vid || *t1.MinDepthMM() != 7.0 {
		t.Fatalf("t1: %+v %v", t1, err)
	}
	t2, err := s.CreateTread(ctx, carSet.ID, TreadInput{
		MeasuredOn:   "2026-09-01",
		OdometerKm:   i64(58000),
		FrontLeftMM:  f64(4.8),
		FrontRightMM: f64(4.5),
		RearLeftMM:   f64(5.2),
		RearRightMM:  f64(5.1),
	}, 0)
	if err != nil {
		t.Fatal(err)
	}

	// Motorcycle measurement.
	mt1, err := s.CreateTread(ctx, motoSet.ID, TreadInput{
		MeasuredOn: "2026-08-01",
		FrontMM:    f64(4.1),
		RearMM:     f64(2.8),
	}, 0)
	if err != nil || mt1.VehicleID != moto.ID || *mt1.MinDepthMM() != 2.8 {
		t.Fatalf("mt1: %+v %v", mt1, err)
	}

	// LatestTread & TreadCount on GetSet and ListSets.
	gotSet, err := s.GetSet(ctx, carSet.ID)
	if err != nil || gotSet.TreadCount != 2 || gotSet.LatestTread == nil || gotSet.LatestTread.ID != t2.ID {
		t.Fatalf("GetSet latest tread: %+v %v", gotSet, err)
	}
	list, err := s.ListSets(ctx, vid)
	if err != nil || len(list) != 1 || list[0].TreadCount != 2 || list[0].LatestTread.ID != t2.ID {
		t.Fatalf("ListSets latest tread: %+v %v", list, err)
	}

	// ReplaceTread updates latest tread.
	t2Updated, err := s.ReplaceTread(ctx, t2.ID, TreadInput{
		MeasuredOn:  "2026-09-01",
		FrontLeftMM: f64(3.9),
	})
	if err != nil || *t2Updated.MinDepthMM() != 3.9 || t2Updated.FrontRightMm.Valid {
		t.Fatalf("ReplaceTread: %+v %v", t2Updated, err)
	}

	// DeleteTread falls back to t1 as latest.
	if err := s.DeleteTread(ctx, t2.ID); err != nil {
		t.Fatal(err)
	}
	gotSet, err = s.GetSet(ctx, carSet.ID)
	if err != nil || gotSet.TreadCount != 1 || gotSet.LatestTread == nil || gotSet.LatestTread.ID != t1.ID {
		t.Fatalf("after DeleteTread: %+v %v", gotSet, err)
	}

	// ListTread & ListTreadForVehicle.
	bySet, err := s.ListTread(ctx, carSet.ID)
	if err != nil || len(bySet) != 1 || bySet[0].ID != t1.ID {
		t.Fatalf("ListTread: %+v %v", bySet, err)
	}
	byVeh, err := s.ListTreadForVehicle(ctx, vid)
	if err != nil || len(byVeh) != 1 || byVeh[0].ID != t1.ID {
		t.Fatalf("ListTreadForVehicle: %+v %v", byVeh, err)
	}
}

// Tyre sets record a wheels cost next to the tyres cost (#146).
func TestSetWheelsCost(t *testing.T) {
	s, vid, ctx := setup(t)

	set, err := s.CreateSet(ctx, vid, SetInput{Name: "Winter", Season: SeasonWinter, PurchaseCostCents: i64(60000), WheelsCostCents: i64(40000)}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if set.WheelsCostCents.Int64 != 40000 || set.TotalCents() != 100000 {
		t.Fatalf("created: wheels %+v total %d", set.WheelsCostCents, set.TotalCents())
	}
	got, err := s.GetSet(ctx, set.ID)
	if err != nil || got.WheelsCostCents.Int64 != 40000 || got.PurchaseCostCents.Int64 != 60000 {
		t.Fatalf("GetSet: %+v %v", got, err)
	}

	set, err = s.ReplaceSet(ctx, set.ID, SetInput{Name: "Winter", Season: SeasonWinter, WheelsCostCents: i64(35000)})
	if err != nil {
		t.Fatal(err)
	}
	if set.PurchaseCostCents.Valid || set.WheelsCostCents.Int64 != 35000 || set.TotalCents() != 35000 {
		t.Fatalf("replaced: %+v", set.TyreSet)
	}
	set, err = s.ReplaceSet(ctx, set.ID, SetInput{Name: "Winter", Season: SeasonWinter})
	if err != nil || set.WheelsCostCents.Valid || set.TotalCents() != 0 {
		t.Fatalf("cleared: %+v %v", set.TyreSet, err)
	}

	_, err = s.CreateSet(ctx, vid, SetInput{Name: "Bad", Season: SeasonWinter, WheelsCostCents: i64(-1)}, 0)
	if f := fields(t, err); f["wheels_cost_cents"] != "validation.non_negative" {
		t.Fatalf("fields %v", f)
	}
}

// A swap may link a service log entry of the same vehicle (#146).
func TestSwapServiceLogLink(t *testing.T) {
	s, vid, ctx := setup(t)
	w := store.New(s.DB.Writer)
	entry, err := w.CreateServiceLog(ctx, store.CreateServiceLogParams{VehicleID: vid, ServiceDate: "2026-10-01", CreatedAt: "x", UpdatedAt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.Vehicles.Create(ctx, vehicles.Profile{Make: "VW", Model: "Golf"}, 1000, 0)
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := w.CreateServiceLog(ctx, store.CreateServiceLogParams{VehicleID: other.ID, ServiceDate: "2026-10-01", CreatedAt: "x", UpdatedAt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	set, err := s.CreateSet(ctx, vid, SetInput{Name: "Winter", Season: SeasonWinter}, 0)
	if err != nil {
		t.Fatal(err)
	}

	for _, bad := range []int64{foreign.ID, 9999} {
		_, err := s.CreateSwap(ctx, vid, SwapInput{MountedSetID: i64(set.ID), SwappedOn: "2026-10-01", ServiceLogID: i64(bad)}, 0)
		if f := fields(t, err); f["service_log_id"] != "validation.invalid_choice" {
			t.Fatalf("service log %d: fields %v", bad, f)
		}
	}

	sw, err := s.CreateSwap(ctx, vid, SwapInput{MountedSetID: i64(set.ID), SwappedOn: "2026-10-01", ServiceLogID: i64(entry.ID)}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if sw.ServiceLogID.Int64 != entry.ID {
		t.Fatalf("created swap: %+v", sw.TyreSwap)
	}
	sw, err = s.ReplaceSwap(ctx, sw.ID, SwapInput{MountedSetID: i64(set.ID), SwappedOn: "2026-10-01"})
	if err != nil || sw.ServiceLogID.Valid {
		t.Fatalf("replaced swap: %+v %v", sw.TyreSwap, err)
	}
	if _, err := s.ReplaceSwap(ctx, sw.ID, SwapInput{MountedSetID: i64(set.ID), SwappedOn: "2026-10-01", ServiceLogID: i64(foreign.ID)}); fields(t, err)["service_log_id"] != "validation.invalid_choice" {
		t.Fatalf("replace with foreign entry: %v", err)
	}
	if _, err := s.ReplaceSwap(ctx, sw.ID, SwapInput{MountedSetID: i64(set.ID), SwappedOn: "2026-10-01", ServiceLogID: i64(entry.ID)}); err != nil {
		t.Fatal(err)
	}

	// Deleting the service log entry keeps the swap and clears the link.
	if err := w.DeleteServiceLog(ctx, entry.ID); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetSwap(ctx, sw.ID)
	if err != nil || got.ServiceLogID.Valid {
		t.Fatalf("swap after entry delete: %+v %v", got.TyreSwap, err)
	}
}

// Deleting a set collects its files inside the transaction and removes them
// after commit, as accessories do.
func TestDeleteSetRemovesFiles(t *testing.T) {
	s, vid, ctx := setup(t)
	set, err := s.CreateSet(ctx, vid, SetInput{Name: "Winter", Season: SeasonWinter}, 0)
	if err != nil {
		t.Fatal(err)
	}
	var collected int64
	var removed []string
	s.CollectFiles = func(_ context.Context, _ *sql.Tx, id int64) ([]string, error) {
		collected = id
		return []string{"2026/10/abc"}, nil
	}
	s.RemoveFiles = func(keys []string) { removed = keys }
	if err := s.DeleteSet(ctx, set.ID); err != nil {
		t.Fatal(err)
	}
	if collected != set.ID || len(removed) != 1 || removed[0] != "2026/10/abc" {
		t.Fatalf("collected %d removed %v", collected, removed)
	}
	removed = nil
	if err := s.DeleteSet(ctx, set.ID); err == nil || removed != nil {
		t.Fatalf("second delete: %v, removed %v", err, removed)
	}
}

func axleOf(t *testing.T, s *Service, ctx context.Context, id int64) (string, int64) {
	t.Helper()
	got, err := s.GetSet(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	axle := ""
	if got.MountedAxle != nil {
		axle = *got.MountedAxle
	}
	if got.Mounted != (got.MountedAxle != nil) {
		t.Fatalf("set %d: Mounted=%v but MountedAxle=%v", id, got.Mounted, got.MountedAxle)
	}
	return axle, *got.DistanceKm
}

func TestMixedAxles(t *testing.T) {
	s, vid, ctx := setup(t)
	newSet := func(name string) int64 {
		set, err := s.CreateSet(ctx, vid, SetInput{Name: name, Season: SeasonAllSeason}, 0)
		if err != nil {
			t.Fatal(err)
		}
		return set.ID
	}
	a, b, c := newSet("CrossClimate II"), newSet("CrossClimate III"), newSet("Winter")
	swap := func(in SwapInput) Swap {
		t.Helper()
		sw, err := s.CreateSwap(ctx, vid, in, 0)
		if err != nil {
			t.Fatal(err)
		}
		return sw
	}

	// A on the rear axle at 50,000, B on the front at 52,000: both mounted, nothing unmounted.
	sw := swap(SwapInput{MountedSetID: &a, Axle: " rear ", SwappedOn: "2026-03-01", OdometerKm: i64(50000)})
	if sw.Axle != AxleRear || sw.UnmountedSetID.Valid {
		t.Fatalf("rear mount: %+v", sw)
	}
	sw = swap(SwapInput{MountedSetID: &b, Axle: AxleFront, SwappedOn: "2026-04-01", OdometerKm: i64(52000)})
	if sw.Axle != AxleFront || sw.UnmountedSetID.Valid {
		t.Fatalf("front mount: %+v", sw)
	}
	if _, err := s.Vehicles.QuickUpdate(ctx, vid, vehicles.QuickUpdateInput{OdometerKm: 55000, ReadingDate: "2026-05-01"}); err != nil {
		t.Fatal(err)
	}
	if axle, d := axleOf(t, s, ctx, a); axle != AxleRear || d != 5000 {
		t.Fatalf("A: %s %d", axle, d)
	}
	if axle, d := axleOf(t, s, ctx, b); axle != AxleFront || d != 3000 {
		t.Fatalf("B: %s %d", axle, d)
	}

	// Mounting a set again on an axle it occupies is rejected.
	_, err := s.CreateSwap(ctx, vid, SwapInput{MountedSetID: &a, Axle: AxleRear, SwappedOn: "2026-05-01"}, 0)
	if f := fields(t, err); f["mounted_set_id"] != "tyres.already_mounted" {
		t.Fatalf("already mounted on rear: %v", f)
	}

	// Retiring A is blocked while it is on one axle.
	_, err = s.ReplaceSet(ctx, a, SetInput{Name: "CrossClimate II", Season: SeasonAllSeason, Retired: true})
	if f := fields(t, err); f["retired"] != "tyres.cannot_retire_mounted" {
		t.Fatalf("retire mounted on rear: %v", f)
	}

	// Winter set C on both axles at 56,000: an unmount of A on the rear axle is
	// recorded first, then C replaces B (front) on all.
	sw = swap(SwapInput{MountedSetID: &c, SwappedOn: "2026-10-01", OdometerKm: i64(56000), Notes: "winter"})
	if sw.Axle != AxleAll || !sw.UnmountedSetID.Valid || sw.UnmountedSetID.Int64 != b || sw.Notes != "winter" {
		t.Fatalf("winter mount: %+v", sw)
	}
	swaps, err := s.ListSwaps(ctx, vid)
	if err != nil || len(swaps) != 4 {
		t.Fatalf("swaps: %d %v", len(swaps), err)
	}
	extra := swaps[1]
	if extra.MountedSetID.Valid || extra.UnmountedSetID.Int64 != a || extra.Axle != AxleRear ||
		extra.SwappedOn != "2026-10-01" || extra.OdometerKm.Int64 != 56000 || extra.Notes != "" || swaps[0].ID != sw.ID {
		t.Fatalf("extra unmount row: %+v", extra)
	}
	if _, err := s.Vehicles.QuickUpdate(ctx, vid, vehicles.QuickUpdateInput{OdometerKm: 57000, ReadingDate: "2026-10-02"}); err != nil {
		t.Fatal(err)
	}
	if axle, d := axleOf(t, s, ctx, a); axle != "" || d != 6000 {
		t.Fatalf("A after winter: %q %d", axle, d)
	}
	if axle, d := axleOf(t, s, ctx, b); axle != "" || d != 4000 {
		t.Fatalf("B after winter: %q %d", axle, d)
	}
	if axle, d := axleOf(t, s, ctx, c); axle != AxleAll || d != 1000 {
		t.Fatalf("C after winter: %q %d", axle, d)
	}

	// Invalid axle.
	_, err = s.CreateSwap(ctx, vid, SwapInput{MountedSetID: &a, Axle: "middle", SwappedOn: "2026-10-02"}, 0)
	if f := fields(t, err); f["axle"] != "validation.invalid_choice" {
		t.Fatalf("invalid axle: %v", f)
	}
	_, err = s.ReplaceSwap(ctx, sw.ID, SwapInput{MountedSetID: &c, Axle: "both", SwappedOn: "2026-10-01"})
	if f := fields(t, err); f["axle"] != "validation.invalid_choice" {
		t.Fatalf("invalid axle on replace: %v", f)
	}
}

func TestNarrowingAxles(t *testing.T) {
	s, vid, ctx := setup(t)
	a, err := s.CreateSet(ctx, vid, SetInput{Name: "A", Season: SeasonSummer}, 0)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateSet(ctx, vid, SetInput{Name: "B", Season: SeasonSummer}, 0)
	if err != nil {
		t.Fatal(err)
	}

	// A on all at 50,000, then B on the front at 51,000: A narrows to the rear and keeps accruing.
	if _, err := s.CreateSwap(ctx, vid, SwapInput{MountedSetID: &a.ID, SwappedOn: "2026-04-01", OdometerKm: i64(50000)}, 0); err != nil {
		t.Fatal(err)
	}
	sw, err := s.CreateSwap(ctx, vid, SwapInput{MountedSetID: &b.ID, Axle: AxleFront, SwappedOn: "2026-05-01", OdometerKm: i64(51000)}, 0)
	if err != nil || sw.UnmountedSetID.Int64 != a.ID || sw.Axle != AxleFront {
		t.Fatalf("front over all: %+v %v", sw, err)
	}
	if _, err := s.Vehicles.QuickUpdate(ctx, vid, vehicles.QuickUpdateInput{OdometerKm: 53000, ReadingDate: "2026-06-01"}); err != nil {
		t.Fatal(err)
	}
	if axle, d := axleOf(t, s, ctx, a.ID); axle != AxleRear || d != 3000 {
		t.Fatalf("A: %q %d", axle, d)
	}
	if axle, d := axleOf(t, s, ctx, b.ID); axle != AxleFront || d != 2000 {
		t.Fatalf("B: %q %d", axle, d)
	}

	// An unmount with the default axle narrows to the set's axle; B stays on the front.
	sw, err = s.CreateSwap(ctx, vid, SwapInput{UnmountedSetID: &a.ID, SwappedOn: "2026-06-01", OdometerKm: i64(53000)}, 0)
	if err != nil || sw.Axle != AxleRear || sw.MountedSetID.Valid {
		t.Fatalf("narrowed unmount: %+v %v", sw, err)
	}
	if _, err := s.Vehicles.QuickUpdate(ctx, vid, vehicles.QuickUpdateInput{OdometerKm: 54000, ReadingDate: "2026-07-01"}); err != nil {
		t.Fatal(err)
	}
	if axle, d := axleOf(t, s, ctx, a.ID); axle != "" || d != 3000 {
		t.Fatalf("A unmounted: %q %d", axle, d)
	}
	if axle, d := axleOf(t, s, ctx, b.ID); axle != AxleFront || d != 3000 {
		t.Fatalf("B still front: %q %d", axle, d)
	}

	// Mounting B on all over B(front) is not "already mounted": it takes the empty rear axle too.
	sw, err = s.CreateSwap(ctx, vid, SwapInput{MountedSetID: &b.ID, SwappedOn: "2026-07-01", OdometerKm: i64(54000)}, 0)
	if err != nil || sw.UnmountedSetID.Valid {
		t.Fatalf("B on all: %+v %v", sw, err)
	}
	if axle, d := axleOf(t, s, ctx, b.ID); axle != AxleAll || d != 3000 {
		t.Fatalf("B on all: %q %d", axle, d)
	}
	_, err = s.CreateSwap(ctx, vid, SwapInput{MountedSetID: &b.ID, Axle: AxleFront, SwappedOn: "2026-07-02"}, 0)
	if f := fields(t, err); f["mounted_set_id"] != "tyres.already_mounted" {
		t.Fatalf("already on front via all: %v", f)
	}
}
