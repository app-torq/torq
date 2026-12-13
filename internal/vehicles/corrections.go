package vehicles

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/store"
)

// Corrections of odometer and hour meter readings (#80). Readings owned by a
// service entry, project or fuel fill-up are changed through that record; every other
// reading can be corrected or deleted. The first original value is kept and
// deletes are soft, so an administrator can show the trail.

// ReadingCorrection changes a reading's value, its date, its note or any of
// them. Value is km for the odometer and tenths of an hour for hour meters;
// a nil field keeps what is stored.
type ReadingCorrection struct {
	Value            *int64
	ReadingDate      *string
	Note             *string
	ConfirmDecrease  bool
	ConfirmLargeJump bool
}

// MaxReadingNote bounds a reading's note in characters.
const MaxReadingNote = 200

// checkNote trims a reading's note and checks its length.
func checkNote(note *string, v *apperr.Validation) {
	if note == nil {
		return
	}
	*note = strings.TrimSpace(*note)
	v.Check(utf8.RuneCountInString(*note) > MaxReadingNote, "note", "validation.length")
}

// liveReading is a reading that counts, in history order (newest first).
type liveReading struct {
	id     int64
	date   string
	value  int64
	source string
}

// currentFrom derives the current value from the live readings: a manual
// update or the initial value sets it (and may lower it), readings recorded
// after that only raise it. So it is the highest reading dated on or after the
// newest initial or manual reading; without one, the highest reading.
func currentFrom(rs []liveReading) (int64, bool) {
	if len(rs) == 0 {
		return 0, false
	}
	from := ""
	for _, r := range rs {
		if r.source == SourceInitial || r.source == SourceQuickUpdate {
			from = r.date
			break
		}
	}
	var best int64 = -1
	for _, r := range rs {
		if r.date >= from && r.value > best {
			best = r.value
		}
	}
	return best, true
}

// previousReading is the reading a corrected reading follows in the history:
// the newest other live reading dated on or before date.
func previousReading(rs []liveReading, self int64, date string) (liveReading, bool) {
	for _, r := range rs {
		if r.id != self && r.date <= date {
			return r, true
		}
	}
	return liveReading{}, false
}

// checkBelowPrevious asks for confirmation before a corrected value goes below
// the reading before it, e.g. after an instrument cluster or engine was
// replaced; the client then offers a note that explains it.
func checkBelowPrevious(prefix string, rs []liveReading, self int64, date string, value int64, in ReadingCorrection, params map[string]any, previousKey string, show func(int64) any) error {
	prev, ok := previousReading(rs, self, date)
	if !ok || value >= prev.value || in.ConfirmDecrease {
		return nil
	}
	params[previousKey] = show(prev.value)
	params["previous_date"] = prev.date
	return apperr.Conflict(prefix+".decrease_requires_confirmation", params)
}

// checkCurrentChange asks for confirmation before the current value goes
// down or jumps, with the quick update's codes (prefix "odometer" or
// "hour_meter").
func checkCurrentChange(prefix string, cur, next int64, in ReadingCorrection, jumpLimit int64, params map[string]any) error {
	if next < cur && !in.ConfirmDecrease {
		return apperr.Conflict(prefix+".decrease_requires_confirmation", params)
	}
	jump := next - cur
	if !in.ConfirmLargeJump && (jump > jumpLimit || (cur > 0 && next > 2*cur)) {
		return apperr.Conflict(prefix+".large_jump_requires_confirmation", params)
	}
	return nil
}

// validateCorrection checks the new value and date; the date is not touched
// when it isn't given.
func (s *Service) validateCorrection(in ReadingCorrection, valueField string, maxValue int64) error {
	var v apperr.Validation
	if in.Value != nil {
		v.Check(*in.Value < 0 || *in.Value > maxValue, valueField, "validation.range")
	}
	if in.ReadingDate != nil {
		s.checkReadingDate(in.ReadingDate, &v, "reading_date")
	}
	checkNote(in.Note, &v)
	return v.Err()
}

func linked(serviceLogID, repairLogID sql.NullInt64) bool {
	return serviceLogID.Valid || repairLogID.Valid
}

// maxOdometerKm bounds corrections like any other distance (SQLite INTEGER).
const maxOdometerKm = 1<<53 - 1

