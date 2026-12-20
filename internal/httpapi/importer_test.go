package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/config"
	"github.com/app-torq/torq/internal/importer"
	"github.com/app-torq/torq/internal/reports"
)

func doRawJSON(c *client, method, path, raw string) *httptest.ResponseRecorder {
	c.e.t.Helper()
	req := httptest.NewRequest(method, "/api/v1"+path, bytes.NewBufferString(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Torq-Request", "1")
	if c.cookie != nil {
		req.AddCookie(c.cookie)
	}
	rec := httptest.NewRecorder()
	c.e.h.ServeHTTP(rec, req)
	if err := contract(c.e.t).checkResponse(method, req.URL.Path, rec.Code, rec.Header().Get("Content-Type"), rec.Body.Bytes()); err != nil {
		c.e.t.Errorf("%s %s -> %d does not match openapi.yaml: %v\nbody: %s", method, path, rec.Code, err, rec.Body)
	}
	return rec
}

func TestTorqJSONImportRoundTrip(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	v := createVehicle(t, c, 185000)
	cats := categoryIDs(t, c)

	c.call(http.MethodPut, "/vehicles/"+itoa(v.ID)+"/specs", map[string]any{
		"engine_oil_viscosity":   "5W-40",
		"engine_oil_capacity_ml": 6500,
	}, http.StatusOK, nil)
	c.call(http.MethodPost, "/vehicles/"+itoa(v.ID)+"/spec-entries", map[string]any{
		"label": "Battery", "value": "AGM 80Ah",
	}, http.StatusCreated, nil)
	c.call(http.MethodPut, "/vehicles/"+itoa(v.ID)+"/service-plan", map[string]any{
		"items": []map[string]any{
			{"service_category_id": cats["engine_oil"], "interval_km": 15000, "interval_months": 12, "note": "Longlife"},
		},
	}, http.StatusOK, nil)
	c.call(http.MethodPost, "/service-logs", map[string]any{
		"vehicle_id": v.ID, "service_date": "2026-10-01", "odometer_km": 185000, "notes": "Annual oil change",
		"items": []map[string]any{
			{"category_id": cats["engine_oil"], "brand": "Liqui Moly", "quantity_ml": 6500, "quantity_unit": "L", "cost_cents": 6900, "cost_type": "fluids"},
		},
	}, http.StatusCreated, nil)
	var rep repairResp
	c.call(http.MethodPost, "/repairs", map[string]any{
		"vehicle_id": v.ID, "title": "Alternator pulley", "symptom": "Chirp at idle",
	}, http.StatusCreated, &rep)
	c.call(http.MethodPost, "/repairs/"+itoa(rep.Repair.ID)+"/status", map[string]any{
		"status": "completed", "completed_on": "2026-10-05", "completion_odometer_km": 185200,
	}, http.StatusOK, nil)
	c.call(http.MethodPost, "/vehicles/"+itoa(v.ID)+"/accessories", map[string]any{
		"name": "Roof rack", "manufacturer": "Thule", "installed_on": "2026-09-15", "installed_odometer_km": 184000,
	}, http.StatusCreated, nil)

	rec := c.do(http.MethodGet, "/vehicles/"+itoa(v.ID)+"/history?download=0", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("export status %d: %s", rec.Code, rec.Body)
	}
	var exported map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &exported); err != nil {
		t.Fatal(err)
	}
	// Forward compatibility: unknown extra fields in torq JSON must be ignored.
	exported["future_field"] = map[string]any{"x": 1}

	var preview importer.TorqImportPreview
	c.call(http.MethodPost, "/import/torq/preview", exported, http.StatusOK, &preview)
	if preview.Schema != importer.SchemaTorqHistoryV1 {
		t.Fatalf("schema = %q", preview.Schema)
	}
	if preview.Vehicle.Make != "Mercedes-Benz" || preview.Counts.SpecsPopulated != 2 ||
		preview.Counts.SpecEntries != 1 || preview.Counts.ServicePlan != 1 ||
		preview.Counts.ServiceLogs != 1 || preview.Counts.Repairs != 1 || preview.Counts.Accessories != 1 {
		t.Fatalf("unexpected preview: %+v", preview)
	}

	var result importer.ImportResult
	c.call(http.MethodPost, "/import/torq", exported, http.StatusCreated, &result)
	if result.VehicleID == 0 || result.VehicleID == v.ID {
		t.Fatalf("expected new vehicle ID, got %d (source %d)", result.VehicleID, v.ID)
	}
	if result.Created.Vehicle != 1 || result.Created.SpecEntries != 1 || result.Created.ServicePlan != 1 ||
		result.Created.ServiceLogs != 1 || result.Created.Repairs != 1 || result.Created.Accessories != 1 {
		t.Fatalf("unexpected created counts: %+v", result.Created)
	}

	var gotV vehicleResp
	c.call(http.MethodGet, "/vehicles/"+itoa(result.VehicleID), nil, http.StatusOK, &gotV)
	if gotV.Vehicle.Make != "Mercedes-Benz" || gotV.Vehicle.CurrentOdometerKm != 185200 {
		t.Fatalf("imported vehicle = %+v", gotV.Vehicle)
	}
	var gotSpecs struct {
		Specs   map[string]any `json:"specs"`
		Entries []any          `json:"entries"`
	}
	c.call(http.MethodGet, "/vehicles/"+itoa(result.VehicleID)+"/specs", nil, http.StatusOK, &gotSpecs)
	if gotSpecs.Specs["engine_oil_viscosity"] != "5W-40" || len(gotSpecs.Entries) != 1 {
		t.Fatalf("imported specs = %+v", gotSpecs)
	}
	var gotPlan planJSON
	c.call(http.MethodGet, "/vehicles/"+itoa(result.VehicleID)+"/service-plan", nil, http.StatusOK, &gotPlan)
	if len(gotPlan.Plan.Items) != 1 {
		t.Fatalf("expected 1 plan item, got %d", len(gotPlan.Plan.Items))
	}
	var gotLogs listResponse[serviceLogJSON]
	c.call(http.MethodGet, "/service-logs?vehicle_id="+itoa(result.VehicleID), nil, http.StatusOK, &gotLogs)
	if len(gotLogs.Items) != 1 || gotLogs.Items[0].Notes != "Annual oil change" {
		t.Fatalf("imported service logs = %+v", gotLogs.Items)
	}
	var gotReps listResponse[repairSummaryJSON]
	c.call(http.MethodGet, "/repairs?vehicle_id="+itoa(result.VehicleID), nil, http.StatusOK, &gotReps)
	if len(gotReps.Items) != 1 || gotReps.Items[0].Title != "Alternator pulley" {
		t.Fatalf("imported repairs = %+v", gotReps.Items)
	}
	var gotAccs listResponse[accessoryJSON]
	c.call(http.MethodGet, "/vehicles/"+itoa(result.VehicleID)+"/accessories", nil, http.StatusOK, &gotAccs)
	if len(gotAccs.Items) != 1 || gotAccs.Items[0].Name != "Roof rack" {
		t.Fatalf("imported accessories = %+v", gotAccs.Items)
	}
}

func TestTorqJSONImportErrors(t *testing.T) {
	e := newEnv(t)
	c := e.admin()

	if code := c.errorCode(http.MethodPost, "/import/torq/preview", map[string]any{"schema": "other/v1"}, http.StatusBadRequest); code != "import.unsupported_schema" {
		t.Fatalf("preview unsupported schema: %q", code)
	}
	if code := c.errorCode(http.MethodPost, "/import/torq", map[string]any{"schema": "other/v1"}, http.StatusBadRequest); code != "import.unsupported_schema" {
		t.Fatalf("commit unsupported schema: %q", code)
	}

	rec := doRawJSON(c, http.MethodPost, "/import/torq/preview", "{bad json")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed status = %d, body = %s", rec.Code, rec.Body)
	}
	var errOut struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &errOut); err != nil {
		t.Fatal(err)
	}
	if errOut.Error.Code != "request.malformed" {
		t.Fatalf("malformed code = %q", errOut.Error.Code)
	}

	rec = doRawJSON(c, http.MethodPost, "/import/torq", `{"schema":"torq.vehicle-history/v1"}{"extra":1}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("trailing token status = %d, body = %s", rec.Code, rec.Body)
	}
}

func TestVehicleBatchImport(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	v := createVehicle(t, c, 100000)
	cats := categoryIDs(t, c)

	// Create an existing service log to trigger duplicate detection in preview.
	c.call(http.MethodPost, "/service-logs", map[string]any{
		"vehicle_id": v.ID, "service_date": "2026-10-01", "odometer_km": 100000,
		"items": []map[string]any{{"category_id": cats["engine_oil"]}},
	}, http.StatusCreated, nil)

	key := "engine_oil"
	dupOdo := int64(100000)
	newOdo := int64(105500)
	repOdo := int64(106200)
	accOdo := int64(104000)
	cost := int64(4500)
	previewReq := importer.BatchImportRequest{
		Services: []importer.BatchServiceInput{
			{RowIndex: 0, ServiceDate: "2026-10-01", OdometerKm: &dupOdo, CategoryKey: &key},
			{RowIndex: 1, ServiceDate: "2026-10-10", OdometerKm: &newOdo, CategoryKey: &key, Brand: "Motul", CostCents: &cost, CostType: "fluids"},
		},
		Repairs: []importer.BatchRepairInput{
			{RowIndex: 0, Title: "", CompletedOn: "2026-10-12"},
			{RowIndex: 1, Title: "Brake pads", CompletedOn: "2026-10-15", OdometerKm: &repOdo, CostCents: &cost},
		},
		Accessories: []importer.BatchAccessoryInput{
			{RowIndex: 0, Name: "Dashcam", Manufacturer: "Viofo", InstalledOn: "2026-10-08", InstalledOdometerKm: &accOdo},
		},
	}

	var preview importer.BatchImportPreview
	c.call(http.MethodPost, "/vehicles/"+itoa(v.ID)+"/import/preview", previewReq, http.StatusOK, &preview)
	if preview.ValidCounts.ServiceLogs != 2 || preview.ValidCounts.Repairs != 1 || preview.ValidCounts.Accessories != 1 {
		t.Fatalf("unexpected valid counts: %+v", preview.ValidCounts)
	}
	if len(preview.Duplicates) != 1 || preview.Duplicates[0].Kind != importer.BatchKindService || preview.Duplicates[0].RowIndex != 0 {
		t.Fatalf("unexpected duplicates: %+v", preview.Duplicates)
	}
	if len(preview.Errors) != 1 || preview.Errors[0].Kind != importer.BatchKindRepair || preview.Errors[0].Field != "title" {
		t.Fatalf("unexpected errors: %+v", preview.Errors)
	}
	if preview.OdometerUpdateKm == nil || *preview.OdometerUpdateKm != repOdo {
		t.Fatalf("unexpected odometer_update_km: %v", preview.OdometerUpdateKm)
	}

	// Commit with the invalid repair fails atomically with 422 validation.failed.
	if code := c.errorCode(http.MethodPost, "/vehicles/"+itoa(v.ID)+"/import", previewReq, http.StatusUnprocessableEntity); code != "validation.failed" {
		t.Fatalf("invalid batch commit code = %q", code)
	}
	// Unknown field is rejected on batch requests.
	if rec := doRawJSON(c, http.MethodPost, "/vehicles/"+itoa(v.ID)+"/import/preview", `{"unknown_field":1}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown batch field status = %d", rec.Code)
	}
	// Empty batch returns 400 import.empty_batch.
	if code := c.errorCode(http.MethodPost, "/vehicles/"+itoa(v.ID)+"/import/preview", importer.BatchImportRequest{}, http.StatusBadRequest); code != importer.ErrEmptyBatch {
		t.Fatalf("empty batch code = %q", code)
	}

	commitReq := importer.BatchImportRequest{
		Services:    []importer.BatchServiceInput{previewReq.Services[1]},
		Repairs:     []importer.BatchRepairInput{previewReq.Repairs[1]},
		Accessories: previewReq.Accessories,
	}
	var res importer.ImportResult
	c.call(http.MethodPost, "/vehicles/"+itoa(v.ID)+"/import", commitReq, http.StatusCreated, &res)
	if res.VehicleID != v.ID || res.Created.ServiceLogs != 1 || res.Created.Repairs != 1 || res.Created.Accessories != 1 {
		t.Fatalf("unexpected commit result: %+v", res)
	}
	if res.OdometerUpdatedToKm == nil || *res.OdometerUpdatedToKm != repOdo {
		t.Fatalf("unexpected odometer_updated_to_km: %v", res.OdometerUpdatedToKm)
	}

	var gotV vehicleResp
	c.call(http.MethodGet, "/vehicles/"+itoa(v.ID), nil, http.StatusOK, &gotV)
	if gotV.Vehicle.CurrentOdometerKm != repOdo {
		t.Fatalf("vehicle odometer = %d, want %d", gotV.Vehicle.CurrentOdometerKm, repOdo)
	}
	var logs listResponse[serviceLogJSON]
	c.call(http.MethodGet, "/service-logs?vehicle_id="+itoa(v.ID), nil, http.StatusOK, &logs)
	if len(logs.Items) != 2 {
		t.Fatalf("expected 2 service logs, got %d", len(logs.Items))
	}
	var reps listResponse[repairSummaryJSON]
	c.call(http.MethodGet, "/repairs?vehicle_id="+itoa(v.ID), nil, http.StatusOK, &reps)
	if len(reps.Items) != 1 || reps.Items[0].Title != "Brake pads" {
		t.Fatalf("expected 1 repair, got %+v", reps.Items)
	}
	var accs listResponse[accessoryJSON]
	c.call(http.MethodGet, "/vehicles/"+itoa(v.ID)+"/accessories", nil, http.StatusOK, &accs)
	if len(accs.Items) != 1 || accs.Items[0].Name != "Dashcam" {
		t.Fatalf("expected 1 accessory, got %+v", accs.Items)
	}
}

