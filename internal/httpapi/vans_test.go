package httpapi

import (
	"net/http"
	"testing"

	"github.com/app-torq/torq/internal/importer"
)

// Vans (#259): a vehicle type that behaves like a car everywhere but in the
// catalog, where it has versions instead of generations.

func createVan(t *testing.T, c *client) vehicleJSON {
	t.Helper()
	var out vehicleResp
	c.call(http.MethodPost, "/vehicles", map[string]any{
		"vehicle_type": "van", "make": "Fiat", "model": "Ducato", "current_odometer_km": 90000,
	}, http.StatusCreated, &out)
	if out.Vehicle.VehicleType != "van" {
		t.Fatalf("created %+v", out.Vehicle)
	}
	return out.Vehicle
}

func TestVanVehicleType(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	van := createVan(t, c)

	var out vehicleResp
	c.call(http.MethodPatch, "/vehicles/"+itoa(van.ID), map[string]any{"license_plate": "MZ-12"}, http.StatusOK, &out)
	if out.Vehicle.VehicleType != "van" {
		t.Fatalf("type lost on patch: %+v", out.Vehicle)
	}
	car := createVehicle(t, c, 1000)
	c.call(http.MethodPatch, "/vehicles/"+itoa(car.ID), map[string]any{"vehicle_type": "van"}, http.StatusOK, &out)
	if out.Vehicle.VehicleType != "van" || out.Vehicle.Make != car.Make || out.Vehicle.CurrentOdometerKm != 1000 {
		t.Fatalf("car to van: %+v", out.Vehicle)
	}
	for _, vt := range []string{"truck", "Van"} {
		if code := c.errorCode(http.MethodPatch, "/vehicles/"+itoa(van.ID), map[string]any{"vehicle_type": vt}, http.StatusUnprocessableEntity); code != "validation.failed" {
			t.Errorf("%s: %s", vt, code)
		}
	}
}

func TestVanCatalog(t *testing.T) {
	_, c := catalogEnv(t)

	var makes catalogList[catalogNameJSON]
	c.call(http.MethodGet, "/catalog/makes?vehicle_type=van", nil, http.StatusOK, &makes)
	if len(makes.Items) != 1 || makes.Items[0].Name != "Fiat" {
		t.Fatalf("van makes %+v", makes.Items)
	}
	// Without vehicle_type the answers are still the cars.
	c.call(http.MethodGet, "/catalog/makes?q=fiat", nil, http.StatusOK, &makes)
	if len(makes.Items) != 0 {
		t.Fatalf("van make without vehicle_type: %+v", makes.Items)
	}
	var models catalogList[catalogModelJSON]
	c.call(http.MethodGet, "/catalog/models?vehicle_type=van&make=fiat", nil, http.StatusOK, &models)
	if len(models.Items) != 1 || models.Items[0].Name != "Ducato" || *models.Items[0].YearFrom != 2006 || *models.Items[0].YearTo != 2021 {
		t.Fatalf("van models %+v", models.Items)
	}
	var generations catalogList[catalogGenerationJSON]
	c.call(http.MethodGet, "/catalog/generations?vehicle_type=van&make=fiat&model=ducato", nil, http.StatusOK, &generations)
	// Like motorcycles: only the empty generation the versions hang off.
	if len(generations.Items) != 1 || generations.Items[0].Name != "" {
		t.Fatalf("van generations %+v", generations.Items)
	}
	// Versions need no generation.
	var engines catalogList[catalogEngineJSON]
	c.call(http.MethodGet, "/catalog/engines?vehicle_type=van&make=Fiat&model=Ducato", nil, http.StatusOK, &engines)
	if len(engines.Items) != 2 {
		t.Fatalf("versions %+v", engines.Items)
	}
	for _, v := range engines.Items {
		if *v.DisplacementCC != 2287 || *v.FuelType != "diesel" || v.YearFrom == nil || v.YearTo == nil {
			t.Errorf("version %+v", v)
		}
	}
}

func TestVanCategoriesAndPlan(t *testing.T) {
	e := newEnv(t)
	c := e.admin()

	list := func(query string) map[string]int64 {
		var l listResponse[categoryJSON]
		c.call(http.MethodGet, "/service-categories"+query, nil, http.StatusOK, &l)
		out := map[string]int64{}
		for _, cat := range l.Items {
			out[*cat.BuiltinKey] = cat.ID
		}
		return out
	}
	van, car := list("?vehicle_type=van"), list("?vehicle_type=car")
	if len(van) != len(car) {
		t.Errorf("%d categories for vans, %d for cars", len(van), len(car))
	}
	for k, want := range map[string]bool{"cabin_filter": true, "differential_fluid": true, "engine_oil": true, "chain_maintenance": false, "fork_oil": false} {
		if _, ok := van[k]; ok != want {
			t.Errorf("van list has %s: %v", k, ok)
		}
	}

	path := "/vehicles/" + itoa(createVan(t, c).ID) + "/service-plan"
	var plan planJSON
	c.call(http.MethodPut, path, map[string]any{"items": []map[string]any{
		{"service_category_id": van["cabin_filter"], "interval_months": 12},
	}}, http.StatusOK, &plan)
	if len(plan.Plan.Items) != 1 || !plan.Plan.Items[0].CategoryApplies {
		t.Fatalf("plan %+v", plan)
	}
	if code := c.errorCode(http.MethodPut, path, map[string]any{"items": []map[string]any{
		{"service_category_id": list("")["chain_maintenance"], "interval_km": 1000},
	}}, http.StatusUnprocessableEntity); code != "validation.failed" {
		t.Errorf("motorcycle category on a van: %s", code)
	}
}

func TestVanHistoryRoundTrip(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	van := createVan(t, c)

	var exported map[string]any
	c.call(http.MethodGet, "/vehicles/"+itoa(van.ID)+"/history?download=0", nil, http.StatusOK, &exported)
	if v, _ := exported["vehicle"].(map[string]any); v["vehicle_type"] != "van" {
		t.Fatalf("exported vehicle %v", exported["vehicle"])
	}
	var result importer.ImportResult
	c.call(http.MethodPost, "/import/torq", exported, http.StatusCreated, &result)
	var got vehicleResp
	c.call(http.MethodGet, "/vehicles/"+itoa(result.VehicleID), nil, http.StatusOK, &got)
	if result.VehicleID == van.ID || got.Vehicle.VehicleType != "van" || got.Vehicle.Model != "Ducato" {
		t.Fatalf("imported %+v", got.Vehicle)
	}
}
