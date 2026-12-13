package inspections

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/reminders/engine"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/vehicles"
)

// Results of an inspection.
const (
	ResultPassed            = "passed"
	ResultPassedWithDefects = "passed_with_defects"
	ResultFailed            = "failed"
)

// Results lists every result.
var Results = []string{ResultPassed, ResultPassedWithDefects, ResultFailed}

// DefectInput is a defect to keep (ID set: one of the inspection's defects)
// or to add (ID 0).
type DefectInput struct {
	ID          int64
	Description string
}

// Input is a complete inspection for create and replace. A nil NextDueDate
// is the inspection date plus the type's interval on create and no next due
// date on replace.
type Input struct {
	InspectionTypeID int64
	InspectionDate   string
	OdometerKm       *int64
	Result           string
	Notes            string
	NextDueDate      *string
	Defects          []DefectInput
}

// Inspection is a stored inspection with its type's name and its defects in
// order.
type Inspection struct {
	store.Inspection
	TypeName string
	Defects  []store.InspectionDefect
}

// Defect is a stored defect with the inspection and vehicle it belongs to.
type Defect struct {
	store.InspectionDefect
	VehicleID      int64
	InspectionDate string
}

// Origin is the defect a repair project was made from.
type Origin struct {
	DefectID       int64
	InspectionID   int64
	InspectionDate string
	TypeName       string
}

// validate checks and normalizes in, including that its type belongs to
// vehicleID. Field codes: inspection_type_id, inspection_date, odometer_km,
// result, notes, next_due_date, defects (too many), defects.<i>.id (not one
// of the inspection's defects, or repeated) and defects.<i>.description.
// existing are the inspection's defects on replace.
func (s *Service) validate(ctx context.Context, q *store.Queries, vehicleID int64, in *Input, existing []store.InspectionDefect) (store.InspectionType, error) {
	var v apperr.Validation
	var typ store.InspectionType
	if in.InspectionTypeID == 0 {
		v.Add("inspection_type_id", "validation.required")
	} else {
		t, err := q.GetInspectionType(ctx, in.InspectionTypeID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return typ, err
		}
		if err != nil || t.VehicleID != vehicleID {
			v.Add("inspection_type_id", "validation.invalid_choice")
		} else {
			typ = t
		}
	}
	in.InspectionDate = strings.TrimSpace(in.InspectionDate)
	dateOK := false
	if in.InspectionDate == "" {
		v.Add("inspection_date", "validation.required")
	} else if _, ok := vehicles.ParseDate(in.InspectionDate); !ok {
		v.Add("inspection_date", "validation.date")
	} else if in.InspectionDate > s.Clock.Today() {
		v.Add("inspection_date", "validation.future_date")
	} else {
		dateOK = true
	}
	v.Check(in.OdometerKm != nil && *in.OdometerKm < 0, "odometer_km", "validation.non_negative")
	in.Result = strings.TrimSpace(in.Result)
	if in.Result == "" {
		v.Add("result", "validation.required")
	} else {
		v.Check(!slices.Contains(Results, in.Result), "result", "validation.invalid_choice")
	}
	in.Notes = strings.TrimSpace(in.Notes)
	v.Check(utf8.RuneCountInString(in.Notes) > MaxNotesLength, "notes", "validation.length")
	if in.NextDueDate != nil {
		d := strings.TrimSpace(*in.NextDueDate)
		in.NextDueDate = &d
		if d == "" {
			in.NextDueDate = nil
		} else if _, ok := vehicles.ParseDate(d); !ok {
			v.Add("next_due_date", "validation.date")
		} else {
			v.Check(dateOK && d < in.InspectionDate, "next_due_date", CodeNextDueBeforeInspection)
		}
	}
	v.Check(len(in.Defects) > MaxDefects, "defects", "validation.length")
	seen := map[int64]bool{}
	for i := range in.Defects {
		d := &in.Defects[i]
		field := "defects." + strconv.Itoa(i)
		if d.ID != 0 {
			own := slices.ContainsFunc(existing, func(e store.InspectionDefect) bool { return e.ID == d.ID })
			v.Check(!own || seen[d.ID], field+".id", "validation.invalid")
			seen[d.ID] = true
		}
		d.Description = strings.TrimSpace(d.Description)
		n := utf8.RuneCountInString(d.Description)
		if n == 0 {
			v.Add(field+".description", "validation.required")
		} else {
			v.Check(n > MaxDefectLength, field+".description", "validation.length")
		}
	}
	return typ, v.Err()
}

