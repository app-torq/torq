package reminders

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
	"github.com/app-torq/torq/internal/servicelog"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/vehicles"
)

// PlanItemInput is one line of a vehicle's service plan: the intervals the
// owner's manual gives for a service category. At least one interval is set.
type PlanItemInput struct {
	ServiceCategoryID int64
	IntervalKm        *int64
	IntervalMonths    *int64
	IntervalHours     *int64
	Note              string
	// Parts are the item's parts; nil (or empty parts) stores none.
	Parts *servicelog.Parts
	// KeepParts keeps the stored parts of the category's item, if it was in
	// the plan, and ignores Parts.
	KeepParts bool
}

// PlanReminder is the vehicle's reminder for a plan item's category.
type PlanReminder struct {
	ID             int64
	IntervalKm     *int64
	IntervalMonths *int64
	IntervalDays   *int64
	IntervalHours  *int64
	Paused         bool
}

// PlanItem is a stored plan item with its category's state and the
// vehicle's reminder for that category, if any.
type PlanItem struct {
	store.ServicePlanItem
	// CategoryApplies is false when the category is archived or meant for
	// another vehicle type; the item stays usable.
	CategoryApplies bool
	Reminder        *PlanReminder
}

// Reasons a plan item gets no reminder in CreateFromPlan.
const (
	SkipExists              = "exists"
	SkipCategoryUnavailable = "category_unavailable"
	SkipNoOdometer          = "no_odometer"
	SkipNoHourMeter         = "no_hour_meter"
)

// PlanSkip is a plan item CreateFromPlan made no reminder for. Paused is
// set with SkipExists when the existing reminder is paused.
type PlanSkip struct {
	ServiceCategoryID int64
	Reason            string
	Paused            bool
}

// PlanResult is what CreateFromPlan did.
type PlanResult struct {
	Created []store.Reminder
	Skipped []PlanSkip
}

func ptrInt(n sql.NullInt64) *int64 {
	if !n.Valid {
		return nil
	}
	return &n.Int64
}

// categoryReminders maps each category to the vehicle's reminder for it,
// preferring an active one over a paused one.
func categoryReminders(rows []store.Reminder) map[int64]store.Reminder {
	out := map[int64]store.Reminder{}
	for _, r := range rows {
		if !r.ServiceCategoryID.Valid {
			continue
		}
		cur, ok := out[r.ServiceCategoryID.Int64]
		if !ok || (cur.PausedAt.Valid && !r.PausedAt.Valid) {
			out[r.ServiceCategoryID.Int64] = r
		}
	}
	return out
}

func categoryApplies(c store.ServiceCategory, vehicleType string) bool {
	return !c.ArchivedAt.Valid && (!c.VehicleType.Valid || c.VehicleType.String == vehicleType)
}

// Plan returns the vehicle's service plan in plan order.
func (s *Service) Plan(ctx context.Context, vehicleID int64) ([]PlanItem, error) {
	q := store.New(s.DB.Reader)
	veh, err := vehicles.Get(ctx, q, vehicleID)
	if err != nil {
		return nil, err
	}
	rows, err := q.ListServicePlanItems(ctx, vehicleID)
	if err != nil {
		return nil, err
	}
	rems, err := q.ListRemindersForVehicle(ctx, vehicleID)
	if err != nil {
		return nil, err
	}
	byCat := categoryReminders(rems)
	out := make([]PlanItem, 0, len(rows))
	for _, row := range rows {
		c, err := q.GetCategory(ctx, row.ServiceCategoryID)
		if err != nil {
			return nil, err
		}
		item := PlanItem{ServicePlanItem: row, CategoryApplies: categoryApplies(c, veh.VehicleType)}
		if r, ok := byCat[row.ServiceCategoryID]; ok {
			item.Reminder = &PlanReminder{
				ID: r.ID, IntervalKm: ptrInt(r.IntervalKm), IntervalMonths: ptrInt(r.IntervalMonths),
				IntervalDays: ptrInt(r.IntervalDays), IntervalHours: ptrInt(r.IntervalHours), Paused: r.PausedAt.Valid,
			}
		}
		out = append(out, item)
	}
	return out, nil
}

func sameInt(a *int64, b sql.NullInt64) bool {
	return (a == nil && !b.Valid) || (a != nil && b.Valid && *a == b.Int64)
}