func TestImportRBACAndScopedVehicleGrant(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	adminVehicle := createVehicle(t, adm, 50000)

	// Create a role without vehicles.create or repairs.write, scoped to assigned vehicles.
	var roleResp struct {
		Role roleJSON `json:"role"`
	}
	adm.call(http.MethodPost, "/roles", map[string]any{
		"name":         "Service Tech",
		"all_vehicles": false,
		"permissions": []auth.Permission{
			auth.PermServiceLogsView,
			auth.PermServiceLogsWrite,
			auth.PermVehiclesEdit,
		},
	}, http.StatusCreated, &roleResp)
	var userResp meResp
	adm.call(http.MethodPost, "/users", map[string]any{
		"username":     "tech",
		"display_name": "Tech",
		"password":     testPassword,
		"role_id":      roleResp.Role.ID,
	}, http.StatusCreated, &userResp)
	adm.call(http.MethodPut, "/users/"+itoa(userResp.User.ID)+"/vehicle-access", map[string]any{
		"items": []map[string]any{{"vehicle_id": adminVehicle.ID, "level": "edit"}},
	}, http.StatusOK, nil)

	tech := e.login("tech", testPassword)

	// Missing vehicles.create -> 403 on /import/torq*.
	torqDoc := map[string]any{
		"schema": "torq.vehicle-history/v1",
		"vehicle": map[string]any{
			"make": "VW", "model": "Golf", "current_odometer_km": 10000, "has_odometer": true,
		},
	}
	if code := tech.errorCode(http.MethodPost, "/import/torq/preview", torqDoc, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("no vehicles.create preview: %q", code)
	}
	if code := tech.errorCode(http.MethodPost, "/import/torq", torqDoc, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("no vehicles.create commit: %q", code)
	}

	// Missing repairs.write -> 403 on vehicle batch import when repairs are included.
	if code := tech.errorCode(http.MethodPost, "/vehicles/"+itoa(adminVehicle.ID)+"/import/preview", importer.BatchImportRequest{
		Repairs: []importer.BatchRepairInput{{RowIndex: 0, Title: "Clutch", CompletedOn: "2026-10-01"}},
	}, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("no repairs.write batch preview: %q", code)
	}
	if code := tech.errorCode(http.MethodPost, "/vehicles/"+itoa(adminVehicle.ID)+"/import", importer.BatchImportRequest{
		Repairs: []importer.BatchRepairInput{{RowIndex: 0, Title: "Clutch", CompletedOn: "2026-10-01"}},
	}, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("no repairs.write batch commit: %q", code)
	}

	// Grant vehicles.create to the scoped role.
	perms := append(slices.Clone(roleResp.Role.Permissions), auth.PermVehiclesCreate)
	adm.call(http.MethodPatch, "/roles/"+itoa(roleResp.Role.ID), map[string]any{"permissions": perms}, http.StatusOK, nil)

	// Unpopulated specs map (as exported by torq) does not require specs.edit,
	// whereas populated specs do require specs.edit.
	torqDocWithEmptySpecs := map[string]any{
		"schema": "torq.vehicle-history/v1",
		"vehicle": map[string]any{
			"make": "VW", "model": "Golf", "current_odometer_km": 10000, "has_odometer": true,
		},
		"specs": map[string]any{"engine_oil_viscosity": "", "engine_oil_capacity_ml": nil},
	}
	tech.call(http.MethodPost, "/import/torq/preview", torqDocWithEmptySpecs, http.StatusOK, nil)

	torqDocWithPopulatedSpecs := map[string]any{
		"schema": "torq.vehicle-history/v1",
		"vehicle": map[string]any{
			"make": "VW", "model": "Golf", "current_odometer_km": 10000, "has_odometer": true,
		},
		"specs": map[string]any{"engine_oil_viscosity": "5W-30"},
	}
	if code := tech.errorCode(http.MethodPost, "/import/torq/preview", torqDocWithPopulatedSpecs, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("no specs.edit preview: %q", code)
	}

	// Scoped user imports a new vehicle and can immediately GET /vehicles/{newID}.
	var imported importer.ImportResult
	tech.call(http.MethodPost, "/import/torq", torqDocWithEmptySpecs, http.StatusCreated, &imported)
	var ownVehicle vehicleResp
	tech.call(http.MethodGet, "/vehicles/"+itoa(imported.VehicleID), nil, http.StatusOK, &ownVehicle)
	if ownVehicle.Vehicle.Make != "VW" {
		t.Fatalf("scoped user got %+v", ownVehicle.Vehicle)
	}

	// Another vehicle not assigned to tech returns 404 on batch import.
	otherVehicle := createVehicle(t, adm, 20000)
	if code := tech.errorCode(http.MethodPost, "/vehicles/"+itoa(otherVehicle.ID)+"/import/preview", importer.BatchImportRequest{
		Services: []importer.BatchServiceInput{{RowIndex: 0, ServiceDate: "2026-10-01"}},
	}, http.StatusNotFound); code != "not_found" {
		t.Fatalf("hidden vehicle preview: %q", code)
	}
}

