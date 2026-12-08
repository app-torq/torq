package reminders

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/servicelog"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/vehicles"
)

func (f *fixture) categories(t *testing.T) map[string]int64 {
	t.Helper()
	rows, err := store.New(f.rem.DB.Reader).ListCategories(f.ctx, store.ListCategoriesParams{IncludeArchived: 1})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int64{}
	for _, c := range rows {
		if c.BuiltinKey.Valid {
			out[c.BuiltinKey.String] = c.ID
		} else {
			out[c.CustomName.String] = c.ID
		}
	}
	return out
}

func fieldErrors(t *testing.T, err error) map[string]string {
	t.Helper()
	e, ok := apperr.As(err)
	if !ok || e.Code != "validation.failed" {
		t.Fatalf("want a validation error, got %v", err)
	}
	return e.Fields
}

func TestPutPlanValidation(t *testing.T) {
	f := newFixture(t, 10000)
	cats := f.categories(t)
	for _, tc := range []struct {
		name  string
		items []PlanItemInput
		field string
		code  string
	}{
		{"no interval", []PlanItemInput{{ServiceCategoryID: cats["engine_oil"]}}, "items.0.interval_km", "validation.required"},
		{"duplicate", []PlanItemInput{{ServiceCategoryID: cats["engine_oil"], IntervalKm: i64(10000)}, {ServiceCategoryID: cats["engine_oil"], IntervalMonths: i64(12)}}, "items.1.service_category_id", "validation.duplicate"},
		{"unknown category", []PlanItemInput{{ServiceCategoryID: 9999, IntervalKm: i64(10000)}}, "items.0.service_category_id", "validation.invalid_choice"},
		{"other vehicle type", []PlanItemInput{{ServiceCategoryID: cats["chain_maintenance"], IntervalKm: i64(800)}}, "items.0.service_category_id", "validation.invalid_choice"},
		{"hours without meter", []PlanItemInput{{ServiceCategoryID: cats["engine_oil"], IntervalHours: i64(100)}}, "items.0.interval_hours", "validation.invalid_choice"},
		{"note too long", []PlanItemInput{{ServiceCategoryID: cats["engine_oil"], IntervalKm: i64(10000), Note: strings.Repeat("x", 201)}}, "items.0.note", "validation.length"},
		{"km range", []PlanItemInput{{ServiceCategoryID: cats["engine_oil"], IntervalKm: i64(1_000_001)}}, "items.0.interval_km", "validation.range"},
		{"km zero", []PlanItemInput{{ServiceCategoryID: cats["engine_oil"], IntervalKm: i64(0)}}, "items.0.interval_km", "validation.range"},
		{"months range", []PlanItemInput{{ServiceCategoryID: cats["engine_oil"], IntervalMonths: i64(241)}}, "items.0.interval_months", "validation.range"},
		{"parts brand too long", []PlanItemInput{{ServiceCategoryID: cats["engine_oil"], IntervalKm: i64(10000), Parts: &servicelog.Parts{Brand: strings.Repeat("ö", 121)}}}, "items.0.parts.brand", "validation.length"},
		{"parts part number too long", []PlanItemInput{{ServiceCategoryID: cats["engine_oil"], IntervalKm: i64(10000), Parts: &servicelog.Parts{OEMPartNumber: strings.Repeat("x", 65)}}}, "items.0.parts.oem_part_number", "validation.length"},
		{"parts zero quantity", []PlanItemInput{{ServiceCategoryID: cats["engine_oil"], IntervalKm: i64(10000), Parts: &servicelog.Parts{QuantityMl: i64(0), QuantityUnit: "L"}}}, "items.0.parts.quantity_ml", "validation.positive"},
		{"parts bad unit", []PlanItemInput{{ServiceCategoryID: cats["engine_oil"], IntervalKm: i64(10000), Parts: &servicelog.Parts{QuantityMl: i64(4500), QuantityUnit: "pint"}}}, "items.0.parts.quantity_unit", "validation.invalid_choice"},
		{"parts quantity without unit", []PlanItemInput{{ServiceCategoryID: cats["engine_oil"], IntervalKm: i64(10000), Parts: &servicelog.Parts{QuantityMl: i64(4500)}}}, "items.0.parts.quantity_unit", "validation.invalid_choice"},
	} {
		_, err := f.rem.PutPlan(f.ctx, f.vehicleID, tc.items)
		if got := fieldErrors(t, err)[tc.field]; got != tc.code {
			t.Errorf("%s: %s = %q, want %q", tc.name, tc.field, got, tc.code)
		}
	}

	// A vehicle without an odometer takes no km interval.
	v, err := f.veh.Create(f.ctx, vehicles.Profile{Make: "Deutz", Model: "D 6206", NoOdometer: true, InitialMeter: &vehicles.MeterInput{Name: "Engine", HoursTenths: 10}}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.rem.PutPlan(f.ctx, v.ID, []PlanItemInput{{ServiceCategoryID: cats["engine_oil"], IntervalKm: i64(10000)}})
	if got := fieldErrors(t, err)["items.0.interval_km"]; got != "validation.invalid_choice" {
		t.Fatalf("km without odometer: %q", got)
	}
	if _, err := f.rem.PutPlan(f.ctx, v.ID, []PlanItemInput{{ServiceCategoryID: cats["engine_oil"], IntervalHours: i64(250)}}); err != nil {
		t.Fatal(err)
	}
}

func TestPutPlanKeepsOrderAndArchivedCategories(t *testing.T) {
	f := newFixture(t, 10000)
	cats := f.categories(t)
	items := []PlanItemInput{
		{ServiceCategoryID: cats["coolant"], IntervalMonths: i64(36)},
		{ServiceCategoryID: cats["engine_oil"], IntervalKm: i64(10000), IntervalMonths: i64(12), Note: "  with filter  "},
		{ServiceCategoryID: cats["air_filter"], IntervalKm: i64(12000)},
	}
	plan, err := f.rem.PutPlan(f.ctx, f.vehicleID, items)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan) != 3 || plan[0].ServiceCategoryID != cats["coolant"] || plan[1].Note != "with filter" || plan[2].ServiceCategoryID != cats["air_filter"] {
		t.Fatalf("plan %+v", plan)
	}
	for _, it := range plan {
		if !it.CategoryApplies || it.Reminder != nil {
			t.Fatalf("item %+v", it)
		}
	}

	// An archived category stays in the plan and can be saved again, but is
	// not accepted for a new item.
	q := store.New(f.rem.DB.Writer)
	if _, err := q.SetCategoryArchived(f.ctx, store.SetCategoryArchivedParams{ArchivedAt: sql.NullString{String: "x", Valid: true}, ID: cats["air_filter"]}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.SetCategoryArchived(f.ctx, store.SetCategoryArchivedParams{ArchivedAt: sql.NullString{String: "x", Valid: true}, ID: cats["brake_fluid"]}); err != nil {
		t.Fatal(err)
	}
	plan, err = f.rem.Plan(f.ctx, f.vehicleID)
	if err != nil {
		t.Fatal(err)
	}
	if plan[2].CategoryApplies {
		t.Fatal("archived category still applies")
	}
	if _, err := f.rem.PutPlan(f.ctx, f.vehicleID, items); err != nil {
		t.Fatalf("re-saving an archived item: %v", err)
	}
	_, err = f.rem.PutPlan(f.ctx, f.vehicleID, append(items, PlanItemInput{ServiceCategoryID: cats["brake_fluid"], IntervalMonths: i64(24)}))
	if got := fieldErrors(t, err)["items.3.service_category_id"]; got != "validation.invalid_choice" {
		t.Fatalf("new archived item: %q", got)
	}
}

func TestPutPlanParts(t *testing.T) {
	f := newFixture(t, 10000)
	cats := f.categories(t)
	oil := servicelog.Parts{
		Brand: "  Castrol EDGE ", Specification: "5W-30 LL04", QuantityMl: i64(5200), QuantityUnit: "L",
		OEMPartNumber: "83 21 2 365 946", AftermarketPartNumber: "",
	}
	put := func(items ...PlanItemInput) []PlanItem {
		t.Helper()
		plan, err := f.rem.PutPlan(f.ctx, f.vehicleID, items)
		if err != nil {
			t.Fatal(err)
		}
		return plan
	}
	parts := func(plan []PlanItem, cat int64) servicelog.Parts {
		t.Helper()
		for _, it := range plan {
			if it.ServiceCategoryID == cat {
				return servicelog.PlanParts(it.ServicePlanItem)
			}
		}
		t.Fatalf("category %d not in plan", cat)
		return servicelog.Parts{}
	}
	wantOil := func(p servicelog.Parts) {
		t.Helper()
		if p.Brand != "Castrol EDGE" || p.Specification != "5W-30 LL04" || p.QuantityMl == nil || *p.QuantityMl != 5200 ||
			p.QuantityUnit != "L" || p.OEMPartNumber != "83 21 2 365 946" || p.AftermarketPartNumber != "" {
			t.Fatalf("parts %+v", p)
		}
	}

	// Round trip, the brand trimmed.
	in := oil
	plan := put(PlanItemInput{ServiceCategoryID: cats["engine_oil"], IntervalKm: i64(15000), Parts: &in})
	wantOil(parts(plan, cats["engine_oil"]))
	plan, err := f.rem.Plan(f.ctx, f.vehicleID)
	if err != nil {
		t.Fatal(err)
	}
	wantOil(parts(plan, cats["engine_oil"]))

	// KeepParts keeps the stored parts, also when Parts is set; a category
	// that wasn't in the plan gets none.
	plan = put(
		PlanItemInput{ServiceCategoryID: cats["engine_oil"], IntervalKm: i64(12000), KeepParts: true, Parts: &servicelog.Parts{Brand: "other"}},
		PlanItemInput{ServiceCategoryID: cats["coolant"], IntervalMonths: i64(36), KeepParts: true},
	)
	wantOil(parts(plan, cats["engine_oil"]))
	if p := parts(plan, cats["coolant"]); !p.Empty() {
		t.Fatalf("new item kept parts %+v", p)
	}

	// An empty object stores none; a unit without a quantity is dropped.
	plan = put(
		PlanItemInput{ServiceCategoryID: cats["engine_oil"], IntervalKm: i64(12000), Parts: &servicelog.Parts{Brand: "  ", QuantityUnit: "L"}},
		PlanItemInput{ServiceCategoryID: cats["coolant"], IntervalMonths: i64(36), Parts: &servicelog.Parts{Brand: "G13", QuantityUnit: "L"}},
	)
	if it := plan[0].ServicePlanItem; !servicelog.PlanParts(it).Empty() || it.PartsQuantityUnit.Valid {
		t.Fatalf("empty parts stored %+v", it)
	}
	if it := plan[1].ServicePlanItem; it.PartsBrand != "G13" || it.PartsQuantityMl.Valid || it.PartsQuantityUnit.Valid {
		t.Fatalf("unit without quantity %+v", it)
	}

	// nil clears.
	in = oil
	put(PlanItemInput{ServiceCategoryID: cats["engine_oil"], IntervalKm: i64(12000), Parts: &in})
	plan = put(PlanItemInput{ServiceCategoryID: cats["engine_oil"], IntervalKm: i64(12000)})
	if p := parts(plan, cats["engine_oil"]); !p.Empty() {
		t.Fatalf("nil kept parts %+v", p)
	}

	// Removing the item drops its parts: adding it back with KeepParts
	// finds none.
	in = oil
	put(PlanItemInput{ServiceCategoryID: cats["engine_oil"], IntervalKm: i64(12000), Parts: &in})
	put(PlanItemInput{ServiceCategoryID: cats["coolant"], IntervalMonths: i64(36), KeepParts: true})
	plan = put(PlanItemInput{ServiceCategoryID: cats["engine_oil"], IntervalKm: i64(12000), KeepParts: true})
	if p := parts(plan, cats["engine_oil"]); !p.Empty() {
		t.Fatalf("removed item kept parts %+v", p)
	}
}

func TestCreateFromPlan(t *testing.T) {
	f := newFixture(t, 10000)
	cats := f.categories(t)
	// An existing oil reminder, a paused coolant reminder.
	oil := f.oilReminder(t, "2026-10-01", 9000)
	coolantID := cats["coolant"]
	coolant, err := f.rem.Create(f.ctx, Input{VehicleID: f.vehicleID, ServiceCategoryID: &coolantID, IntervalMonths: i64(48)}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.rem.SetPaused(f.ctx, coolant.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.rem.PutPlan(f.ctx, f.vehicleID, []PlanItemInput{
		{ServiceCategoryID: cats["engine_oil"], IntervalKm: i64(8000)},
		{ServiceCategoryID: cats["coolant"], IntervalMonths: i64(36)},
		{ServiceCategoryID: cats["air_filter"], IntervalKm: i64(12000)},
		{ServiceCategoryID: cats["spark_glow_plugs"], IntervalKm: i64(20000), IntervalMonths: i64(48)},
		{ServiceCategoryID: cats["brake_fluid"], IntervalMonths: i64(24)},
	}); err != nil {
		t.Fatal(err)
	}
	// The latest air filter service is the baseline of its new reminder.
	if _, _, err := f.svc.Create(f.ctx, servicelogAirFilter(cats["air_filter"], f.vehicleID), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := store.New(f.rem.DB.Writer).SetCategoryArchived(f.ctx, store.SetCategoryArchivedParams{ArchivedAt: sql.NullString{String: "x", Valid: true}, ID: cats["brake_fluid"]}); err != nil {
		t.Fatal(err)
	}

	res, err := f.rem.CreateFromPlan(f.ctx, f.vehicleID, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Created) != 2 {
		t.Fatalf("created %d reminders", len(res.Created))
	}
	skipped := map[int64]PlanSkip{}
	for _, s := range res.Skipped {
		skipped[s.ServiceCategoryID] = s
	}
	if s := skipped[cats["engine_oil"]]; s.Reason != SkipExists || s.Paused {
		t.Errorf("oil %+v", s)
	}
	if s := skipped[cats["coolant"]]; s.Reason != SkipExists || !s.Paused {
		t.Errorf("coolant %+v", s)
	}
	if s := skipped[cats["brake_fluid"]]; s.Reason != SkipCategoryUnavailable {
		t.Errorf("brake fluid %+v", s)
	}
	// The existing reminders are unchanged.
	if got := f.reload(t, oil.ID); got.IntervalKm.Int64 != 10000 {
		t.Errorf("oil reminder changed: %+v", got)
	}
	for _, r := range res.Created {
		switch r.ServiceCategoryID.Int64 {
		case cats["air_filter"]:
			if r.IntervalKm.Int64 != 12000 || r.IntervalMonths.Valid || r.StartOdometerKm != 10000 {
				t.Errorf("air filter %+v", r)
			}
			v, err := f.rem.ViewOf(f.ctx, r)
			if err != nil {
				t.Fatal(err)
			}
			if v.BaselineSource != BaselineServiceLog || v.Baseline.Km != 9500 {
				t.Errorf("air filter baseline %s %+v", v.BaselineSource, v.Baseline)
			}
		case cats["spark_glow_plugs"]:
			if r.IntervalKm.Int64 != 20000 || r.IntervalMonths.Int64 != 48 {
				t.Errorf("plugs %+v", r)
			}
		default:
			t.Errorf("unexpected reminder %+v", r)
		}
	}

	// A second run creates nothing.
	res, err = f.rem.CreateFromPlan(f.ctx, f.vehicleID, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Created) != 0 || len(res.Skipped) != 5 {
		t.Fatalf("second run %+v", res)
	}
	plan, err := f.rem.Plan(f.ctx, f.vehicleID)
	if err != nil {
		t.Fatal(err)
	}
	if plan[0].Reminder == nil || plan[0].Reminder.ID != oil.ID || plan[1].Reminder == nil || !plan[1].Reminder.Paused {
		t.Fatalf("plan reminders %+v %+v", plan[0].Reminder, plan[1].Reminder)
	}
}

func TestCreateFromPlanDimensions(t *testing.T) {
	f := newFixture(t, 10000)
	cats := f.categories(t)
	v, err := f.veh.Create(f.ctx, vehicles.Profile{Make: "Deutz", Model: "D 6206", NoOdometer: true, InitialMeter: &vehicles.MeterInput{Name: "Engine", HoursTenths: 1200}}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.rem.PutPlan(f.ctx, v.ID, []PlanItemInput{
		{ServiceCategoryID: cats["engine_oil"], IntervalHours: i64(250), IntervalMonths: i64(12)},
		{ServiceCategoryID: cats["air_filter"], IntervalHours: i64(500)},
	}); err != nil {
		t.Fatal(err)
	}
	res, err := f.rem.CreateFromPlan(f.ctx, v.ID, []int64{cats["air_filter"]}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Created) != 1 || len(res.Skipped) != 0 {
		t.Fatalf("filtered run %+v", res)
	}
	// An hours-only item gets no category default intervals.
	r := res.Created[0]
	if r.IntervalHours.Int64 != 500 || !r.HourMeterID.Valid || r.IntervalKm.Valid || r.IntervalMonths.Valid || r.StartHoursTenths.Int64 != 1200 {
		t.Fatalf("hours reminder %+v", r)
	}

	// Plan items whose intervals the vehicle can't track are skipped; mixed
	// items lose the dimension it can't track.
	car := f.vehicleID
	q := store.New(f.rem.DB.Writer)
	for _, it := range []store.InsertServicePlanItemParams{
		{VehicleID: car, ServiceCategoryID: cats["engine_oil"], IntervalHours: sql.NullInt64{Int64: 250, Valid: true}, SortOrder: 0},
		{VehicleID: car, ServiceCategoryID: cats["air_filter"], IntervalKm: sql.NullInt64{Int64: 12000, Valid: true}, IntervalHours: sql.NullInt64{Int64: 500, Valid: true}, SortOrder: 1},
		{VehicleID: v.ID, ServiceCategoryID: cats["coolant"], IntervalKm: sql.NullInt64{Int64: 60000, Valid: true}, SortOrder: 2},
	} {
		it.CreatedAt, it.UpdatedAt = "x", "x"
		if _, err := q.InsertServicePlanItem(f.ctx, it); err != nil {
			t.Fatal(err)
		}
	}
	res, err = f.rem.CreateFromPlan(f.ctx, car, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Created) != 1 || res.Created[0].IntervalKm.Int64 != 12000 || res.Created[0].IntervalHours.Valid ||
		len(res.Skipped) != 1 || res.Skipped[0].Reason != SkipNoHourMeter {
		t.Fatalf("car run %+v", res)
	}
	res, err = f.rem.CreateFromPlan(f.ctx, v.ID, []int64{cats["coolant"]}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Created) != 0 || len(res.Skipped) != 1 || res.Skipped[0].Reason != SkipNoOdometer {
		t.Fatalf("no odometer run %+v", res)
	}
}

func servicelogAirFilter(categoryID, vehicleID int64) servicelog.Input {
	return servicelog.Input{VehicleID: vehicleID, ServiceDate: "2026-09-01", OdometerKm: 9500, Items: []servicelog.ItemInput{{CategoryID: categoryID}}}
}

func (f *fixture) logCategory(t *testing.T, vehicleID, categoryID int64, in servicelog.Input) servicelog.Log {
	t.Helper()
	in.VehicleID = vehicleID
	in.Items = []servicelog.ItemInput{{CategoryID: categoryID}}
	l, _, err := f.svc.Create(f.ctx, in, 0)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func planByCategory(t *testing.T, items []PlanItem) map[int64]PlanItem {
	t.Helper()
	out := map[int64]PlanItem{}
	for _, it := range items {
		out[it.ServiceCategoryID] = it
	}
	return out
}

func eqInt(p *int64, want int64) bool { return p != nil && *p == want }

func TestPlanLastDoneAndNextDue(t *testing.T) {
	f := newFixture(t, 20000) // today is 2026-10-30
	cats := f.categories(t)
	oil, air, brake, cabin := cats["engine_oil"], cats["air_filter"], cats["brake_fluid"], cats["cabin_filter"]
	if _, err := f.rem.PutPlan(f.ctx, f.vehicleID, []PlanItemInput{
		{ServiceCategoryID: oil, IntervalKm: i64(15000), IntervalMonths: i64(12)},
		{ServiceCategoryID: air, IntervalKm: i64(5000)},
		{ServiceCategoryID: brake, IntervalMonths: i64(24)},
		{ServiceCategoryID: cabin, IntervalKm: i64(15000), IntervalMonths: i64(12)},
	}); err != nil {
		t.Fatal(err)
	}
	f.logCategory(t, f.vehicleID, oil, servicelog.Input{ServiceDate: "2026-03-01", OdometerKm: 10000})
	latest := f.logCategory(t, f.vehicleID, oil, servicelog.Input{ServiceDate: "2026-05-01", OdometerKm: 12000})
	f.logCategory(t, f.vehicleID, oil, servicelog.Input{ServiceDate: "2026-01-01", OdometerKm: 9000})
	f.logCategory(t, f.vehicleID, air, servicelog.Input{ServiceDate: "2026-04-01", OdometerKm: 12000})
	f.logCategory(t, f.vehicleID, brake, servicelog.Input{ServiceDate: "2024-11-15", OdometerKm: 5000})

	items, err := f.rem.Plan(f.ctx, f.vehicleID)
	if err != nil {
		t.Fatal(err)
	}
	plan := planByCategory(t, items)

	// The latest entry counts, not the last one logged.
	o := plan[oil]
	if o.LastDone == nil || o.LastDone.ServiceLogID != latest.ID || o.LastDone.Date != "2026-05-01" || !eqInt(o.LastDone.OdometerKm, 12000) || o.LastDone.HoursTenths != nil {
		t.Fatalf("oil last done %+v", o.LastDone)
	}
	n := o.NextDue
	if n == nil || !eqInt(n.OdometerKm, 27000) || n.Date == nil || *n.Date != "2027-05-01" || n.HoursTenths != nil ||
		!eqInt(n.RemainingKm, 7000) || !eqInt(n.RemainingDays, 183) || n.RemainingHoursTenths != nil || n.State != "upcoming" {
		t.Fatalf("oil next due %+v", n)
	}

	// Overdue by distance: due at 17,000 km, the vehicle is at 20,000.
	if n := plan[air].NextDue; n == nil || !eqInt(n.OdometerKm, 17000) || !eqInt(n.RemainingKm, -3000) || n.Date != nil || n.RemainingDays != nil || n.State != "overdue" {
		t.Fatalf("air next due %+v", n)
	}

	// Due soon by time: due 2026-11-15, within the 30-day lead.
	b := plan[brake]
	if b.LastDone == nil || !eqInt(b.LastDone.OdometerKm, 5000) {
		t.Fatalf("brake last done %+v", b.LastDone)
	}
	if n := b.NextDue; n == nil || n.OdometerKm != nil || n.Date == nil || *n.Date != "2026-11-15" || !eqInt(n.RemainingDays, 16) || n.State != "due_soon" {
		t.Fatalf("brake next due %+v", n)
	}

	// Never done.
	if c := plan[cabin]; c.LastDone != nil || c.NextDue != nil {
		t.Fatalf("cabin %+v %+v", c.LastDone, c.NextDue)
	}
}

func TestPlanNextDueHours(t *testing.T) {
	f := newFixture(t, 10000)
	cats := f.categories(t)
	oil, air := cats["engine_oil"], cats["air_filter"]
	tractor, err := f.veh.Create(f.ctx, vehicles.Profile{Make: "Deutz", Model: "D 6206", NoOdometer: true, InitialMeter: &vehicles.MeterInput{Name: "Engine", HoursTenths: 1000}}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	meters, err := f.veh.Meters(f.ctx, []int64{tractor.ID})
	if err != nil {
		t.Fatal(err)
	}
	meter := meters[tractor.ID][0]
	if _, err := f.rem.PutPlan(f.ctx, tractor.ID, []PlanItemInput{{ServiceCategoryID: oil, IntervalHours: i64(250)}}); err != nil {
		t.Fatal(err)
	}
	f.logCategory(t, tractor.ID, oil, servicelog.Input{ServiceDate: "2026-09-01", NoOdometerKm: true,
		MeterReadings: []vehicles.HoursReading{{MeterID: meter.ID, HoursTenths: 1200}}})
	if _, err := f.veh.QuickUpdateHours(f.ctx, meter.ID, vehicles.HoursUpdate{HoursTenths: 3300, ConfirmLargeJump: true}); err != nil {
		t.Fatal(err)
	}
	items, err := f.rem.Plan(f.ctx, tractor.ID)
	if err != nil {
		t.Fatal(err)
	}
	it := items[0]
	if it.LastDone == nil || it.LastDone.OdometerKm != nil || !eqInt(it.LastDone.HoursTenths, 1200) {
		t.Fatalf("tractor last done %+v", it.LastDone)
	}
	// Due at 120 h + 250 h = 370 h; the meter is at 330 h, outside the 25 h lead.
	if n := it.NextDue; n == nil || n.OdometerKm != nil || n.Date != nil || !eqInt(n.HoursTenths, 3700) ||
		!eqInt(n.RemainingHoursTenths, 400) || n.RemainingKm != nil || n.RemainingDays != nil || n.State != "upcoming" {
		t.Fatalf("tractor next due %+v", n)
	}

	// A car with an hour meter: an entry without a reading leaves an
	// hours-only item without a due point.
	if _, err := f.veh.CreateMeter(f.ctx, f.vehicleID, vehicles.MeterInput{Name: "PTO", HoursTenths: 500}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.rem.PutPlan(f.ctx, f.vehicleID, []PlanItemInput{{ServiceCategoryID: air, IntervalHours: i64(100)}}); err != nil {
		t.Fatal(err)
	}
	f.logCategory(t, f.vehicleID, air, servicelog.Input{ServiceDate: "2026-09-01", OdometerKm: 9000})
	items, err = f.rem.Plan(f.ctx, f.vehicleID)
	if err != nil {
		t.Fatal(err)
	}
	if it := items[0]; it.LastDone == nil || it.LastDone.HoursTenths != nil || !eqInt(it.LastDone.OdometerKm, 9000) || it.NextDue != nil {
		t.Fatalf("car %+v %+v", it.LastDone, it.NextDue)
	}
}