// Create records an inspection with its defects, raises the vehicle's
// odometer when the inspection's is higher, moves the type's reminder to
// the latest inspection and re-evaluates the vehicle's reminders in one
// transaction.
func (s *Service) Create(ctx context.Context, vehicleID int64, in Input, createdBy int64) (Inspection, error) {
	var out Inspection
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		veh, err := vehicleForWrite(ctx, q, vehicleID)
		if err != nil {
			return err
		}
		typ, err := s.validate(ctx, q, veh.ID, &in, nil)
		if err != nil {
			return err
		}
		if in.NextDueDate == nil {
			d, err := engine.ParseDate(in.InspectionDate)
			if err != nil {
				return err
			}
			due := engine.AddMonths(d, int(typ.IntervalMonths)).String()
			in.NextDueDate = &due
		}
		ignoreOdometer(veh, &in)
		now := clock.Timestamp(s.Clock.Now())
		row, err := q.CreateInspection(ctx, store.CreateInspectionParams{
			InspectionTypeID: typ.ID, VehicleID: veh.ID, InspectionDate: in.InspectionDate, OdometerKm: nullInt(in.OdometerKm),
			Result: in.Result, NextDueDate: nullString(in.NextDueDate), Notes: in.Notes,
			CreatedBy: sql.NullInt64{Int64: createdBy, Valid: createdBy > 0}, CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			return err
		}
		if err := reconcileDefects(ctx, q, row.ID, in.Defects, nil); err != nil {
			return err
		}
		if err := s.afterWrite(ctx, tx, row, typ); err != nil {
			return err
		}
		out, err = load(ctx, q, row.ID)
		return err
	})
	return out, err
}

// Replace overwrites an inspection (PUT). Defects listed with their id keep
// it and their repair project; defects not listed are deleted, those without
// an id added. The next due date is stored as sent.
func (s *Service) Replace(ctx context.Context, id int64, in Input) (Inspection, error) {
	var out Inspection
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		cur, err := get(ctx, q, id)
		if err != nil {
			return err
		}
		veh, err := vehicleForWrite(ctx, q, cur.VehicleID)
		if err != nil {
			return err
		}
		existing, err := q.ListInspectionDefects(ctx, id)
		if err != nil {
			return err
		}
		typ, err := s.validate(ctx, q, veh.ID, &in, existing)
		if err != nil {
			return err
		}
		ignoreOdometer(veh, &in)
		row, err := q.UpdateInspection(ctx, store.UpdateInspectionParams{
			InspectionTypeID: typ.ID, InspectionDate: in.InspectionDate, OdometerKm: nullInt(in.OdometerKm),
			Result: in.Result, NextDueDate: nullString(in.NextDueDate), Notes: in.Notes,
			UpdatedAt: clock.Timestamp(s.Clock.Now()), ID: id,
		})
		if err != nil {
			return err
		}
		if err := reconcileDefects(ctx, q, id, in.Defects, existing); err != nil {
			return err
		}
		if cur.InspectionTypeID != typ.ID {
			// The inspection moved to another type: the old type's reminder
			// follows its remaining inspections.
			old, err := getType(ctx, q, cur.InspectionTypeID)
			if err != nil {
				return err
			}
			if err := s.syncReminder(ctx, q, old); err != nil {
				return err
			}
		}
		if err := s.afterWrite(ctx, tx, row, typ); err != nil {
			return err
		}
		out, err = load(ctx, q, id)
		return err
	})
	return out, err
}

