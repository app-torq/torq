package reminders

import (
	"context"
	"testing"
	"time"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/inspections"
	"github.com/app-torq/torq/internal/store"
)

// inspectionReminder sets up an inspection type "HU" with 14 days' lead and
// an inspection due on due, and returns the type's reminder.
func (f *fixture) inspectionReminder(t *testing.T, ins *inspections.Service, due string) store.Reminder {
	t.Helper()
	if err := ins.SetTracking(f.ctx, f.vehicleID, true); err != nil {
		t.Fatal(err)
	}
	typ, err := ins.CreateType(f.ctx, f.vehicleID, inspections.TypeInput{Name: "HU", IntervalMonths: i64(24), LeadDays: i64(14)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ins.Create(f.ctx, f.vehicleID, inspections.Input{
		InspectionTypeID: typ.ID, InspectionDate: "2026-10-01", OdometerKm: i64(214000), Result: inspections.ResultPassed, NextDueDate: &due,
	}, 0); err != nil {
		t.Fatal(err)
	}
	views, err := f.rem.List(f.ctx, Filter{VehicleID: f.vehicleID})
	if err != nil || len(views) != 1 {
		t.Fatalf("reminders %+v %v", views, err)
	}
	return views[0].Reminder
}

func (f *fixture) inspections() *inspections.Service {
	return &inspections.Service{DB: f.rem.DB, Clock: f.clk, Vehicles: f.veh}
}

func TestInspectionReminderStates(t *testing.T) {
	f := newFixture(t, 214500)
	ins := f.inspections()
	// Today is 2026-10-30; due 2026-11-20 is 21 days out, beyond the lead.
	r := f.inspectionReminder(t, ins, "2026-11-20")
	if r.State != "upcoming" || r.NextDueDate.String != "2026-11-20" || r.LastDoneDate.String != "2026-10-01" ||
		r.LastDoneOdometerKm.Int64 != 214000 || r.NextDueKm.Valid || !r.InspectionTypeID.Valid {
		t.Fatalf("reminder %+v", r)
	}
	v, err := f.rem.ViewOf(f.ctx, r)
	if err != nil || v.BaselineSource != BaselineInspection || v.Baseline.Date.String() != "2026-10-01" ||
		v.Status.RemainingDays == nil || *v.Status.RemainingDays != 21 {
		t.Fatalf("view %+v %v", v, err)
	}
	// Distance doesn't count: a big odometer jump changes nothing.
	f.odometer(t, 400000)
	if got := f.reload(t, r.ID); got.State != "upcoming" {
		t.Fatalf("after odometer %s", got.State)
	}

	f.clk.Advance(7 * 24 * time.Hour) // 14 days before
	if err := f.rem.EvaluateAll(f.ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.reload(t, r.ID); got.State != "due_soon" || got.StateTrigger.String != "time" {
		t.Fatalf("lead %+v", got)
	}
	if len(f.transitions) != 1 || f.transitions[0].To != "due_soon" {
		t.Fatalf("transitions %+v", f.transitions)
	}
	if err := f.rem.EvaluateAll(f.ctx); err != nil {
		t.Fatal(err)
	}
	if len(f.transitions) != 1 {
		t.Fatalf("notified twice %+v", f.transitions)
	}
	f.clk.Advance(14 * 24 * time.Hour) // the due date
	if err := f.rem.EvaluateAll(f.ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.reload(t, r.ID); got.State != "overdue" {
		t.Fatalf("due %+v", got)
	}
	if len(f.transitions) != 2 || f.transitions[1].To != "overdue" {
		t.Fatalf("transitions %+v", f.transitions)
	}
}

func TestInspectionReminderTrackingOff(t *testing.T) {
	f := newFixture(t, 214500)
	ins := f.inspections()
	r := f.inspectionReminder(t, ins, "2026-11-20")
	if err := ins.SetTracking(f.ctx, f.vehicleID, false); err != nil {
		t.Fatal(err)
	}
	f.clk.Advance(30 * 24 * time.Hour)
	if err := f.rem.EvaluateAll(f.ctx); err != nil {
		t.Fatal(err)
	}
	// Evaluated, but not notified, listed or counted.
	if got := f.reload(t, r.ID); got.State != "overdue" || got.LastNotifiedState != "overdue" {
		t.Fatalf("off %+v", got)
	}
	if len(f.transitions) != 0 {
		t.Fatalf("notified while off %+v", f.transitions)
	}
	if views, err := f.rem.List(f.ctx, Filter{VehicleID: f.vehicleID, IncludePaused: true, IncludeArchived: true}); err != nil || len(views) != 0 {
		t.Fatalf("listed while off %+v %v", views, err)
	}
	if counts, err := f.rem.CountsByVehicle(f.ctx); err != nil || counts[f.vehicleID] != [2]int64{} {
		t.Fatalf("counted while off %+v %v", counts, err)
	}
	due, err := store.New(f.rem.DB.Reader).ListDueReminders(f.ctx)
	if err != nil || len(due) != 0 {
		t.Fatalf("digest while off %+v %v", due, err)
	}
	// Switching on again shows it without notifying the state it already had.
	if err := ins.SetTracking(f.ctx, f.vehicleID, true); err != nil {
		t.Fatal(err)
	}
	if len(f.transitions) != 0 {
		t.Fatalf("notified on switching on %+v", f.transitions)
	}
	if views, _ := f.rem.List(f.ctx, Filter{VehicleID: f.vehicleID}); len(views) != 1 {
		t.Fatalf("hidden after switching on %+v", views)
	}
	if counts, _ := f.rem.CountsByVehicle(f.ctx); counts[f.vehicleID] != [2]int64{0, 1} {
		t.Fatalf("counts %+v", counts)
	}
}

func TestInspectionReminderIsManaged(t *testing.T) {
	f := newFixture(t, 214500)
	r := f.inspectionReminder(t, f.inspections(), "2026-11-20")
	managed := func(name string, err error) {
		t.Helper()
		if e, ok := apperr.As(err); !ok || e.Code != CodeInspectionManaged {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err := f.rem.Update(f.ctx, r.ID, Input{Title: "x", IntervalMonths: i64(12)})
	managed("update", err)
	managed("delete", f.rem.Delete(f.ctx, r.ID))
	_, err = f.rem.MarkDone(f.ctx, r.ID, "", nil)
	managed("done", err)
	// Pausing is allowed.
	if _, err := f.rem.SetPaused(context.Background(), r.ID, true); err != nil {
		t.Fatal(err)
	}
}
