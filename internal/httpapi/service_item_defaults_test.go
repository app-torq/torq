package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

type serviceItemDefaultsResp struct {
	Items []struct {
		ServiceCategoryID int64           `json:"service_category_id"`
		Plan              json.RawMessage `json:"plan"`
		Last              *struct {
			ServiceLogID          int64   `json:"service_log_id"`
			ServiceDate           string  `json:"service_date"`
			OdometerKm            int64   `json:"odometer_km"`
			OdometerRecorded      bool    `json:"odometer_recorded"`
			Brand                 string  `json:"brand"`
			Specification         string  `json:"specification"`
			QuantityMl            *int64  `json:"quantity_ml"`
			QuantityUnit          *string `json:"quantity_unit"`
			OEMPartNumber         string  `json:"oem_part_number"`
			AftermarketPartNumber string  `json:"aftermarket_part_number"`
		} `json:"last"`
	} `json:"items"`
}

func TestServiceItemDefaults(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	v := createVehicle(t, c, 100000)
	other := createVehicle(t, c, 50000)
	cats := categoryIDs(t, c)
	path := "/vehicles/" + itoa(v.ID) + "/service-item-defaults"

	var out serviceItemDefaultsResp
	c.call(http.MethodGet, path, nil, http.StatusOK, &out)
	if out.Items == nil || len(out.Items) != 0 {
		t.Fatalf("without entries %+v", out)
	}

	logService := func(vehicleID int64, date string, km int64, items ...map[string]any) int64 {
		t.Helper()
		var res serviceLogResp
		c.call(http.MethodPost, "/service-logs", map[string]any{
			"vehicle_id": vehicleID, "service_date": date, "odometer_km": km, "notes": "secret notes", "items": items,
		}, http.StatusCreated, &res)
		return res.ServiceLog.ID
	}
	oil := func(brand string) map[string]any {
		return map[string]any{"category_id": cats["engine_oil"], "brand": brand, "specification": "MB 229.51",
			"quantity_ml": 6500, "quantity_unit": "L", "oem_part_number": "A6511800109", "cost_cents": 8950}
	}

	logService(v.ID, "2025-01-10", 90000, oil("Old"), map[string]any{"category_id": cats["air_filter"], "brand": "Mann", "aftermarket_part_number": "C 26 110", "cost_cents": 2490})
	// Newer by date, but a lower odometer than the next entry on the same date.
	logService(v.ID, "2025-06-01", 95000, oil("Lower km"))
	sameDate := logService(v.ID, "2025-06-01", 96000, oil("Higher km"))
	// Other vehicles don't count, even when newer.
	logService(other.ID, "2025-09-01", 60000, oil("Other vehicle"))

	get := func(p string) map[int64]int {
		t.Helper()
		out = serviceItemDefaultsResp{}
		c.call(http.MethodGet, p, nil, http.StatusOK, &out)
		idx := map[int64]int{}
		for i, it := range out.Items {
			idx[it.ServiceCategoryID] = i
			if string(it.Plan) != "null" {
				t.Fatalf("plan %s", it.Plan)
			}
		}
		return idx
	}

	idx := get(path)
	if len(out.Items) != 2 || out.Items[0].ServiceCategoryID > out.Items[1].ServiceCategoryID {
		t.Fatalf("items %+v", out.Items)
	}
	last := out.Items[idx[cats["engine_oil"]]].Last
	if last == nil || last.Brand != "Higher km" || last.ServiceLogID != sameDate || last.ServiceDate != "2025-06-01" ||
		last.OdometerKm != 96000 || !last.OdometerRecorded || last.Specification != "MB 229.51" ||
		last.QuantityMl == nil || *last.QuantityMl != 6500 || last.QuantityUnit == nil || *last.QuantityUnit != "L" ||
		last.OEMPartNumber != "A6511800109" || last.AftermarketPartNumber != "" {
		t.Fatalf("oil %+v", last)
	}
	air := out.Items[idx[cats["air_filter"]]].Last
	if air == nil || air.Brand != "Mann" || air.AftermarketPartNumber != "C 26 110" || air.QuantityMl != nil || air.QuantityUnit != nil {
		t.Fatalf("air filter %+v", air)
	}

	// Same date and km: the higher entry ID wins.
	tie := logService(v.ID, "2025-06-01", 96000, oil("Later ID"))
	idx = get(path)
	if l := out.Items[idx[cats["engine_oil"]]].Last; l.ServiceLogID != tie || l.Brand != "Later ID" {
		t.Fatalf("tie %+v", l)
	}

	// The entry being edited is skipped.
	idx = get(path + "?exclude_service_log_id=" + itoa(tie))
	if l := out.Items[idx[cats["engine_oil"]]].Last; l.ServiceLogID != sameDate {
		t.Fatalf("excluded %+v", l)
	}

	// Never costs, cost type or notes.
	raw := c.do(http.MethodGet, path, nil).Body.String()
	for _, k := range []string{"cost", "notes", "secret"} {
		if strings.Contains(raw, k) {
			t.Fatalf("response contains %q: %s", k, raw)
		}
	}

	for _, bad := range []string{"abc", "0", "-3", "1.5"} {
		var res struct {
			Error struct {
				Code   string            `json:"code"`
				Fields map[string]string `json:"fields"`
			} `json:"error"`
		}
		c.call(http.MethodGet, path+"?exclude_service_log_id="+bad, nil, http.StatusUnprocessableEntity, &res)
		if res.Error.Code != "validation.failed" || res.Error.Fields["exclude_service_log_id"] == "" {
			t.Fatalf("%s: %+v", bad, res.Error)
		}
	}
}