func TestImportDemoModeLocked(t *testing.T) {
	cfg, err := config.Load(func(k string) string {
		switch k {
		case "TORQ_DATA_DIR":
			return t.TempDir()
		case "TORQ_DEMO_MODE":
			return "true"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	e := newEnvWithConfig(t, cfg)
	adm := e.admin()
	v := createVehicle(t, adm, 10000)

	endpoints := []string{
		"/import/torq/preview",
		"/import/torq",
		"/vehicles/" + itoa(v.ID) + "/import/preview",
		"/vehicles/" + itoa(v.ID) + "/import",
	}
	for _, ep := range endpoints {
		if code := adm.errorCode(http.MethodPost, ep, map[string]any{}, http.StatusForbidden); code != importsLocked {
			t.Errorf("POST %s: got %q, want %q", ep, code, importsLocked)
		}
	}
}

func TestVehicleBatchImportFillUps(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := fuelVehicle(t, adm, 10000)
	vpath := "/vehicles/" + itoa(v.ID)
	adm.call(http.MethodPost, vpath+"/fill-ups", map[string]any{
		"fill_date": "2026-09-01", "odometer_km": 10000, "volume_ml": 40000,
	}, http.StatusCreated, nil)

	dupOdo, odo1, odo2 := int64(10000), int64(10500), int64(11000)
	neg, total := int64(-5), int64(5400)
	req := importer.BatchImportRequest{FillUps: []importer.BatchFillUpInput{
		{RowIndex: 0, FillDate: "2026-09-01", OdometerKm: &dupOdo, VolumeMl: 40000, FullTank: true},
		{RowIndex: 1, FillDate: "", VolumeMl: 1000},
		{RowIndex: 2, FillDate: "2026-09-05", VolumeMl: 0},
		{RowIndex: 3, FillDate: "2999-01-01", VolumeMl: 1000},
		{RowIndex: 4, FillDate: "2026-09-06", VolumeMl: 1000, TotalCostCents: &neg},
		{RowIndex: 5, FillDate: "2026-10-10", OdometerKm: &odo1, VolumeMl: 20000, FullTank: false, Notes: "  partial "},
		{RowIndex: 6, FillDate: "2026-10-20", OdometerKm: &odo2, VolumeMl: 30000, TotalCostCents: &total, FullTank: true, MissedPrevious: true},
	}}
	var preview importer.BatchImportPreview
	adm.call(http.MethodPost, vpath+"/import/preview", req, http.StatusOK, &preview)
	if preview.ValidCounts.FillUps != 3 || preview.FuelLoggingWillEnable {
		t.Fatalf("preview %+v", preview)
	}
	if len(preview.Duplicates) != 1 || preview.Duplicates[0].Kind != importer.BatchKindFillUp || preview.Duplicates[0].RowIndex != 0 {
		t.Fatalf("duplicates %+v", preview.Duplicates)
	}
	wantErrs := map[int]string{1: "fill_date validation.required", 2: "volume_ml validation.positive", 3: "fill_date validation.future_date", 4: "total_cost_cents validation.non_negative"}
	if len(preview.Errors) != len(wantErrs) {
		t.Fatalf("errors %+v", preview.Errors)
	}
	for _, re := range preview.Errors {
		if re.Kind != importer.BatchKindFillUp || wantErrs[re.RowIndex] != re.Field+" "+re.Code {
			t.Fatalf("error %+v", re)
		}
	}
	if preview.OdometerUpdateKm == nil || *preview.OdometerUpdateKm != odo2 {
		t.Fatalf("odometer update %v", preview.OdometerUpdateKm)
	}

	var bad validationResp
	adm.call(http.MethodPost, vpath+"/import", req, http.StatusUnprocessableEntity, &bad)
	if bad.Error.Fields["fill_ups.2.volume_ml"] != "validation.positive" {
		t.Fatalf("commit errors %+v", bad.Error)
	}

	var res importer.ImportResult
	adm.call(http.MethodPost, vpath+"/import", importer.BatchImportRequest{FillUps: req.FillUps[5:]}, http.StatusCreated, &res)
	if res.Created.FillUps != 2 || res.FuelLoggingEnabled || res.OdometerUpdatedToKm == nil || *res.OdometerUpdatedToKm != odo2 {
		t.Fatalf("result %+v", res)
	}
	var list fillUpListResp
	adm.call(http.MethodGet, vpath+"/fill-ups", nil, http.StatusOK, &list)
	if len(list.Items) != 3 {
		t.Fatalf("fill-ups %+v", list.Items)
	}
	last := list.Items[0]
	if last.PricePerLCents == nil || *last.PricePerLCents != 180 || last.TotalCostCents == nil || *last.TotalCostCents != total ||
		!last.FullTank || !last.MissedPrevious || last.OdometerKm == nil || *last.OdometerKm != odo2 {
		t.Fatalf("imported fill-up %+v", last)
	}
	if p := list.Items[1]; p.FullTank || p.Notes != "partial" || p.PricePerLCents != nil || p.TotalCostCents != nil {
		t.Fatalf("partial fill-up %+v", p)
	}
	var got vehicleResp
	adm.call(http.MethodGet, vpath, nil, http.StatusOK, &got)
	if got.Vehicle.CurrentOdometerKm != odo2 {
		t.Fatalf("odometer %d", got.Vehicle.CurrentOdometerKm)
	}
	var readings listResponse[readingJSON]
	adm.call(http.MethodGet, vpath+"/odometer-readings", nil, http.StatusOK, &readings)
	found := false
	for _, r := range readings.Items {
		if r.Source == "fuel_fill_up" && r.OdometerKm == odo2 && r.FuelFillUpID != nil && *r.FuelFillUpID == last.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("no reading for the imported fill-up: %+v", readings.Items)
	}

	// A vehicle without an odometer drops the fill-up's odometer.
	var boat vehicleResp
	adm.call(http.MethodPost, "/vehicles", map[string]any{
		"make": "Yamaha", "model": "F25", "has_odometer": false, "hour_meters": []map[string]any{{"name": "Engine", "hours": 120}},
	}, http.StatusCreated, &boat)
	bpath := "/vehicles/" + itoa(boat.Vehicle.ID)
	adm.call(http.MethodPost, bpath+"/import", importer.BatchImportRequest{FillUps: []importer.BatchFillUpInput{
		{FillDate: "2026-10-01", OdometerKm: &odo2, VolumeMl: 15000, FullTank: true},
	}}, http.StatusCreated, &res)
	if res.Created.FillUps != 1 || res.OdometerUpdatedToKm != nil || !res.FuelLoggingEnabled {
		t.Fatalf("boat result %+v", res)
	}
	adm.call(http.MethodGet, bpath+"/fill-ups", nil, http.StatusOK, &list)
	if len(list.Items) != 1 || list.Items[0].OdometerKm != nil {
		t.Fatalf("boat fill-ups %+v", list.Items)
	}
}

func TestVehicleBatchImportFuelLogging(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 10000)
	vpath := "/vehicles/" + itoa(v.ID)
	req := importer.BatchImportRequest{FillUps: []importer.BatchFillUpInput{
		{FillDate: "2026-10-01", VolumeMl: 40000, FullTank: true},
	}}

	// Without fuel_logging.manage the import can't switch fuel logging on.
	noSwitch := roleUser(t, e, adm, "NoSwitch", without(auth.PermFuelLoggingManage))
	if code := noSwitch.errorCode(http.MethodPost, vpath+"/import/preview", req, http.StatusConflict); code != "fuel.logging_off" {
		t.Fatalf("preview without fuel_logging.manage %q", code)
	}
	if code := noSwitch.errorCode(http.MethodPost, vpath+"/import", req, http.StatusConflict); code != "fuel.logging_off" {
		t.Fatalf("commit without fuel_logging.manage %q", code)
	}
	// Without fuel.write fill-ups are forbidden.
	noWrite := roleUser(t, e, adm, "NoFuelWrite", without(auth.PermFuelWrite))
	if code := noWrite.errorCode(http.MethodPost, vpath+"/import/preview", req, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("preview without fuel.write %q", code)
	}
	if code := noWrite.errorCode(http.MethodPost, vpath+"/import", req, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("commit without fuel.write %q", code)
	}
	// A service-only batch doesn't care about fuel logging.
	key := "engine_oil"
	var services importer.BatchImportPreview
	noSwitch.call(http.MethodPost, vpath+"/import/preview", importer.BatchImportRequest{
		Services: []importer.BatchServiceInput{{ServiceDate: "2026-10-01", CategoryKey: &key}},
	}, http.StatusOK, &services)
	if services.ValidCounts.ServiceLogs != 1 || services.ValidCounts.FillUps != 0 || services.FuelLoggingWillEnable {
		t.Fatalf("service-only preview %+v", services)
	}

	// The admin's import switches it on.
	var preview importer.BatchImportPreview
	adm.call(http.MethodPost, vpath+"/import/preview", req, http.StatusOK, &preview)
	if !preview.FuelLoggingWillEnable || preview.ValidCounts.FillUps != 1 {
		t.Fatalf("preview %+v", preview)
	}
	var got vehicleResp
	adm.call(http.MethodGet, vpath, nil, http.StatusOK, &got)
	if got.Vehicle.FuelLogging {
		t.Fatal("preview switched fuel logging on")
	}
	var res importer.ImportResult
	adm.call(http.MethodPost, vpath+"/import", req, http.StatusCreated, &res)
	if !res.FuelLoggingEnabled || res.Created.FillUps != 1 {
		t.Fatalf("result %+v", res)
	}
	adm.call(http.MethodGet, vpath, nil, http.StatusOK, &got)
	if !got.Vehicle.FuelLogging {
		t.Fatal("fuel logging still off")
	}
	// Now it is on, the user without fuel_logging.manage may import fill-ups.
	noSwitch.call(http.MethodPost, vpath+"/import", importer.BatchImportRequest{FillUps: []importer.BatchFillUpInput{
		{FillDate: "2026-10-02", VolumeMl: 10000, FullTank: true},
	}}, http.StatusCreated, &res)
	if res.FuelLoggingEnabled || res.Created.FillUps != 1 {
		t.Fatalf("second result %+v", res)
	}
}

// torq JSON carries the fill-ups and the fuel logging switch (#217).
func TestTorqJSONFillUps(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := fuelVehicle(t, adm, 10000)
	vpath := "/vehicles/" + itoa(v.ID)
	adm.call(http.MethodPost, vpath+"/fill-ups", map[string]any{
		"fill_date": "2026-09-15", "odometer_km": 11000, "volume_ml": 30000, "total_cost_cents": 5400,
		"full_tank": false, "missed_previous": true,
	}, http.StatusCreated, nil)
	adm.call(http.MethodPost, vpath+"/fill-ups", map[string]any{
		"fill_date": "2026-09-01", "odometer_km": 10500, "volume_ml": 40000, "price_per_l_cents": 179.9, "notes": "Aral",
	}, http.StatusCreated, nil)

	exportOf := func(c *client, query string) map[string]any {
		t.Helper()
		rec := c.do(http.MethodGet, vpath+"/history?download=0"+query, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("export status %d: %s", rec.Code, rec.Body)
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	typed := func(doc map[string]any) reports.History {
		t.Helper()
		raw, _ := json.Marshal(doc)
		var h reports.History
		if err := json.Unmarshal(raw, &h); err != nil {
			t.Fatal(err)
		}
		return h
	}

	// The admin's export has both fill-ups, oldest first, with costs and notes.
	exported := exportOf(adm, "")
	h := typed(exported)
	if !h.Vehicle.FuelLogging || len(h.FillUps) != 2 {
		t.Fatalf("export fuel_logging %v, fill-ups %+v", h.Vehicle.FuelLogging, h.FillUps)
	}
	first, second := h.FillUps[0], h.FillUps[1]
	if first.Date != "2026-09-01" || first.OdometerKm == nil || *first.OdometerKm != 10500 || first.VolumeMl != 40000 ||
		first.PricePerLCents == nil || *first.PricePerLCents != 179.9 || first.TotalCostCents == nil || *first.TotalCostCents != 7196 ||
		!first.FullTank || first.MissedPrevious || first.Notes != "Aral" {
		t.Fatalf("first exported fill-up %+v", first)
	}
	if second.Date != "2026-09-15" || second.FullTank || !second.MissedPrevious || second.TotalCostCents == nil || *second.TotalCostCents != 5400 {
		t.Fatalf("second exported fill-up %+v", second)
	}
	// Without costs and notes they are stripped.
	if bare := typed(exportOf(adm, "&include_costs=0&include_notes=0")).FillUps; len(bare) != 2 ||
		bare[0].PricePerLCents != nil || bare[0].TotalCostCents != nil || bare[0].Notes != "" || bare[0].VolumeMl != 40000 {
		t.Fatalf("fill-ups without costs and notes %+v", bare)
	}
	// A role without fuel.view gets none.
	noView := roleUser(t, e, adm, "NoFuelView", without(auth.PermFuelView))
	if _, ok := exportOf(noView, "")["fill_ups"]; ok {
		t.Fatal("export without fuel.view has fill-ups")
	}

	// Round trip: the new vehicle gets the fill-ups and fuel logging.
	var preview importer.TorqImportPreview
	adm.call(http.MethodPost, "/import/torq/preview", exported, http.StatusOK, &preview)
	if preview.Counts.FillUps != 2 || slices.Contains(preview.Warnings, importer.WarnFuelLoggingNotRestored) {
		t.Fatalf("preview %+v", preview)
	}
	var res importer.ImportResult
	adm.call(http.MethodPost, "/import/torq", exported, http.StatusCreated, &res)
	if res.Created.FillUps != 2 || res.FuelLoggingEnabled {
		t.Fatalf("result %+v", res)
	}
	npath := "/vehicles/" + itoa(res.VehicleID)
	var got vehicleResp
	adm.call(http.MethodGet, npath, nil, http.StatusOK, &got)
	if !got.Vehicle.FuelLogging {
		t.Fatal("imported vehicle has fuel logging off")
	}
	var list fillUpListResp
	adm.call(http.MethodGet, npath+"/fill-ups", nil, http.StatusOK, &list)
	if len(list.Items) != 2 {
		t.Fatalf("imported fill-ups %+v", list.Items)
	}
	newer, older := list.Items[0], list.Items[1]
	if older.FillDate != "2026-09-01" || older.OdometerKm == nil || *older.OdometerKm != 10500 || older.VolumeMl != 40000 ||
		older.PricePerLCents == nil || *older.PricePerLCents != 179.9 || older.TotalCostCents == nil || *older.TotalCostCents != 7196 ||
		!older.FullTank || older.MissedPrevious || older.Notes != "Aral" {
		t.Fatalf("imported older fill-up %+v", older)
	}
	if newer.FillDate != "2026-09-15" || newer.PricePerLCents == nil || *newer.PricePerLCents != 180 || newer.TotalCostCents == nil ||
		*newer.TotalCostCents != 5400 || newer.FullTank || !newer.MissedPrevious {
		t.Fatalf("imported newer fill-up %+v", newer)
	}
	var readings listResponse[readingJSON]
	adm.call(http.MethodGet, npath+"/odometer-readings", nil, http.StatusOK, &readings)
	linked := 0
	for _, r := range readings.Items {
		if r.Source == "fuel_fill_up" && r.FuelFillUpID != nil && (*r.FuelFillUpID == newer.ID && r.OdometerKm == 11000 || *r.FuelFillUpID == older.ID && r.OdometerKm == 10500) {
			linked++
		}
	}
	if linked != 2 {
		t.Fatalf("fill-up readings %+v", readings.Items)
	}

	// A price-only fill-up gets its total derived; invalid ones are rejected.
	priceOnly := typed(exported)
	priceOnly.FillUps = priceOnly.FillUps[:1]
	priceOnly.FillUps[0].TotalCostCents = nil
	adm.call(http.MethodPost, "/import/torq", priceOnly, http.StatusCreated, &res)
	adm.call(http.MethodGet, "/vehicles/"+itoa(res.VehicleID)+"/fill-ups", nil, http.StatusOK, &list)
	if len(list.Items) != 1 || list.Items[0].TotalCostCents == nil || *list.Items[0].TotalCostCents != 7196 {
		t.Fatalf("price-only fill-up %+v", list.Items)
	}
	priceOnly.FillUps[0].VolumeMl = 0
	var bad validationResp
	adm.call(http.MethodPost, "/import/torq/preview", priceOnly, http.StatusUnprocessableEntity, &bad)
	if bad.Error.Fields["fill_ups.0.volume_ml"] != "validation.positive" {
		t.Fatalf("invalid fill-up %+v", bad.Error)
	}

	// Without fuel_logging.manage the fill-ups arrive, logging stays off.
	noSwitch := roleUser(t, e, adm, "NoFuelSwitch", without(auth.PermFuelLoggingManage))
	noSwitch.call(http.MethodPost, "/import/torq/preview", exported, http.StatusOK, &preview)
	if preview.Counts.FillUps != 2 || !slices.Contains(preview.Warnings, importer.WarnFuelLoggingNotRestored) {
		t.Fatalf("preview without fuel_logging.manage %+v", preview)
	}
	noSwitch.call(http.MethodPost, "/import/torq", exported, http.StatusCreated, &res)
	if res.Created.FillUps != 2 {
		t.Fatalf("result without fuel_logging.manage %+v", res)
	}
	adm.call(http.MethodGet, "/vehicles/"+itoa(res.VehicleID), nil, http.StatusOK, &got)
	if got.Vehicle.FuelLogging {
		t.Fatal("fuel logging switched on without fuel_logging.manage")
	}

	// Without fuel.write a document with fill-ups is forbidden.
	noWrite := roleUser(t, e, adm, "NoFuelWrite", without(auth.PermFuelWrite))
	if code := noWrite.errorCode(http.MethodPost, "/import/torq/preview", exported, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("preview without fuel.write %q", code)
	}
	if code := noWrite.errorCode(http.MethodPost, "/import/torq", exported, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("commit without fuel.write %q", code)
	}

	// An older document without fill_ups or fuel_logging still imports.
	delete(exported, "fill_ups")
	delete(exported["vehicle"].(map[string]any), "fuel_logging")
	noWrite.call(http.MethodPost, "/import/torq/preview", exported, http.StatusOK, &preview)
	if preview.Counts.FillUps != 0 || len(preview.Warnings) != 0 {
		t.Fatalf("old document preview %+v", preview)
	}
	noWrite.call(http.MethodPost, "/import/torq", exported, http.StatusCreated, &res)
	adm.call(http.MethodGet, "/vehicles/"+itoa(res.VehicleID), nil, http.StatusOK, &got)
	if res.Created.FillUps != 0 || got.Vehicle.FuelLogging {
		t.Fatalf("old document result %+v, fuel logging %v", res, got.Vehicle.FuelLogging)
	}
}
