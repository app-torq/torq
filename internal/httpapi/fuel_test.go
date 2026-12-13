package httpapi

import (
	"net/http"
	"slices"
	"testing"

	"github.com/app-torq/torq/internal/auth"
)

type fillUpResp struct {
	FillUp fillUpJSON `json:"fill_up"`
}

type fillUpListResp struct {
	Items   []fillUpJSON      `json:"items"`
	Summary fillUpSummaryJSON `json:"summary"`
}

type fuelLoggingResp struct {
	FuelLogging bool `json:"fuel_logging"`
}

type validationResp struct {
	Error struct {
		Code   string            `json:"code"`
		Fields map[string]string `json:"fields"`
	} `json:"error"`
}

// fuelVehicle creates a vehicle with fuel logging switched on.
func fuelVehicle(t *testing.T, c *client, km int64) vehicleJSON {
	t.Helper()
	v := createVehicle(t, c, km)
	var out fuelLoggingResp
	c.call(http.MethodPut, "/vehicles/"+itoa(v.ID)+"/fuel-logging", map[string]any{"enabled": true}, http.StatusOK, &out)
	if !out.FuelLogging {
		t.Fatalf("switch answered %+v", out)
	}
	return v
}

func TestFillUpsCRUD(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 9000)
	if v.FuelLogging {
		t.Fatal("fuel logging is on for a new vehicle")
	}
	vpath := "/vehicles/" + itoa(v.ID)
	adm.call(http.MethodPut, vpath+"/fuel-logging", map[string]any{"enabled": true}, http.StatusOK, nil)
	var got vehicleResp
	adm.call(http.MethodGet, vpath, nil, http.StatusOK, &got)
	if !got.Vehicle.FuelLogging {
		t.Fatal("vehicle doesn't show fuel_logging")
	}
	base := vpath + "/fill-ups"

	var list fillUpListResp
	adm.call(http.MethodGet, base, nil, http.StatusOK, &list)
	if len(list.Items) != 0 || list.Summary != (fillUpSummaryJSON{}) {
		t.Fatalf("empty list %+v", list)
	}

	// A full fill-up with a price: the total is derived; full_tank defaults to true.
	var f1 fillUpResp
	adm.call(http.MethodPost, base, map[string]any{
		"fill_date": "2026-10-01", "odometer_km": 10000, "volume_ml": 40000, "price_per_l_cents": 179.9, "notes": "First",
	}, http.StatusCreated, &f1)
	if !f1.FillUp.FullTank || f1.FillUp.MissedPrevious || f1.FillUp.TotalCostCents == nil || *f1.FillUp.TotalCostCents != 7196 ||
		f1.FillUp.EconomyDistanceKm != nil || f1.FillUp.Notes != "First" || f1.FillUp.VehicleID != v.ID {
		t.Fatalf("first fill-up %+v", f1.FillUp)
	}
	// A partial one, then a full one with a total: the segment closes.
	var f2, f3 fillUpResp
	adm.call(http.MethodPost, base, map[string]any{
		"fill_date": "2026-10-10", "odometer_km": 10500, "volume_ml": 20000, "full_tank": false,
	}, http.StatusCreated, &f2)
	if f2.FillUp.FullTank || f2.FillUp.PricePerLCents != nil || f2.FillUp.TotalCostCents != nil || f2.FillUp.EconomyDistanceKm != nil {
		t.Fatalf("partial fill-up %+v", f2.FillUp)
	}
	adm.call(http.MethodPost, base, map[string]any{
		"fill_date": "2026-10-20", "odometer_km": 11000, "volume_ml": 30000, "total_cost_cents": 5400,
	}, http.StatusCreated, &f3)
	fu := f3.FillUp
	if fu.PricePerLCents == nil || *fu.PricePerLCents != 180 || fu.EconomyDistanceKm == nil || *fu.EconomyDistanceKm != 1000 ||
		fu.EconomyVolumeMl == nil || *fu.EconomyVolumeMl != 50000 {
		t.Fatalf("closing fill-up %+v", fu)
	}

	// The odometer is raised, and the readings name the fill-up.
	adm.call(http.MethodGet, vpath, nil, http.StatusOK, &got)
	if got.Vehicle.CurrentOdometerKm != 11000 {
		t.Fatalf("odometer %d", got.Vehicle.CurrentOdometerKm)
	}
	var readings listResponse[readingJSON]
	adm.call(http.MethodGet, vpath+"/odometer-readings", nil, http.StatusOK, &readings)
	found := false
	for _, r := range readings.Items {
		if r.Source == "fuel_fill_up" && r.OdometerKm == 11000 {
			found = r.FuelFillUpID != nil && *r.FuelFillUpID == fu.ID
		}
	}
	if !found {
		t.Fatalf("no reading for the fill-up: %+v", readings.Items)
	}

	adm.call(http.MethodGet, base, nil, http.StatusOK, &list)
	want := fillUpSummaryJSON{Count: 3, TotalVolumeMl: 90000, TotalCostCents: 7196 + 5400, MeasuredDistanceKm: 1000, MeasuredVolumeMl: 50000}
	if len(list.Items) != 3 || list.Items[0].ID != fu.ID || list.Items[2].ID != f1.FillUp.ID || list.Summary != want {
		t.Fatalf("list %+v", list)
	}

	path := "/fill-ups/" + itoa(fu.ID)
	var one fillUpResp
	adm.call(http.MethodGet, path, nil, http.StatusOK, &one)
	if one.FillUp.EconomyDistanceKm == nil || *one.FillUp.EconomyDistanceKm != 1000 {
		t.Fatalf("get %+v", one.FillUp)
	}

	// Replace: a missed fill-up before it means no economy.
	adm.call(http.MethodPut, path, map[string]any{
		"fill_date": "2026-10-20", "odometer_km": 11000, "volume_ml": 31000, "missed_previous": true,
	}, http.StatusOK, &one)
	if !one.FillUp.MissedPrevious || one.FillUp.VolumeMl != 31000 || one.FillUp.EconomyDistanceKm != nil || one.FillUp.TotalCostCents != nil {
		t.Fatalf("replaced %+v", one.FillUp)
	}

	// Validation.
	var bad validationResp
	adm.call(http.MethodPost, base, map[string]any{}, http.StatusUnprocessableEntity, &bad)
	if bad.Error.Code != "validation.failed" || bad.Error.Fields["fill_date"] != "validation.required" || bad.Error.Fields["volume_ml"] != "validation.positive" {
		t.Fatalf("empty fill-up %+v", bad.Error)
	}
	adm.call(http.MethodPost, base, map[string]any{
		"fill_date": "2026-11-01", "odometer_km": -1, "volume_ml": 3_000_000, "price_per_l_cents": -1, "total_cost_cents": -1,
	}, http.StatusUnprocessableEntity, &bad)
	if bad.Error.Fields["fill_date"] != "validation.future_date" || bad.Error.Fields["odometer_km"] != "validation.non_negative" ||
		bad.Error.Fields["volume_ml"] != "validation.range" || bad.Error.Fields["price_per_l_cents"] != "validation.non_negative" ||
		bad.Error.Fields["total_cost_cents"] != "validation.non_negative" {
		t.Fatalf("bad fill-up %+v", bad.Error)
	}
	adm.call(http.MethodPost, base, map[string]any{"fill_date": "01.10.2026", "volume_ml": 1000}, http.StatusUnprocessableEntity, &bad)
	if bad.Error.Fields["fill_date"] != "validation.date" {
		t.Fatalf("bad date %+v", bad.Error)
	}
	adm.call(http.MethodPut, vpath+"/fuel-logging", map[string]any{}, http.StatusUnprocessableEntity, &bad)
	if bad.Error.Fields["enabled"] != "validation.required" {
		t.Fatalf("switch without enabled %+v", bad.Error)
	}

	// Missing records.
	if code := adm.errorCode(http.MethodGet, "/vehicles/999999/fill-ups", nil, http.StatusNotFound); code != "not_found" {
		t.Fatalf("missing vehicle %q", code)
	}
	if code := adm.errorCode(http.MethodGet, "/fill-ups/999999", nil, http.StatusNotFound); code != "not_found" {
		t.Fatalf("missing fill-up %q", code)
	}

	adm.call(http.MethodDelete, path, nil, http.StatusNoContent, nil)
	if code := adm.errorCode(http.MethodGet, path, nil, http.StatusNotFound); code != "not_found" {
		t.Fatalf("deleted fill-up %q", code)
	}
	adm.call(http.MethodGet, base, nil, http.StatusOK, &list)
	if len(list.Items) != 2 {
		t.Fatalf("after delete %+v", list.Items)
	}
}