func TestServiceItemDefaultsAccess(t *testing.T) {
	e, adm, scoped, viewOnly, _, a, b := accessUsers(t)
	path := "/vehicles/" + itoa(a.vehicle) + "/service-item-defaults"

	scoped.call(http.MethodGet, path, nil, http.StatusOK, nil)
	if code := viewOnly.errorCode(http.MethodGet, path, nil, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("view only: %s", code)
	}
	if code := scoped.errorCode(http.MethodGet, "/vehicles/"+itoa(b.vehicle)+"/service-item-defaults", nil, http.StatusNotFound); code != "not_found" {
		t.Fatalf("hidden vehicle: %s", code)
	}

	newUser := func(name string, perms ...string) *client {
		t.Helper()
		var role struct {
			Role roleJSON `json:"role"`
		}
		adm.call(http.MethodPost, "/roles", map[string]any{"name": name, "all_vehicles": false, "permissions": perms}, http.StatusCreated, &role)
		var u struct {
			User userJSON `json:"user"`
		}
		adm.call(http.MethodPost, "/users", map[string]any{"username": name, "display_name": name, "password": testPassword, "role_id": role.Role.ID}, http.StatusCreated, &u)
		adm.call(http.MethodPut, "/users/"+itoa(u.User.ID)+"/vehicle-access", map[string]any{
			"items": []map[string]any{{"vehicle_id": a.vehicle, "level": "edit"}},
		}, http.StatusOK, nil)
		return e.login(name, testPassword)
	}

	// Logging services is enough; the service plan's area doesn't need to be visible.
	logger := newUser("logger", "service_logs.view", "service_logs.write")
	var out serviceItemDefaultsResp
	logger.call(http.MethodGet, path, nil, http.StatusOK, &out)
	if len(out.Items) != 1 || out.Items[0].Last == nil || out.Items[0].Last.ServiceLogID != a.log {
		t.Fatalf("logger %+v", out)
	}

	// The plan's parts are included although logger can't see the plan.
	cats := categoryIDs(t, adm)
	adm.call(http.MethodPut, "/vehicles/"+itoa(a.vehicle)+"/service-plan", map[string]any{"items": []map[string]any{
		{"service_category_id": cats["coolant"], "interval_months": 48, "parts": map[string]any{"brand": "G13"}},
	}}, http.StatusOK, nil)
	if code := logger.errorCode(http.MethodGet, "/vehicles/"+itoa(a.vehicle)+"/service-plan", nil, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("logger sees the plan: %s", code)
	}
	out = serviceItemDefaultsResp{}
	logger.call(http.MethodGet, path, nil, http.StatusOK, &out)
	found := false
	for _, it := range out.Items {
		if it.ServiceCategoryID == cats["coolant"] {
			found = strings.Contains(string(it.Plan), `"brand":"G13"`)
		}
	}
	if !found {
		t.Fatalf("logger plan parts %+v", out)
	}

	reader := newUser("reader", "service_logs.view")
	if code := reader.errorCode(http.MethodGet, path, nil, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("without service_logs.write: %s", code)
	}
}

