package condition

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/vehicles"
)

// Views of the vehicle outline a damage mark is placed on (#187).
const (
	ViewTop   = "top"
	ViewLeft  = "left"
	ViewRight = "right"
	ViewFront = "front"
	ViewRear  = "rear"
)

// Views are the outline views.
var Views = []string{ViewTop, ViewLeft, ViewRight, ViewFront, ViewRear}

// Kinds of damage marks.
const (
	KindDamage = "damage"
	KindRust   = "rust"
	KindLeak   = "leak"
)

// Kinds are the damage mark kinds.
var Kinds = []string{KindDamage, KindRust, KindLeak}

// Damage map limits.
const (
	MaxDamageMarks = 500
	MaxMarkNote    = 2000
)

// CodeDamageMarksLimit is returned when a vehicle already has MaxDamageMarks
// marks.
const CodeDamageMarksLimit = "damage_marks.limit_reached"

// MarkInput is a damage mark as entered. X and Y are the position relative
// to the view's drawing, 0 to 1; nil is missing. FindingID optionally points
// at a finding of one of the vehicle's condition reports.
type MarkInput struct {
	View      string
	X, Y      *float64
	Kind      string
	Note      string
	Fixed     bool
	FindingID *int64
}

// FindingRef summarizes a condition finding with its report and area, for
// the finding picker and a mark's linked finding.
type FindingRef struct {
	ID          int64
	ReportID    int64
	ReportDate  string
	ReportTitle string
	Area        string
	Description string
	Fixed       int64
	RepairLogID sql.NullInt64
	SortOrder   int64
}

// Mark is a stored damage mark with its linked finding, if any.
type Mark struct {
	store.DamageMark
	Finding *FindingRef
}

// validateMark checks and normalizes in. The finding must belong to a
// report of vehicleID. Field codes: view, x, y, kind, note, finding_id.
func validateMark(ctx context.Context, q *store.Queries, vehicleID int64, in *MarkInput) error {
	var v apperr.Validation
	v.Check(!slices.Contains(Views, in.View), "view", "validation.invalid_choice")
	for _, c := range []struct {
		name string
		p    *float64
	}{{"x", in.X}, {"y", in.Y}} {
		if c.p == nil {
			v.Add(c.name, "validation.required")
		} else if math.IsNaN(*c.p) || *c.p < 0 || *c.p > 1 {
			v.Add(c.name, "validation.range")
		}
	}
	v.Check(!slices.Contains(Kinds, in.Kind), "kind", "validation.invalid_choice")
	in.Note = strings.TrimSpace(in.Note)
	v.Check(utf8.RuneCountInString(in.Note) > MaxMarkNote, "note", "validation.length")
	if in.FindingID != nil {
		f, err := q.GetConditionFindingRef(ctx, *in.FindingID)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			v.Add("finding_id", "validation.invalid")
		case err != nil:
			return err
		case f.VehicleID != vehicleID:
			v.Add("finding_id", "validation.invalid")
		}
	}
	return v.Err()
}

// ListMarks returns a vehicle's marks, newest first, with their linked
// findings.
func (s *Service) ListMarks(ctx context.Context, vehicleID int64) ([]Mark, error) {
	q := store.New(s.DB.Reader)
	if _, err := vehicles.Get(ctx, q, vehicleID); err != nil {
		return nil, err
	}
	rows, err := q.ListDamageMarksForVehicle(ctx, vehicleID)
	if err != nil {
		return nil, err
	}
	refs, err := findingRefs(ctx, q, vehicleID)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]*FindingRef, len(refs))
	for i := range refs {
		byID[refs[i].ID] = &refs[i]
	}
	out := make([]Mark, 0, len(rows))
	for _, m := range rows {
		mk := Mark{DamageMark: m}
		if m.FindingID.Valid {
			mk.Finding = byID[m.FindingID.Int64]
		}
		out = append(out, mk)
	}
	return out, nil
}

// GetMark returns a mark with its linked finding.
func (s *Service) GetMark(ctx context.Context, id int64) (Mark, error) {
	return getMark(ctx, store.New(s.DB.Reader), id)
}

