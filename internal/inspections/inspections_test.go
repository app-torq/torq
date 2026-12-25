package inspections

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/reminders"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/testutil"
	"github.com/app-torq/torq/internal/vehicles"
)

type fixture struct {
	s         *Service
	rem       *reminders.Service
	vid       int64
	ctx       context.Context
	removed   []string
	collected map[int64][]string
}

func setup(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	d := testutil.NewDB(t)
	clk := testutil.FixedClock(t, "2026-10-30")
	veh := &vehicles.Service{DB: d, Clock: clk}
	rem := &reminders.Service{DB: d, Clock: clk, Vehicles: veh}
	veh.AfterOdometerChange = rem.EvaluateVehicle
	v, err := veh.Create(ctx, vehicles.Profile{Make: "VW", Model: "Golf"}, 50000, 0)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{rem: rem, vid: v.ID, ctx: ctx, collected: map[int64][]string{}}
	f.s = &Service{DB: d, Clock: clk, Vehicles: veh,
		CollectTypeFiles: func(_ context.Context, _ *sql.Tx, id int64) ([]string, error) { return f.collected[id], nil },
		RemoveFiles:      func(keys []string) { f.removed = append(f.removed, keys...) },
	}
	if err := f.s.SetTracking(ctx, v.ID, true); err != nil {
		t.Fatal(err)
	}
	return f
}

func i64(v int64) *int64    { return &v }
func str(v string) *string  { return &v }
func code(err error) string { e, _ := apperr.As(err); return codeOf(e) }

