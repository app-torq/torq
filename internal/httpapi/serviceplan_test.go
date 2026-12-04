package httpapi

import (
	"net/http"
	"testing"

	"github.com/app-torq/torq/internal/specfill"
)

type planJSON struct {
	Plan struct {
		Items []struct {
			ID                int64  `json:"id"`
			ServiceCategoryID int64  `json:"service_category_id"`
			IntervalKm        *int64 `json:"interval_km"`
			IntervalMonths    *int64 `json:"interval_months"`
			IntervalHours     *int64 `json:"interval_hours"`
			Note              string `json:"note"`
			CategoryApplies   bool   `json:"category_applies"`
			Reminder          *struct {
				ID         int64  `json:"id"`
				IntervalKm *int64 `json:"interval_km"`
				Paused     bool   `json:"paused"`
			} `json:"reminder"`
		} `json:"items"`
	} `json:"plan"`
}

type planResultJSON struct {
	Created []reminderJSON `json:"created"`
	Skipped []struct {
		ServiceCategoryID int64  `json:"service_category_id"`
		Reason            string `json:"reason"`
		Paused            bool   `json:"paused"`
	} `json:"skipped"`
}

func TestServicePlan(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	cats := categoryIDs(t, c)
	var out vehicleResp
	c.call(http.MethodPost, "/vehicles", map[string]any{
		"vehicle_type": "motorcycle", "make": "Yamaha", "model": "MT-07", "current_odometer_km": 12000,
	}, http.StatusCreated, &out)
	bike := out.Vehicle
	path := "/vehicles/" + itoa(bike.ID) + "/service-plan"

	var plan planJSON
	c.call(http.MethodGet, path, nil, http.StatusOK, &plan)
	if len(plan.Plan.Items) != 0 {
		t.Fatalf("new plan %+v", plan)
	}

	// An existing oil reminder.
	var rem struct {
		Reminder reminderJSON `json:"reminder"`
	}
	c.call(http.MethodPost, "/reminders", map[string]any{
		"vehicle_id": bike.ID, "service_category_id": cats["engine_oil"], "interval_km": 10000, "interval_months": 12,
	}, http.StatusCreated, &rem)

	items := []map[string]any{
		{"service_category_id": cats["engine_oil"], "interval_km": 8000, "interval_months": 12},
		{"service_category_id": cats["valve_clearance"], "interval_km": 40000, "note": "check, adjust if needed"},
		{"service_category_id": cats["chain_maintenance"], "interval_km": 800},
		{"service_category_id": cats["brake_fluid"], "interval_months": 24},
	}
	c.call(http.MethodPut, path, map[string]any{"items": items}, http.StatusOK, &plan)
	if len(plan.Plan.Items) != 4 || plan.Plan.Items[1].Note != "check, adjust if needed" || !plan.Plan.Items[2].CategoryApplies {
		t.Fatalf("saved plan %+v", plan)
	}
	if r := plan.Plan.Items[0].Reminder; r == nil || r.ID != rem.Reminder.ID || *r.IntervalKm != 10000 || r.Paused {
		t.Fatalf("oil reminder %+v", r)
	}

	var bad struct {
		Error struct {
			Code   string            `json:"code"`
			Fields map[string]string `json:"fields"`
		} `json:"error"`
	}
	c.call(http.MethodPut, path, map[string]any{"items": []map[string]any{
		{"service_category_id": cats["cabin_filter"], "interval_km": 15000},
		{"service_category_id": cats["coolant"]},
	}}, http.StatusUnprocessableEntity, &bad)
	if bad.Error.Fields["items.0.service_category_id"] != "validation.invalid_choice" || bad.Error.Fields["items.1.interval_km"] != "validation.required" {
		t.Fatalf("errors %+v", bad.Error)
	}

	// Only the brake fluid item is created when asked for it alone.
	var res planResultJSON
	c.call(http.MethodPost, path+"/reminders", map[string]any{"service_category_ids": []int64{cats["brake_fluid"]}}, http.StatusOK, &res)
	if len(res.Created) != 1 || res.Created[0].IntervalMonths == nil || *res.Created[0].IntervalMonths != 24 || len(res.Skipped) != 0 {
		t.Fatalf("filtered %+v", res)
	}
	c.call(http.MethodPost, "/reminders/"+itoa(res.Created[0].ID)+"/pause", nil, http.StatusOK, nil)
	// Without a body: every item.
	c.call(http.MethodPost, path+"/reminders", nil, http.StatusOK, &res)
	if len(res.Created) != 2 || len(res.Skipped) != 2 {
		t.Fatalf("all %+v", res)
	}
	for _, s := range res.Skipped {
		if s.Reason != "exists" || s.Paused != (s.ServiceCategoryID == cats["brake_fluid"]) {
			t.Errorf("skipped %+v", s)
		}
	}

	// A car-only category from an earlier vehicle type stays, marked.
	c.call(http.MethodPatch, "/vehicles/"+itoa(bike.ID), map[string]any{"vehicle_type": "car"}, http.StatusOK, nil)
	c.call(http.MethodGet, path, nil, http.StatusOK, &plan)
	if plan.Plan.Items[2].CategoryApplies || !plan.Plan.Items[0].CategoryApplies {
		t.Fatalf("after type change %+v", plan.Plan.Items)
	}
	c.call(http.MethodPut, path, map[string]any{"items": items}, http.StatusOK, nil)

	// A custom category in a plan can't be deleted.
	var custom struct {
		Category categoryJSON `json:"category"`
	}
	c.call(http.MethodPost, "/service-categories", map[string]any{"custom_name": "Air box", "is_fluid": false}, http.StatusCreated, &custom)
	c.call(http.MethodPut, path, map[string]any{"items": append(items, map[string]any{"service_category_id": custom.Category.ID, "interval_months": 6})}, http.StatusOK, nil)
	if code := c.errorCode(http.MethodDelete, "/service-categories/"+itoa(custom.Category.ID), nil, http.StatusConflict); code != "category.in_use" {
		t.Fatalf("delete used category: %s", code)
	}
}