// TestFuelLoggingOff: writes are refused while the switch is off, the
// fill-ups stay readable.
func TestFuelLoggingOff(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 1000)
	vpath := "/vehicles/" + itoa(v.ID)
	fill := map[string]any{"fill_date": "2026-10-01", "odometer_km": 1100, "volume_ml": 40000}
	if code := adm.errorCode(http.MethodPost, vpath+"/fill-ups", fill, http.StatusConflict); code != "fuel.logging_off" {
		t.Fatalf("create while off %q", code)
	}

	adm.call(http.MethodPut, vpath+"/fuel-logging", map[string]any{"enabled": true}, http.StatusOK, nil)
	var f fillUpResp
	adm.call(http.MethodPost, vpath+"/fill-ups", fill, http.StatusCreated, &f)

	var out fuelLoggingResp
	adm.call(http.MethodPut, vpath+"/fuel-logging", map[string]any{"enabled": false}, http.StatusOK, &out)
	if out.FuelLogging {
		t.Fatal("switch still on")
	}
	var got vehicleResp
	adm.call(http.MethodGet, vpath, nil, http.StatusOK, &got)
	if got.Vehicle.FuelLogging {
		t.Fatal("vehicle shows fuel_logging after switching it off")
	}
	path := "/fill-ups/" + itoa(f.FillUp.ID)
	if code := adm.errorCode(http.MethodPut, path, fill, http.StatusConflict); code != "fuel.logging_off" {
		t.Fatalf("replace while off %q", code)
	}
	if code := adm.errorCode(http.MethodDelete, path, nil, http.StatusConflict); code != "fuel.logging_off" {
		t.Fatalf("delete while off %q", code)
	}
	var list fillUpListResp
	adm.call(http.MethodGet, vpath+"/fill-ups", nil, http.StatusOK, &list)
	if len(list.Items) != 1 || list.Summary.Count != 1 {
		t.Fatalf("list while off %+v", list)
	}
	adm.call(http.MethodGet, path, nil, http.StatusOK, nil)
}

