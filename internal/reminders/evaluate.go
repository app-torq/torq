// Package reminders manages reminders and evaluates their state whenever
// odometer readings, service history or time change (FR-027–FR-034).
package reminders

import (
	"context"
	"database/sql"
	"errors"

	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/db"
	"github.com/app-torq/torq/internal/reminders/engine"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/vehicles"
)

// Transition is a reminder entering due_soon or overdue that should notify.
type Transition struct {
	ReminderID int64
	VehicleID  int64
	From       string
	To         string
}

// Service owns reminders.
type Service struct {
	DB       *db.DB
	Clock    clock.Clock
	Vehicles *vehicles.Service
	// OnTransitions runs in the evaluating transaction for every batch of
	// notify-worthy transitions (the webhook outbox installs itself here).
	OnTransitions func(ctx context.Context, tx *sql.Tx, transitions []Transition) error
}

// Baseline sources reported to clients.
const (
	BaselineServiceLog = "service_log"
	BaselineMarkDone   = "mark_done"
	BaselineStart      = "start"
	// BaselineUnknown is the start point of a reminder whose last service is
	// unknown; it is due right away.
	BaselineUnknown = "unknown"
	// BaselineInspection is the latest inspection of the reminder's
	// inspection type (#186).
	BaselineInspection = "inspection"
)

// CodeInspectionManaged is returned when an inspection reminder is changed,
// deleted or marked done: it follows the type's latest inspection.
const CodeInspectionManaged = "reminders.inspection_managed"

// inspectionPoint is the due point of an inspection reminder: the next due
// date of its type's latest inspection, whose date and odometer are the
// baseline.
type inspectionPoint struct {
	due  engine.Due
	base engine.Baseline
	// km is the inspection's odometer, if it has one.
	km sql.NullInt64
}

// inspectionDue returns an inspection reminder's due point. ok is false when
// the type's latest inspection has no next due date or there is none; the
// reminder is then left as it is (the inspections service removes it).
func inspectionDue(ctx context.Context, q *store.Queries, r store.Reminder) (p inspectionPoint, ok bool, err error) {
	in, err := q.LatestInspectionForType(ctx, r.InspectionTypeID.Int64)
	if errors.Is(err, sql.ErrNoRows) {
		return p, false, nil
	}
	if err != nil || !in.NextDueDate.Valid {
		return p, false, err
	}
	due, err := engine.ParseDate(in.NextDueDate.String)
	if err != nil {
		return p, false, err
	}
	done, err := engine.ParseDate(in.InspectionDate)
	if err != nil {
		return p, false, err
	}
	return inspectionPoint{due: engine.Due{Date: &due}, base: engine.Baseline{Date: done, Km: in.OdometerKm.Int64}, km: in.OdometerKm}, true, nil
}

func ptr(n sql.NullInt64) *int64 {
	if !n.Valid {
		return nil
	}
	v := n.Int64
	return &v
}

// tenths converts whole hours to tenths of an hour for the engine.
func tenths(n sql.NullInt64) *int64 {
	if !n.Valid {
		return nil
	}
	v := n.Int64 * 10
	return &v
}

// intervalOf is the reminder's interval; distance only counts on vehicles
// with an odometer, hours only with a meter.
func intervalOf(r store.Reminder, hasOdometer bool) engine.Interval {
	iv := engine.Interval{Months: ptr(r.IntervalMonths), Days: ptr(r.IntervalDays)}
	if hasOdometer {
		iv.Km = ptr(r.IntervalKm)
	}
	if r.HourMeterID.Valid {
		iv.HoursTenths = tenths(r.IntervalHours)
	}
	return iv
}

func leadOf(r store.Reminder) engine.Lead {
	return engine.Lead{Km: ptr(r.LeadKm), Days: ptr(r.LeadDays), HoursTenths: tenths(r.LeadHours)}
}

// currentHours is the current value of the reminder's hour meter, or 0.
func currentHours(ctx context.Context, q *store.Queries, r store.Reminder) (int64, error) {
	if !r.HourMeterID.Valid {
		return 0, nil
	}
	m, err := q.GetHourMeter(ctx, r.HourMeterID.Int64)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return m.CurrentHoursTenths, err
}

