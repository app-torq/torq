package httpapi

import (
	"net/http"
	"testing"
)

// logLegacyBrakes logs an entry with the archived brake pads/rotors category,
// as it was logged before migration 00052 archived it.
func logLegacyBrakes(t *testing.T, e *env, c *client, vehicleID, legacyID int64, date string, km int64, axle string) int64 {
	t.Helper()
	if _, err := e.db.Writer.Exec(`UPDATE service_categories SET archived_at = NULL WHERE id = ?`, legacyID); err != nil {
		t.Fatal(err)
	}
	item := map[string]any{"category_id": legacyID, "brand": "ATE"}
	if axle != "" {
		item["axle"] = axle
	}
	var res serviceLogResp
	c.call(http.MethodPost, "/service-logs", map[string]any{
		"vehicle_id": vehicleID, "service_date": date, "odometer_km": km, "items": []map[string]any{item},
	}, http.StatusCreated, &res)
	if _, err := e.db.Writer.Exec(`UPDATE service_categories SET archived_at = '2026-10-01T00:00:00Z' WHERE id = ?`, legacyID); err != nil {
		t.Fatal(err)
	}
	return res.ServiceLog.ID
}

func TestBrakePadsRotorsCategories(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	var list listResponse[categoryJSON]
	c.call(http.MethodGet, "/service-categories?include_archived=true", nil, http.StatusOK, &list)
	pos := map[string]int{}
	archived := map[string]bool{}
	for i, cat := range list.Items {
		if cat.BuiltinKey != nil {
			pos[*cat.BuiltinKey] = i
			archived[*cat.BuiltinKey] = cat.Archived
		}
	}
	legacy, ok := pos["brake_pads_rotors"]
	if !ok || pos["brake_pads"] != legacy+1 || pos["brake_rotors"] != legacy+2 {
		t.Fatalf("positions %v", pos)
	}
	if !archived["brake_pads_rotors"] || archived["brake_pads"] || archived["brake_rotors"] {
		t.Fatalf("archived %v", archived)
	}
	cats := categoryIDs(t, c)
	if _, ok := cats["brake_pads_rotors"]; ok {
		t.Fatal("archived category listed by default")
	}
}

func TestBrakePadsRotorsReminderFallback(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	v := createVehicle(t, c, 100000)
	cats := categoryIDs(t, c)
	var all listResponse[categoryJSON]
	c.call(http.MethodGet, "/service-categories?include_archived=true", nil, http.StatusOK, &all)
	var legacyID int64
	for _, cat := range all.Items {
		if cat.BuiltinKey != nil && *cat.BuiltinKey == "brake_pads_rotors" {
			legacyID = cat.ID
		}
	}
	legacyLog := logLegacyBrakes(t, e, c, v.ID, legacyID, "2026-03-01", 90000, "front")

	var rem struct {
		Reminder reminderJSON `json:"reminder"`
	}
	rotors := cats["brake_rotors"]
	c.call(http.MethodPost, "/reminders", map[string]any{"vehicle_id": v.ID, "service_category_id": rotors, "interval_km": 60000}, http.StatusCreated, &rem)
	if b := rem.Reminder.Baseline; b.Source != "service_log" || b.Date != "2026-03-01" || b.OdometerKm != 90000 {
		t.Fatalf("rotors baseline from the legacy entry: %+v", b)
	}
	c.call(http.MethodPost, "/reminders", map[string]any{"vehicle_id": v.ID, "service_category_id": cats["brake_pads"], "interval_km": 30000}, http.StatusCreated, &rem)
	padsRem := rem.Reminder.ID
	if b := rem.Reminder.Baseline; b.Source != "service_log" || b.Date != "2026-03-01" {
		t.Fatalf("pads baseline from the legacy entry: %+v", b)
	}

	// The plan's last done falls back too.
	path := "/vehicles/" + itoa(v.ID) + "/service-plan"
	c.call(http.MethodPut, path, map[string]any{"items": []map[string]any{
		{"service_category_id": cats["brake_pads"], "interval_km": 30000},
	}}, http.StatusOK, nil)
	var plan struct {
		Plan struct {
			Items []map[string]any `json:"items"`
		} `json:"plan"`
	}
	c.call(http.MethodGet, path, nil, http.StatusOK, &plan)
	last, _ := plan.Plan.Items[0]["last_done"].(map[string]any)
	if last == nil || last["service_log_id"] != float64(legacyLog) {
		t.Fatalf("plan last_done %+v", plan.Plan.Items[0]["last_done"])
	}

	// The first brake pads entry counts from then on, even when older ones
	// would be newer than it.
	c.call(http.MethodPost, "/service-logs", map[string]any{
		"vehicle_id": v.ID, "service_date": "2026-02-01", "odometer_km": 85000,
		"items": []map[string]any{{"category_id": cats["brake_pads"], "axle": "front"}},
	}, http.StatusCreated, nil)
	c.call(http.MethodGet, "/reminders/"+itoa(padsRem), nil, http.StatusOK, &rem)
	if b := rem.Reminder.Baseline; b.Date != "2026-02-01" || b.OdometerKm != 85000 {
		t.Fatalf("pads baseline from the new entry: %+v", b)
	}
	c.call(http.MethodPost, "/service-logs", map[string]any{
		"vehicle_id": v.ID, "service_date": "2026-09-01", "odometer_km": 98000,
		"items": []map[string]any{{"category_id": cats["brake_pads"], "axle": "front"}},
	}, http.StatusCreated, nil)
	c.call(http.MethodGet, "/reminders/"+itoa(padsRem), nil, http.StatusOK, &rem)
	if b := rem.Reminder.Baseline; b.Date != "2026-09-01" || b.OdometerKm != 98000 {
		t.Fatalf("pads baseline from the newer entry: %+v", b)
	}
}