func codeOf(e *apperr.Error) string {
	if e == nil {
		return ""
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

func (f *fixture) typ(t *testing.T, name string, months int64) Type {
	t.Helper()
	ty, err := f.s.CreateType(f.ctx, f.vid, TypeInput{Name: name, IntervalMonths: i64(months)})
	if err != nil {
		t.Fatal(err)
	}
	return ty
}

func (f *fixture) reminder(t *testing.T, typeID int64) (store.Reminder, bool) {
	t.Helper()
	r, err := store.New(f.s.DB.Reader).GetReminderForInspectionType(f.ctx, sql.NullInt64{Int64: typeID, Valid: true})
	if err == sql.ErrNoRows {
		return r, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return r, true
}

func TestTypes(t *testing.T) {
	f := setup(t)
	bad := func(in TypeInput, field, want string) {
		t.Helper()
		_, err := f.s.CreateType(f.ctx, f.vid, in)
		if got := fields(t, err)[field]; got != want {
			t.Fatalf("%s = %q, want %q", field, got, want)
		}
	}
	bad(TypeInput{Name: " ", IntervalMonths: i64(24)}, "name", "validation.required")
	bad(TypeInput{Name: strings.Repeat("ü", 61), IntervalMonths: i64(24)}, "name", "validation.length")
	bad(TypeInput{Name: "HU"}, "interval_months", "validation.required")
	bad(TypeInput{Name: "HU", IntervalMonths: i64(0)}, "interval_months", "validation.range")
	bad(TypeInput{Name: "HU", IntervalMonths: i64(121)}, "interval_months", "validation.range")
	bad(TypeInput{Name: "HU", IntervalMonths: i64(12), LeadDays: i64(366)}, "lead_days", "validation.range")
	bad(TypeInput{Name: "HU", IntervalMonths: i64(12), LeadDays: i64(-1)}, "lead_days", "validation.range")

	tuv := f.typ(t, " TÜV ", 24)
	if tuv.Name != "TÜV" || tuv.LeadDays != DefaultLeadDays || tuv.LatestInspectionID.Valid || tuv.NextDueDate.Valid {
		t.Fatalf("created %+v", tuv)
	}
	if _, err := f.s.CreateType(f.ctx, f.vid, TypeInput{Name: "tüv", IntervalMonths: i64(12)}); code(err) != CodeTypeNameTaken {
		t.Fatalf("duplicate name: %v", err)
	}
	au := f.typ(t, "AU", 24)
	if _, err := f.s.UpdateType(f.ctx, au.ID, TypeInput{Name: "Tüv", IntervalMonths: i64(12)}); code(err) != CodeTypeNameTaken {
		t.Fatalf("rename to taken name: %v", err)
	}
	// Renaming to its own name in another case is fine; omitted lead stays.
	if _, err := f.s.UpdateType(f.ctx, tuv.ID, TypeInput{Name: "TÜV", IntervalMonths: i64(24), LeadDays: i64(60)}); err != nil {
		t.Fatal(err)
	}
	up, err := f.s.UpdateType(f.ctx, tuv.ID, TypeInput{Name: "tüv", IntervalMonths: i64(12)})
	if err != nil || up.Name != "tüv" || up.LeadDays != 60 || up.IntervalMonths != 12 {
		t.Fatalf("update %+v %v", up, err)
	}
	list, err := f.s.ListTypes(f.ctx, f.vid)
	if err != nil || len(list) != 2 || list[0].Name != "AU" {
		t.Fatalf("list %+v %v", list, err)
	}
}

func TestInspectionValidation(t *testing.T) {
	f := setup(t)
	ty := f.typ(t, "HU", 24)
	ok := Input{InspectionTypeID: ty.ID, InspectionDate: "2026-10-01", Result: ResultPassed}
	bad := func(mod func(in *Input), field, want string) {
		t.Helper()
		in := ok
		in.Defects = nil
		mod(&in)
		_, err := f.s.Create(f.ctx, f.vid, in, 0)
		if got := fields(t, err)[field]; got != want {
			t.Fatalf("%s = %q, want %q (%v)", field, got, want, err)
		}
	}
	bad(func(in *Input) { in.InspectionTypeID = 0 }, "inspection_type_id", "validation.required")
	bad(func(in *Input) { in.InspectionTypeID = ty.ID + 100 }, "inspection_type_id", "validation.invalid_choice")
	bad(func(in *Input) { in.InspectionDate = "" }, "inspection_date", "validation.required")
	bad(func(in *Input) { in.InspectionDate = "01.10.2026" }, "inspection_date", "validation.date")
	bad(func(in *Input) { in.InspectionDate = "2026-10-31" }, "inspection_date", "validation.future_date")
	bad(func(in *Input) { in.OdometerKm = i64(-1) }, "odometer_km", "validation.non_negative")
	bad(func(in *Input) { in.Result = "" }, "result", "validation.required")
	bad(func(in *Input) { in.Result = "ok" }, "result", "validation.invalid_choice")
	bad(func(in *Input) { in.Notes = strings.Repeat("x", 5001) }, "notes", "validation.length")
	bad(func(in *Input) { in.NextDueDate = str("2026-13-01") }, "next_due_date", "validation.date")
	bad(func(in *Input) { in.NextDueDate = str("2026-09-30") }, "next_due_date", CodeNextDueBeforeInspection)
	bad(func(in *Input) { in.Defects = make([]DefectInput, 51) }, "defects", "validation.length")
	bad(func(in *Input) { in.Defects = []DefectInput{{Description: " "}} }, "defects.0.description", "validation.required")
	bad(func(in *Input) {
		in.Defects = []DefectInput{{Description: "a"}, {Description: strings.Repeat("x", 301)}}
	}, "defects.1.description", "validation.length")
	bad(func(in *Input) { in.Defects = []DefectInput{{ID: 99, Description: "a"}} }, "defects.0.id", "validation.invalid")

	// Another vehicle's type is not a choice.
	v2, err := f.s.Vehicles.Create(f.ctx, vehicles.Profile{Make: "BMW", Model: "E30"}, 1000, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetTracking(f.ctx, v2.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Create(f.ctx, v2.ID, ok, 0); fields(t, err)["inspection_type_id"] != "validation.invalid_choice" {
		t.Fatalf("other vehicle's type: %v", err)
	}
	// The same day as the inspection is a valid next due date.
	in := ok
	in.NextDueDate = str("2026-10-01")
	if _, err := f.s.Create(f.ctx, f.vid, in, 0); err != nil {
		t.Fatal(err)
	}
}

func TestNextDueDefault(t *testing.T) {
	f := setup(t)
	ty := f.typ(t, "HU", 1)
	in, err := f.s.Create(f.ctx, f.vid, Input{InspectionTypeID: ty.ID, InspectionDate: "2026-01-31", Result: ResultPassed}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if in.NextDueDate.String != "2026-02-28" || in.TypeName != "HU" {
		t.Fatalf("next due %+v", in.Inspection)
	}
	// An explicit date wins on create; on replace null clears it.
	in2, err := f.s.Create(f.ctx, f.vid, Input{InspectionTypeID: ty.ID, InspectionDate: "2026-03-01", Result: ResultFailed, NextDueDate: str("2026-04-01")}, 0)
	if err != nil || in2.NextDueDate.String != "2026-04-01" {
		t.Fatalf("explicit %+v %v", in2.Inspection, err)
	}
	rep, err := f.s.Replace(f.ctx, in2.ID, Input{InspectionTypeID: ty.ID, InspectionDate: "2026-03-01", Result: ResultFailed})
	if err != nil || rep.NextDueDate.Valid {
		t.Fatalf("cleared %+v %v", rep.Inspection, err)
	}
}

func TestDefectReconcileKeepsRepairLink(t *testing.T) {
	f := setup(t)
	ty := f.typ(t, "HU", 24)
	in, err := f.s.Create(f.ctx, f.vid, Input{
		InspectionTypeID: ty.ID, InspectionDate: "2026-10-01", Result: ResultPassedWithDefects,
		Defects: []DefectInput{{Description: " Left low beam misaligned "}, {Description: "Brake hose cracked"}, {Description: "Wiper"}},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.Defects) != 3 || in.Defects[0].Description != "Left low beam misaligned" {
		t.Fatalf("defects %+v", in.Defects)
	}
	// A repair project to link to.
	var repairID int64
	if err := f.s.DB.Writer.QueryRowContext(f.ctx, `INSERT INTO repair_logs (vehicle_id, title, status, created_at, updated_at)
		VALUES (?, 'Brake hose', 'planned', '2026-10-01T00:00:00Z', '2026-10-01T00:00:00Z') RETURNING id`, f.vid).Scan(&repairID); err != nil {
		t.Fatal(err)
	}
	hose := in.Defects[1]
	d, err := f.s.LinkDefectRepair(f.ctx, hose.ID, repairID)
	if err != nil || d.RepairLogID.Int64 != repairID || d.VehicleID != f.vid {
		t.Fatalf("link %+v %v", d, err)
	}
	if _, err := f.s.LinkDefectRepair(f.ctx, hose.ID, repairID); code(err) != CodeDefectHasRepair {
		t.Fatalf("second link: %v", err)
	}
	o, found, err := f.s.DefectOrigin(f.ctx, repairID)
	if err != nil || !found || o.InspectionID != in.ID || o.TypeName != "HU" || o.InspectionDate != "2026-10-01" {
		t.Fatalf("origin %+v %v %v", o, found, err)
	}

	rep, err := f.s.Replace(f.ctx, in.ID, Input{
		InspectionTypeID: ty.ID, InspectionDate: "2026-10-01", Result: ResultPassedWithDefects,
		Defects: []DefectInput{{ID: hose.ID, Description: "Brake hose cracked, front left"}, {Description: "Horn"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Defects) != 2 || rep.Defects[0].ID != hose.ID || rep.Defects[0].Description != "Brake hose cracked, front left" ||
		rep.Defects[0].RepairLogID.Int64 != repairID || rep.Defects[1].Description != "Horn" || rep.Defects[1].RepairLogID.Valid {
		t.Fatalf("reconciled %+v", rep.Defects)
	}
	// Repeated ids are refused.
	_, err = f.s.Replace(f.ctx, in.ID, Input{
		InspectionTypeID: ty.ID, InspectionDate: "2026-10-01", Result: ResultPassed,
		Defects: []DefectInput{{ID: hose.ID, Description: "a"}, {ID: hose.ID, Description: "b"}},
	})
	if fields(t, err)["defects.1.id"] != "validation.invalid" {
		t.Fatalf("repeated id: %v", err)
	}
}

func TestTrackingOffRefusesWrites(t *testing.T) {
	f := setup(t)
	ty := f.typ(t, "HU", 24)
	in, err := f.s.Create(f.ctx, f.vid, Input{InspectionTypeID: ty.ID, InspectionDate: "2026-10-01", Result: ResultPassedWithDefects,
		Defects: []DefectInput{{Description: "Horn"}}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetTracking(f.ctx, f.vid, false); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"create type": func() error {
			_, err := f.s.CreateType(f.ctx, f.vid, TypeInput{Name: "AU", IntervalMonths: i64(12)})
			return err
		}(),
		"update type": func() error {
			_, err := f.s.UpdateType(f.ctx, ty.ID, TypeInput{Name: "HU", IntervalMonths: i64(12)})
			return err
		}(),
		"delete type": f.s.DeleteType(f.ctx, ty.ID),
		"create": func() error {
			_, err := f.s.Create(f.ctx, f.vid, Input{InspectionTypeID: ty.ID, InspectionDate: "2026-10-01", Result: ResultPassed}, 0)
			return err
		}(),
		"replace": func() error {
			_, err := f.s.Replace(f.ctx, in.ID, Input{InspectionTypeID: ty.ID, InspectionDate: "2026-10-01", Result: ResultPassed})
			return err
		}(),
		"delete":      f.s.Delete(f.ctx, in.ID),
		"link defect": func() error { _, err := f.s.LinkDefectRepair(f.ctx, in.Defects[0].ID, 1); return err }(),
		"check":       f.s.CheckTracking(f.ctx, f.vid),
	} {
		if code(err) != CodeTrackingOff {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Reads stay allowed and the records are kept.
	if got, err := f.s.Get(f.ctx, in.ID); err != nil || len(got.Defects) != 1 {
		t.Fatalf("get %+v %v", got, err)
	}
	if list, err := f.s.List(f.ctx, f.vid); err != nil || len(list) != 1 {
		t.Fatalf("list %+v %v", list, err)
	}
}

func inspectionReadings(t *testing.T, f *fixture) []store.ListOdometerReadingsRow {
	t.Helper()
	rs, err := f.s.Vehicles.Readings(f.ctx, f.vid, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	var out []store.ListOdometerReadingsRow
	for _, r := range rs {
		if r.Source == vehicles.SourceInspection {
			out = append(out, r)
		}
	}
	return out
}

func TestReadings(t *testing.T) {
	f := setup(t)
	ty := f.typ(t, "HU", 24)
	in, err := f.s.Create(f.ctx, f.vid, Input{InspectionTypeID: ty.ID, InspectionDate: "2026-10-01", OdometerKm: i64(52000), Result: ResultPassed}, 0)
	if err != nil {
		t.Fatal(err)
	}
	rs := inspectionReadings(t, f)
	if len(rs) != 1 || rs[0].OdometerKm != 52000 || rs[0].InspectionID.Int64 != in.ID {
		t.Fatalf("readings %+v", rs)
	}
	v, _ := f.s.Vehicles.Get(f.ctx, f.vid)
	if v.CurrentOdometerKm != 52000 {
		t.Fatalf("odometer %d", v.CurrentOdometerKm)
	}
	if _, err := f.s.Replace(f.ctx, in.ID, Input{InspectionTypeID: ty.ID, InspectionDate: "2026-10-02", OdometerKm: i64(52100), Result: ResultPassed}); err != nil {
		t.Fatal(err)
	}
	if rs := inspectionReadings(t, f); len(rs) != 1 || rs[0].OdometerKm != 52100 || rs[0].ReadingDate != "2026-10-02" {
		t.Fatalf("re-recorded %+v", rs)
	}
	if _, err := f.s.Replace(f.ctx, in.ID, Input{InspectionTypeID: ty.ID, InspectionDate: "2026-10-02", Result: ResultPassed}); err != nil {
		t.Fatal(err)
	}
	if rs := inspectionReadings(t, f); len(rs) != 0 {
		t.Fatalf("reading without odometer %+v", rs)
	}
	// Deleting the inspection deletes its reading.
	if _, err := f.s.Replace(f.ctx, in.ID, Input{InspectionTypeID: ty.ID, InspectionDate: "2026-10-02", OdometerKm: i64(60000), Result: ResultPassed}); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Delete(f.ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	if rs := inspectionReadings(t, f); len(rs) != 0 {
		t.Fatalf("reading after delete %+v", rs)
	}
}

func TestDeleteTypeCascades(t *testing.T) {
	f := setup(t)
	ty := f.typ(t, "HU", 24)
	other := f.typ(t, "AU", 24)
	in, err := f.s.Create(f.ctx, f.vid, Input{InspectionTypeID: ty.ID, InspectionDate: "2026-10-01", OdometerKm: i64(52000), Result: ResultPassedWithDefects,
		Defects: []DefectInput{{Description: "Horn"}}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Create(f.ctx, f.vid, Input{InspectionTypeID: other.ID, InspectionDate: "2026-10-01", Result: ResultPassed}, 0); err != nil {
		t.Fatal(err)
	}
	f.collected[ty.ID] = []string{"2026/10/abc"}
	if err := f.s.DeleteType(f.ctx, ty.ID); err != nil {
		t.Fatal(err)
	}
	if len(f.removed) != 1 || f.removed[0] != "2026/10/abc" {
		t.Fatalf("removed %v", f.removed)
	}
	if _, err := f.s.Get(f.ctx, in.ID); code(err) != "not_found" {
		t.Fatalf("inspection kept: %v", err)
	}
	if _, ok := f.reminder(t, ty.ID); ok {
		t.Fatal("reminder kept")
	}
	if _, ok := f.reminder(t, other.ID); !ok {
		t.Fatal("other type's reminder gone")
	}
	if rs := inspectionReadings(t, f); len(rs) != 0 {
		t.Fatalf("readings kept %+v", rs)
	}
	if list, _ := f.s.List(f.ctx, f.vid); len(list) != 1 {
		t.Fatalf("list %+v", list)
	}
}

func TestReminderFollowsLatestInspection(t *testing.T) {
	f := setup(t)
	ty := f.typ(t, "HU", 24)
	if _, ok := f.reminder(t, ty.ID); ok {
		t.Fatal("reminder without inspection")
	}
	// Today is 2026-10-30; due 2026-11-15 is within the 30 days lead.
	first, err := f.s.Create(f.ctx, f.vid, Input{InspectionTypeID: ty.ID, InspectionDate: "2024-11-15", OdometerKm: i64(40000), Result: ResultPassed}, 0)
	if err != nil {
		t.Fatal(err)
	}
	r, ok := f.reminder(t, ty.ID)
	if !ok || r.Title != "HU" || r.NextDueDate.String != "2026-11-15" || r.State != "due_soon" || r.LeadDays.Int64 != 30 ||
		r.LastDoneDate.String != "2024-11-15" || r.LastDoneOdometerKm.Int64 != 40000 || r.StartDate != "2024-11-15" {
		t.Fatalf("reminder %+v", r)
	}
	// A newer inspection moves it.
	second, err := f.s.Create(f.ctx, f.vid, Input{InspectionTypeID: ty.ID, InspectionDate: "2026-10-20", Result: ResultFailed, NextDueDate: str("2026-11-20")}, 0)
	if err != nil {
		t.Fatal(err)
	}
	r, _ = f.reminder(t, ty.ID)
	if r.NextDueDate.String != "2026-11-20" || r.LastDoneDate.String != "2026-10-20" || r.LastDoneOdometerKm.Valid {
		t.Fatalf("moved %+v", r)
	}
	tl, _ := f.s.GetType(f.ctx, ty.ID)
	if tl.LatestInspectionID.Int64 != second.ID || tl.NextDueDate.String != "2026-11-20" {
		t.Fatalf("type latest %+v", tl)
	}
	// Renaming the type and changing its lead time follows.
	if _, err := f.s.UpdateType(f.ctx, ty.ID, TypeInput{Name: "TÜV", IntervalMonths: i64(24), LeadDays: i64(10)}); err != nil {
		t.Fatal(err)
	}
	r, _ = f.reminder(t, ty.ID)
	if r.Title != "TÜV" || r.LeadDays.Int64 != 10 || r.State != "upcoming" {
		t.Fatalf("renamed %+v", r)
	}
	// Deleting the newest makes it follow the one before.
	if err := f.s.Delete(f.ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	r, _ = f.reminder(t, ty.ID)
	if r.NextDueDate.String != "2026-11-15" {
		t.Fatalf("after delete %+v", r)
	}
	// Clearing the latest next due date removes it; no inspection, no reminder.
	if _, err := f.s.Replace(f.ctx, first.ID, Input{InspectionTypeID: ty.ID, InspectionDate: "2024-11-15", Result: ResultPassed}); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.reminder(t, ty.ID); ok {
		t.Fatal("reminder without next due date")
	}
	if _, err := f.s.Replace(f.ctx, first.ID, Input{InspectionTypeID: ty.ID, InspectionDate: "2024-10-01", Result: ResultPassed, NextDueDate: str("2026-10-01")}); err != nil {
		t.Fatal(err)
	}
	r, _ = f.reminder(t, ty.ID)
	if r.State != "overdue" {
		t.Fatalf("overdue %+v", r)
	}
	if err := f.s.Delete(f.ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.reminder(t, ty.ID); ok {
		t.Fatal("reminder without inspections")
	}
}

func TestReminderMovesWithType(t *testing.T) {
	f := setup(t)
	hu := f.typ(t, "HU", 24)
	au := f.typ(t, "AU", 24)
	in, err := f.s.Create(f.ctx, f.vid, Input{InspectionTypeID: hu.ID, InspectionDate: "2026-10-01", Result: ResultPassed}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Replace(f.ctx, in.ID, Input{InspectionTypeID: au.ID, InspectionDate: "2026-10-01", Result: ResultPassed, NextDueDate: str("2028-10-01")}); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.reminder(t, hu.ID); ok {
		t.Fatal("old type keeps its reminder")
	}
	if r, ok := f.reminder(t, au.ID); !ok || r.Title != "AU" {
		t.Fatalf("new type's reminder %+v", r)
	}
}