// PutPlan replaces the vehicle's service plan; the order of items is the
// plan order. New items need a category that applies to the vehicle; items
// already in the plan keep theirs when it was archived or no longer applies,
// and keep a km or hours interval the vehicle can no longer track.
func (s *Service) PutPlan(ctx context.Context, vehicleID int64, items []PlanItemInput) ([]PlanItem, error) {
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		veh, err := vehicles.Get(ctx, q, vehicleID)
		if err != nil {
			return err
		}
		meters, err := q.ListHourMetersForVehicles(ctx, []int64{vehicleID})
		if err != nil {
			return err
		}
		current, err := q.ListServicePlanItems(ctx, vehicleID)
		if err != nil {
			return err
		}
		stored := map[int64]store.ServicePlanItem{}
		for _, it := range current {
			stored[it.ServiceCategoryID] = it
		}
		var v apperr.Validation
		seen := map[int64]bool{}
		for i := range items {
			it := &items[i]
			p := "items." + strconv.Itoa(i) + "."
			it.Note = strings.TrimSpace(it.Note)
			v.Check(utf8.RuneCountInString(it.Note) > 200, p+"note", "validation.length")
			if it.IntervalKm == nil && it.IntervalMonths == nil && it.IntervalHours == nil {
				v.Add(p+"interval_km", "validation.required")
			}
			v.Check(it.IntervalKm != nil && (*it.IntervalKm < 1 || *it.IntervalKm > 1_000_000), p+"interval_km", "validation.range")
			v.Check(it.IntervalMonths != nil && (*it.IntervalMonths < 1 || *it.IntervalMonths > 240), p+"interval_months", "validation.range")
			v.Check(it.IntervalHours != nil && (*it.IntervalHours < 1 || *it.IntervalHours > 100_000), p+"interval_hours", "validation.range")
			old, inPlan := stored[it.ServiceCategoryID]
			v.Check(it.IntervalKm != nil && veh.HasOdometer == 0 && (!inPlan || !sameInt(it.IntervalKm, old.IntervalKm)), p+"interval_km", "validation.invalid_choice")
			v.Check(it.IntervalHours != nil && len(meters) == 0 && (!inPlan || !sameInt(it.IntervalHours, old.IntervalHours)), p+"interval_hours", "validation.invalid_choice")
			if !it.KeepParts && it.Parts != nil {
				servicelog.ValidateParts(&v, it.Parts, p+"parts.")
			}
			if seen[it.ServiceCategoryID] {
				v.Add(p+"service_category_id", "validation.duplicate")
				continue
			}
			seen[it.ServiceCategoryID] = true
			c, err := q.GetCategory(ctx, it.ServiceCategoryID)
			if errors.Is(err, sql.ErrNoRows) {
				v.Add(p+"service_category_id", "validation.invalid_choice")
				continue
			}
			if err != nil {
				return err
			}
			v.Check(!inPlan && !categoryApplies(c, veh.VehicleType), p+"service_category_id", "validation.invalid_choice")
		}
		if err := v.Err(); err != nil {
			return err
		}
		if err := q.DeleteServicePlanItems(ctx, vehicleID); err != nil {
			return err
		}
		now := clock.Timestamp(s.Clock.Now())
		for i, it := range items {
			created := now
			parts := it.Parts
			if old, ok := stored[it.ServiceCategoryID]; ok {
				created = old.CreatedAt
				if it.KeepParts {
					kept := servicelog.PlanParts(old)
					parts = &kept
				}
			} else if it.KeepParts {
				parts = nil
			}
			params := store.InsertServicePlanItemParams{
				VehicleID: vehicleID, ServiceCategoryID: it.ServiceCategoryID,
				IntervalKm: nullInt(it.IntervalKm), IntervalMonths: nullInt(it.IntervalMonths), IntervalHours: nullInt(it.IntervalHours),
				Note: it.Note, SortOrder: int64(i), CreatedAt: created, UpdatedAt: now,
			}
			servicelog.PlanPartsParams(parts, &params)
			if _, err := q.InsertServicePlanItem(ctx, params); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.Plan(ctx, vehicleID)
}

// CreateFromPlan creates a reminder for each plan item (or for those whose
// category is in categoryIDs, when given) that has none yet. Reminders get
// the plan's intervals; their start is today and the current readings, and
// the engine counts from the latest service entry of the category when there
// is one. Items are skipped when the vehicle already has a reminder for the
// category (paused ones too), the category is archived, or none of the
// item's intervals can be tracked on the vehicle; intervals it can't track
// are dropped from the others.
func (s *Service) CreateFromPlan(ctx context.Context, vehicleID int64, categoryIDs []int64, createdBy int64) (PlanResult, error) {
	res := PlanResult{Created: []store.Reminder{}, Skipped: []PlanSkip{}}
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		veh, err := vehicles.Get(ctx, q, vehicleID)
		if err != nil {
			return err
		}
		items, err := q.ListServicePlanItems(ctx, vehicleID)
		if err != nil {
			return err
		}
		rems, err := q.ListRemindersForVehicle(ctx, vehicleID)
		if err != nil {
			return err
		}
		meters, err := q.ListHourMetersForVehicles(ctx, []int64{vehicleID})
		if err != nil {
			return err
		}
		byCat := categoryReminders(rems)
		for _, it := range items {
			if categoryIDs != nil && !slices.Contains(categoryIDs, it.ServiceCategoryID) {
				continue
			}
			skip := func(reason string, paused bool) {
				res.Skipped = append(res.Skipped, PlanSkip{ServiceCategoryID: it.ServiceCategoryID, Reason: reason, Paused: paused})
			}
			if r, ok := byCat[it.ServiceCategoryID]; ok {
				skip(SkipExists, r.PausedAt.Valid)
				continue
			}
			c, err := q.GetCategory(ctx, it.ServiceCategoryID)
			if err != nil {
				return err
			}
			if c.ArchivedAt.Valid {
				skip(SkipCategoryUnavailable, false)
				continue
			}
			in := Input{VehicleID: vehicleID, ServiceCategoryID: &it.ServiceCategoryID, IntervalMonths: ptrInt(it.IntervalMonths), noDefaults: true}
			if veh.HasOdometer == 1 {
				in.IntervalKm = ptrInt(it.IntervalKm)
			}
			if len(meters) > 0 && it.IntervalHours.Valid {
				in.IntervalHours, in.HourMeterID = ptrInt(it.IntervalHours), &meters[0].ID
			}
			if in.IntervalKm == nil && in.IntervalMonths == nil && in.IntervalHours == nil {
				if it.IntervalHours.Valid && !it.IntervalKm.Valid {
					skip(SkipNoHourMeter, false)
				} else {
					skip(SkipNoOdometer, false)
				}
				continue
			}
			r, err := s.create(ctx, tx, in, createdBy)
			if err != nil {
				return err
			}
			res.Created = append(res.Created, r)
		}
		return nil
	})
	return res, err
}
