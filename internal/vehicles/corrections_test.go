package vehicles

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/apperr"
)

func ptr[T any](v T) *T { return &v }

func TestCurrentFrom(t *testing.T) {
	for name, tc := range map[string]struct {
		rs   []liveReading
		want int64
	}{
		"newest manual":            {[]liveReading{{0, "2026-10-02", 1200, SourceQuickUpdate}, {0, "2026-10-01", 1000, SourceInitial}}, 1200},
		"swap lowers":              {[]liveReading{{0, "2026-10-02", 50, SourceQuickUpdate}, {0, "2026-10-01", 1000, SourceInitial}}, 50},
		"service after manual":     {[]liveReading{{0, "2026-10-03", 1300, SourceServiceLog}, {0, "2026-10-02", 1200, SourceQuickUpdate}}, 1300},
		"backdated service higher": {[]liveReading{{0, "2026-10-02", 1200, SourceQuickUpdate}, {0, "2026-10-01", 1250, SourceServiceLog}, {0, "2026-09-01", 900, SourceInitial}}, 1200},
		"no set point":             {[]liveReading{{0, "2026-10-02", 1200, SourceReminderDone}, {0, "2026-10-01", 1250, SourceServiceLog}}, 1250},
	} {
		if got, _ := currentFrom(tc.rs); got != tc.want {
			t.Errorf("%s: %d, want %d", name, got, tc.want)
		}
	}
	if _, ok := currentFrom(nil); ok {
		t.Fatal("empty")
	}
}

func TestCorrectOdometerReading(t *testing.T) {
	s, ctx := newService(t)
	v := createS203(t, s, 150000)
	if _, err := s.QuickUpdate(ctx, v.ID, QuickUpdateInput{OdometerKm: 1520300, ConfirmLargeJump: true}); err != nil {
		t.Fatal(err)
	}
	rs, _ := s.Readings(ctx, v.ID, "", "", false)
	typo := rs[0].ID

	_, err := s.CorrectReading(ctx, v.ID, typo, ReadingCorrection{Value: ptr[int64](152030)})
	if code := conflictCode(t, err); code != "odometer.decrease_requires_confirmation" {
		t.Fatalf("code %q", code)
	}
	if got, _ := s.Get(ctx, v.ID); got.CurrentOdometerKm != 1520300 {
		t.Fatalf("refused correction changed the vehicle: %d", got.CurrentOdometerKm)
	}
	got, err := s.CorrectReading(ctx, v.ID, typo, ReadingCorrection{Value: ptr[int64](152030), ConfirmDecrease: true})
	if err != nil || got.CurrentOdometerKm != 152030 {
		t.Fatalf("corrected: %d %v", got.CurrentOdometerKm, err)
	}
	// A second correction keeps the first original.
	if _, err := s.CorrectReading(ctx, v.ID, typo, ReadingCorrection{Value: ptr[int64](152040)}); err != nil {
		t.Fatal(err)
	}
	rs, _ = s.Readings(ctx, v.ID, "", "", true)
	r := rs[0]
	if r.OdometerKm != 152040 || r.OriginalOdometerKm.Int64 != 1520300 || r.OriginalReadingDate.String != "2026-10-30" || !r.CorrectedAt.Valid {
		t.Fatalf("reading %+v", r)
	}
	// Moving the manual reading before the initial one makes the initial
	// reading the newest: the current odometer goes back to it.
	if _, err := s.CorrectReading(ctx, v.ID, typo, ReadingCorrection{ReadingDate: ptr("2026-10-29")}); conflictCode(t, err) != "odometer.decrease_requires_confirmation" {
		t.Fatalf("move: %v", err)
	}

	var verr error
	_, verr = s.CorrectReading(ctx, v.ID, typo, ReadingCorrection{Value: ptr[int64](-1)})
	if code := conflictCode(t, verr); code != "validation.failed" {
		t.Fatalf("negative: %q", code)
	}
	_, verr = s.CorrectReading(ctx, v.ID, typo, ReadingCorrection{ReadingDate: ptr("2026-11-01")})
	if code := conflictCode(t, verr); code != "validation.failed" {
		t.Fatalf("future: %q", code)
	}
	other := createS203(t, s, 1000)
	if _, err := s.CorrectReading(ctx, other.ID, typo, ReadingCorrection{Value: ptr[int64](1)}); conflictCode(t, err) != "not_found" {
		t.Fatalf("other vehicle: %v", err)
	}
}

