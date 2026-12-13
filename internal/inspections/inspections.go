package inspections

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/db"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/vehicles"
)

// Limits of inspection types.
const (
	MaxTypeNameLength = 60
	MinIntervalMonths = 1
	MaxIntervalMonths = 120
	MaxLeadDays       = 365
	DefaultLeadDays   = 30
	MaxNotesLength    = 5000
	MaxDefects        = 50
	MaxDefectLength   = 300
)

// Service owns a vehicle's inspection types, inspections and their defects,
// and keeps each type's reminder in step with its latest inspection. The
// reminder rows are written here through the explicit
// reminders.inspection_type_id reference; evaluating them is left to the
// reminders service, which runs through vehicles.AfterHistoryChange.
type Service struct {
	DB       *db.DB
	Clock    clock.Clock
	Vehicles *vehicles.Service
	// CollectInspectionFiles and CollectTypeFiles return the storage keys of
	// an inspection's or a type's inspections' files inside the deleting
	// transaction; RemoveFiles deletes them after it commits.
	CollectInspectionFiles func(ctx context.Context, tx *sql.Tx, inspectionID int64) ([]string, error)
	CollectTypeFiles       func(ctx context.Context, tx *sql.Tx, typeID int64) ([]string, error)
	RemoveFiles            func(keys []string)
}

// TypeInput defines an inspection type. A nil IntervalMonths is missing; a
// nil LeadDays is the default on create and unchanged on update.
type TypeInput struct {
	Name           string
	IntervalMonths *int64
	LeadDays       *int64
}

// Type is an inspection type with its latest inspection and that
// inspection's next due date, if any.
type Type struct {
	store.InspectionType
	LatestInspectionID sql.NullInt64
	NextDueDate        sql.NullString
}

// SetTracking switches inspection tracking for a vehicle. Types and
// inspections are kept when it is switched off; their reminders are hidden
// and don't notify until it is switched on again.
func (s *Service) SetTracking(ctx context.Context, vehicleID int64, enabled bool) error {
	return s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if _, err := vehicles.Get(ctx, q, vehicleID); err != nil {
			return err
		}
		on := int64(0)
		if enabled {
			on = 1
		}
		if err := q.SetVehicleInspectionTracking(ctx, store.SetVehicleInspectionTrackingParams{
			InspectionTracking: on, UpdatedAt: clock.Timestamp(s.Clock.Now()), ID: vehicleID,
		}); err != nil {
			return err
		}
		types, err := q.ListInspectionTypesForVehicle(ctx, vehicleID)
		if err != nil {
			return err
		}
		for _, t := range types {
			if err := s.syncReminder(ctx, q, t); err != nil {
				return err
			}
		}
		return s.Vehicles.AfterHistoryChange(ctx, tx, vehicleID)
	})
}

// CheckTracking returns CodeTrackingOff unless the vehicle's inspection
// tracking is on.
func (s *Service) CheckTracking(ctx context.Context, vehicleID int64) error {
	_, err := vehicleForWrite(ctx, store.New(s.DB.Reader), vehicleID)
	return err
}

// vehicleForWrite returns the vehicle and refuses writes while its
// inspection tracking is off.
func vehicleForWrite(ctx context.Context, q *store.Queries, vehicleID int64) (store.Vehicle, error) {
	veh, err := vehicles.Get(ctx, q, vehicleID)
	if err != nil {
		return store.Vehicle{}, err
	}
	if veh.InspectionTracking != 1 {
		return store.Vehicle{}, apperr.Conflict(CodeTrackingOff, nil)
	}
	return veh, nil
}