func TestServiceItemDefaultsPlan(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	v := createVehicle(t, c, 100000)
	cats := categoryIDs(t, c)
	path := "/vehicles/" + itoa(v.ID) + "/service-item-defaults"

	c.call(http.MethodPost, "/service-logs", map[string]any{
		"vehicle_id": v.ID, "service_date": "2025-06-01", "odometer_km": 96000, "items": []map[string]any{
			{"category_id": cats["engine_oil"], "brand": "Last oil", "quantity_ml": 6500, "quantity_unit": "L"},
		},
	}, http.StatusCreated, nil)
	c.call(http.MethodPut, "/vehicles/"+itoa(v.ID)+"/service-plan", map[string]any{"items": []map[string]any{
		{"service_category_id": cats["engine_oil"], "interval_km": 15000, "note": "secret plan note",
			"parts": map[string]any{"brand": "Plan oil", "specification": "MB 229.51", "quantity_ml": 6500, "quantity_unit": "L"}},
		{"service_category_id": cats["cabin_filter"], "interval_km": 15000, "parts": map[string]any{"aftermarket_part_number": "CUK 2939"}},
		// No parts: not listed.
		{"service_category_id": cats["coolant"], "interval_months": 48},
	}}, http.StatusOK, nil)

	type partsJSON struct {
		Brand                 string  `json:"brand"`
		Specification         string  `json:"specification"`
		QuantityMl            *int64  `json:"quantity_ml"`
		QuantityUnit          *string `json:"quantity_unit"`
		AftermarketPartNumber string  `json:"aftermarket_part_number"`
	}
	var out serviceItemDefaultsResp
	c.call(http.MethodGet, path, nil, http.StatusOK, &out)
	if len(out.Items) != 2 || out.Items[0].ServiceCategoryID > out.Items[1].ServiceCategoryID {
		t.Fatalf("items %+v", out.Items)
	}
	for _, it := range out.Items {
		var p partsJSON
		if err := json.Unmarshal(it.Plan, &p); err != nil {
			t.Fatal(err)
		}
		switch it.ServiceCategoryID {
		case cats["engine_oil"]:
			if p.Brand != "Plan oil" || p.Specification != "MB 229.51" || p.QuantityMl == nil || *p.QuantityMl != 6500 ||
				p.QuantityUnit == nil || *p.QuantityUnit != "L" || it.Last == nil || it.Last.Brand != "Last oil" {
				t.Fatalf("oil plan %+v last %+v", p, it.Last)
			}
		case cats["cabin_filter"]:
			if p.AftermarketPartNumber != "CUK 2939" || p.QuantityMl != nil || p.QuantityUnit != nil || it.Last != nil {
				t.Fatalf("filter plan %+v last %+v", p, it.Last)
			}
		default:
			t.Fatalf("unexpected category %d", it.ServiceCategoryID)
		}
	}
	if raw := c.do(http.MethodGet, path, nil).Body.String(); strings.Contains(raw, "secret") || strings.Contains(raw, "note") {
		t.Fatalf("plan note in response: %s", raw)
	}
}