func TestDeleteOdometerReading(t *testing.T) {
	s, ctx := newService(t)
	v := createS203(t, s, 150000)
	if _, err := s.QuickUpdate(ctx, v.ID, QuickUpdateInput{OdometerKm: 151000}); err != nil {
		t.Fatal(err)
	}
	rs, _ := s.Readings(ctx, v.ID, "", "", false)
	newest, initial := rs[0].ID, rs[1].ID

	if _, err := s.DeleteReading(ctx, v.ID, newest, false); conflictCode(t, err) != "odometer.decrease_requires_confirmation" {
		t.Fatalf("decrease: %v", err)
	}
	got, err := s.DeleteReading(ctx, v.ID, newest, true)
	if err != nil || got.CurrentOdometerKm != 150000 {
		t.Fatalf("deleted: %d %v", got.CurrentOdometerKm, err)
	}
	if _, err := s.DeleteReading(ctx, v.ID, initial, true); conflictCode(t, err) != "odometer.last_reading" {
		t.Fatalf("last: %v", err)
	}
	if _, err := s.DeleteReading(ctx, v.ID, newest, true); conflictCode(t, err) != "not_found" {
		t.Fatalf("twice: %v", err)
	}
	if live, _ := s.Readings(ctx, v.ID, "", "", false); len(live) != 1 {
		t.Fatalf("live %d", len(live))
	}
	all, _ := s.Readings(ctx, v.ID, "", "", true)
	if len(all) != 2 || !all[0].DeletedAt.Valid {
		t.Fatalf("with deleted %+v", all)
	}
}

func TestLinkedReadingRefused(t *testing.T) {
	s, ctx := newService(t)
	v := createS203(t, s, 150000)
	var id int64
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		id, err = s.RecordReading(ctx, tx, v.ID, "2026-10-30", 150500, SourceServiceLog)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO service_logs (vehicle_id, service_date, odometer_km, created_at, updated_at)
			VALUES (?, '2026-10-30', 150500, '', '')`, v.ID)
		if err != nil {
			return err
		}
		logID, _ := res.LastInsertId()
		_, err = tx.ExecContext(ctx, "UPDATE odometer_readings SET service_log_id = ? WHERE id = ?", logID, id)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CorrectReading(ctx, v.ID, id, ReadingCorrection{Value: ptr[int64](150400)}); conflictCode(t, err) != "odometer.reading_linked" {
		t.Fatalf("correct: %v", err)
	}
	if _, err := s.DeleteReading(ctx, v.ID, id, true); conflictCode(t, err) != "odometer.reading_linked" {
		t.Fatalf("delete: %v", err)
	}
}

// Readings a condition report or an inspection owns are changed through
// their record (#186).
func TestConditionInspectionReadingRefused(t *testing.T) {
	s, ctx := newService(t)
	v := createS203(t, s, 150000)
	var reportReading, inspectionReading int64
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		if reportReading, err = s.RecordReading(ctx, tx, v.ID, "2026-10-30", 150500, SourceConditionReport); err != nil {
			return err
		}
		if inspectionReading, err = s.RecordReading(ctx, tx, v.ID, "2026-10-31", 150600, SourceInspection); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO condition_reports (vehicle_id, report_date, odometer_km, created_at, updated_at)
			VALUES (?, '2026-10-30', 150500, '', '')`, v.ID)
		if err != nil {
			return err
		}
		reportID, _ := res.LastInsertId()
		if _, err := tx.ExecContext(ctx, "UPDATE odometer_readings SET condition_report_id = ? WHERE id = ?", reportID, reportReading); err != nil {
			return err
		}
		res, err = tx.ExecContext(ctx, `INSERT INTO inspection_types (vehicle_id, name, interval_months, created_at, updated_at)
			VALUES (?, 'MOT', 12, '', '')`, v.ID)
		if err != nil {
			return err
		}
		typeID, _ := res.LastInsertId()
		res, err = tx.ExecContext(ctx, `INSERT INTO inspections (inspection_type_id, vehicle_id, inspection_date, odometer_km, result, created_at, updated_at)
			VALUES (?, ?, '2026-10-31', 150600, 'passed', '', '')`, typeID, v.ID)
		if err != nil {
			return err
		}
		inspectionID, _ := res.LastInsertId()
		_, err = tx.ExecContext(ctx, "UPDATE odometer_readings SET inspection_id = ? WHERE id = ?", inspectionID, inspectionReading)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{reportReading, inspectionReading} {
		if _, err := s.CorrectReading(ctx, v.ID, id, ReadingCorrection{Value: ptr[int64](150400)}); conflictCode(t, err) != "odometer.reading_linked" {
			t.Fatalf("correct %d: %v", id, err)
		}
		if _, err := s.DeleteReading(ctx, v.ID, id, true); conflictCode(t, err) != "odometer.reading_linked" {
			t.Fatalf("delete %d: %v", id, err)
		}
	}
}