func TestFuelPermissions(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := fuelVehicle(t, adm, 1000)
	vpath := "/vehicles/" + itoa(v.ID)
	var f fillUpResp
	adm.call(http.MethodPost, vpath+"/fill-ups", map[string]any{
		"fill_date": "2026-10-01", "volume_ml": 40000, "total_cost_cents": 7000, "notes": "Receipt in glovebox",
	}, http.StatusCreated, &f)
	path := "/fill-ups/" + itoa(f.FillUp.ID)

	// The built-in Member role may switch fuel logging.
	adm.call(http.MethodPost, "/users", map[string]string{"username": "anna", "display_name": "Anna", "password": testPassword, "role": "member"}, http.StatusCreated, nil)
	member := e.login("anna", testPassword)
	var out fuelLoggingResp
	member.call(http.MethodPut, vpath+"/fuel-logging", map[string]any{"enabled": false}, http.StatusOK, &out)
	member.call(http.MethodPut, vpath+"/fuel-logging", map[string]any{"enabled": true}, http.StatusOK, &out)
	if !out.FuelLogging {
		t.Fatal("member's switch didn't turn it on")
	}
	var got vehicleResp
	member.call(http.MethodGet, vpath, nil, http.StatusOK, &got)
	if !slices.Contains(got.Vehicle.Permissions, auth.PermFuelLoggingManage) || !slices.Contains(got.Vehicle.Permissions, auth.PermFuelWrite) {
		t.Fatalf("member's vehicle permissions %v", got.Vehicle.Permissions)
	}

	noSwitch := roleUser(t, e, adm, "NoSwitch", without(auth.PermFuelLoggingManage))
	if code := noSwitch.errorCode(http.MethodPut, vpath+"/fuel-logging", map[string]any{"enabled": false}, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("switch without fuel_logging.manage %q", code)
	}

	noView := roleUser(t, e, adm, "NoFuel", without(auth.PermFuelView, auth.PermFuelWrite, auth.PermFuelDelete))
	if code := noView.errorCode(http.MethodGet, vpath+"/fill-ups", nil, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("list without fuel.view %q", code)
	}
	if code := noView.errorCode(http.MethodGet, path, nil, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("get without fuel.view %q", code)
	}

	readOnly := roleUser(t, e, adm, "FuelReader", without(auth.PermFuelWrite, auth.PermFuelDelete))
	readOnly.call(http.MethodGet, vpath+"/fill-ups", nil, http.StatusOK, nil)
	if code := readOnly.errorCode(http.MethodPost, vpath+"/fill-ups", map[string]any{"fill_date": "2026-10-02", "volume_ml": 1000}, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("create without fuel.write %q", code)
	}
	if code := readOnly.errorCode(http.MethodDelete, path, nil, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("delete without fuel.delete %q", code)
	}

	// Costs and notes the role doesn't see are hidden and kept on replace.
	blind := roleUser(t, e, adm, "Blind", without(auth.PermCostsView, auth.PermNotesView))
	var list fillUpListResp
	blind.call(http.MethodGet, vpath+"/fill-ups", nil, http.StatusOK, &list)
	if len(list.Items) != 1 || list.Items[0].TotalCostCents != nil || list.Items[0].PricePerLCents != nil || list.Items[0].Notes != "" || list.Summary.TotalCostCents != 0 {
		t.Fatalf("blind list %+v", list)
	}
	blind.call(http.MethodPut, path, map[string]any{"fill_date": "2026-10-01", "volume_ml": 41000, "total_cost_cents": 1}, http.StatusOK, nil)
	var one fillUpResp
	adm.call(http.MethodGet, path, nil, http.StatusOK, &one)
	if one.FillUp.VolumeMl != 41000 || one.FillUp.TotalCostCents == nil || *one.FillUp.TotalCostCents != 7000 || one.FillUp.Notes != "Receipt in glovebox" {
		t.Fatalf("hidden fields not kept %+v", one.FillUp)
	}
}