// priorHours is the hours base kept when the latest work has no reading for
// the reminder's meter: the last evaluated value, else the start value.
func priorHours(r store.Reminder) int64 {
	if r.LastDoneHoursTenths.Valid {
		return r.LastDoneHoursTenths.Int64
	}
	return r.StartHoursTenths.Int64
}

// legacyBrakeKey is the archived combined brake category that brake pads and
// brake rotors replaced (#211).
const legacyBrakeKey = "brake_pads_rotors"

// latestService is the vehicle's latest service entry with the category. For
// brake pads and rotors without an entry of their own, the latest entry of
// the legacy combined category counts.
func latestService(ctx context.Context, q *store.Queries, p store.LatestServiceForCategoryParams) (store.LatestServiceForCategoryRow, error) {
	row, err := q.LatestServiceForCategory(ctx, p)
	if !errors.Is(err, sql.ErrNoRows) {
		return row, err
	}
	c, cerr := q.GetCategory(ctx, p.CategoryID)
	if cerr != nil {
		if errors.Is(cerr, sql.ErrNoRows) {
			return row, err
		}
		return row, cerr
	}
	if c.BuiltinKey.String != "brake_pads" && c.BuiltinKey.String != "brake_rotors" {
		return row, err
	}
	legacy, lerr := q.GetCategoryByBuiltinKey(ctx, sql.NullString{String: legacyBrakeKey, Valid: true})
	if lerr != nil {
		if errors.Is(lerr, sql.ErrNoRows) {
			return row, err
		}
		return row, lerr
	}
	p.CategoryID = legacy.ID
	return q.LatestServiceForCategory(ctx, p)
}

// resolveBaseline returns the effective baseline (data-model §6) and its source.
func resolveBaseline(ctx context.Context, q *store.Queries, r store.Reminder) (engine.Baseline, string, error) {
	if r.ServiceCategoryID.Valid {
		row, err := latestService(ctx, q, store.LatestServiceForCategoryParams{
			VehicleID: r.VehicleID, CategoryID: r.ServiceCategoryID.Int64, HourMeterID: r.HourMeterID,
		})
		switch {
		case err == nil:
			d, perr := engine.ParseDate(row.ServiceDate)
			if perr != nil {
				return engine.Baseline{}, "", perr
			}
			hours := priorHours(r)
			if row.HoursTenths.Valid {
				hours = row.HoursTenths.Int64
			}
			return engine.Baseline{Date: d, Km: row.OdometerKm, HoursTenths: hours}, BaselineServiceLog, nil
		case !errors.Is(err, sql.ErrNoRows):
			return engine.Baseline{}, "", err
		}
	} else if r.LastDoneDate.Valid && r.LastDoneOdometerKm.Valid {
		d, err := engine.ParseDate(r.LastDoneDate.String)
		if err != nil {
			return engine.Baseline{}, "", err
		}
		return engine.Baseline{Date: d, Km: r.LastDoneOdometerKm.Int64, HoursTenths: priorHours(r)}, BaselineMarkDone, nil
	}
	d, err := engine.ParseDate(r.StartDate)
	if err != nil {
		return engine.Baseline{}, "", err
	}
	if r.LastDoneUnknown == 1 {
		return engine.Baseline{Date: d, Km: r.StartOdometerKm, HoursTenths: r.StartHoursTenths.Int64, Unknown: true}, BaselineUnknown, nil
	}
	return engine.Baseline{Date: d, Km: r.StartOdometerKm, HoursTenths: r.StartHoursTenths.Int64}, BaselineStart, nil
}