// CorrectReading changes an odometer reading of the vehicle and recomputes
// the current odometer.
func (s *Service) CorrectReading(ctx context.Context, vehicleID, readingID int64, in ReadingCorrection) (store.Vehicle, error) {
	if err := s.validateCorrection(in, "odometer_km", maxOdometerKm); err != nil {
		return store.Vehicle{}, err
	}
	return s.changeOdometer(ctx, vehicleID, readingID, in, false)
}

// DeleteReading soft-deletes an odometer reading and recomputes the current
// odometer. The last remaining reading can't be deleted.
func (s *Service) DeleteReading(ctx context.Context, vehicleID, readingID int64, confirmDecrease bool) (store.Vehicle, error) {
	return s.changeOdometer(ctx, vehicleID, readingID, ReadingCorrection{ConfirmDecrease: confirmDecrease, ConfirmLargeJump: true}, true)
}

func (s *Service) changeOdometer(ctx context.Context, vehicleID, readingID int64, in ReadingCorrection, del bool) (store.Vehicle, error) {
	var out store.Vehicle
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		veh, err := Get(ctx, q, vehicleID)
		if err != nil {
			return err
		}
		r, err := q.GetOdometerReading(ctx, store.GetOdometerReadingParams{ID: readingID, VehicleID: vehicleID})
		if errors.Is(err, sql.ErrNoRows) {
			return apperr.NotFound()
		} else if err != nil {
			return err
		}
		if linked(r.ServiceLogID, r.RepairLogID) || r.FuelFillUpID.Valid || r.ConditionReportID.Valid || r.InspectionID.Valid {
			return apperr.Conflict("odometer.reading_linked", nil)
		}
		now := clock.Timestamp(s.Clock.Now())
		if del {
			live, err := q.ListLiveOdometerReadings(ctx, vehicleID)
			if err != nil {
				return err
			}
			if len(live) <= 1 {
				return apperr.Conflict("odometer.last_reading", nil)
			}
			if err := q.SoftDeleteOdometerReading(ctx, store.SoftDeleteOdometerReadingParams{DeletedAt: sql.NullString{String: now, Valid: true}, ID: readingID}); err != nil {
				return err
			}
		} else {
			km, date, note := r.OdometerKm, r.ReadingDate, r.Note
			if in.Value != nil {
				km = *in.Value
			}
			if in.ReadingDate != nil {
				date = *in.ReadingDate
			}
			if in.Note != nil {
				note = *in.Note
			}
			if km == r.OdometerKm && date == r.ReadingDate {
				if note != r.Note {
					if err := q.SetOdometerReadingNote(ctx, store.SetOdometerReadingNoteParams{Note: note, ID: readingID}); err != nil {
						return err
					}
				}
				out = veh
				return nil
			}
			before, err := liveOdometer(ctx, q, vehicleID)
			if err != nil {
				return err
			}
			params := map[string]any{"current_km": veh.CurrentOdometerKm}
			if err := checkBelowPrevious("odometer", before, readingID, date, km, in, params, "previous_km", func(v int64) any { return v }); err != nil {
				return err
			}
			if err := q.CorrectOdometerReading(ctx, store.CorrectOdometerReadingParams{
				OdometerKm: km, ReadingDate: date, CorrectedAt: sql.NullString{String: now, Valid: true}, Note: note, ID: readingID,
			}); err != nil {
				return err
			}
		}
		rs, err := liveOdometer(ctx, q, vehicleID)
		if err != nil {
			return err
		}
		if next, ok := currentFrom(rs); ok && next != veh.CurrentOdometerKm {
			params := map[string]any{"current_km": veh.CurrentOdometerKm}
			if err := checkCurrentChange("odometer", veh.CurrentOdometerKm, next, in, largeJumpKm, params); err != nil {
				return err
			}
			if err := q.SetCurrentOdometer(ctx, store.SetCurrentOdometerParams{CurrentOdometerKm: next, UpdatedAt: now, ID: vehicleID}); err != nil {
				return err
			}
		}
		if err := s.afterChange(ctx, tx, vehicleID); err != nil {
			return err
		}
		out, err = q.GetVehicle(ctx, vehicleID)
		return err
	})
	return out, err
}

