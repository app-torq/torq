package repairs

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/testutil"
	"github.com/app-torq/torq/internal/vehicles"
)

func setup(t *testing.T) (*Service, *vehicles.Service, int64, context.Context) {
	t.Helper()
	d := testutil.NewDB(t)
	clk := testutil.FixedClock(t, "2026-10-30")
	veh := &vehicles.Service{DB: d, Clock: clk}
	v, err := veh.Create(context.Background(), vehicles.Profile{Make: "Mercedes-Benz", Model: "C 220 CDI"}, 215200, 0)
	if err != nil {
		t.Fatal(err)
	}
	return &Service{DB: d, Clock: clk, Vehicles: veh}, veh, v.ID, context.Background()
}

func i64(v int64) *int64 { return &v }

func TestWorkflowAndCompletion(t *testing.T) {
	s, veh, vid, ctx := setup(t)
	r, err := s.Create(ctx, Input{VehicleID: vid, Title: "Injector seal replacement", Symptom: "rough idle cold start", FaultCodes: []string{"P0201", "p0300", "P0201", " "}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != StatusPlanned || len(r.FaultCodes) != 2 || r.FaultCodes[1] != "P0300" {
		t.Fatalf("created %+v", r)
	}

	r, err = s.SetStatus(ctx, r.ID, StatusInProgress, "", nil)
	if err != nil || r.StartedOn.String != "2026-10-30" {
		t.Fatalf("in progress: %v %v", r.StartedOn, err)
	}

	if _, err := s.SetStatus(ctx, r.ID, StatusCompleted, "2026-10-30", nil); err == nil {
		t.Fatal("completing without odometer must fail")
	} else if e, _ := apperr.As(err); e.Fields["completion_odometer_km"] != "validation.required" {
		t.Fatalf("fields %v", e.Fields)
	}

	if _, err = s.SetStatus(ctx, r.ID, StatusCompleted, "2026-10-30", i64(216000)); err != nil {
		t.Fatal(err)
	}
	v, _ := veh.Get(ctx, vid)
	if v.CurrentOdometerKm != 216000 {
		t.Fatalf("odometer %d", v.CurrentOdometerKm)
	}
	readings, _ := veh.Readings(ctx, vid, "", "", false)
	if readings[0].Source != vehicles.SourceRepairCompletion {
		t.Fatalf("latest reading %+v", readings[0])
	}

	// Reopen: reading removed, completion values kept.
	r, err = s.SetStatus(ctx, r.ID, StatusInProgress, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !r.CompletedOn.Valid || r.CompletionOdometerKm.Int64 != 216000 {
		t.Fatalf("completion values lost: %+v", r.RepairLog)
	}
	readings, _ = veh.Readings(ctx, vid, "", "", false)
	for _, rd := range readings {
		if rd.Source == vehicles.SourceRepairCompletion {
			t.Fatal("completion reading not removed on reopen")
		}
	}
}

func TestBOMTotals(t *testing.T) {
	s, _, vid, ctx := setup(t)
	r, err := s.Create(ctx, Input{VehicleID: vid, Title: "Seals"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	parts := []PartInput{
		{Name: "Injector seal", Quantity: 4, UnitCostCents: i64(295)},
		{Name: "Clamp bolt", Quantity: 4, UnitCostCents: i64(189), Status: "ordered"},
		{Name: "Return line", Quantity: 1, UnitCostCents: i64(1999), Status: "in_stock", SupplierURL: "https://shop.example/part"},
		{Name: "Copper grease", CostType: "fluids", Status: "installed"},
	}
	for _, p := range parts {
		if _, err := s.CreatePart(ctx, r.ID, p); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Get(ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Totals.TotalCents != 4*295+4*189+1999 {
		t.Fatalf("total %d", got.Totals.TotalCents)
	}
	c := got.Totals.StatusCounts
	if c["needed"] != 1 || c["ordered"] != 1 || c["in_stock"] != 1 || c["installed"] != 1 {
		t.Fatalf("counts %v", c)
	}
	if _, err := s.CreatePart(ctx, r.ID, PartInput{Name: "x", SupplierURL: "javascript:alert(1)"}); err == nil {
		t.Fatal("non-http supplier URL accepted")
	}
	if _, err := s.CreatePart(ctx, r.ID, PartInput{Name: "x", Quantity: -1}); err == nil {
		t.Fatal("negative quantity accepted")
	}
	ids := []int64{got.Parts[3].ID, got.Parts[2].ID, got.Parts[1].ID, got.Parts[0].ID}
	reordered, err := s.ReorderParts(ctx, r.ID, ids)
	if err != nil || reordered[0].Name != "Copper grease" {
		t.Fatalf("reorder %v %v", reordered, err)
	}
}

func TestSearchAndFilter(t *testing.T) {
	s, _, vid, ctx := setup(t)
	a, _ := s.Create(ctx, Input{VehicleID: vid, Title: "Injector seals", FaultCodes: []string{"P0201"}}, 0)
	if _, err := s.CreatePart(ctx, a.ID, PartInput{Name: "Seal", OEMPartNumber: "A6110170060"}); err != nil {
		t.Fatal(err)
	}
	b, _ := s.Create(ctx, Input{VehicleID: vid, Title: "Swirl flaps"}, 0)
	if _, err := s.SetStatus(ctx, b.ID, StatusWaitingOnParts, "", nil); err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string]int64{"P0201": 1, "A6110170060": 1, "swirl": 1, "": 2, "nothing": 0} {
		_, total, err := s.List(ctx, Filter{Q: q, Limit: 50})
		if err != nil || total != want {
			t.Fatalf("q=%q: total %d err %v", q, total, err)
		}
	}
	rows, total, err := s.List(ctx, Filter{Statuses: []string{StatusPlanned, StatusWaitingOnParts}, Limit: 50})
	if err != nil || total != 2 || rows[0].Status != StatusWaitingOnParts {
		t.Fatalf("status filter: %d %v", total, err)
	}
	if _, _, err := s.List(ctx, Filter{Statuses: []string{"bogus"}, Limit: 50}); err == nil {
		t.Fatal("invalid status accepted")
	}
}

func TestReopenWithoutStartDate(t *testing.T) {
	s, _, vid, ctx := setup(t)
	r, err := s.Create(ctx, Input{VehicleID: vid, Title: "Quick fix"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetStatus(ctx, r.ID, StatusCompleted, "2026-10-01", i64(215300)); err != nil {
		t.Fatal(err)
	}
	r, err = s.SetStatus(ctx, r.ID, StatusInProgress, "", nil)
	if err != nil {
		t.Fatalf("reopen failed: %v", err)
	}
	if r.StartedOn.String != "2026-10-01" {
		t.Fatalf("started_on %q, want the retained completion date", r.StartedOn.String)
	}
}

func TestWorkLogCRUDAndOrdering(t *testing.T) {
	d := testutil.NewDB(t)
	clk := testutil.FixedClock(t, "2026-10-30")
	veh := &vehicles.Service{DB: d, Clock: clk}
	ctx := context.Background()
	v, err := veh.Create(ctx, vehicles.Profile{Make: "Mercedes-Benz", Model: "C 220 CDI"}, 215200, 0)
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{DB: d, Clock: clk, Vehicles: veh}

	r1, err := s.Create(ctx, Input{VehicleID: v.ID, Title: "Timing chain"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	r2, err := s.Create(ctx, Input{VehicleID: v.ID, Title: "No duration project"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(r1.WorkLog) != 0 || r1.TotalMinutes != 0 {
		t.Fatalf("expected empty work log, got %+v total=%d", r1.WorkLog, r1.TotalMinutes)
	}

	// Insert out of chronological order and with same-day ties.
	e1, err := s.CreateWorkLogEntry(ctx, r1.ID, 0, WorkLogInput{LoggedOn: "2026-10-20", Note: "  First same-day  ", DurationMinutes: i64(90)})
	if err != nil {
		t.Fatal(err)
	}
	if e1.Note != "First same-day" {
		t.Fatalf("note not trimmed: %q", e1.Note)
	}
	e2, err := s.CreateWorkLogEntry(ctx, r1.ID, 0, WorkLogInput{LoggedOn: "2026-10-15", Note: "Earlier inspection"})
	if err != nil {
		t.Fatal(err)
	}
	e3, err := s.CreateWorkLogEntry(ctx, r1.ID, 0, WorkLogInput{LoggedOn: "2026-10-20", Note: "Full day", DurationMinutes: i64(1440)})
	if err != nil {
		t.Fatal(err)
	}
	e4, err := s.CreateWorkLogEntry(ctx, r1.ID, 0, WorkLogInput{LoggedOn: "2026-10-20", Note: "Evening wrap-up", DurationMinutes: i64(60)})
	if err != nil {
		t.Fatal(err)
	}
	// Nil-duration entry on r2 should yield TotalMinutes == 0.
	if _, err := s.CreateWorkLogEntry(ctx, r2.ID, 0, WorkLogInput{LoggedOn: "2026-10-18", Note: "Looked over"}); err != nil {
		t.Fatal(err)
	}

	got, err := s.Get(ctx, r1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.TotalMinutes != 90+1440+60 {
		t.Fatalf("Get TotalMinutes = %d, want 1590", got.TotalMinutes)
	}
	if len(got.WorkLog) != 4 || got.WorkLog[0].ID != e2.ID || got.WorkLog[1].ID != e1.ID || got.WorkLog[2].ID != e3.ID || got.WorkLog[3].ID != e4.ID {
		t.Fatalf("WorkLog order = %+v", got.WorkLog)
	}

	list, _, err := s.List(ctx, Filter{VehicleID: v.ID, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	totalsByID := map[int64]int64{}
	for _, item := range list {
		totalsByID[item.ID] = item.TotalMinutes
	}
	if totalsByID[r1.ID] != 1590 || totalsByID[r2.ID] != 0 {
		t.Fatalf("List TotalMinutes = %+v", totalsByID)
	}

	// Touch updated_at on create, update, and delete.
	prevUpdated := got.UpdatedAt
	clk.Advance(time.Hour)
	updated, err := s.UpdateWorkLogEntry(ctx, e1.ID, WorkLogInput{LoggedOn: "2026-10-19", Note: "Updated note", DurationMinutes: nil})
	if err != nil {
		t.Fatal(err)
	}
	if updated.LoggedOn != "2026-10-19" || updated.Note != "Updated note" || updated.DurationMinutes.Valid {
		t.Fatalf("updated = %+v", updated)
	}
	if updated.UpdatedAt != clock.Timestamp(clk.Now()) {
		t.Fatalf("entry updated_at = %q, want %q", updated.UpdatedAt, clock.Timestamp(clk.Now()))
	}
	gotAfterUpdate, err := s.Get(ctx, r1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotAfterUpdate.UpdatedAt <= prevUpdated || gotAfterUpdate.TotalMinutes != 1440+60 {
		t.Fatalf("after update: updated_at=%q (was %q) total=%d", gotAfterUpdate.UpdatedAt, prevUpdated, gotAfterUpdate.TotalMinutes)
	}

	clk.Advance(time.Hour)
	if err := s.DeleteWorkLogEntry(ctx, e3.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetWorkLogEntry(ctx, e3.ID); err == nil {
		t.Fatal("deleted entry still readable")
	} else if ae, ok := apperr.As(err); !ok || ae.Code != "not_found" {
		t.Fatalf("expected not_found, got %v", err)
	}
	gotAfterDelete, err := s.Get(ctx, r1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotAfterDelete.UpdatedAt <= gotAfterUpdate.UpdatedAt || gotAfterDelete.TotalMinutes != 60 {
		t.Fatalf("after delete: updated_at=%q (was %q) total=%d", gotAfterDelete.UpdatedAt, gotAfterUpdate.UpdatedAt, gotAfterDelete.TotalMinutes)
	}

	// Missing repair / entry returns not_found.
	for _, fn := range []func() error{
		func() error {
			_, err := s.CreateWorkLogEntry(ctx, 99999, 0, WorkLogInput{LoggedOn: "2026-10-30", Note: "x"})
			return err
		},
		func() error {
			_, err := s.UpdateWorkLogEntry(ctx, 99999, WorkLogInput{LoggedOn: "2026-10-30", Note: "x"})
			return err
		},
		func() error { return s.DeleteWorkLogEntry(ctx, 99999) },
	} {
		if ae, ok := apperr.As(fn()); !ok || ae.Code != "not_found" {
			t.Fatalf("expected not_found, got %v", ae)
		}
	}

	// Deleting project cascades work log entries.
	if err := s.Delete(ctx, r1.ID); err != nil {
		t.Fatal(err)
	}
	if ae, ok := apperr.As(func() error { _, err := s.GetWorkLogEntry(ctx, e1.ID); return err }()); !ok || ae.Code != "not_found" {
		t.Fatalf("expected cascade delete, got %v", ae)
	}
}

func TestWorkLogValidation(t *testing.T) {
	s, _, vid, ctx := setup(t)
	r, err := s.Create(ctx, Input{VehicleID: vid, Title: "Validation"}, 0)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name  string
		in    WorkLogInput
		field string
		code  string
	}{
		{"empty date", WorkLogInput{LoggedOn: "  ", Note: "ok"}, "logged_on", "validation.required"},
		{"invalid date", WorkLogInput{LoggedOn: "2026-02-30", Note: "ok"}, "logged_on", "validation.date"},
		{"future date", WorkLogInput{LoggedOn: "2026-10-31", Note: "ok"}, "logged_on", "validation.future_date"},
		{"empty note", WorkLogInput{LoggedOn: "2026-10-30", Note: "   \n\t "}, "note", "validation.required"},
		{"note too long", WorkLogInput{LoggedOn: "2026-10-30", Note: strings.Repeat("ä", 10001)}, "note", "validation.length"},
		{"duration zero", WorkLogInput{LoggedOn: "2026-10-30", Note: "ok", DurationMinutes: i64(0)}, "duration_minutes", "validation.range"},
		{"duration negative", WorkLogInput{LoggedOn: "2026-10-30", Note: "ok", DurationMinutes: i64(-1)}, "duration_minutes", "validation.range"},
		{"duration over 24h", WorkLogInput{LoggedOn: "2026-10-30", Note: "ok", DurationMinutes: i64(1441)}, "duration_minutes", "validation.range"},
	}
	for _, tc := range cases {
		_, err := s.CreateWorkLogEntry(ctx, r.ID, 0, tc.in)
		ae, ok := apperr.As(err)
		if !ok || ae.Code != "validation.failed" || ae.Fields[tc.field] != tc.code {
			t.Errorf("%s: got err=%v (fields=%v), want %s=%s", tc.name, err, ae, tc.field, tc.code)
		}
	}

	// Boundary valid inputs: today, 10,000 multi-byte runes, duration 1 and 1440.
	if _, err := s.CreateWorkLogEntry(ctx, r.ID, 0, WorkLogInput{LoggedOn: "2026-10-30", Note: strings.Repeat("ä", 10000), DurationMinutes: i64(1)}); err != nil {
		t.Fatalf("min boundary failed: %v", err)
	}
	if _, err := s.CreateWorkLogEntry(ctx, r.ID, 0, WorkLogInput{LoggedOn: "2026-10-30", Note: "max dur", DurationMinutes: i64(1440)}); err != nil {
		t.Fatalf("max boundary failed: %v", err)
	}
}