// EvaluateVehicle recomputes due points and states for every reminder of the
// vehicle inside tx and reports notify-worthy transitions to OnTransitions.
//
// Notification idempotency (R10): a transition is emitted only when the new
// state is more urgent than last_notified_state. Returning to upcoming resets
// last_notified_state so a later re-entry notifies again; a downgrade from
// overdue to due_soon is recorded silently. Paused reminders, reminders of
// archived vehicles and inspection reminders while the vehicle's inspection
// tracking is off are evaluated for display but never notify.
func (s *Service) EvaluateVehicle(ctx context.Context, tx *sql.Tx, vehicleID int64) error {
	q := store.New(tx)
	v, err := vehicles.Get(ctx, q, vehicleID)
	if err != nil {
		return err
	}
	today, err := engine.ParseDate(s.Clock.Today())
	if err != nil {
		return err
	}
	rems, err := q.ListRemindersForVehicle(ctx, vehicleID)
	if err != nil {
		return err
	}
	now := clock.Timestamp(s.Clock.Now())
	var transitions []Transition
	for _, r := range rems {
		var (
			base   engine.Baseline
			source string
			due    engine.Due
			hours  int64
			lead   = leadOf(r)
			insp   inspectionPoint
		)
		if r.InspectionTypeID.Valid {
			var ok bool
			if insp, ok, err = inspectionDue(ctx, q, r); err != nil {
				return err
			}
			if !ok {
				continue
			}
			due, base, source, lead = insp.due, insp.base, BaselineInspection, engine.Lead{Days: ptr(r.LeadDays)}
		} else {
			if base, source, err = resolveBaseline(ctx, q, r); err != nil {
				return err
			}
			if hours, err = currentHours(ctx, q, r); err != nil {
				return err
			}
			due = engine.NextDue(base, intervalOf(r, v.HasOdometer == 1))
		}
		st := engine.EvaluateWithHours(due, lead, v.CurrentOdometerKm, hours, today)

		// Inspection reminders are inactive while the vehicle's inspection
		// tracking is off: evaluated, but hidden and never notified.
		active := !r.PausedAt.Valid && !v.ArchivedAt.Valid && (!r.InspectionTypeID.Valid || v.InspectionTracking == 1)
		notified := r.LastNotifiedState
		switch {
		case !active:
			notified = st.State
		case st.State == engine.Upcoming:
			notified = engine.Upcoming
		case st.State != r.LastNotifiedState:
			if engine.Rank(st.State) > engine.Rank(r.LastNotifiedState) {
				transitions = append(transitions, Transition{ReminderID: r.ID, VehicleID: vehicleID, From: r.State, To: st.State})
			}
			notified = st.State
		}

		changedAt := r.StateChangedAt
		if st.State != r.State {
			changedAt = now
		}
		lastDate, lastKm, lastHours := sql.NullString{}, sql.NullInt64{}, sql.NullInt64{}
		if source != BaselineStart && source != BaselineUnknown {
			lastDate = sql.NullString{String: base.Date.String(), Valid: true}
			lastKm = sql.NullInt64{Int64: base.Km, Valid: true}
			if source == BaselineInspection {
				lastKm = insp.km
			}
			if r.HourMeterID.Valid {
				lastHours = sql.NullInt64{Int64: base.HoursTenths, Valid: true}
			}
		}
		params := store.SetReminderEvaluationParams{
			LastDoneDate: lastDate, LastDoneOdometerKm: lastKm, LastDoneHoursTenths: lastHours,
			State: st.State, StateChangedAt: changedAt, LastNotifiedState: notified, ID: r.ID,
		}
		if due.Km != nil {
			params.NextDueKm = sql.NullInt64{Int64: *due.Km, Valid: true}
		}
		if due.Date != nil {
			params.NextDueDate = sql.NullString{String: due.Date.String(), Valid: true}
		}
		if due.HoursTenths != nil {
			params.NextDueHoursTenths = sql.NullInt64{Int64: *due.HoursTenths, Valid: true}
		}
		if st.Trigger != "" {
			params.StateTrigger = sql.NullString{String: st.Trigger, Valid: true}
		}
		if err := q.SetReminderEvaluation(ctx, params); err != nil {
			return err
		}
	}
	if len(transitions) > 0 && s.OnTransitions != nil {
		return s.OnTransitions(ctx, tx, transitions)
	}
	return nil
}

// EvaluateAll re-evaluates every vehicle with reminders, one transaction each,
// so time-based states advance without user activity (FR-031).
func (s *Service) EvaluateAll(ctx context.Context) error {
	ids, err := store.New(s.DB.Reader).ListVehicleIDsWithReminders(ctx)
	if err != nil {
		return err
	}
	var firstErr error
	for _, id := range ids {
		err := s.DB.WithTx(ctx, func(tx *sql.Tx) error { return s.EvaluateVehicle(ctx, tx, id) })
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
