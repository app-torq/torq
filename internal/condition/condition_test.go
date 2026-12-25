package condition

import (
	"context"
	"database/sql"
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
	return &Service{DB: d, Clock: clk, Vehicles: veh}, v.ID, ctx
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

func reportReadings(t *testing.T, s *Service, ctx context.Context, vid int64) []store.ListOdometerReadingsRow {
	t.Helper()
	rs, err := s.Vehicles.Readings(ctx, vid, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	var out []store.ListOdometerReadingsRow
	for _, r := range rs {
		if r.Source == vehicles.SourceConditionReport {
			out = append(out, r)
		}
	}
	return out
}

func areaByCode(t *testing.T, r Report, area string) Area {
	t.Helper()
	for _, a := range r.Areas {
		if a.Area == area {
			return a
		}
	}
	t.Fatalf("report has no area %s", area)
	return Area{}
}

func TestValidation(t *testing.T) {
	s, vid, ctx := setup(t)
	ok := func(in Input) {
		t.Helper()
		if _, err := s.Create(ctx, vid, in, 0); err != nil {
			t.Fatalf("%+v: %v", in, err)
		}
	}
	bad := func(in Input, field, want string) {
		t.Helper()
		_, err := s.Create(ctx, vid, in, 0)
		if got := fields(t, err)[field]; got != want {
			t.Fatalf("%s = %q, want %q (%v)", field, got, want, err)
		}
	}
	bad(Input{}, "report_date", "validation.required")
	bad(Input{ReportDate: "30.10.2026"}, "report_date", "validation.date")
	bad(Input{ReportDate: "2026-10-31"}, "report_date", "validation.future_date")
	bad(Input{ReportDate: "2026-10-30", OdometerKm: i64(-1)}, "odometer_km", "validation.non_negative")
	ok(Input{ReportDate: "2026-10-30", Title: strings.Repeat("ä", 120)})
	bad(Input{ReportDate: "2026-10-30", Title: strings.Repeat("ä", 121)}, "title", "validation.length")
	bad(Input{ReportDate: "2026-10-30", Notes: strings.Repeat("x", 5001)}, "notes", "validation.length")

	ok(Input{ReportDate: "2026-10-30", Measurements: Measurements{TreadFrontLeftMm: f64(50), PadRearMm: f64(50), DiscFrontMm: f64(100), TreadRearMm: f64(0)}})
	bad(Input{ReportDate: "2026-10-30", Measurements: Measurements{TreadRearRightMm: f64(50.1)}}, "measurements.tread_rear_right_mm", "validation.range")
	bad(Input{ReportDate: "2026-10-30", Measurements: Measurements{PadFrontMm: f64(50.1)}}, "measurements.pad_front_mm", "validation.range")
	bad(Input{ReportDate: "2026-10-30", Measurements: Measurements{DiscRearMm: f64(100.1)}}, "measurements.disc_rear_mm", "validation.range")
	bad(Input{ReportDate: "2026-10-30", Measurements: Measurements{TreadFrontMm: f64(-0.1)}}, "measurements.tread_front_mm", "validation.range")

	bad(Input{ReportDate: "2026-10-30", Areas: []AreaInput{{Area: "roof", Rating: RatingGood}}}, "areas", "validation.invalid_choice")
	bad(Input{ReportDate: "2026-10-30", Areas: []AreaInput{{Area: AreaLeaks}, {Area: AreaLeaks}}}, "areas", "validation.invalid_choice")
	bad(Input{ReportDate: "2026-10-30", Areas: []AreaInput{{Area: AreaLeaks, Rating: "bad"}}}, "areas.leaks.rating", "validation.invalid_choice")
	bad(Input{ReportDate: "2026-10-30", Areas: []AreaInput{{Area: AreaLeaks, Note: strings.Repeat("x", 2001)}}}, "areas.leaks.note", "validation.length")

	if _, err := s.Create(ctx, vid+100, Input{ReportDate: "2026-10-30"}, 0); code(t, err) != "not_found" {
		t.Fatalf("unknown vehicle: %v", err)
	}
}

func TestCreateHasSixAreasAndReplaceKeepsOmitted(t *testing.T) {
	s, vid, ctx := setup(t)
	r, err := s.Create(ctx, vid, Input{
		ReportDate: "2026-10-20", Title: "  Before winter ", Notes: " Walk-around ",
		Areas:        []AreaInput{{Area: AreaBrakes, Rating: RatingPoor, Note: " Pads low "}, {Area: AreaBodyPaint, Rating: RatingGood}},
		Measurements: Measurements{PadFrontMm: f64(3.5)},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if r.Title != "Before winter" || r.Notes != "Walk-around" || !r.PadFrontMm.Valid || r.PadFrontMm.Float64 != 3.5 || r.TreadFrontLeftMm.Valid {
		t.Fatalf("created %+v", r.ConditionReport)
	}
	if len(r.Areas) != 6 {
		t.Fatalf("areas %d", len(r.Areas))
	}
	for i, a := range r.Areas {
		if a.Area != Areas[i] {
			t.Fatalf("area %d is %s", i, a.Area)
		}
	}
	if a := areaByCode(t, r, AreaBrakes); a.Rating != RatingPoor || a.Note != "Pads low" {
		t.Fatalf("brakes %+v", a)
	}
	if a := areaByCode(t, r, AreaLeaks); a.Rating != RatingNotChecked || a.Note != "" {
		t.Fatalf("leaks %+v", a)
	}
	if r.Counts != (Counts{Good: 1, Poor: 1, NotChecked: 4}) {
		t.Fatalf("counts %+v", r.Counts)
	}

	f, err := s.CreateFinding(ctx, r.ID, AreaBrakes, FindingInput{Description: "Front pads at 3 mm"}, 0)
	if err != nil {
		t.Fatal(err)
	}

	// Replace: listed areas change, others stay; findings stay.
	r, err = s.Replace(ctx, r.ID, Input{
		ReportDate: "2026-10-21", Areas: []AreaInput{{Area: AreaBrakes, Rating: RatingFair}, {Area: AreaLeaks, Rating: RatingGood, Note: "Dry"}},
		Measurements: Measurements{DiscFrontMm: f64(24)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if r.ReportDate != "2026-10-21" || r.Title != "" || r.PadFrontMm.Valid || !r.DiscFrontMm.Valid {
		t.Fatalf("replaced %+v", r.ConditionReport)
	}
	if a := areaByCode(t, r, AreaBodyPaint); a.Rating != RatingGood {
		t.Fatalf("omitted area changed %+v", a)
	}
	if a := areaByCode(t, r, AreaLeaks); a.Rating != RatingGood || a.Note != "Dry" {
		t.Fatalf("leaks %+v", a)
	}
	brakes := areaByCode(t, r, AreaBrakes)
	if brakes.Rating != RatingFair || brakes.Note != "" || len(brakes.Findings) != 1 || brakes.Findings[0].ID != f.ID {
		t.Fatalf("brakes %+v", brakes)
	}
	if _, err := s.Replace(ctx, r.ID+100, Input{ReportDate: "2026-10-21"}); code(t, err) != "not_found" {
		t.Fatalf("replace missing: %v", err)
	}
}

func TestReadingRecordedReplacedAndDeleted(t *testing.T) {
	s, vid, ctx := setup(t)
	r, err := s.Create(ctx, vid, Input{ReportDate: "2026-10-20", OdometerKm: i64(50500)}, 0)
	if err != nil {
		t.Fatal(err)
	}
	v, _ := s.Vehicles.Get(ctx, vid)
	if v.CurrentOdometerKm != 50500 {
		t.Fatalf("odometer %d", v.CurrentOdometerKm)
	}
	rs := reportReadings(t, s, ctx, vid)
	if len(rs) != 1 || rs[0].ConditionReportID.Int64 != r.ID || rs[0].OdometerKm != 50500 || rs[0].ReadingDate != "2026-10-20" {
		t.Fatalf("readings %+v", rs)
	}
	if _, err := s.Vehicles.DeleteReading(ctx, vid, rs[0].ID, false); code(t, err) != "odometer.reading_linked" {
		t.Fatalf("deleting a report reading: %v", err)
	}

	if _, err := s.Replace(ctx, r.ID, Input{ReportDate: "2026-10-22", OdometerKm: i64(50700)}); err != nil {
		t.Fatal(err)
	}
	rs = reportReadings(t, s, ctx, vid)
	if len(rs) != 1 || rs[0].OdometerKm != 50700 || rs[0].ReadingDate != "2026-10-22" {
		t.Fatalf("replaced readings %+v", rs)
	}
	if _, err := s.Replace(ctx, r.ID, Input{ReportDate: "2026-10-22"}); err != nil {
		t.Fatal(err)
	}
	if rs := reportReadings(t, s, ctx, vid); len(rs) != 0 {
		t.Fatalf("readings without odometer %+v", rs)
	}
	if _, err := s.Replace(ctx, r.ID, Input{ReportDate: "2026-10-22", OdometerKm: i64(50800)}); err != nil {
		t.Fatal(err)
	}

	var removed []string
	s.CollectReportFiles = func(_ context.Context, _ *sql.Tx, id int64) ([]string, error) {
		if id != r.ID {
			t.Fatalf("collect for %d", id)
		}
		return []string{"2026/10/a"}, nil
	}
	s.RemoveFiles = func(keys []string) { removed = append(removed, keys...) }
	if err := s.Delete(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	if rs := reportReadings(t, s, ctx, vid); len(rs) != 0 {
		t.Fatalf("readings after delete %+v", rs)
	}
	if len(removed) != 1 || removed[0] != "2026/10/a" {
		t.Fatalf("removed %v", removed)
	}
	v, _ = s.Vehicles.Get(ctx, vid)
	if v.CurrentOdometerKm != 50800 {
		t.Fatalf("odometer after delete %d", v.CurrentOdometerKm)
	}
	if _, err := s.Get(ctx, r.ID); code(t, err) != "not_found" {
		t.Fatalf("get deleted: %v", err)
	}
	if err := s.Delete(ctx, r.ID); code(t, err) != "not_found" {
		t.Fatalf("delete twice: %v", err)
	}
}

func TestOdometerIgnoredWithoutOdometer(t *testing.T) {
	s, _, ctx := setup(t)
	v, err := s.Vehicles.Create(ctx, vehicles.Profile{Make: "Fendt", Model: "Vario", NoOdometer: true,
		InitialMeter: &vehicles.MeterInput{Name: "Engine", HoursTenths: 100}}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.Create(ctx, v.ID, Input{ReportDate: "2026-10-20", OdometerKm: i64(100)}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if r.OdometerKm.Valid {
		t.Fatalf("odometer kept %+v", r.ConditionReport)
	}
}

func TestListSummaries(t *testing.T) {
	s, vid, ctx := setup(t)
	old, err := s.Create(ctx, vid, Input{ReportDate: "2026-04-01", Areas: []AreaInput{{Area: AreaTyres, Rating: RatingGood}}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	cur, err := s.Create(ctx, vid, Input{ReportDate: "2026-10-01", Measurements: Measurements{TreadFrontLeftMm: f64(4.2)},
		Areas: []AreaInput{{Area: AreaTyres, Rating: RatingFair}, {Area: AreaUnderbodyRust, Rating: RatingPoor}}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	f1, _ := s.CreateFinding(ctx, cur.ID, AreaUnderbodyRust, FindingInput{Description: "Rust at rear arch"}, 0)
	if _, err := s.CreateFinding(ctx, cur.ID, AreaUnderbodyRust, FindingInput{Description: "Sill", Fixed: true}, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateFinding(ctx, cur.ID, AreaTyres, FindingInput{Description: "Cut in sidewall"}, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateFinding(ctx, f1.ID, FindingInput{Description: "Rust at rear arch", Fixed: true}); err != nil {
		t.Fatal(err)
	}

	list, err := s.List(ctx, vid)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != cur.ID || list[1].ID != old.ID {
		t.Fatalf("order %+v", list)
	}
	if want := (Counts{Fair: 1, Poor: 1, NotChecked: 4, Findings: 3, OpenFindings: 1}); list[0].Counts != want {
		t.Fatalf("counts %+v", list[0].Counts)
	}
	if want := (Counts{Good: 1, NotChecked: 5}); list[1].Counts != want {
		t.Fatalf("old counts %+v", list[1].Counts)
	}
	if len(list[0].Areas) != 6 || list[0].Areas[4].Area != AreaTyres || list[0].Areas[4].Rating != RatingFair || !list[0].TreadFrontLeftMm.Valid {
		t.Fatalf("summary %+v", list[0])
	}
	if _, err := s.List(ctx, vid+100); code(t, err) != "not_found" {
		t.Fatalf("list unknown vehicle: %v", err)
	}
}

func TestFindings(t *testing.T) {
	s, vid, ctx := setup(t)
	r, err := s.Create(ctx, vid, Input{ReportDate: "2026-10-01"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateFinding(ctx, r.ID, "roof", FindingInput{Description: "x"}, 0); code(t, err) != "not_found" {
		t.Fatalf("unknown area: %v", err)
	}
	if _, err := s.CreateFinding(ctx, r.ID+100, AreaLeaks, FindingInput{Description: "x"}, 0); code(t, err) != "not_found" {
		t.Fatalf("unknown report: %v", err)
	}
	if _, err := s.CreateFinding(ctx, r.ID, AreaLeaks, FindingInput{Description: "  "}, 0); fields(t, err)["description"] != "validation.required" {
		t.Fatalf("empty: %v", err)
	}
	if _, err := s.CreateFinding(ctx, r.ID, AreaLeaks, FindingInput{Description: strings.Repeat("x", 501)}, 0); fields(t, err)["description"] != "validation.length" {
		t.Fatalf("long: %v", err)
	}
	f1, err := s.CreateFinding(ctx, r.ID, AreaLeaks, FindingInput{Description: " Oil at sump "}, 0)
	if err != nil {
		t.Fatal(err)
	}
	f2, err := s.CreateFinding(ctx, r.ID, AreaLeaks, FindingInput{Description: strings.Repeat("x", 500), Fixed: true}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if f1.Description != "Oil at sump" || f1.Fixed != 0 || f1.Area != AreaLeaks || f1.ReportID != r.ID || f1.VehicleID != vid || f2.SortOrder != f1.SortOrder+1 {
		t.Fatalf("findings %+v %+v", f1, f2)
	}

	f1, err = s.UpdateFinding(ctx, f1.ID, FindingInput{Description: "Oil at sump gasket", Fixed: true})
	if err != nil || f1.Fixed != 1 || f1.Description != "Oil at sump gasket" {
		t.Fatalf("update %+v %v", f1, err)
	}
	if _, err := s.UpdateFinding(ctx, f1.ID+100, FindingInput{Description: "x"}); code(t, err) != "not_found" {
		t.Fatalf("update missing: %v", err)
	}

	// Repair link: once only.
	if _, err := s.LinkRepair(ctx, f1.ID, 0); err == nil {
		t.Fatal("linked to a missing repair")
	}
	q := store.New(s.DB.Writer)
	rep, err := q.CreateRepair(ctx, store.CreateRepairParams{VehicleID: vid, Title: "Sump gasket", Status: "planned", CreatedAt: "x", UpdatedAt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	f1, err = s.LinkRepair(ctx, f1.ID, rep.ID)
	if err != nil || f1.RepairLogID.Int64 != rep.ID {
		t.Fatalf("link %+v %v", f1, err)
	}
	if _, err := s.LinkRepair(ctx, f1.ID, rep.ID); code(t, err) != CodeFindingHasRepair {
		t.Fatalf("second link: %v", err)
	}
	o, ok, err := s.RepairOrigin(ctx, rep.ID)
	if err != nil || !ok || o.FindingID != f1.ID || o.ReportID != r.ID || o.ReportDate != "2026-10-01" || o.Area != AreaLeaks {
		t.Fatalf("origin %+v %v %v", o, ok, err)
	}
	if _, ok, _ := s.RepairOrigin(ctx, rep.ID+100); ok {
		t.Fatal("origin for an unrelated repair")
	}

	var removed []string
	s.CollectFindingFiles = func(_ context.Context, _ *sql.Tx, id int64) ([]string, error) {
		if id != f2.ID {
			t.Fatalf("collect for %d", id)
		}
		return []string{"2026/10/b"}, nil
	}
	s.RemoveFiles = func(keys []string) { removed = append(removed, keys...) }
	if err := s.DeleteFinding(ctx, f2.ID); err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0] != "2026/10/b" {
		t.Fatalf("removed %v", removed)
	}
	if _, err := s.GetFinding(ctx, f2.ID); code(t, err) != "not_found" {
		t.Fatalf("get deleted: %v", err)
	}
	// Deleting the report keeps the repair project.
	if err := s.Delete(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := q.GetRepair(ctx, rep.ID); err != nil {
		t.Fatalf("repair gone with the report: %v", err)
	}
}