// CreateMark adds a mark to a vehicle's damage map. A vehicle has at most
// MaxDamageMarks: CodeDamageMarksLimit beyond that.
func (s *Service) CreateMark(ctx context.Context, vehicleID int64, in MarkInput, createdBy int64) (Mark, error) {
	var out Mark
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if _, err := vehicles.Get(ctx, q, vehicleID); err != nil {
			return err
		}
		if err := validateMark(ctx, q, vehicleID, &in); err != nil {
			return err
		}
		n, err := q.CountDamageMarksForVehicle(ctx, vehicleID)
		if err != nil {
			return err
		}
		if n >= MaxDamageMarks {
			return apperr.Conflict(CodeDamageMarksLimit, nil)
		}
		now := clock.Timestamp(s.Clock.Now())
		m, err := q.CreateDamageMark(ctx, store.CreateDamageMarkParams{
			VehicleID: vehicleID, View: in.View, PosX: *in.X, PosY: *in.Y, Kind: in.Kind, Note: in.Note,
			Fixed: boolInt(in.Fixed), FindingID: nullInt(in.FindingID),
			CreatedBy: sql.NullInt64{Int64: createdBy, Valid: createdBy > 0}, CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			return err
		}
		out, err = getMark(ctx, q, m.ID)
		return err
	})
	return out, err
}

// UpdateMark replaces a mark's position, kind, note, fixed state and linked
// finding.
func (s *Service) UpdateMark(ctx context.Context, id int64, in MarkInput) (Mark, error) {
	var out Mark
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		cur, err := getMarkRow(ctx, q, id)
		if err != nil {
			return err
		}
		if err := validateMark(ctx, q, cur.VehicleID, &in); err != nil {
			return err
		}
		if _, err := q.UpdateDamageMark(ctx, store.UpdateDamageMarkParams{
			View: in.View, PosX: *in.X, PosY: *in.Y, Kind: in.Kind, Note: in.Note, Fixed: boolInt(in.Fixed),
			FindingID: nullInt(in.FindingID), UpdatedAt: clock.Timestamp(s.Clock.Now()), ID: id,
		}); err != nil {
			return err
		}
		out, err = getMark(ctx, q, id)
		return err
	})
	return out, err
}

// DeleteMark removes a mark with its photos. A linked finding stays.
func (s *Service) DeleteMark(ctx context.Context, id int64) error {
	var files []string
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if _, err := getMarkRow(ctx, q, id); err != nil {
			return err
		}
		if s.CollectMarkFiles != nil {
			var err error
			if files, err = s.CollectMarkFiles(ctx, tx, id); err != nil {
				return err
			}
		}
		return q.DeleteDamageMark(ctx, id)
	})
	if err == nil && s.RemoveFiles != nil && len(files) > 0 {
		s.RemoveFiles(files)
	}
	return err
}

// FindingRefs returns every finding of a vehicle's condition reports, newest
// report first, then in area and finding order.
func (s *Service) FindingRefs(ctx context.Context, vehicleID int64) ([]FindingRef, error) {
	q := store.New(s.DB.Reader)
	if _, err := vehicles.Get(ctx, q, vehicleID); err != nil {
		return nil, err
	}
	return findingRefs(ctx, q, vehicleID)
}

func findingRefs(ctx context.Context, q *store.Queries, vehicleID int64) ([]FindingRef, error) {
	rows, err := q.ListConditionFindingRefsForVehicle(ctx, vehicleID)
	if err != nil {
		return nil, err
	}
	out := make([]FindingRef, 0, len(rows))
	for _, r := range rows {
		out = append(out, FindingRef{
			ID: r.ID, ReportID: r.ReportID, ReportDate: r.ReportDate, ReportTitle: r.ReportTitle, Area: r.Area,
			Description: r.Description, Fixed: r.Fixed, RepairLogID: r.RepairLogID, SortOrder: r.SortOrder,
		})
	}
	slices.SortStableFunc(out, func(a, b FindingRef) int {
		return cmp.Or(
			cmp.Compare(b.ReportDate, a.ReportDate),
			cmp.Compare(b.ReportID, a.ReportID),
			cmp.Compare(slices.Index(Areas, a.Area), slices.Index(Areas, b.Area)),
			cmp.Compare(a.SortOrder, b.SortOrder),
			cmp.Compare(a.ID, b.ID),
		)
	})
	return out, nil
}

func getMarkRow(ctx context.Context, q *store.Queries, id int64) (store.DamageMark, error) {
	m, err := q.GetDamageMark(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.DamageMark{}, apperr.NotFound()
	}
	return m, err
}

// getMark returns a mark with its linked finding.
func getMark(ctx context.Context, q *store.Queries, id int64) (Mark, error) {
	m, err := getMarkRow(ctx, q, id)
	if err != nil {
		return Mark{}, err
	}
	out := Mark{DamageMark: m}
	if !m.FindingID.Valid {
		return out, nil
	}
	f, err := q.GetConditionFindingRef(ctx, m.FindingID.Int64)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return Mark{}, err
	}
	out.Finding = &FindingRef{
		ID: f.ID, ReportID: f.ReportID, ReportDate: f.ReportDate, ReportTitle: f.ReportTitle, Area: f.Area,
		Description: f.Description, Fixed: f.Fixed, RepairLogID: f.RepairLogID, SortOrder: f.SortOrder,
	}
	return out, nil
}