func TestCorrectHoursReading(t *testing.T) {
	s, ctx := newService(t)
	v := createS203(t, s, 1000)
	m, err := s.CreateMeter(ctx, v.ID, MeterInput{Name: "Engine", HoursTenths: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.QuickUpdateHours(ctx, m.ID, HoursUpdate{HoursTenths: 12000, ConfirmLargeJump: true}); err != nil {
		t.Fatal(err)
	}
	rs, _, _ := s.HoursReadingsPage(ctx, m.ID, "", "", false, MaxUnpagedReadings, 0)
	if _, err := s.CorrectHoursReading(ctx, m.ID, rs[0].ID, ReadingCorrection{Value: ptr[int64](1200)}); conflictCode(t, err) != "hour_meter.decrease_requires_confirmation" {
		t.Fatalf("decrease: %v", err)
	}
	if _, err := s.CorrectHoursReading(ctx, m.ID, rs[0].ID, ReadingCorrection{Value: ptr[int64](1200), ConfirmDecrease: true}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetMeter(ctx, m.ID); got.CurrentHoursTenths != 1200 {
		t.Fatalf("current %d", got.CurrentHoursTenths)
	}
	if _, err := s.DeleteHoursReading(ctx, m.ID, rs[0].ID, true); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetMeter(ctx, m.ID); got.CurrentHoursTenths != 1000 {
		t.Fatalf("after delete %d", got.CurrentHoursTenths)
	}
	if _, err := s.DeleteHoursReading(ctx, m.ID, rs[1].ID, true); conflictCode(t, err) != "hour_meter.last_reading" {
		t.Fatalf("last: %v", err)
	}
}

func TestCorrectionBelowPreviousReading(t *testing.T) {
	s, ctx := newService(t)
	v := createS203(t, s, 1000)
	for _, km := range []int64{2000, 3000} {
		if _, err := s.QuickUpdate(ctx, v.ID, QuickUpdateInput{OdometerKm: km, ConfirmLargeJump: true}); err != nil {
			t.Fatal(err)
		}
	}
	rs, _ := s.Readings(ctx, v.ID, "", "", false)
	newest, middle := rs[0], rs[1]

	// Going below the reading before asks first and names that reading.
	_, err := s.CorrectReading(ctx, v.ID, newest.ID, ReadingCorrection{Value: ptr[int64](1500)})
	e, ok := apperr.As(err)
	if !ok || e.Code != "odometer.decrease_requires_confirmation" || e.Params["previous_km"] != int64(2000) || e.Params["previous_date"] != "2026-10-30" {
		t.Fatalf("below previous: %+v", err)
	}
	// Confirmed with a note that explains it.
	if _, err := s.CorrectReading(ctx, v.ID, newest.ID, ReadingCorrection{Value: ptr[int64](1500), Note: ptr("  Replaced the instrument cluster "), ConfirmDecrease: true}); err != nil {
		t.Fatal(err)
	}
	// A note alone is not a correction.
	if _, err := s.CorrectReading(ctx, v.ID, middle.ID, ReadingCorrection{Note: ptr("Checked at the MOT")}); err != nil {
		t.Fatal(err)
	}
	rs, _ = s.Readings(ctx, v.ID, "", "", true)
	byID := map[int64]int{}
	for i, r := range rs {
		byID[r.ID] = i
	}
	if r := rs[byID[newest.ID]]; r.Note != "Replaced the instrument cluster" || !r.CorrectedAt.Valid {
		t.Fatalf("noted correction %+v", r)
	}
	if r := rs[byID[middle.ID]]; r.Note != "Checked at the MOT" || r.CorrectedAt.Valid || r.OdometerKm != 2000 {
		t.Fatalf("note only %+v", r)
	}
	long := strings.Repeat("x", MaxReadingNote+1)
	if _, err := s.CorrectReading(ctx, v.ID, middle.ID, ReadingCorrection{Note: &long}); err == nil {
		t.Fatal("long note accepted")
	}
	// Quick updates take a note too.
	if _, err := s.QuickUpdate(ctx, v.ID, QuickUpdateInput{OdometerKm: 100, ConfirmDecrease: true, Note: "New engine"}); err != nil {
		t.Fatal(err)
	}
	rs, _ = s.Readings(ctx, v.ID, "", "", false)
	found := false
	for _, r := range rs {
		found = found || (r.OdometerKm == 100 && r.Note == "New engine")
	}
	if !found {
		t.Fatalf("quick update note %+v", rs)
	}
}
