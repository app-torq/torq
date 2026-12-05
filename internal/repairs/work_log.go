package repairs

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/vehicles"
)

const (
	maxWorkLogNoteRunes = 10_000
	maxDurationMinutes  = 1440
)

// WorkLogInput holds the editable fields of a repair work log entry.
type WorkLogInput struct {
	LoggedOn        string
	Note            string
	DurationMinutes *int64
}

func nullID(id int64) sql.NullInt64 { return sql.NullInt64{Int64: id, Valid: id > 0} }

func (s *Service) validateWorkLog(in *WorkLogInput) error {
	var v apperr.Validation
	in.LoggedOn = strings.TrimSpace(in.LoggedOn)
	if in.LoggedOn == "" {
		v.Add("logged_on", "validation.required")
	} else if _, ok := vehicles.ParseDate(in.LoggedOn); !ok {
		v.Add("logged_on", "validation.date")
	} else {
		v.Check(in.LoggedOn > s.Clock.Today(), "logged_on", "validation.future_date")
	}

	in.Note = strings.TrimSpace(in.Note)
	if in.Note == "" {
		v.Add("note", "validation.required")
	} else {
		v.Check(utf8.RuneCountInString(in.Note) > maxWorkLogNoteRunes, "note", "validation.length")
	}

	if in.DurationMinutes != nil {
		v.Check(*in.DurationMinutes < 1 || *in.DurationMinutes > maxDurationMinutes, "duration_minutes", "validation.range")
	}
	return v.Err()
}

// CreateWorkLogEntry appends a work log entry to a repair project.
func (s *Service) CreateWorkLogEntry(ctx context.Context, repairID, createdBy int64, in WorkLogInput) (store.RepairWorkLog, error) {
	if err := s.validateWorkLog(&in); err != nil {
		return store.RepairWorkLog{}, err
	}
	var out store.RepairWorkLog
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if err := s.touch(ctx, q, repairID); err != nil {
			return err
		}
		now := clock.Timestamp(s.Clock.Now())
		var err error
		out, err = q.CreateWorkLogEntry(ctx, store.CreateWorkLogEntryParams{
			RepairLogID:     repairID,
			LoggedOn:        in.LoggedOn,
			Note:            in.Note,
			DurationMinutes: nullInt(in.DurationMinutes),
			CreatedBy:       nullID(createdBy),
			CreatedAt:       now,
			UpdatedAt:       now,
		})
		return err
	})
	return out, err
}

// GetWorkLogEntry returns one work log entry.
func (s *Service) GetWorkLogEntry(ctx context.Context, id int64) (store.RepairWorkLog, error) {
	e, err := store.New(s.DB.Reader).GetWorkLogEntry(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.RepairWorkLog{}, apperr.NotFound()
	}
	return e, err
}

// UpdateWorkLogEntry replaces a work log entry's editable fields.
func (s *Service) UpdateWorkLogEntry(ctx context.Context, id int64, in WorkLogInput) (store.RepairWorkLog, error) {
	if err := s.validateWorkLog(&in); err != nil {
		return store.RepairWorkLog{}, err
	}
	var out store.RepairWorkLog
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		cur, err := q.GetWorkLogEntry(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return apperr.NotFound()
		}
		if err != nil {
			return err
		}
		out, err = q.UpdateWorkLogEntry(ctx, store.UpdateWorkLogEntryParams{
			LoggedOn:        in.LoggedOn,
			Note:            in.Note,
			DurationMinutes: nullInt(in.DurationMinutes),
			UpdatedAt:       clock.Timestamp(s.Clock.Now()),
			ID:              id,
		})
		if err != nil {
			return err
		}
		return s.touch(ctx, q, cur.RepairLogID)
	})
	return out, err
}

// DeleteWorkLogEntry removes a work log entry while keeping any linked attachments on the project.
func (s *Service) DeleteWorkLogEntry(ctx context.Context, id int64) error {
	return s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		cur, err := q.GetWorkLogEntry(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return apperr.NotFound()
		}
		if err != nil {
			return err
		}
		if err := q.DeleteWorkLogEntry(ctx, id); err != nil {
			return err
		}
		return s.touch(ctx, q, cur.RepairLogID)
	})
}