func TestServiceLogArchivedCategoryOnEdit(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	v := createVehicle(t, c, 100000)
	cats := categoryIDs(t, c)
	var all listResponse[categoryJSON]
	c.call(http.MethodGet, "/service-categories?include_archived=true", nil, http.StatusOK, &all)
	var legacyID int64
	for _, cat := range all.Items {
		if cat.BuiltinKey != nil && *cat.BuiltinKey == "brake_pads_rotors" {
			legacyID = cat.ID
		}
	}
	id := logLegacyBrakes(t, e, c, v.ID, legacyID, "2026-03-01", 90000, "")

	// The entry holding the archived category stays editable.
	var res serviceLogResp
	c.call(http.MethodPut, "/service-logs/"+itoa(id), map[string]any{
		"vehicle_id": v.ID, "service_date": "2026-03-02", "odometer_km": 90100, "notes": "Pads and rotors",
		"items": []map[string]any{
			{"category_id": legacyID, "brand": "Brembo", "axle": "front"},
			{"category_id": legacyID, "brand": "Brembo", "axle": "rear"},
			{"category_id": cats["brake_fluid"]},
		},
	}, http.StatusOK, &res)
	if len(res.ServiceLog.Items) != 3 || res.ServiceLog.Items[0].CategoryID != legacyID || res.ServiceLog.Items[0].Brand != "Brembo" {
		t.Fatalf("replaced %+v", res.ServiceLog.Items)
	}

	// Another entry can't take the archived category, neither new nor edited.
	code := c.errorCode(http.MethodPost, "/service-logs", map[string]any{
		"vehicle_id": v.ID, "service_date": "2026-04-01", "odometer_km": 91000,
		"items": []map[string]any{{"category_id": legacyID}},
	}, http.StatusUnprocessableEntity)
	if code != "service_log.category_archived" {
		t.Fatalf("create code %q", code)
	}
	var other serviceLogResp
	c.call(http.MethodPost, "/service-logs", map[string]any{
		"vehicle_id": v.ID, "service_date": "2026-04-01", "odometer_km": 91000,
		"items": []map[string]any{{"category_id": cats["brake_pads"]}},
	}, http.StatusCreated, &other)
	code = c.errorCode(http.MethodPut, "/service-logs/"+itoa(other.ServiceLog.ID), map[string]any{
		"vehicle_id": v.ID, "service_date": "2026-04-01", "odometer_km": 91000,
		"items": []map[string]any{{"category_id": legacyID}},
	}, http.StatusUnprocessableEntity)
	if code != "service_log.category_archived" {
		t.Fatalf("replace code %q", code)
	}
}

