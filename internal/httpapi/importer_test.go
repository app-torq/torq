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
