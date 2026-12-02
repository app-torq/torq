package vehicles

import (
	"context"
	"database/sql"
	"errors"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/store"
)

// Corrections of odometer and hour meter readings (#80). Readings owned by a
// service entry or project are changed through that record; every other
// reading can be corrected or deleted. The first original value is kept and
// deletes are soft, so an administrator can show the trail.

// ReadingCorrection changes a reading's value, its date or both. Value is km
// for the odometer and tenths of an hour for hour meters.
type ReadingCorrection struct {
	Value            *int64
	ReadingDate      *string
	ConfirmDecrease  bool
	ConfirmLargeJump bool
}

// liveReading is a reading that counts, in history order (newest first).
type liveReading struct {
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
		if linked(r.ServiceLogID, r.RepairLogID) {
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
			km, date := r.OdometerKm, r.ReadingDate
			if in.Value != nil {
				km = *in.Value
			}
			if in.ReadingDate != nil {
				date = *in.ReadingDate
			}
			if km == r.OdometerKm && date == r.ReadingDate {
				out = veh
				return nil
			}
			if err := q.CorrectOdometerReading(ctx, store.CorrectOdometerReadingParams{
				OdometerKm: km, ReadingDate: date, CorrectedAt: sql.NullString{String: now, Valid: true}, ID: readingID,
			}); err != nil {
				return err
			}
		}
		live, err := q.ListLiveOdometerReadings(ctx, vehicleID)
		if err != nil {
			return err
		}
		rs := make([]liveReading, len(live))
		for i, l := range live {
			rs[i] = liveReading{date: l.ReadingDate, value: l.OdometerKm, source: l.Source}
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
		live, err := q.ListLiveHourMeterReadings(ctx, meterID)
		if err != nil {
			return err
		}
		rs := make([]liveReading, len(live))
		for i, l := range live {
			rs[i] = liveReading{date: l.ReadingDate, value: l.HoursTenths, source: l.Source}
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