func TestServiceItemDefaultsByAxle(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	v := createVehicle(t, c, 100000)
	cats := categoryIDs(t, c)
	path := "/vehicles/" + itoa(v.ID) + "/service-item-defaults"

	logItems := func(date string, km int64, items ...map[string]any) int64 {
		t.Helper()
		var res serviceLogResp
		c.call(http.MethodPost, "/service-logs", map[string]any{
			"vehicle_id": v.ID, "service_date": date, "odometer_km": km, "items": items,
		}, http.StatusCreated, &res)
		return res.ServiceLog.ID
	}
	pads := func(brand, axle string) map[string]any {
		m := map[string]any{"category_id": cats["brake_pads"], "brand": brand}
		if axle != "" {
			m["axle"] = axle
		}
		return m
	}

	type last struct {
		ServiceLogID int64   `json:"service_log_id"`
		Brand        string  `json:"brand"`
		Axle         *string `json:"axle"`
	}
	type resp struct {
		Items []struct {
			ServiceCategoryID int64 `json:"service_category_id"`
			Last              *last `json:"last"`
			LastByAxle        struct {
				Front *last `json:"front"`
				Rear  *last `json:"rear"`
				Both  *last `json:"both"`
			} `json:"last_by_axle"`
		} `json:"items"`
	}
	get := func() (l *last, front, rear, both *last) {
		t.Helper()
		var out resp
		c.call(http.MethodGet, path, nil, http.StatusOK, &out)
		for _, it := range out.Items {
			if it.ServiceCategoryID == cats["brake_pads"] {
				return it.Last, it.LastByAxle.Front, it.LastByAxle.Rear, it.LastByAxle.Both
			}
		}
		t.Fatalf("no brake pads in %+v", out.Items)
		return nil, nil, nil, nil
	}
	brand := func(l *last) string {
		if l == nil {
			return "<nil>"
		}
		return l.Brand
	}

	// No axle: counts for front, rear and both.
	logItems("2025-01-01", 80000, pads("None", ""))
	l, f, r, b := get()
	if brand(l) != "None" || l.Axle != nil || brand(f) != "None" || brand(r) != "None" || brand(b) != "None" {
		t.Fatalf("null axle: %s %s %s %s", brand(l), brand(f), brand(r), brand(b))
	}

	// Front and rear in one entry: the earlier item is last; both stays.
	pair := logItems("2025-06-01", 85000, pads("Front", "front"), pads("Rear", "rear"))
	l, f, r, b = get()
	if brand(l) != "Front" || l.Axle == nil || *l.Axle != "front" || l.ServiceLogID != pair ||
		brand(f) != "Front" || brand(r) != "Rear" || r.Axle == nil || *r.Axle != "rear" || brand(b) != "None" {
		t.Fatalf("pair: %s %s %s %s", brand(l), brand(f), brand(r), brand(b))
	}

	// A newer rear item only changes rear.
	logItems("2025-09-01", 90000, pads("Rear 2", "rear"))
	l, f, r, b = get()
	if brand(l) != "Rear 2" || brand(f) != "Front" || brand(r) != "Rear 2" || brand(b) != "None" {
		t.Fatalf("rear: %s %s %s %s", brand(l), brand(f), brand(r), brand(b))
	}

	// Both axles: everything.
	logItems("2026-01-01", 95000, pads("Both", "both"))
	l, f, r, b = get()
	if brand(l) != "Both" || l.Axle == nil || *l.Axle != "both" || brand(f) != "Both" || brand(r) != "Both" || brand(b) != "Both" {
		t.Fatalf("both: %s %s %s %s", brand(l), brand(f), brand(r), brand(b))
	}

	// A category with plan parts only: every axle is null.
	c.call(http.MethodPut, "/vehicles/"+itoa(v.ID)+"/service-plan", map[string]any{"items": []map[string]any{
		{"service_category_id": cats["brake_rotors"], "interval_km": 60000, "parts": map[string]any{"brand": "Zimmermann"}},
	}}, http.StatusOK, nil)
	var out resp
	c.call(http.MethodGet, path, nil, http.StatusOK, &out)
	for _, it := range out.Items {
		if it.ServiceCategoryID == cats["brake_rotors"] {
			if it.Last != nil || it.LastByAxle.Front != nil || it.LastByAxle.Rear != nil || it.LastByAxle.Both != nil {
				t.Fatalf("plan only %+v", it)
			}
		}
	}
}