func TestServicePlanAccess(t *testing.T) {
	_, adm, scoped, viewOnly, viewer, a, b := accessUsers(t)
	path := "/vehicles/" + itoa(a.vehicle) + "/service-plan"
	var cats listResponse[categoryJSON]
	adm.call(http.MethodGet, "/service-categories", nil, http.StatusOK, &cats)
	body := map[string]any{"items": []map[string]any{{"service_category_id": cats.Items[0].ID, "interval_months": 12}}}
	adm.call(http.MethodPut, path, body, http.StatusOK, nil)

	var plan planJSON
	viewOnly.call(http.MethodGet, path, nil, http.StatusOK, &plan)
	if len(plan.Plan.Items) != 1 {
		t.Fatalf("view-only plan %+v", plan)
	}
	viewer.call(http.MethodGet, path, nil, http.StatusOK, nil)
	for _, c := range []*client{viewOnly, viewer} {
		c.call(http.MethodPut, path, body, http.StatusForbidden, nil)
		c.call(http.MethodPost, path+"/reminders", nil, http.StatusForbidden, nil)
	}
	scoped.call(http.MethodPut, path, body, http.StatusOK, nil)
	scoped.call(http.MethodGet, "/vehicles/"+itoa(b.vehicle)+"/service-plan", nil, http.StatusNotFound, nil)
}

func TestAutofillServicePlan(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	cats := categoryIDs(t, c)
	var out vehicleResp
	c.call(http.MethodPost, "/vehicles", map[string]any{"vehicle_type": "motorcycle", "make": "Yamaha", "model": "MT-07", "current_odometer_km": 1000}, http.StatusCreated, &out)
	path := "/vehicles/" + itoa(out.Vehicle.ID) + "/autofill-service-plan"
	if code := c.errorCode(http.MethodPost, path, nil, http.StatusForbidden); code != "specs.autofill_disabled" {
		t.Fatalf("disabled %q", code)
	}

	src, name, km := "https://www.mt07.de/plan", "mt07.de", int64(10000)
	fake := &fakeLookup{intervals: map[int64]specfill.Interval{cats["engine_oil"]: {Km: &km, SourceURL: &src, SourceName: &name}}}
	e.srv.specfill = fake
	var res struct {
		Items map[string]struct {
			IntervalKm *int64  `json:"interval_km"`
			SourceURL  *string `json:"source_url"`
		} `json:"items"`
	}
	c.call(http.MethodPost, path, nil, http.StatusOK, &res)
	if it := res.Items[itoa(cats["engine_oil"])]; it.IntervalKm == nil || *it.IntervalKm != 10000 || *it.SourceURL != src || len(res.Items) != 1 {
		t.Fatalf("items %+v", res.Items)
	}
	if fake.got.VehicleType != "motorcycle" || fake.got.Make != "Yamaha" {
		t.Fatalf("vehicle %+v", fake.got)
	}
	// Only categories for this vehicle type, built-in ones named in English.
	names := map[string]bool{}
	for _, cat := range fake.cats {
		names[cat.Key] = true
		if cat.Key == "fork_service" && cat.Name != "Fork Service" {
			t.Errorf("name %q", cat.Name)
		}
	}
	if !names["fork_service"] || !names["tyres"] || names["cabin_filter"] {
		t.Fatalf("categories %+v", fake.cats)
	}
	// Nothing is saved.
	var plan planJSON
	c.call(http.MethodGet, "/vehicles/"+itoa(out.Vehicle.ID)+"/service-plan", nil, http.StatusOK, &plan)
	if len(plan.Plan.Items) != 0 {
		t.Fatal("auto-fill saved the plan")
	}
	fake.err, res.Items = specfill.ErrNoSources, nil
	c.call(http.MethodPost, path, nil, http.StatusOK, &res)
	if len(res.Items) != 0 {
		t.Fatalf("no sources %+v", res.Items)
	}
	fake.err = &specfill.APIError{Status: 429}
	if code := c.errorCode(http.MethodPost, path, nil, http.StatusBadGateway); code != "specs.autofill_quota" {
		t.Fatalf("quota %q", code)
	}

	// The spec auto-fill for a motorcycle asks for its fields.
	fake.err, fake.out = specfill.ErrNoSources, nil
	var fields struct {
		Fields map[string]any `json:"fields"`
	}
	c.call(http.MethodPost, "/vehicles/"+itoa(out.Vehicle.ID)+"/autofill-specs", nil, http.StatusOK, &fields)
	if _, ok := fields.Fields["chain_links"]; !ok || fake.got.VehicleType != "motorcycle" {
		t.Fatalf("motorcycle fields %v", fields.Fields)
	}
}