// validateType checks and normalizes in. Field codes: name, interval_months,
// lead_days.
func validateType(in *TypeInput) error {
	var v apperr.Validation
	in.Name = strings.TrimSpace(in.Name)
	n := utf8.RuneCountInString(in.Name)
	if n == 0 {
		v.Add("name", "validation.required")
	} else {
		v.Check(n > MaxTypeNameLength, "name", "validation.length")
	}
	if in.IntervalMonths == nil {
		v.Add("interval_months", "validation.required")
	} else {
		v.Check(*in.IntervalMonths < MinIntervalMonths || *in.IntervalMonths > MaxIntervalMonths, "interval_months", "validation.range")
	}
	v.Check(in.LeadDays != nil && (*in.LeadDays < 0 || *in.LeadDays > MaxLeadDays), "lead_days", "validation.range")
	return v.Err()
}

// checkNameFree refuses a name another type of the vehicle has. The
// comparison folds Unicode case ("TÜV" and "tüv" are the same name), which
// SQLite's NOCASE index doesn't do beyond ASCII.
func checkNameFree(ctx context.Context, q *store.Queries, vehicleID, selfID int64, name string) error {
	types, err := q.ListInspectionTypesForVehicle(ctx, vehicleID)
	if err != nil {
		return err
	}
	for _, t := range types {
		if t.ID != selfID && strings.EqualFold(t.Name, name) {
			return apperr.Conflict(CodeTypeNameTaken, nil)
		}
	}
	return nil
}

// CreateType adds an inspection type to a vehicle.
func (s *Service) CreateType(ctx context.Context, vehicleID int64, in TypeInput) (Type, error) {
	var out Type
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if _, err := vehicleForWrite(ctx, q, vehicleID); err != nil {
			return err
		}
		if err := validateType(&in); err != nil {
			return err
		}
		if err := checkNameFree(ctx, q, vehicleID, 0, in.Name); err != nil {
			return err
		}
		lead := int64(DefaultLeadDays)
		if in.LeadDays != nil {
			lead = *in.LeadDays
		}
		now := clock.Timestamp(s.Clock.Now())
		t, err := q.CreateInspectionType(ctx, store.CreateInspectionTypeParams{
			VehicleID: vehicleID, Name: in.Name, IntervalMonths: *in.IntervalMonths, LeadDays: lead, CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			return err
		}
		out, err = withLatest(ctx, q, t)
		return err
	})
	return out, err
}

// UpdateType renames a type or changes its interval or lead time. Recorded
// next due dates stay; the reminder takes the new name and lead time.
func (s *Service) UpdateType(ctx context.Context, id int64, in TypeInput) (Type, error) {
	var out Type
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		cur, err := getType(ctx, q, id)
		if err != nil {
			return err
		}
		if _, err := vehicleForWrite(ctx, q, cur.VehicleID); err != nil {
			return err
		}
		if err := validateType(&in); err != nil {
			return err
		}
		if err := checkNameFree(ctx, q, cur.VehicleID, id, in.Name); err != nil {
			return err
		}
		lead := cur.LeadDays
		if in.LeadDays != nil {
			lead = *in.LeadDays
		}
		t, err := q.UpdateInspectionType(ctx, store.UpdateInspectionTypeParams{
			Name: in.Name, IntervalMonths: *in.IntervalMonths, LeadDays: lead, UpdatedAt: clock.Timestamp(s.Clock.Now()), ID: id,
		})
		if err != nil {
			return err
		}
		if err := s.syncReminder(ctx, q, t); err != nil {
			return err
		}
		if err := s.Vehicles.AfterHistoryChange(ctx, tx, t.VehicleID); err != nil {
			return err
		}
		out, err = withLatest(ctx, q, t)
		return err
	})
	return out, err
}

// DeleteType removes a type with its inspections, their defects, files and
// odometer readings, and its reminder. Repair projects made from its defects
// stay. The current odometer is not lowered.
func (s *Service) DeleteType(ctx context.Context, id int64) error {
	var files []string
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		cur, err := getType(ctx, q, id)
		if err != nil {
			return err
		}
		if _, err := vehicleForWrite(ctx, q, cur.VehicleID); err != nil {
			return err
		}
		if s.CollectTypeFiles != nil {
			if files, err = s.CollectTypeFiles(ctx, tx, id); err != nil {
				return err
			}
		}
		if err := q.DeleteInspectionType(ctx, id); err != nil {
			return err
		}
		return s.Vehicles.AfterHistoryChange(ctx, tx, cur.VehicleID)
	})
	if err == nil && s.RemoveFiles != nil && len(files) > 0 {
		s.RemoveFiles(files)
	}
	return err
}

