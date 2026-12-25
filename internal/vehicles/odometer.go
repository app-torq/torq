package vehicles

import (
	"context"
	"database/sql"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/store"
)

// Odometer reading sources (data-model §2).
const (
	SourceInitial          = "initial"
	SourceQuickUpdate      = "quick_update"
	SourceServiceLog       = "service_log"
	SourceRepairCompletion = "repair_completion"
	SourceReminderDone     = "reminder_done"
	SourceFuelFillUp       = "fuel_fill_up"     // #184
	SourceConditionReport  = "condition_report" // #186
	SourceInspection       = "inspection"       // #186
)

// largeJumpKm is the absolute increase that requires confirmation.
const largeJumpKm = 100_000

// RecordReading stores a reading from an automatic source (service log,
// repair completion, reminder done, fuel fill-up, condition report, inspection) inside tx. The current odometer is raised
// when the reading is higher and never lowered (FR-012). Linking a reading to
// its owning record is done by the caller via the returned reading ID.
func (s *Service) RecordReading(ctx context.Context, tx *sql.Tx, vehicleID int64, date string, km int64, source string) (int64, error) {
	q := store.New(tx)
	v, err := Get(ctx, q, vehicleID)
	if err != nil {
		return 0, err
	}
	id, err := q.InsertOdometerReading(ctx, store.InsertOdometerReadingParams{
		VehicleID: vehicleID, ReadingDate: date, OdometerKm: km, Source: source, CreatedAt: clock.Timestamp(s.Clock.Now()),
	})
	if err != nil {
		return 0, err
	}
	if km > v.CurrentOdometerKm {
		if err := q.SetCurrentOdometer(ctx, store.SetCurrentOdometerParams{
			CurrentOdometerKm: km, UpdatedAt: clock.Timestamp(s.Clock.Now()), ID: vehicleID,
		}); err != nil {
			return 0, err
		}
	}
	return id, nil
}

// AfterHistoryChange re-evaluates the vehicle's reminders inside tx; callers
// that changed readings or service history must invoke it before commit.
func (s *Service) AfterHistoryChange(ctx context.Context, tx *sql.Tx, vehicleID int64) error {
	return s.afterChange(ctx, tx, vehicleID)
}

// QuickUpdateInput is a manual odometer update from the dashboard or palette.
type QuickUpdateInput struct {
	OdometerKm       int64
	ReadingDate      string // default today
	Note             string // e.g. why the odometer went down (#80)
	ConfirmDecrease  bool
	ConfirmLargeJump bool
}

// QuickUpdate sets the current odometer. Lowering it or jumping by more than
// double / 100,000 km requires explicit confirmation (FR-013 and edge cases).
func (s *Service) QuickUpdate(ctx context.Context, vehicleID int64, in QuickUpdateInput) (store.Vehicle, error) {
	today := s.Clock.Today()
	if in.ReadingDate == "" {
		in.ReadingDate = today
	}
	var v apperr.Validation
	v.Check(in.OdometerKm < 0, "odometer_km", "validation.non_negative")
	if _, ok := ParseDate(in.ReadingDate); !ok {
		v.Add("reading_date", "validation.date")
	} else {
		v.Check(in.ReadingDate > today, "reading_date", "validation.future_date")
	}
	checkNote(&in.Note, &v)
	if err := v.Err(); err != nil {
		return store.Vehicle{}, err
	}

	var out store.Vehicle
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		cur, err := Get(ctx, q, vehicleID)
		if err != nil {
			return err
		}
		if in.OdometerKm < cur.CurrentOdometerKm && !in.ConfirmDecrease {
			return apperr.Conflict("odometer.decrease_requires_confirmation", map[string]any{"current_km": cur.CurrentOdometerKm})
		}
		if err := s.setManualOdometer(ctx, q, cur, in.ReadingDate, in.OdometerKm, in.Note, in.ConfirmLargeJump); err != nil {
			return err
		}
		if err := s.afterChange(ctx, tx, vehicleID); err != nil {
			return err
		}
		out, err = q.GetVehicle(ctx, vehicleID)
		return err
	})
	return out, err
}

// setManualOdometer records a manual reading of km on date and makes it the
// current odometer of cur, inside the caller's transaction. A jump by more
// than largeJumpKm or to more than double the current value needs
// confirmLargeJump (QuickUpdate, MarkSold).
func (s *Service) setManualOdometer(ctx context.Context, q *store.Queries, cur store.Vehicle, date string, km int64, note string, confirmLargeJump bool) error {
	jump := km - cur.CurrentOdometerKm
	if !confirmLargeJump && (jump > largeJumpKm || (cur.CurrentOdometerKm > 0 && km > 2*cur.CurrentOdometerKm)) {
		return apperr.Conflict("odometer.large_jump_requires_confirmation", map[string]any{"current_km": cur.CurrentOdometerKm})
	}
	now := clock.Timestamp(s.Clock.Now())
	if _, err := q.InsertOdometerReading(ctx, store.InsertOdometerReadingParams{
		VehicleID: cur.ID, ReadingDate: date, OdometerKm: km, Source: SourceQuickUpdate, CreatedAt: now, Note: note,
	}); err != nil {
		return err
	}
	return q.SetCurrentOdometer(ctx, store.SetCurrentOdometerParams{CurrentOdometerKm: km, UpdatedAt: now, ID: cur.ID})
}

// MaxUnpagedReadings is how many readings a history returns when the caller
// asks for no page size.
const MaxUnpagedReadings = 500

// Readings lists a vehicle's newest odometer readings, up to
// MaxUnpagedReadings; see ReadingsPage.
func (s *Service) Readings(ctx context.Context, vehicleID int64, from, to string, includeDeleted bool) ([]store.ListOdometerReadingsRow, error) {
	rows, _, err := s.ReadingsPage(ctx, vehicleID, from, to, includeDeleted, MaxUnpagedReadings, 0)
	return rows, err
}

// ReadingsPage lists a page of a vehicle's odometer history, newest first, and
// the number of all matching readings; deleted readings only with
// includeDeleted (#80).
func (s *Service) ReadingsPage(ctx context.Context, vehicleID int64, from, to string, includeDeleted bool, limit, offset int64) ([]store.ListOdometerReadingsRow, int64, error) {
	if _, err := s.Get(ctx, vehicleID); err != nil {
		return nil, 0, err
	}
	var fromArg, toArg any
	if from != "" {
		fromArg = from
	}
	if to != "" {
		toArg = to
	}
	q := store.New(s.DB.Reader)
	total, err := q.CountOdometerReadings(ctx, store.CountOdometerReadingsParams{VehicleID: vehicleID, IncludeDeleted: boolInt(includeDeleted), FromDate: fromArg, ToDate: toArg})
	if err != nil {
		return nil, 0, err
	}
	rows, err := q.ListOdometerReadings(ctx, store.ListOdometerReadingsParams{VehicleID: vehicleID, IncludeDeleted: boolInt(includeDeleted), FromDate: fromArg, ToDate: toArg, Limit: limit, Offset: offset})
	return rows, total, err
}