// Delete removes an inspection with its defects, files and odometer
// reading; the type's reminder follows the inspection before it. Repair
// projects made from its defects stay. The current odometer is not lowered.
func (s *Service) Delete(ctx context.Context, id int64) error {
	var files []string
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		cur, err := get(ctx, q, id)
		if err != nil {
			return err
		}
		if _, err := vehicleForWrite(ctx, q, cur.VehicleID); err != nil {
			return err
		}
		if s.CollectInspectionFiles != nil {
			if files, err = s.CollectInspectionFiles(ctx, tx, id); err != nil {
				return err
			}
		}
		if err := q.DeleteInspection(ctx, id); err != nil {
			return err
		}
		typ, err := getType(ctx, q, cur.InspectionTypeID)
		if err != nil {
			return err
		}
		if err := s.syncReminder(ctx, q, typ); err != nil {
			return err
		}
		return s.Vehicles.AfterHistoryChange(ctx, tx, cur.VehicleID)
	})
	if err == nil && s.RemoveFiles != nil && len(files) > 0 {
		s.RemoveFiles(files)
	}
	return err
}

// afterWrite records the inspection's odometer reading, moves its type's
// reminder and re-evaluates the vehicle's reminders.
func (s *Service) afterWrite(ctx context.Context, tx *sql.Tx, row store.Inspection, typ store.InspectionType) error {
	if err := s.recordReading(ctx, tx, row); err != nil {
		return err
	}
	if err := s.syncReminder(ctx, store.New(tx), typ); err != nil {
		return err
	}
	return s.Vehicles.AfterHistoryChange(ctx, tx, row.VehicleID)
}

// reconcileDefects makes the inspection's defects those of in, in order:
// listed ids are updated, other existing defects deleted, new ones added.
func reconcileDefects(ctx context.Context, q *store.Queries, inspectionID int64, in []DefectInput, existing []store.InspectionDefect) error {
	keep := map[int64]bool{}
	for _, d := range in {
		if d.ID != 0 {
			keep[d.ID] = true
		}
	}
	for _, e := range existing {
		if !keep[e.ID] {
			if err := q.DeleteInspectionDefect(ctx, e.ID); err != nil {
				return err
			}
		}
	}
	for i, d := range in {
		if d.ID != 0 {
			if err := q.UpdateInspectionDefect(ctx, store.UpdateInspectionDefectParams{Description: d.Description, SortOrder: int64(i), ID: d.ID}); err != nil {
				return err
			}
			continue
		}
		if _, err := q.CreateInspectionDefect(ctx, store.CreateInspectionDefectParams{InspectionID: inspectionID, Description: d.Description, SortOrder: int64(i)}); err != nil {
			return err
		}
	}
	return nil
}

// VehicleOf returns the vehicle an inspection belongs to.
func (s *Service) VehicleOf(ctx context.Context, id int64) (int64, error) {
	in, err := get(ctx, store.New(s.DB.Reader), id)
	return in.VehicleID, err
}

// Get returns an inspection with its type's name and defects.
func (s *Service) Get(ctx context.Context, id int64) (Inspection, error) {
	return load(ctx, store.New(s.DB.Reader), id)
}

// List returns a vehicle's inspections of all types, newest first, with
// their defects.
func (s *Service) List(ctx context.Context, vehicleID int64) ([]Inspection, error) {
	q := store.New(s.DB.Reader)
	if _, err := vehicles.Get(ctx, q, vehicleID); err != nil {
		return nil, err
	}
	rows, err := q.ListInspectionsForVehicle(ctx, vehicleID)
	if err != nil {
		return nil, err
	}
	defectRows, err := q.ListInspectionDefectsForVehicle(ctx, vehicleID)
	if err != nil {
		return nil, err
	}
	defects := map[int64][]store.InspectionDefect{}
	for _, d := range defectRows {
		defects[d.InspectionID] = append(defects[d.InspectionID], d)
	}
	out := make([]Inspection, 0, len(rows))
	for _, r := range rows {
		ds := defects[r.ID]
		if ds == nil {
			ds = []store.InspectionDefect{}
		}
		out = append(out, Inspection{
			Inspection: store.Inspection{
				ID: r.ID, InspectionTypeID: r.InspectionTypeID, VehicleID: r.VehicleID, InspectionDate: r.InspectionDate,
				OdometerKm: r.OdometerKm, Result: r.Result, NextDueDate: r.NextDueDate, Notes: r.Notes,
				CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
			},
			TypeName: r.InspectionTypeName, Defects: ds,
		})
	}
	return out, nil
}