// GetType returns a type with its latest inspection.
func (s *Service) GetType(ctx context.Context, id int64) (Type, error) {
	q := store.New(s.DB.Reader)
	t, err := getType(ctx, q, id)
	if err != nil {
		return Type{}, err
	}
	return withLatest(ctx, q, t)
}

// ListTypes returns a vehicle's inspection types by name, each with its
// latest inspection.
func (s *Service) ListTypes(ctx context.Context, vehicleID int64) ([]Type, error) {
	q := store.New(s.DB.Reader)
	if _, err := vehicles.Get(ctx, q, vehicleID); err != nil {
		return nil, err
	}
	rows, err := q.ListInspectionTypesForVehicle(ctx, vehicleID)
	if err != nil {
		return nil, err
	}
	out := make([]Type, 0, len(rows))
	for _, t := range rows {
		tl, err := withLatest(ctx, q, t)
		if err != nil {
			return nil, err
		}
		out = append(out, tl)
	}
	return out, nil
}

// TypeVehicle returns the vehicle a type belongs to.
func (s *Service) TypeVehicle(ctx context.Context, id int64) (int64, error) {
	t, err := getType(ctx, store.New(s.DB.Reader), id)
	return t.VehicleID, err
}

func getType(ctx context.Context, q *store.Queries, id int64) (store.InspectionType, error) {
	t, err := q.GetInspectionType(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.InspectionType{}, apperr.NotFound()
	}
	return t, err
}

// latest returns the type's latest inspection (by date, then id), the one
// that decides its next due date and reminder.
func latest(ctx context.Context, q *store.Queries, typeID int64) (store.Inspection, bool, error) {
	in, err := q.LatestInspectionForType(ctx, typeID)
	if errors.Is(err, sql.ErrNoRows) {
		return store.Inspection{}, false, nil
	}
	return in, err == nil, err
}

func withLatest(ctx context.Context, q *store.Queries, t store.InspectionType) (Type, error) {
	out := Type{InspectionType: t}
	in, ok, err := latest(ctx, q, t.ID)
	if err != nil || !ok {
		return out, err
	}
	out.LatestInspectionID = sql.NullInt64{Int64: in.ID, Valid: true}
	out.NextDueDate = in.NextDueDate
	return out, nil
}

// syncReminder keeps the type's reminder in step with its latest
// inspection: a reminder named after the type while that inspection has a
// next due date, none otherwise. The reminder's state is evaluated by the
// reminders service afterwards (vehicles.AfterHistoryChange).
func (s *Service) syncReminder(ctx context.Context, q *store.Queries, t store.InspectionType) error {
	typeID := sql.NullInt64{Int64: t.ID, Valid: true}
	in, ok, err := latest(ctx, q, t.ID)
	if err != nil {
		return err
	}
	if !ok || !in.NextDueDate.Valid {
		return q.DeleteReminderForInspectionType(ctx, typeID)
	}
	now := clock.Timestamp(s.Clock.Now())
	_, err = q.UpsertInspectionReminder(ctx, store.UpsertInspectionReminderParams{
		VehicleID: t.VehicleID, InspectionTypeID: typeID, Title: t.Name,
		IntervalMonths: sql.NullInt64{Int64: t.IntervalMonths, Valid: true}, LeadDays: sql.NullInt64{Int64: t.LeadDays, Valid: true},
		StartDate: in.InspectionDate, StartOdometerKm: in.OdometerKm.Int64,
		StateChangedAt: now, CreatedAt: now, UpdatedAt: now,
	})
	return err
}