// CorrectHoursReading changes an hour meter reading and recomputes the
// meter's current hours.
func (s *Service) CorrectHoursReading(ctx context.Context, meterID, readingID int64, in ReadingCorrection) (store.Vehicle, error) {
	if err := s.validateCorrection(in, "hours", MaxHoursTenths); err != nil {
		return store.Vehicle{}, err
	}
	return s.changeHours(ctx, meterID, readingID, in, false)
}

// DeleteHoursReading soft-deletes an hour meter reading; the last remaining
// reading can't be deleted.
func (s *Service) DeleteHoursReading(ctx context.Context, meterID, readingID int64, confirmDecrease bool) (store.Vehicle, error) {
	return s.changeHours(ctx, meterID, readingID, ReadingCorrection{ConfirmDecrease: confirmDecrease, ConfirmLargeJump: true}, true)
}

func (s *Service) changeHours(ctx context.Context, meterID, readingID int64, in ReadingCorrection, del bool) (store.Vehicle, error) {
	var out store.Vehicle
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		m, err := getMeter(ctx, q, meterID)
		if err != nil {
			return err
		}
		r, err := q.GetHourMeterReading(ctx, store.GetHourMeterReadingParams{ID: readingID, HourMeterID: meterID})
		if errors.Is(err, sql.ErrNoRows) {
			return apperr.NotFound()
		} else if err != nil {
			return err
		}
		if linked(r.ServiceLogID, r.RepairLogID) {
			return apperr.Conflict("hour_meter.reading_linked", nil)
		}
		now := clock.Timestamp(s.Clock.Now())
		if del {
			live, err := q.ListLiveHourMeterReadings(ctx, meterID)
			if err != nil {
				return err
			}
			if len(live) <= 1 {
				return apperr.Conflict("hour_meter.last_reading", nil)
			}
			if err := q.SoftDeleteHourMeterReading(ctx, store.SoftDeleteHourMeterReadingParams{DeletedAt: sql.NullString{String: now, Valid: true}, ID: readingID}); err != nil {
				return err
			}
		} else {
			tenths, date := r.HoursTenths, r.ReadingDate
			if in.Value != nil {
				tenths = *in.Value
			}
			if in.ReadingDate != nil {
				date = *in.ReadingDate
			}
			if tenths == r.HoursTenths && date == r.ReadingDate {
				out, err = q.GetVehicle(ctx, m.VehicleID)
				return err
			}
			if err := q.CorrectHourMeterReading(ctx, store.CorrectHourMeterReadingParams{
				HoursTenths: tenths, ReadingDate: date, CorrectedAt: sql.NullString{String: now, Valid: true}, ID: readingID,
			}); err != nil {
				return err
			}
		}
		rs, err := liveHours(ctx, q, meterID)
		if err != nil {
			return err
		}
		if next, ok := currentFrom(rs); ok && next != m.CurrentHoursTenths {
			params := map[string]any{"current_hours": TenthsToHours(m.CurrentHoursTenths)}
			if err := checkCurrentChange("hour_meter", m.CurrentHoursTenths, next, in, largeJumpHoursTenths, params); err != nil {
				return err
			}
			if err := q.SetHourMeterCurrent(ctx, store.SetHourMeterCurrentParams{CurrentHoursTenths: next, UpdatedAt: now, ID: meterID}); err != nil {
				return err
			}
		}
		if err := s.afterChange(ctx, tx, m.VehicleID); err != nil {
			return err
		}
		out, err = q.GetVehicle(ctx, m.VehicleID)
		return err
	})
	return out, err
}

func liveOdometer(ctx context.Context, q *store.Queries, vehicleID int64) ([]liveReading, error) {
	live, err := q.ListLiveOdometerReadings(ctx, vehicleID)
	rs := make([]liveReading, len(live))
	for i, l := range live {
		rs[i] = liveReading{id: l.ID, date: l.ReadingDate, value: l.OdometerKm, source: l.Source}
	}
	return rs, err
}

func liveHours(ctx context.Context, q *store.Queries, meterID int64) ([]liveReading, error) {
	live, err := q.ListLiveHourMeterReadings(ctx, meterID)
	rs := make([]liveReading, len(live))
	for i, l := range live {
		rs[i] = liveReading{id: l.ID, date: l.ReadingDate, value: l.HoursTenths, source: l.Source}
	}
	return rs, err
}
