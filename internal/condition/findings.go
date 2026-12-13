package condition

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

// MaxFindingLength is the longest finding description.
const MaxFindingLength = 500

// CodeFindingHasRepair is returned when a repair project is made from a
// finding that already has one.
const CodeFindingHasRepair = "condition.finding_has_repair"

// FindingInput is a finding's description and fixed state.
type FindingInput struct {
	Description string
	Fixed       bool
}

// Finding is a stored finding with the area, report and vehicle it belongs
// to.
type Finding struct {
	store.ConditionFinding
	Area       string
	ReportID   int64
	VehicleID  int64
	ReportDate string
}

// Origin is the finding a repair project was made from.
type Origin struct {
	FindingID  int64
	ReportID   int64
	ReportDate string
	Area       string
}

func validateFinding(in *FindingInput) error {
	var v apperr.Validation
	in.Description = strings.TrimSpace(in.Description)
	n := utf8.RuneCountInString(in.Description)
	if n == 0 {
		v.Add("description", "validation.required")
	} else {
		v.Check(n > MaxFindingLength, "description", "validation.length")
	}
	return v.Err()
}

// CreateFinding appends a finding to an area of a report.
func (s *Service) CreateFinding(ctx context.Context, reportID int64, area string, in FindingInput, createdBy int64) (Finding, error) {
	if !ValidArea(area) {
		return Finding{}, apperr.NotFound()
	}
	if err := validateFinding(&in); err != nil {
		return Finding{}, err
	}
	var out Finding
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		a, err := q.GetConditionReportAreaByCode(ctx, store.GetConditionReportAreaByCodeParams{ReportID: reportID, Area: area})
		if errors.Is(err, sql.ErrNoRows) {
			return apperr.NotFound()
		}
		if err != nil {
			return err
		}
		order, err := q.NextConditionFindingSortOrder(ctx, a.ID)
		if err != nil {
			return err
		}
		now := clock.Timestamp(s.Clock.Now())
		f, err := q.CreateConditionFinding(ctx, store.CreateConditionFindingParams{
			AreaID: a.ID, Description: in.Description, Fixed: boolInt(in.Fixed), SortOrder: order,
			CreatedBy: sql.NullInt64{Int64: createdBy, Valid: createdBy > 0}, CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			return err
		}
		out, err = getFinding(ctx, q, f.ID)
		return err
	})
	return out, err
}

// GetFinding returns a finding with its owners.
func (s *Service) GetFinding(ctx context.Context, id int64) (Finding, error) {
	return getFinding(ctx, store.New(s.DB.Reader), id)
}

// UpdateFinding changes a finding's description and fixed state. Marking it
// fixed changes nothing else.
func (s *Service) UpdateFinding(ctx context.Context, id int64, in FindingInput) (Finding, error) {
	if err := validateFinding(&in); err != nil {
		return Finding{}, err
	}
	var out Finding
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if _, err := getFinding(ctx, q, id); err != nil {
			return err
		}
		if _, err := q.UpdateConditionFinding(ctx, store.UpdateConditionFindingParams{
			Description: in.Description, Fixed: boolInt(in.Fixed), UpdatedAt: clock.Timestamp(s.Clock.Now()), ID: id,
		}); err != nil {
			return err
		}
		var err error
		out, err = getFinding(ctx, q, id)
		return err
	})
	return out, err
}

// DeleteFinding removes a finding with its photos. A repair project made
// from it stays.
func (s *Service) DeleteFinding(ctx context.Context, id int64) error {
	var files []string
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if _, err := getFinding(ctx, q, id); err != nil {
			return err
		}
		if s.CollectFindingFiles != nil {
			var err error
			if files, err = s.CollectFindingFiles(ctx, tx, id); err != nil {
				return err
			}
		}
		return q.DeleteConditionFinding(ctx, id)
	})
	if err == nil && s.RemoveFiles != nil && len(files) > 0 {
		s.RemoveFiles(files)
	}
	return err
}

// LinkRepair records the repair project made from a finding. A finding has
// at most one: CodeFindingHasRepair when it is already linked.
func (s *Service) LinkRepair(ctx context.Context, findingID, repairID int64) (Finding, error) {
	var out Finding
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		f, err := getFinding(ctx, q, findingID)
		if err != nil {
			return err
		}
		if f.RepairLogID.Valid {
			return apperr.Conflict(CodeFindingHasRepair, nil)
		}
		if err := q.SetConditionFindingRepair(ctx, store.SetConditionFindingRepairParams{
			RepairLogID: sql.NullInt64{Int64: repairID, Valid: true}, UpdatedAt: clock.Timestamp(s.Clock.Now()), ID: findingID,
		}); err != nil {
			return err
		}
		out, err = getFinding(ctx, q, findingID)
		return err
	})
	return out, err
}

// RepairOrigin returns the finding a repair project was made from, if any.
func (s *Service) RepairOrigin(ctx context.Context, repairID int64) (Origin, bool, error) {
	rows, err := store.New(s.DB.Reader).ListConditionFindingsForRepair(ctx, sql.NullInt64{Int64: repairID, Valid: true})
	if err != nil || len(rows) == 0 {
		return Origin{}, false, err
	}
	r := rows[0]
	return Origin{FindingID: r.ID, ReportID: r.ReportID, ReportDate: r.ReportDate, Area: r.Area}, true, nil
}

func getFinding(ctx context.Context, q *store.Queries, id int64) (Finding, error) {
	f, err := q.GetConditionFinding(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Finding{}, apperr.NotFound()
	}
	if err != nil {
		return Finding{}, err
	}
	o, err := q.GetConditionFindingOwner(ctx, id)
	if err != nil {
		return Finding{}, err
	}
	return Finding{ConditionFinding: f, Area: o.Area, ReportID: o.ReportID, VehicleID: o.VehicleID, ReportDate: o.ReportDate}, nil
}
