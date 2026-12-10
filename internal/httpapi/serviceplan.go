package httpapi

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/i18n"
	"github.com/app-torq/torq/internal/reminders"
	"github.com/app-torq/torq/internal/servicelog"
	"github.com/app-torq/torq/internal/specfill"
	"github.com/app-torq/torq/internal/store"
)

type planReminderJSON struct {
	ID             int64  `json:"id"`
	IntervalKm     *int64 `json:"interval_km"`
	IntervalMonths *int64 `json:"interval_months"`
	IntervalDays   *int64 `json:"interval_days"`
	IntervalHours  *int64 `json:"interval_hours"`
	Paused         bool   `json:"paused"`
}

type planItemJSON struct {
	ID                int64             `json:"id"`
	ServiceCategoryID int64             `json:"service_category_id"`
	IntervalKm        *int64            `json:"interval_km"`
	IntervalMonths    *int64            `json:"interval_months"`
	IntervalHours     *int64            `json:"interval_hours"`
	Note              string            `json:"note"`
	CategoryApplies   bool              `json:"category_applies"`
	Reminder          *planReminderJSON `json:"reminder"`
	// Added in API level 25 (#102): null when the item has no parts.
	Parts *serviceItemPartsJSON `json:"parts"`
	// Added in API level 30 (#131): null when the work was never logged,
	// or (next_due) when no interval can be counted from it.
	LastDone *planLastDoneJSON `json:"last_done"`
	NextDue  *planNextDueJSON  `json:"next_due"`
}

type planLastDoneJSON struct {
	ServiceLogID int64    `json:"service_log_id"`
	Date         string   `json:"date"`
	OdometerKm   *int64   `json:"odometer_km"`
	Hours        *float64 `json:"hours"`
}

type planNextDueJSON struct {
	OdometerKm     *int64   `json:"odometer_km"`
	Date           *string  `json:"date"`
	Hours          *float64 `json:"hours"`
	RemainingKm    *int64   `json:"remaining_km"`
	RemainingDays  *int64   `json:"remaining_days"`
	RemainingHours *float64 `json:"remaining_hours"`
	State          string   `json:"state"`
}

// planPartsInput is a plan item's parts in a request; every field is
// optional.
type planPartsInput struct {
	Brand                 string  `json:"brand"`
	Specification         string  `json:"specification"`
	QuantityMl            *int64  `json:"quantity_ml"`
	QuantityUnit          *string `json:"quantity_unit"`
	OEMPartNumber         string  `json:"oem_part_number"`
	AftermarketPartNumber string  `json:"aftermarket_part_number"`
}

func toPlanJSON(items []reminders.PlanItem) map[string]any {
	out := make([]planItemJSON, 0, len(items))
	for _, it := range items {
		j := planItemJSON{
			ID: it.ID, ServiceCategoryID: it.ServiceCategoryID, IntervalKm: intPtr(it.IntervalKm),
			IntervalMonths: intPtr(it.IntervalMonths), IntervalHours: intPtr(it.IntervalHours), Note: it.Note,
			CategoryApplies: it.CategoryApplies,
		}
		if r := it.Reminder; r != nil {
			j.Reminder = &planReminderJSON{ID: r.ID, IntervalKm: r.IntervalKm, IntervalMonths: r.IntervalMonths,
				IntervalDays: r.IntervalDays, IntervalHours: r.IntervalHours, Paused: r.Paused}
		}
		if parts := servicelog.PlanParts(it.ServicePlanItem); !parts.Empty() {
			pj := toServiceItemPartsJSON(parts)
			j.Parts = &pj
		}
		if l := it.LastDone; l != nil {
			j.LastDone = &planLastDoneJSON{ServiceLogID: l.ServiceLogID, Date: l.Date, OdometerKm: l.OdometerKm, Hours: hoursOf(l.HoursTenths)}
		}
		if n := it.NextDue; n != nil {
			j.NextDue = &planNextDueJSON{
				OdometerKm: n.OdometerKm, Date: n.Date, Hours: hoursOf(n.HoursTenths),
				RemainingKm: n.RemainingKm, RemainingDays: n.RemainingDays, RemainingHours: hoursOf(n.RemainingHoursTenths), State: n.State,
			}
		}
		out = append(out, j)
	}
	return map[string]any{"plan": map[string]any{"items": out}}
}

// getServicePlan returns the vehicle's service plan: the intervals from the
// owner's manual, with the vehicle's reminder for each category.
func (s *Server) getServicePlan(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	items, err := s.reminders.Plan(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, toPlanJSON(items))
	return nil
}