// The cost report has fuel_cents (#184), in the total, also with fuel
// logging switched off, and not for a role without fuel.view.
func TestFuelCostReport(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := fuelVehicle(t, adm, 1000)
	vpath := "/vehicles/" + itoa(v.ID)
	adm.call(http.MethodPost, vpath+"/fill-ups", map[string]any{"fill_date": "2026-10-01", "volume_ml": 40000, "total_cost_cents": 7000}, http.StatusCreated, nil)
	adm.call(http.MethodPut, vpath+"/fuel-logging", map[string]any{"enabled": false}, http.StatusOK, nil)

	type report struct {
		TotalCents int64            `json:"total_cents"`
		BySource   map[string]int64 `json:"by_source"`
		ByVehicle  []struct {
			BySource map[string]int64 `json:"by_source"`
		} `json:"by_vehicle"`
	}
	var rep report
	adm.call(http.MethodGet, "/reports/costs?vehicle_id="+itoa(v.ID)+"&from=2026-01-01&to=2026-12-31", nil, http.StatusOK, &rep)
	if rep.TotalCents != 7000 || rep.BySource["fuel_cents"] != 7000 {
		t.Fatalf("cost report = %+v", rep)
	}
	adm.call(http.MethodGet, "/reports/costs?from=2026-01-01&to=2026-12-31", nil, http.StatusOK, &rep)
	if rep.BySource["fuel_cents"] != 7000 || len(rep.ByVehicle) != 1 || rep.ByVehicle[0].BySource["fuel_cents"] != 7000 {
		t.Fatalf("garage cost report = %+v", rep)
	}
	noView := roleUser(t, e, adm, "NoFuel", without(auth.PermFuelView, auth.PermFuelWrite, auth.PermFuelDelete))
	noView.call(http.MethodGet, "/reports/costs?vehicle_id="+itoa(v.ID)+"&from=2026-01-01&to=2026-12-31", nil, http.StatusOK, &rep)
	if rep.TotalCents != 0 || rep.BySource["fuel_cents"] != 0 {
		t.Fatalf("cost report without fuel.view = %+v", rep)
	}
}
