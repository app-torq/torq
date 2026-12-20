package reports

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/app-torq/torq/internal/i18n"
	"github.com/app-torq/torq/internal/repairs"
	"github.com/app-torq/torq/internal/servicelog"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/testutil"
	"github.com/app-torq/torq/internal/tyres"
	"github.com/app-torq/torq/internal/vehicles"
)

type fx struct {
	ctx context.Context
	r   *Service
	veh *vehicles.Service
	svc *servicelog.Service
	rep *repairs.Service
	tyr *tyres.Service
	vid int64
}

func i64(v int64) *int64 { return &v }

func setup(t testing.TB) *fx {
	t.Helper()
	d := testutil.NewDB(t)
	clk := testutil.FixedClock(t, "2025-11-01")
	f := &fx{ctx: context.Background()}
	f.veh = &vehicles.Service{DB: d, Clock: clk}
	f.svc = &servicelog.Service{DB: d, Clock: clk, Vehicles: f.veh}
	f.rep = &repairs.Service{DB: d, Clock: clk, Vehicles: f.veh}
	f.tyr = &tyres.Service{DB: d, Clock: clk, Vehicles: f.veh}
	f.r = &Service{DB: d, Vehicles: f.veh, ServiceLog: f.svc, Repairs: f.rep, Tyres: f.tyr}
	v, err := f.veh.Create(f.ctx, vehicles.Profile{Make: "Mercedes-Benz", Model: "C 220 CDI", ChassisCode: "S203",
		HSN: ptr("0710"), TSN: ptr("abc"), DisplacementCC: i64(2148), PowerKW: i64(110), FuelType: ptr("diesel")}, 204000, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.vid = v.ID
	// Its initial reading is dated 2025-11-01, outside the 2026 report range.
	clk.At = clk.At.AddDate(1, 1, 30)
	return f
}

// seed2026: services €420 (incl. €20 other), completed repairs €1,180, readings 205,000 → 225,000 km.
func (f *fx) seed2026(t testing.TB) {
	t.Helper()
	mustLog := func(date string, km int64, extra int64, items ...servicelog.ItemInput) {
		if _, _, err := f.svc.Create(f.ctx, servicelog.Input{VehicleID: f.vid, ServiceDate: date, OdometerKm: km, ExtraCostCents: extra, ExtraCostLabel: "Shop supplies", Notes: "private, \"quoted\" note", Items: items}, 0); err != nil {
			t.Fatal(err)
		}
	}
	mustLog("2026-01-10", 205000, 2000, servicelog.ItemInput{CategoryID: 1, Brand: "Mobil 1", QuantityMl: i64(6500), QuantityUnit: "L", CostCents: i64(9000)})
	mustLog("2026-06-01", 215000, 0, servicelog.ItemInput{CategoryID: 6, CostCents: i64(31000)})
	// Outside the range: must not count.
	mustLog("2025-12-01", 204000, 0, servicelog.ItemInput{CategoryID: 1, CostCents: i64(99999)})

	r, err := f.rep.Create(f.ctx, repairs.Input{VehicleID: f.vid, Title: "Injektor-Dichtungen, \"Kupfer\""}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.rep.CreatePart(f.ctx, r.ID, repairs.PartInput{Name: "Dichtring, Öl", Quantity: 4, UnitCostCents: i64(25000)}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.rep.CreatePart(f.ctx, r.ID, repairs.PartInput{Name: "Kupferpaste", Quantity: 1, UnitCostCents: i64(18000), CostType: "fluids"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.rep.SetStatus(f.ctx, r.ID, repairs.StatusCompleted, "2026-11-20", i64(225000)); err != nil {
		t.Fatal(err)
	}
	// Open project: must not count.
	open, _ := f.rep.Create(f.ctx, repairs.Input{VehicleID: f.vid, Title: "Open"}, 0)
	if _, err := f.rep.CreatePart(f.ctx, open.ID, repairs.PartInput{Name: "x", UnitCostCents: i64(50000)}); err != nil {
		t.Fatal(err)
	}
}

func TestCostReportExact(t *testing.T) {
	f := setup(t)
	f.seed2026(t)
	rep, err := f.r.CostReport(f.ctx, f.vid, "2026-01-01", "2026-12-31", nil)
	if err != nil {
		t.Fatal(err)
	}
	if rep.TotalCents != 160000 || rep.RoutineServiceCents != 42000 || rep.SelfRepairCents != 118000 {
		t.Fatalf("totals %+v", rep.Costs)
	}
	if rep.PartsCents != 100000+31000 || rep.FluidsCents != 9000+18000 || rep.OtherCents != 2000 {
		t.Fatalf("types parts=%d fluids=%d other=%d", rep.PartsCents, rep.FluidsCents, rep.OtherCents)
	}
	if rep.DistanceKm == nil || *rep.DistanceKm != 20000 || *rep.CostPerKmCents() != 8 {
		t.Fatalf("distance %v cpk %v", rep.DistanceKm, rep.CostPerKmCents())
	}

	// A range with a single reading has no cost per km.
	one, err := f.r.CostReport(f.ctx, f.vid, "2026-06-01", "2026-06-30", nil)
	if err != nil {
		t.Fatal(err)
	}
	if one.DistanceKm != nil || one.CostPerKmCents() != nil {
		t.Fatal("single reading must not yield a distance")
	}

	// Garage-wide equals the sum of vehicles.
	g, err := f.r.CostReport(f.ctx, 0, "2026-01-01", "2026-12-31", nil)
	if err != nil {
		t.Fatal(err)
	}
	if g.TotalCents != 160000 || len(g.ByVehicle) != 1 || g.ByVehicle[0].TotalCents != 160000 {
		t.Fatalf("garage %+v", g)
	}

	// A user who doesn't see the vehicle gets an empty garage total.
	hidden, err := f.r.CostReport(f.ctx, 0, "2026-01-01", "2026-12-31", []int64{f.vid + 1})
	if err != nil {
		t.Fatal(err)
	}
	if hidden.TotalCents != 0 || len(hidden.ByVehicle) != 0 {
		t.Fatalf("hidden vehicle counted: %+v", hidden)
	}

	// Reopening a repair removes it from the report.
	reps, _, _ := f.rep.List(f.ctx, repairs.Filter{Statuses: []string{repairs.StatusCompleted}, Limit: 10})
	if _, err := f.rep.SetStatus(f.ctx, reps[0].ID, repairs.StatusInProgress, "", nil); err != nil {
		t.Fatal(err)
	}
	rep, _ = f.r.CostReport(f.ctx, f.vid, "2026-01-01", "2026-12-31", nil)
	if rep.SelfRepairCents != 0 {
		t.Fatalf("reopened repair counted: %d", rep.SelfRepairCents)
	}
	if _, err := f.r.CostReport(f.ctx, f.vid, "2026-12-31", "2026-01-01", nil); err == nil {
		t.Fatal("inverted range accepted")
	}
}

func TestTimeline(t *testing.T) {
	f := setup(t)
	f.seed2026(t)
	items, total, err := f.r.Timeline(f.ctx, f.vid, "", "", 50, 0, AllKinds)
	if err != nil {
		t.Fatal(err)
	}
	if total != 4 || items[0].Kind != KindRepair || items[0].Date != "2026-11-20" || items[len(items)-1].Date != "2025-12-01" {
		t.Fatalf("timeline %+v", items)
	}
	page, _, _ := f.r.Timeline(f.ctx, f.vid, "", "", 2, 2, AllKinds)
	if len(page) != 2 || page[0].Date != "2026-01-10" {
		t.Fatalf("page %+v", page)
	}
}

func ptr[T any](v T) *T { return &v }

func TestHistoryExport(t *testing.T) {
	f := setup(t)
	f.seed2026(t)
	// A service plan item and parts on the spec sheet (#28).
	if _, err := store.New(f.r.DB.Writer).InsertServicePlanItem(f.ctx, store.InsertServicePlanItemParams{
		VehicleID: f.vid, ServiceCategoryID: 1, IntervalKm: sql.NullInt64{Int64: 10000, Valid: true},
		IntervalMonths: sql.NullInt64{Int64: 12, Valid: true}, Note: "with filter", CreatedAt: "x", UpdatedAt: "x",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.veh.PutSpecs(f.ctx, f.vid, vehicles.Specs{Parts: &vehicles.PartsSpecs{TireSizeFront: "225/45 R17 94W XL", OilFilterPartNumber: "A 611 180 00 09"}}); err != nil {
		t.Fatal(err)
	}
	h, err := f.r.History(f.ctx, f.vid, ExportOptions{IncludeCosts: true, IncludeNotes: true, Locale: i18n.Locale{Lang: "de"}})
	if err != nil {
		t.Fatal(err)
	}
	if h.Schema != "torq.vehicle-history/v1" || len(h.Services) != 3 || len(h.Repairs) != 1 || len(h.Repairs[0].Parts) != 2 {
		t.Fatalf("history %+v", h)
	}
	if len(h.ServicePlan) != 1 || h.ServicePlan[0].CategoryKey != "engine_oil" || h.ServicePlan[0].CategoryName != "Motoröl & Filter" ||
		*h.ServicePlan[0].IntervalKm != 10000 || h.ServicePlan[0].Note != "with filter" {
		t.Fatalf("service plan %+v", h.ServicePlan)
	}
	if h.Specs["tire_size_front"] != "225/45 R17 94W XL" || h.Specs["oil_filter_part_number"] != "A 611 180 00 09" || h.Specs["sag_front_mm"] != nil {
		t.Fatalf("specs %v", h.Specs)
	}
	if h.Services[0].Items[0].Category == "" || h.Services[0].Items[0].CategoryKey != "air_filter" ||
		h.Services[len(h.Services)-1].Items[0].Category != "Motoröl & Filter" || h.Services[len(h.Services)-1].Items[0].CategoryKey != "engine_oil" {
		t.Fatalf("localized category: %+v", h.Services[len(h.Services)-1].Items[0])
	}
	// Custom category exports empty CategoryKey.
	customCat, err := f.svc.CreateCategory(f.ctx, servicelog.CategoryInput{CustomName: ptr("Underbody Coating")})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.Create(f.ctx, servicelog.Input{VehicleID: f.vid, ServiceDate: "2026-06-15", OdometerKm: 216000,
		Items: []servicelog.ItemInput{{CategoryID: customCat.ID}}}, 0); err != nil {
		t.Fatal(err)
	}
	hCustom, err := f.r.History(f.ctx, f.vid, ExportOptions{Locale: i18n.Locale{Lang: "de"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := hCustom.Services[0].Items[0]; got.Category != "Underbody Coating" || got.CategoryKey != "" {
		t.Fatalf("custom category item = %+v", got)
	}

	var buf bytes.Buffer
	if err := WriteCSV(&buf, h); err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(buf.Bytes(), []byte("\xEF\xBB\xBF")) {
		t.Fatal("missing UTF-8 BOM")
	}
	rows, err := csv.NewReader(bytes.NewReader(buf.Bytes()[3:])).ReadAll()
	if err != nil {
		t.Fatalf("not RFC 4180: %v", err)
	}
	// The hour meter columns (#24), the vehicle type and the plan intervals (#28) are appended, so earlier columns keep their positions.
	if strings.Join(rows[0], ",") != "record_type,date,odometer_km,record_title,category_or_part,brand,specification,quantity,unit,oem_part_number,aftermarket_part_number,cost,cost_type,status,notes,hsn,tsn,displacement_cc,power_kw,fuel_type,hour_meter,hours,vehicle_type,interval_km,interval_months,interval_hours" {
		t.Fatalf("header %v", rows[0])
	}
	// FR-027: the leading vehicle record carries the extended profile; JSON has the fields too.
	if v := rows[1]; v[0] != "vehicle" || v[3] != "Mercedes-Benz C 220 CDI" || v[15] != "0710" || v[16] != "ABC" || v[17] != "2148" || v[18] != "110" || v[19] != "diesel" || v[22] != "car" {
		t.Fatalf("vehicle row %v", v)
	}
	if hv := h.Vehicle; hv.HSN == nil || *hv.HSN != "0710" || hv.PowerKW == nil || *hv.PowerKW != 110 || hv.FuelType == nil || *hv.FuelType != "diesel" {
		t.Fatalf("json vehicle %+v", hv)
	}
	if p := rows[2]; p[0] != "service_plan" || p[4] != "Motoröl & Filter" || p[14] != "with filter" || p[23] != "10000" || p[24] != "12" || p[25] != "" {
		t.Fatalf("plan row %v", p)
	}
	for _, r := range rows[2:] {
		if len(r) != len(CSVHeader) || r[15] != "" || r[19] != "" || r[22] != "" {
			t.Fatalf("line item carries vehicle columns: %v", r)
		}
		if r[0] != "service_plan" && r[23] != "" {
			t.Fatalf("line item carries plan columns: %v", r)
		}
	}
	var found bool
	for _, r := range rows[1:] {
		if r[0] == "repair_part" && r[4] == "Dichtring, Öl" && r[11] == "1000.00" && r[3] == `Injektor-Dichtungen, "Kupfer"` {
			found = true
		}
		if r[0] == "service" && r[7] == "6.5" && r[8] == "L" && r[14] != `private, "quoted" note` {
			t.Fatalf("notes round-trip %q", r[14])
		}
	}
	if !found {
		t.Fatalf("repair part row missing: %v", rows)
	}

	// Without costs and notes.
	h, _ = f.r.History(f.ctx, f.vid, ExportOptions{})
	buf.Reset()
	_ = WriteCSV(&buf, h)
	rows, _ = csv.NewReader(bytes.NewReader(buf.Bytes()[3:])).ReadAll()
	// The plan's note is part of the plan, not a private note.
	for _, r := range rows[3:] {
		if r[11] != "" || r[14] != "" {
			t.Fatalf("costs/notes leaked: %v", r)
		}
	}

	// Service items with axle (#117): front + rear pair in JSON and CSV without changing CSV column count.
	cats, err := f.svc.ListCategories(f.ctx, false, "")
	if err != nil {
		t.Fatal(err)
	}
	var pads int64
	for _, c := range cats {
		if c.BuiltinKey.String == "brake_pads" {
			pads = c.ID
		}
	}
	if _, _, err := f.svc.Create(f.ctx, servicelog.Input{
		VehicleID: f.vid, ServiceDate: "2026-07-01", OdometerKm: 217000,
		Items: []servicelog.ItemInput{
			{CategoryID: pads, Brand: "ATE", Specification: "Front", Axle: servicelog.AxleFront, CostCents: i64(15000)},
			{CategoryID: pads, Brand: "Brembo", Specification: "Rear", Axle: servicelog.AxleRear, CostCents: i64(12000)},
		},
	}, 0); err != nil {
		t.Fatal(err)
	}
	hAxle, err := f.r.History(f.ctx, f.vid, ExportOptions{IncludeCosts: true, Locale: i18n.Locale{Lang: "en"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(hAxle.Services[0].Items) != 2 || *hAxle.Services[0].Items[0].Axle != "front" || *hAxle.Services[0].Items[1].Axle != "rear" {
		t.Fatalf("axle items in History: %+v", hAxle.Services[0].Items)
	}
	buf.Reset()
	if err := WriteCSV(&buf, hAxle); err != nil {
		t.Fatal(err)
	}
	axleRows, err := csv.NewReader(bytes.NewReader(buf.Bytes()[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	var sawFront, sawRear bool
	for _, r := range axleRows[1:] {
		if len(r) != len(CSVHeader) {
			t.Fatalf("CSV column count %d, want %d", len(r), len(CSVHeader))
		}
		if r[0] == "service" && r[4] == "Brake Pads (front)" && r[5] == "ATE" {
			sawFront = true
		}
		if r[0] == "service" && r[4] == "Brake Pads (rear)" && r[5] == "Brembo" {
			sawRear = true
		}
	}
	if !sawFront || !sawRear {
		t.Fatalf("missing axle rows in CSV: %v", axleRows)
	}
}

func TestExportPerformance(t *testing.T) {
	f := setup(t)
	km := int64(205000)
	for i := 0; i < 500; i++ {
		km += 100
		date := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i*3).Format("2006-01-02")
		if _, _, err := f.svc.Create(f.ctx, servicelog.Input{VehicleID: f.vid, ServiceDate: date, OdometerKm: km,
			Items: []servicelog.ItemInput{{CategoryID: 1, CostCents: i64(5000)}, {CategoryID: 6, CostCents: i64(2000)}}}, 0); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now()
	h, err := f.r.History(f.ctx, f.vid, ExportOptions{IncludeCosts: true, IncludeNotes: true})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := WriteCSV(&buf, h); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 10*time.Second || len(h.Services) != 500 {
		t.Fatalf("500-record export took %v (%d services)", d, len(h.Services))
	}
}

func TestCSVNeutralizesFormulas(t *testing.T) {
	h := History{
		Vehicle: HistoryVehicle{Make: "=HYPERLINK(\"http://x\")", Model: "C 220"},
		Repairs: []HistoryRepair{{CompletedOn: "2026-10-30", Title: "@SUM(A1)", Procedure: "-2+3", OdometerRecorded: true}},
	}
	var buf bytes.Buffer
	if err := WriteCSV(&buf, h); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(bytes.NewReader(buf.Bytes()[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if v := rows[1][3]; v != `'=HYPERLINK("http://x") C 220` {
		t.Fatalf("vehicle %q", v)
	}
	if r := rows[2]; r[3] != "'@SUM(A1)" || r[14] != "'-2+3" || r[2] != "0" {
		t.Fatalf("repair %v", r)
	}
	if got := neutralize([]string{"-12.50", "+5", "a=b"}); strings.Join(got, "|") != "-12.50|+5|a=b" {
		t.Fatalf("numbers and inner signs must stay: %v", got)
	}
}

// TestHoursReports covers a vehicle tracked by hours only (#24): cost per
// operating hour (€840 over 1,250 → 1,450 h = €4.20/h), no distance, and
// hours in the history and CSV.
func TestHoursReports(t *testing.T) {
	f := setup(t)
	f.seed2026(t)
	tractor, err := f.veh.Create(f.ctx, vehicles.Profile{Make: "Deutz", Model: "D 6206", NoOdometer: true,
		InitialMeter: &vehicles.MeterInput{Name: "Engine hours", HoursTenths: 12500, ReadingDate: "2026-01-02"}}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	meters, err := f.veh.Meters(f.ctx, []int64{tractor.ID})
	if err != nil {
		t.Fatal(err)
	}
	meter := meters[tractor.ID][0].ID
	if _, _, err := f.svc.Create(f.ctx, servicelog.Input{VehicleID: tractor.ID, ServiceDate: "2026-06-01", NoOdometerKm: true,
		MeterReadings: []vehicles.HoursReading{{MeterID: meter, HoursTenths: 14500}},
		Items:         []servicelog.ItemInput{{CategoryID: 1, CostCents: i64(84000)}}}, 0); err != nil {
		t.Fatal(err)
	}

	rep, err := f.r.CostReport(f.ctx, tractor.ID, "2026-01-01", "2026-12-31", nil)
	if err != nil {
		t.Fatal(err)
	}
	if rep.DistanceKm != nil || rep.HoursTenths == nil || *rep.HoursTenths != 2000 || rep.CostPerHourCents() == nil || *rep.CostPerHourCents() != 420 {
		t.Fatalf("tractor report %+v", rep)
	}
	// The garage's distance and cost per km ignore the tractor.
	all, err := f.r.CostReport(f.ctx, 0, "2026-01-01", "2026-12-31", nil)
	if err != nil {
		t.Fatal(err)
	}
	if all.DistanceKm == nil || *all.DistanceKm != 20000 || all.HoursTenths != nil {
		t.Fatalf("garage report %+v", all)
	}
	// One reading in the period: not enough data.
	single, err := f.r.CostReport(f.ctx, tractor.ID, "2026-05-01", "2026-12-31", nil)
	if err != nil {
		t.Fatal(err)
	}
	if single.HoursTenths != nil || single.CostPerHourCents() != nil {
		t.Fatalf("single reading %+v", single)
	}

	h, err := f.r.History(f.ctx, tractor.ID, ExportOptions{IncludeCosts: true, Locale: i18n.Default})
	if err != nil {
		t.Fatal(err)
	}
	if h.Vehicle.HasOdometer || len(h.Vehicle.HourMeters) != 1 || h.Vehicle.HourMeters[0].CurrentHours != 1450 {
		t.Fatalf("history vehicle %+v", h.Vehicle)
	}
	if s := h.Services[0]; s.OdometerRecorded || len(s.MeterReadings) != 1 || s.MeterReadings[0].Hours != 1450 {
		t.Fatalf("history service %+v", s)
	}
	var buf bytes.Buffer
	if err := WriteCSV(&buf, h); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(bytes.NewReader(buf.Bytes()[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	// hour_meter and hours are columns 20 and 21.
	if v := rows[1]; v[2] != "" || v[20] != "Engine hours" || v[21] != "1450" {
		t.Fatalf("vehicle row %v", v)
	}
	if s := rows[2]; s[0] != "service" || s[2] != "" || s[20] != "Engine hours" || s[21] != "1450" {
		t.Fatalf("service row %v", s)
	}

	items, _, err := f.r.Timeline(f.ctx, tractor.ID, "", "", 50, 0, AllKinds)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].OdometerRecorded || len(items[0].MeterReadings) != 1 {
		t.Fatalf("timeline %+v", items)
	}
}

func TestHistoryExportWorkLog(t *testing.T) {
	f := setup(t)
	r, err := f.rep.Create(f.ctx, repairs.Input{VehicleID: f.vid, Title: "Timing belt", StartedOn: "2026-03-01"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Create out of chronological order to verify oldest-first sorting in export.
	if _, err := f.rep.CreateWorkLogEntry(f.ctx, r.ID, 0, repairs.WorkLogInput{
		LoggedOn: "2026-03-03", Note: "Torqued tensioner and buttoned up covers", DurationMinutes: i64(90),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.rep.CreateWorkLogEntry(f.ctx, r.ID, 0, repairs.WorkLogInput{
		LoggedOn: "2026-03-01", Note: "Removed accessory belts and crank pulley", DurationMinutes: i64(60),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.rep.CreateWorkLogEntry(f.ctx, r.ID, 0, repairs.WorkLogInput{
		LoggedOn: "2026-03-02", Note: "Waiting for coolant seal to cure",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.rep.SetStatus(f.ctx, r.ID, repairs.StatusCompleted, "2026-03-03", i64(210000)); err != nil {
		t.Fatal(err)
	}

	// IncludeNotes: true -> total_minutes, chronological entries, and notes.
	h, err := f.r.History(f.ctx, f.vid, ExportOptions{IncludeNotes: true, Locale: i18n.Default})
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Repairs) != 1 {
		t.Fatalf("repairs %d, want 1", len(h.Repairs))
	}
	rep := h.Repairs[0]
	if rep.TotalMinutes != 150 || len(rep.WorkLog) != 3 {
		t.Fatalf("total_minutes=%d len=%d", rep.TotalMinutes, len(rep.WorkLog))
	}
	if rep.WorkLog[0].LoggedOn != "2026-03-01" || *rep.WorkLog[0].DurationMinutes != 60 || rep.WorkLog[0].Note != "Removed accessory belts and crank pulley" ||
		rep.WorkLog[1].LoggedOn != "2026-03-02" || rep.WorkLog[1].DurationMinutes != nil || rep.WorkLog[1].Note != "Waiting for coolant seal to cure" ||
		rep.WorkLog[2].LoggedOn != "2026-03-03" || *rep.WorkLog[2].DurationMinutes != 90 || rep.WorkLog[2].Note != "Torqued tensioner and buttoned up covers" {
		t.Fatalf("work_log %+v", rep.WorkLog)
	}

	// IncludeNotes: false -> total_minutes, dates and durations remain; notes omitted in JSON.
	hNoNotes, err := f.r.History(f.ctx, f.vid, ExportOptions{IncludeNotes: false, Locale: i18n.Default})
	if err != nil {
		t.Fatal(err)
	}
	repNoNotes := hNoNotes.Repairs[0]
	if repNoNotes.TotalMinutes != 150 || len(repNoNotes.WorkLog) != 3 {
		t.Fatalf("no-notes total_minutes=%d len=%d", repNoNotes.TotalMinutes, len(repNoNotes.WorkLog))
	}
	for i, wl := range repNoNotes.WorkLog {
		if wl.Note != "" {
			t.Errorf("work_log[%d].Note = %q, want empty", i, wl.Note)
		}
	}
	if *repNoNotes.WorkLog[0].DurationMinutes != 60 || repNoNotes.WorkLog[1].DurationMinutes != nil || *repNoNotes.WorkLog[2].DurationMinutes != 90 {
		t.Fatalf("no-notes durations %+v", repNoNotes.WorkLog)
	}
	raw, err := json.Marshal(repNoNotes)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"note"`) || strings.Contains(string(raw), "Removed accessory") {
		t.Fatalf("JSON leaked note: %s", raw)
	}
}

func TestTyresInReportsAndExports(t *testing.T) {
	f := setup(t)
	f64 := func(v float64) *float64 { return &v }

	summer, err := f.tyr.CreateSet(f.ctx, f.vid, tyres.SetInput{
		Name: "Summer 18", Season: tyres.SeasonSummer, Brand: "Michelin", Model: "Pilot Sport 5",
		SizeFront: "225/40 R18", SizeRear: "255/35 R18", DotFront: "1225", WheelDetails: "Style 791M",
		StorageLocation: "Garage rack", PurchaseDate: ptr("2026-03-10"), PurchaseCostCents: i64(120000),
		Notes: "Private tyre note",
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	winter, err := f.tyr.CreateSet(f.ctx, f.vid, tyres.SetInput{
		Name: "Winter 17", Season: tyres.SeasonWinter, Brand: "Continental", Model: "TS 870",
		PurchaseDate: ptr("2025-10-01"), PurchaseCostCents: i64(80000),
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.tyr.CreateTread(f.ctx, summer.ID, tyres.TreadInput{
		MeasuredOn: "2026-05-01", FrontLeftMM: f64(6.5), FrontRightMM: f64(6.4), RearLeftMM: f64(5.8), RearRightMM: f64(5.9),
	}, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := f.tyr.CreateSwap(f.ctx, f.vid, tyres.SwapInput{
		MountedSetID: &summer.ID, UnmountedSetID: &winter.ID, SwappedOn: "2026-04-01", OdometerKm: i64(206000),
		Notes: "Private swap note",
	}, 0); err != nil {
		t.Fatal(err)
	}

	// Timeline includes tyre_swap and omits when Tyres is false.
	items, total, err := f.r.Timeline(f.ctx, f.vid, "2026-01-01", "2026-12-31", 50, 0, AllKinds)
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || items[0].Kind != KindTyreSwap || items[0].Title != "Summer 18" || items[0].Subtitle != "Winter 17" ||
		items[0].EntityID == nil || *items[0].EntityID != summer.ID || items[0].OdometerKm != 206000 || items[0].Axle != tyres.AxleAll {
		t.Fatalf("timeline = %+v", items)
	}
	hiddenTL, _, err := f.r.Timeline(f.ctx, f.vid, "", "", 50, 0, TimelineKinds{Services: true, Repairs: true, Accessories: true})
	if err != nil || len(hiddenTL) != 0 {
		t.Fatalf("timeline without Tyres: %+v err=%v", hiddenTL, err)
	}

	// History JSON/CSV with costs and notes.
	h, err := f.r.History(f.ctx, f.vid, ExportOptions{IncludeCosts: true, IncludeNotes: true, Locale: i18n.Default})
	if err != nil {
		t.Fatal(err)
	}
	if len(h.TyreSets) != 2 || len(h.TyreSwaps) != 1 {
		t.Fatalf("history tyres: sets=%d swaps=%d", len(h.TyreSets), len(h.TyreSwaps))
	}
	var gotSummer *HistoryTyreSet
	for i := range h.TyreSets {
		if h.TyreSets[i].ID == summer.ID {
			gotSummer = &h.TyreSets[i]
		}
	}
	if gotSummer == nil || !gotSummer.Mounted || gotSummer.PurchaseCostCents == nil || *gotSummer.PurchaseCostCents != 120000 ||
		gotSummer.Notes != "Private tyre note" || gotSummer.LatestTread == nil || *gotSummer.LatestTread.MinDepthMM != 5.8 {
		t.Fatalf("history summer set = %+v", gotSummer)
	}
	if gotSummer.MountedAxle == nil || *gotSummer.MountedAxle != tyres.AxleAll {
		t.Fatalf("history summer mounted_axle = %v", gotSummer.MountedAxle)
	}
	if h.TyreSwaps[0].Notes != "Private swap note" || h.TyreSwaps[0].MountedSetName != "Summer 18" || h.TyreSwaps[0].UnmountedSetName != "Winter 17" ||
		h.TyreSwaps[0].Axle != tyres.AxleAll {
		t.Fatalf("history swap = %+v", h.TyreSwaps[0])
	}

	var buf bytes.Buffer
	if err := WriteCSV(&buf, h); err != nil {
		t.Fatal(err)
	}
	csvBody := buf.String()
	if !strings.Contains(csvBody, "tyre_set,2026-03-10,,Summer 18,Pilot Sport 5,Michelin,summer · 225/40 R18 / 255/35 R18,,,,,1200.00,parts,mounted,Private tyre note") {
		t.Fatalf("CSV missing tyre_set row:\n%s", csvBody)
	}
	if !strings.Contains(csvBody, "tyre_swap,2026-04-01,206000,Summer 18,Winter 17,,,,,,,,,swapped,Private swap note") {
		t.Fatalf("CSV missing tyre_swap row:\n%s", csvBody)
	}

	// History without costs, without notes, and with OmitTyres.
	hClean, err := f.r.History(f.ctx, f.vid, ExportOptions{IncludeCosts: false, IncludeNotes: false, Locale: i18n.Default})
	if err != nil {
		t.Fatal(err)
	}
	rawClean, _ := json.Marshal(hClean)
	if strings.Contains(string(rawClean), "120000") || strings.Contains(string(rawClean), "Private tyre note") || strings.Contains(string(rawClean), "Private swap note") {
		t.Fatalf("history leaked cost/note: %s", rawClean)
	}
	hOmit, err := f.r.History(f.ctx, f.vid, ExportOptions{OmitTyres: true, Locale: i18n.Default})
	if err != nil {
		t.Fatal(err)
	}
	if len(hOmit.TyreSets) != 0 || len(hOmit.TyreSwaps) != 0 {
		t.Fatalf("OmitTyres did not omit tyres: %+v", hOmit)
	}

	// Cost report includes only the 2026 purchase cost when querying 2026.
	rep, err := f.r.CostReport(f.ctx, f.vid, "2026-01-01", "2026-12-31", nil)
	if err != nil {
		t.Fatal(err)
	}
	if rep.TyresCents != 120000 || rep.TotalCents != 120000 || rep.PartsCents != 120000 {
		t.Fatalf("cost report with tyres = %+v", rep.Costs)
	}
	noTyresCost, err := f.r.CostReportFrom(f.ctx, f.vid, "2026-01-01", "2026-12-31", nil, CostSources{Services: true, Repairs: true, Accessories: true})
	if err != nil {
		t.Fatal(err)
	}
	if noTyresCost.TyresCents != 0 || noTyresCost.TotalCents != 0 {
		t.Fatalf("cost report without Tyres source = %+v", noTyresCost.Costs)
	}
}

// Tyre sets carry a wheels cost and attachments (#146): the cost report
// counts tyres plus wheels, the history exports both costs, their total and
// the set's files.
func TestTyreSetWheelsCostAndAttachments(t *testing.T) {
	f := setup(t)
	full, err := f.tyr.CreateSet(f.ctx, f.vid, tyres.SetInput{
		Name: "Winter 17", Season: tyres.SeasonWinter, PurchaseDate: ptr("2026-03-10"),
		PurchaseCostCents: i64(60000), WheelsCostCents: i64(40000),
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.tyr.CreateSet(f.ctx, f.vid, tyres.SetInput{
		Name: "Rims only", Season: tyres.SeasonOther, PurchaseDate: ptr("2026-05-01"), WheelsCostCents: i64(25000),
	}, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := f.tyr.CreateSet(f.ctx, f.vid, tyres.SetInput{Name: "No costs", Season: tyres.SeasonSummer}, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := store.New(f.r.DB.Writer).CreateAttachment(f.ctx, store.CreateAttachmentParams{
		StorageKey: "2026/03/abc", OriginalName: "invoice.pdf", MimeType: "application/pdf", SizeBytes: 10, Purpose: "file",
		TyreSetID: sql.NullInt64{Int64: full.ID, Valid: true}, CreatedAt: "x",
	}); err != nil {
		t.Fatal(err)
	}

	// The spare wheel's cost counts with tyres too (#236).
	if _, _, err := f.tyr.PutSpare(f.ctx, f.vid, tyres.SpareInput{
		Kind: tyres.SpareFullSize, PurchaseDate: ptr("2026-06-01"), PurchaseCostCents: i64(5000),
	}, 0); err != nil {
		t.Fatal(err)
	}

	rep, err := f.r.CostReport(f.ctx, f.vid, "2026-01-01", "2026-12-31", nil)
	if err != nil {
		t.Fatal(err)
	}
	if rep.TyresCents != 130000 || rep.TotalCents != 130000 || rep.PartsCents != 130000 {
		t.Fatalf("cost report = %+v", rep.Costs)
	}
	before, err := f.r.CostReport(f.ctx, f.vid, "2025-01-01", "2025-12-31", nil)
	if err != nil {
		t.Fatal(err)
	}
	if before.TyresCents != 0 {
		t.Fatalf("2025 cost report = %+v", before.Costs)
	}

	h, err := f.r.History(f.ctx, f.vid, ExportOptions{IncludeCosts: true, Locale: i18n.Default})
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]HistoryTyreSet{}
	for _, ts := range h.TyreSets {
		byName[ts.Name] = ts
	}
	w := byName["Winter 17"]
	if w.PurchaseCostCents == nil || *w.PurchaseCostCents != 60000 || w.WheelsCostCents == nil || *w.WheelsCostCents != 40000 ||
		w.TotalCents == nil || *w.TotalCents != 100000 || len(w.Attachments) != 1 || w.Attachments[0].OriginalName != "invoice.pdf" {
		t.Fatalf("winter set = %+v", w)
	}
	if r := byName["Rims only"]; r.PurchaseCostCents != nil || r.TotalCents == nil || *r.TotalCents != 25000 || r.Attachments == nil {
		t.Fatalf("rims set = %+v", r)
	}
	if n := byName["No costs"]; n.TotalCents != nil || n.WheelsCostCents != nil {
		t.Fatalf("set without costs = %+v", n)
	}
	var buf bytes.Buffer
	if err := WriteCSV(&buf, h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "tyre_set,2026-03-10,,Winter 17,,,winter,,,,,1000.00,parts,stored,") {
		t.Fatalf("CSV tyre_set row without the total:\n%s", buf.String())
	}

	hClean, err := f.r.History(f.ctx, f.vid, ExportOptions{OmitAttachments: true, Locale: i18n.Default})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(hClean)
	if strings.Contains(string(raw), "40000") || strings.Contains(string(raw), "total_cents") || strings.Contains(string(raw), "invoice.pdf") {
		t.Fatalf("history leaked costs or attachments: %s", raw)
	}
}

// Fill-ups count as fuel in the cost report (#184), also with fuel logging
// switched off, and not for a role that doesn't see fuel.
func TestFuelInCostReport(t *testing.T) {
	f := setup(t)
	for _, fill := range []struct {
		date  string
		cents any
	}{{"2026-03-01", 7000}, {"2026-04-01", 5500}, {"2026-05-01", nil}, {"2025-12-31", 9999}} {
		if _, err := f.r.DB.Writer.ExecContext(f.ctx, `INSERT INTO fuel_fill_ups (vehicle_id, fill_date, volume_ml, total_cost_cents, created_at, updated_at)
			VALUES (?, ?, 40000, ?, 'x', 'x')`, f.vid, fill.date, fill.cents); err != nil {
			t.Fatal(err)
		}
	}
	rep, err := f.r.CostReport(f.ctx, f.vid, "2026-01-01", "2026-12-31", nil)
	if err != nil {
		t.Fatal(err)
	}
	if rep.FuelCents != 12500 || rep.TotalCents != 12500 || rep.OtherCents != 12500 {
		t.Fatalf("cost report with fuel = %+v", rep.Costs)
	}
	garage, err := f.r.CostReport(f.ctx, 0, "2026-01-01", "2026-12-31", nil)
	if err != nil {
		t.Fatal(err)
	}
	if garage.FuelCents != 12500 || len(garage.ByVehicle) != 1 || garage.ByVehicle[0].FuelCents != 12500 {
		t.Fatalf("garage cost report with fuel = %+v", garage)
	}
	noFuel, err := f.r.CostReportFrom(f.ctx, f.vid, "2026-01-01", "2026-12-31", nil, CostSources{Services: true, Repairs: true, Accessories: true, Tyres: true})
	if err != nil {
		t.Fatal(err)
	}
	if noFuel.FuelCents != 0 || noFuel.TotalCents != 0 {
		t.Fatalf("cost report without Fuel source = %+v", noFuel.Costs)
	}
}

// The spare wheel is part of the history (#236): costs and notes only when
// included, gone with the tyres, and a row of its own in the CSV.
func TestSpareWheelInHistory(t *testing.T) {
	f := setup(t)
	h, err := f.r.History(f.ctx, f.vid, ExportOptions{IncludeCosts: true, IncludeNotes: true, Locale: i18n.Default})
	if err != nil {
		t.Fatal(err)
	}
	if h.SpareWheel != nil {
		t.Fatalf("spare wheel without one recorded: %+v", h.SpareWheel)
	}
	if raw, _ := json.Marshal(h); strings.Contains(string(raw), "spare_wheel") {
		t.Fatalf("history without a spare names one: %s", raw)
	}

	tread, pressure := 7.5, 4.2
	if _, _, err := f.tyr.PutSpare(f.ctx, f.vid, tyres.SpareInput{
		Kind: tyres.SpareSpaceSaver, Brand: "Continental", Model: "sContact", Size: "T125/70 R17", Dot: "2319",
		TreadMM: &tread, WheelType: ptr(tyres.SpareWheelSteel), WheelSize: "4Jx17", Location: ptr(tyres.SpareLocationTrunk),
		PressureBar: &pressure, MaxSpeedKmh: i64(80), PurchaseDate: ptr("2026-02-01"), PurchaseCostCents: i64(9900),
		LastCheckedOn: ptr("2026-09-01"), Notes: "Private spare note",
	}, 0); err != nil {
		t.Fatal(err)
	}

	h, err = f.r.History(f.ctx, f.vid, ExportOptions{IncludeCosts: true, IncludeNotes: true, Locale: i18n.Default})
	if err != nil {
		t.Fatal(err)
	}
	sp := h.SpareWheel
	if sp == nil || sp.Kind != tyres.SpareSpaceSaver || sp.Brand != "Continental" || sp.Size != "T125/70 R17" || sp.Dot != "2319" ||
		sp.TreadMM == nil || *sp.TreadMM != 7.5 || sp.WheelType == nil || *sp.WheelType != "steel" || sp.WheelSize != "4Jx17" ||
		sp.Location == nil || *sp.Location != "trunk" || sp.PressureBar == nil || *sp.PressureBar != 4.2 ||
		sp.MaxSpeedKmh == nil || *sp.MaxSpeedKmh != 80 || sp.PurchaseDate == nil || *sp.PurchaseDate != "2026-02-01" ||
		sp.PurchaseCostCents == nil || *sp.PurchaseCostCents != 9900 || sp.LastCheckedOn == nil || *sp.LastCheckedOn != "2026-09-01" ||
		sp.Notes != "Private spare note" {
		t.Fatalf("history spare wheel = %+v", sp)
	}

	var buf bytes.Buffer
	if err := WriteCSV(&buf, h); err != nil {
		t.Fatal(err)
	}
	if want := "spare_wheel,2026-02-01,,space_saver,sContact,Continental,T125/70 R17 · steel · 4Jx17,,,2319,,99.00,parts,trunk,Private spare note"; !strings.Contains(buf.String(), want) {
		t.Fatalf("CSV missing %q:\n%s", want, buf.String())
	}

	clean, err := f.r.History(f.ctx, f.vid, ExportOptions{Locale: i18n.Default})
	if err != nil {
		t.Fatal(err)
	}
	if clean.SpareWheel == nil || clean.SpareWheel.PurchaseCostCents != nil || clean.SpareWheel.Notes != "" {
		t.Fatalf("spare wheel without costs and notes = %+v", clean.SpareWheel)
	}
	raw, _ := json.Marshal(clean)
	if strings.Contains(string(raw), "9900") || strings.Contains(string(raw), "Private spare note") || strings.Contains(string(raw), "purchase_cost_cents") {
		t.Fatalf("history leaked the spare's cost or note: %s", raw)
	}

	omit, err := f.r.History(f.ctx, f.vid, ExportOptions{IncludeCosts: true, IncludeNotes: true, OmitTyres: true, Locale: i18n.Default})
	if err != nil {
		t.Fatal(err)
	}
	if omit.SpareWheel != nil {
		t.Fatalf("OmitTyres kept the spare wheel: %+v", omit.SpareWheel)
	}
}

// Fill-ups join the history only with IncludeFuel (#217), oldest first, with
// costs and notes only when included.
func TestFillUpsInHistory(t *testing.T) {
	f := setup(t)
	if _, err := f.r.DB.Writer.ExecContext(f.ctx, `UPDATE vehicles SET fuel_logging = 1 WHERE id = ?`, f.vid); err != nil {
		t.Fatal(err)
	}
	for _, fill := range []struct {
		date  string
		odo   any
		price any
		total any
		full  int
		notes string
	}{{"2026-05-01", 215000, 180.5, 7220, 1, "Aral"}, {"2026-03-01", nil, nil, nil, 0, ""}} {
		if _, err := f.r.DB.Writer.ExecContext(f.ctx, `INSERT INTO fuel_fill_ups (vehicle_id, fill_date, odometer_km, volume_ml, price_per_l_cents,
			total_cost_cents, full_tank, missed_previous, notes, created_at, updated_at) VALUES (?, ?, ?, 40000, ?, ?, ?, 1, ?, 'x', 'x')`,
			f.vid, fill.date, fill.odo, fill.price, fill.total, fill.full, fill.notes); err != nil {
			t.Fatal(err)
		}
	}

	h, err := f.r.History(f.ctx, f.vid, ExportOptions{IncludeCosts: true, IncludeNotes: true, Locale: i18n.Default})
	if err != nil {
		t.Fatal(err)
	}
	if !h.Vehicle.FuelLogging || h.FillUps != nil {
		t.Fatalf("history without IncludeFuel: fuel_logging %v, fill-ups %+v", h.Vehicle.FuelLogging, h.FillUps)
	}
	if raw, _ := json.Marshal(h); strings.Contains(string(raw), "fill_ups") {
		t.Fatalf("history without IncludeFuel names fill-ups: %s", raw)
	}

	h, err = f.r.History(f.ctx, f.vid, ExportOptions{IncludeCosts: true, IncludeNotes: true, IncludeFuel: true, Locale: i18n.Default})
	if err != nil {
		t.Fatal(err)
	}
	if len(h.FillUps) != 2 || h.FillUps[0].Date != "2026-03-01" || h.FillUps[1].Date != "2026-05-01" {
		t.Fatalf("fill-ups = %+v", h.FillUps)
	}
	first, last := h.FillUps[0], h.FillUps[1]
	if first.OdometerKm != nil || first.PricePerLCents != nil || first.TotalCostCents != nil || first.FullTank || !first.MissedPrevious {
		t.Fatalf("first fill-up = %+v", first)
	}
	if last.OdometerKm == nil || *last.OdometerKm != 215000 || last.VolumeMl != 40000 || last.PricePerLCents == nil || *last.PricePerLCents != 180.5 ||
		last.TotalCostCents == nil || *last.TotalCostCents != 7220 || !last.FullTank || last.Notes != "Aral" {
		t.Fatalf("last fill-up = %+v", last)
	}

	h, err = f.r.History(f.ctx, f.vid, ExportOptions{IncludeFuel: true, Locale: i18n.Default})
	if err != nil {
		t.Fatal(err)
	}
	if l := h.FillUps[1]; l.PricePerLCents != nil || l.TotalCostCents != nil || l.Notes != "" || l.VolumeMl != 40000 {
		t.Fatalf("fill-up without costs and notes = %+v", l)
	}
}