// putServicePlan replaces the vehicle's service plan. Reminders don't
// change; the client applies plan intervals to a reminder with PATCH.
func (s *Server) putServicePlan(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	var in struct {
		Items []struct {
			ServiceCategoryID int64  `json:"service_category_id"`
			IntervalKm        *int64 `json:"interval_km"`
			IntervalMonths    *int64 `json:"interval_months"`
			IntervalHours     *int64 `json:"interval_hours"`
			Note              string `json:"note"`
			// Added in API level 25 (#102): omitted keeps the stored parts.
			Parts optional[planPartsInput] `json:"parts"`
		} `json:"items"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	items := make([]reminders.PlanItemInput, 0, len(in.Items))
	for _, it := range in.Items {
		item := reminders.PlanItemInput{
			ServiceCategoryID: it.ServiceCategoryID, IntervalKm: it.IntervalKm, IntervalMonths: it.IntervalMonths,
			IntervalHours: it.IntervalHours, Note: it.Note, KeepParts: !it.Parts.Set,
		}
		if p := it.Parts.Value; p != nil {
			item.Parts = &servicelog.Parts{
				Brand: p.Brand, Specification: p.Specification, QuantityMl: p.QuantityMl,
				OEMPartNumber: p.OEMPartNumber, AftermarketPartNumber: p.AftermarketPartNumber,
			}
			if p.QuantityUnit != nil {
				item.Parts.QuantityUnit = *p.QuantityUnit
			}
		}
		items = append(items, item)
	}
	plan, err := s.reminders.PutPlan(r.Context(), id, items)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, toPlanJSON(plan))
	return nil
}

// createRemindersFromPlan creates the missing reminders for the plan's items
// (or for the listed categories) and reports the ones it skipped.
func (s *Server) createRemindersFromPlan(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	var in struct {
		ServiceCategoryIDs []int64 `json:"service_category_ids"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(w, r, &in); err != nil {
			return err
		}
	}
	res, err := s.reminders.CreateFromPlan(r.Context(), id, in.ServiceCategoryIDs, currentUser(r).ID)
	if err != nil {
		return err
	}
	created := make([]reminderJSON, 0, len(res.Created))
	for _, rem := range res.Created {
		view, err := s.reminders.ViewOf(r.Context(), rem)
		if err != nil {
			return err
		}
		created = append(created, toReminderJSON(view))
	}
	type skipJSON struct {
		ServiceCategoryID int64  `json:"service_category_id"`
		Reason            string `json:"reason"`
		Paused            bool   `json:"paused"`
	}
	skipped := make([]skipJSON, 0, len(res.Skipped))
	for _, sk := range res.Skipped {
		skipped = append(skipped, skipJSON{ServiceCategoryID: sk.ServiceCategoryID, Reason: sk.Reason, Paused: sk.Paused})
	}
	writeJSON(w, http.StatusOK, map[string]any{"created": created, "skipped": skipped})
	return nil
}

// autofillServicePlan looks up the manufacturer's service intervals on the
// web (optional feature, like autofillSpecs) for the categories that apply
// to the vehicle's type. It saves nothing: the plan page shows the
// suggestions with their sources, and the user picks which to keep.
func (s *Server) autofillServicePlan(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	if s.specfill == nil {
		return apperr.Forbidden("specs.autofill_disabled")
	}
	v, err := s.vehicles.Get(r.Context(), id)
	if err != nil {
		return err
	}
	leave, err := s.enterAutofill(r, "plan")
	if err != nil {
		return err
	}
	defer leave()
	rows, err := store.New(s.DB.Reader).ListCategories(r.Context(), store.ListCategoriesParams{VehicleType: v.VehicleType})
	if err != nil {
		return err
	}
	// Built-in names in English, the language of most service schedules.
	en := i18n.Locale{Lang: "en"}
	cats := make([]specfill.Category, 0, len(rows))
	for _, c := range rows {
		cat := specfill.Category{ID: c.ID, Key: c.BuiltinKey.String, Name: c.CustomName.String}
		if c.BuiltinKey.Valid {
			cat.Name = en.T("categories."+c.BuiltinKey.String, nil)
		}
		cats = append(cats, cat)
	}
	found, err := s.specfill.LookupIntervals(r.Context(), specfill.Vehicle{
		Make: v.Make, Model: v.Model, ChassisCode: v.ChassisCode, EngineCode: v.EngineCode,
		FuelType: v.FuelType.String, ModelYear: v.ModelYear.Int64, DisplacementCC: v.DisplacementCc.Int64,
		PowerKW: v.PowerKw.Int64, VehicleType: v.VehicleType,
	}, cats)
	switch {
	case errors.Is(err, specfill.ErrNoSources):
		found = map[int64]specfill.Interval{}
	case err != nil:
		s.Log.ErrorContext(r.Context(), "service plan auto-fill failed", "vehicle", id, "err", err)
		return autofillError(err)
	}
	items := make(map[string]specfill.Interval, len(found))
	for catID, iv := range found {
		items[strconv.FormatInt(catID, 10)] = iv
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
	return nil
}