// GetDefect returns a defect with its inspection's vehicle and date.
func (s *Service) GetDefect(ctx context.Context, id int64) (Defect, error) {
	return getDefect(ctx, store.New(s.DB.Reader), id)
}

// LinkDefectRepair records the repair project made from a defect. A defect
// has at most one: CodeDefectHasRepair when it is already linked.
func (s *Service) LinkDefectRepair(ctx context.Context, defectID, repairID int64) (Defect, error) {
	var out Defect
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		d, err := getDefect(ctx, q, defectID)
		if err != nil {
			return err
		}
		if _, err := vehicleForWrite(ctx, q, d.VehicleID); err != nil {
			return err
		}
		if d.RepairLogID.Valid {
			return apperr.Conflict(CodeDefectHasRepair, nil)
		}
		if err := q.SetInspectionDefectRepair(ctx, store.SetInspectionDefectRepairParams{
			RepairLogID: sql.NullInt64{Int64: repairID, Valid: true}, ID: defectID,
		}); err != nil {
			return err
		}
		out, err = getDefect(ctx, q, defectID)
		return err
	})
	return out, err
}

// DefectOrigin returns the defect a repair project was made from, if any.
func (s *Service) DefectOrigin(ctx context.Context, repairID int64) (Origin, bool, error) {
	rows, err := store.New(s.DB.Reader).ListInspectionDefectsForRepair(ctx, sql.NullInt64{Int64: repairID, Valid: true})
	if err != nil || len(rows) == 0 {
		return Origin{}, false, err
	}
	r := rows[0]
	return Origin{DefectID: r.ID, InspectionID: r.InspectionID, InspectionDate: r.InspectionDate, TypeName: r.InspectionTypeName}, true, nil
}

// recordReading replaces the inspection's odometer reading; inspections
// without an odometer get none.
func (s *Service) recordReading(ctx context.Context, tx *sql.Tx, in store.Inspection) error {
	q := store.New(tx)
	link := sql.NullInt64{Int64: in.ID, Valid: true}
	if err := q.DeleteInspectionReading(ctx, link); err != nil {
		return err
	}
	if !in.OdometerKm.Valid {
		return nil
	}
	readingID, err := s.Vehicles.RecordReading(ctx, tx, in.VehicleID, in.InspectionDate, in.OdometerKm.Int64, vehicles.SourceInspection)
	if err != nil {
		return err
	}
	return q.LinkReadingToInspection(ctx, store.LinkReadingToInspectionParams{InspectionID: link, ID: readingID})
}

// ignoreOdometer drops the odometer of inspections of vehicles that measure
// hours instead.
func ignoreOdometer(veh store.Vehicle, in *Input) {
	if veh.HasOdometer != 1 {
		in.OdometerKm = nil
	}
}

func get(ctx context.Context, q *store.Queries, id int64) (store.Inspection, error) {
	in, err := q.GetInspection(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.Inspection{}, apperr.NotFound()
	}
	return in, err
}

func load(ctx context.Context, q *store.Queries, id int64) (Inspection, error) {
	in, err := get(ctx, q, id)
	if err != nil {
		return Inspection{}, err
	}
	t, err := getType(ctx, q, in.InspectionTypeID)
	if err != nil {
		return Inspection{}, err
	}
	ds, err := q.ListInspectionDefects(ctx, id)
	if err != nil {
		return Inspection{}, err
	}
	if ds == nil {
		ds = []store.InspectionDefect{}
	}
	return Inspection{Inspection: in, TypeName: t.Name, Defects: ds}, nil
}

func getDefect(ctx context.Context, q *store.Queries, id int64) (Defect, error) {
	d, err := q.GetInspectionDefect(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Defect{}, apperr.NotFound()
	}
	if err != nil {
		return Defect{}, err
	}
	o, err := q.GetInspectionDefectOwner(ctx, id)
	if err != nil {
		return Defect{}, err
	}
	return Defect{InspectionDefect: d, VehicleID: o.VehicleID, InspectionDate: o.InspectionDate}, nil
}

func nullInt(p *int64) sql.NullInt64 {
	if p == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *p, Valid: true}
}

func nullString(p *string) sql.NullString {
	if p == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *p, Valid: true}
}
