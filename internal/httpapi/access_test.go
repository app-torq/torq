package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/auth"
)

// garageFixture is one vehicle with a record of every kind.
type garageFixture struct {
	vehicle, meter, entry, entryFile, log, logFile, reminder, repair, part, workLog, repairFile int64
	accessory, accessoryFile                                                                    int64
	tyreSet, tyreSwap, tyreTread                                                                int64
	// fillUp is a fuel fill-up; fuel logging is on for the vehicle.
	fillUp int64
	// conditionReport is a condition report with finding in its brakes area (#186).
	conditionReport, finding int64
	// damageMark is a damage map mark linked to finding (#187).
	damageMark int64
	// inspectionType has inspection with defect; inspections are on (#186).
	inspectionType, inspection, defect int64
	// odoReading and hourReading are the initial readings (#80).
	odoReading, hourReading int64
	// sharee is a user the vehicle can be shared with (set by accessUsers).
	sharee int64
	// libraryDoc is an indexed reference library document of the vehicle.
	libraryDoc int64
	// libraryBookmark is a bookmark on libraryDoc.
	libraryBookmark int64
}

// buildVehicle creates a vehicle whose records all carry name, so tests can
// look for it in responses.
func buildVehicle(t *testing.T, c *client, name string, category int64) garageFixture {
	t.Helper()
	var f garageFixture
	var v vehicleResp
	c.call(http.MethodPost, "/vehicles", map[string]any{
		"make": name, "model": name + " model", "current_odometer_km": 1000, "license_plate": name + "-PLATE", "vin": name[:1] + "VWZZZ1KZAW123456",
	}, http.StatusCreated, &v)
	f.vehicle = v.Vehicle.ID
	base := "/vehicles/" + itoa(f.vehicle)

	var meter struct {
		HourMeter hourMeterJSON `json:"hour_meter"`
	}
	c.call(http.MethodPost, base+"/hour-meters", map[string]any{"name": name + " meter", "hours": 10}, http.StatusCreated, &meter)
	f.meter = meter.HourMeter.ID
	initial := func(path string) int64 {
		var rs listResponse[struct {
			ID     int64  `json:"id"`
			Source string `json:"source"`
		}]
		c.call(http.MethodGet, path, nil, http.StatusOK, &rs)
		for _, r := range rs.Items {
			if r.Source == "initial" {
				return r.ID
			}
		}
		t.Fatalf("no initial reading in %s", path)
		return 0
	}
	f.odoReading = initial(base + "/odometer-readings")
	f.hourReading = initial("/hour-meters/" + itoa(f.meter) + "/readings")

	var entry struct {
		Entry specEntryJSON `json:"entry"`
	}
	c.call(http.MethodPost, base+"/spec-entries", map[string]any{"label": name + " label", "value": "1"}, http.StatusCreated, &entry)
	f.entry = entry.Entry.ID

	var log struct {
		ServiceLog serviceLogJSON `json:"service_log"`
	}
	c.call(http.MethodPost, "/service-logs", map[string]any{
		"vehicle_id": f.vehicle, "service_date": "2026-10-01", "odometer_km": 1000, "notes": name + " notes",
		"items": []map[string]any{{"category_id": category, "brand": name + " brand", "cost_cents": 43219}},
	}, http.StatusCreated, &log)
	f.log = log.ServiceLog.ID

	var rem struct {
		Reminder reminderJSON `json:"reminder"`
	}
	c.call(http.MethodPost, "/reminders", map[string]any{"vehicle_id": f.vehicle, "service_category_id": category, "interval_km": 500}, http.StatusCreated, &rem)
	f.reminder = rem.Reminder.ID

	var rep repairResp
	c.call(http.MethodPost, "/repairs", map[string]any{
		"vehicle_id": f.vehicle, "title": name + " project", "tags": []string{name + "-tag"}, "procedure_notes": name + " procedure",
	}, http.StatusCreated, &rep)
	f.repair = rep.Repair.ID
	var part struct {
		Part partJSON `json:"part"`
	}
	c.call(http.MethodPost, "/repairs/"+itoa(f.repair)+"/parts", map[string]any{"name": name + " part", "unit_cost_cents": 77713}, http.StatusCreated, &part)
	f.part = part.Part.ID

	var wl struct {
		Entry workLogEntryJSON `json:"entry"`
	}
	c.call(http.MethodPost, "/repairs/"+itoa(f.repair)+"/work-log", map[string]any{"logged_on": "2026-10-01", "note": name + " work log", "duration_minutes": 30}, http.StatusCreated, &wl)
	f.workLog = wl.Entry.ID

	var acc struct {
		Accessory accessoryJSON `json:"accessory"`
	}
	c.call(http.MethodPost, base+"/accessories", map[string]any{
		"name": name + " tow bar", "installed_on": "2026-09-01", "part_cost_cents": 45000, "notes": name + " accessory notes",
	}, http.StatusCreated, &acc)
	f.accessory = acc.Accessory.ID

	var ts struct {
		TyreSet tyreSetJSON `json:"tyre_set"`
	}
	c.call(http.MethodPost, base+"/tyre-sets", map[string]any{
		"name": name + " summer tyres", "season": "summer", "purchase_cost_cents": 43219, "notes": name + " notes",
	}, http.StatusCreated, &ts)
	f.tyreSet = ts.TyreSet.ID

	var sw struct {
		TyreSwap tyreSwapJSON `json:"tyre_swap"`
	}
	c.call(http.MethodPost, base+"/tyre-swaps", map[string]any{
		"mounted_set_id": f.tyreSet, "swapped_on": "2026-09-01", "odometer_km": 1000, "notes": name + " notes",
	}, http.StatusCreated, &sw)
	f.tyreSwap = sw.TyreSwap.ID

	var tm struct {
		Measurement tyreTreadJSON `json:"measurement"`
	}
	c.call(http.MethodPost, "/tyre-sets/"+itoa(f.tyreSet)+"/tread", map[string]any{
		"measured_on": "2026-09-01", "front_left_mm": 6.5, "notes": name + " notes",
	}, http.StatusCreated, &tm)
	f.tyreTread = tm.Measurement.ID

	c.call(http.MethodPut, base+"/fuel-logging", map[string]any{"enabled": true}, http.StatusOK, nil)
	var fu struct {
		FillUp fillUpJSON `json:"fill_up"`
	}
	c.call(http.MethodPost, base+"/fill-ups", map[string]any{
		"fill_date": "2026-10-01", "odometer_km": 1000, "volume_ml": 40000, "total_cost_cents": 43219, "notes": name + " notes",
	}, http.StatusCreated, &fu)
	f.fillUp = fu.FillUp.ID

	var cr struct {
		ConditionReport conditionReportJSON `json:"condition_report"`
	}
	c.call(http.MethodPost, base+"/condition-reports", map[string]any{
		"report_date": "2026-10-01", "odometer_km": 1000, "notes": name + " notes", "areas": []map[string]any{{"area": "brakes", "rating": "fair"}},
	}, http.StatusCreated, &cr)
	f.conditionReport = cr.ConditionReport.ID
	var fd struct {
		Finding conditionFindingJSON `json:"finding"`
	}
	c.call(http.MethodPost, "/condition-reports/"+itoa(f.conditionReport)+"/areas/brakes/findings", map[string]any{"description": name + " pads worn"}, http.StatusCreated, &fd)
	f.finding = fd.Finding.ID
	var dm damageMarkJSON
	c.call(http.MethodPost, base+"/damage-marks", map[string]any{
		"view": "left", "x": 0.4, "y": 0.6, "kind": "rust", "note": name + " sill", "finding_id": f.finding,
	}, http.StatusCreated, markInto(&dm))
	f.damageMark = dm.ID

	c.call(http.MethodPut, base+"/inspection-tracking", map[string]any{"enabled": true}, http.StatusOK, nil)
	var it struct {
		InspectionType inspectionTypeJSON `json:"inspection_type"`
	}
	c.call(http.MethodPost, base+"/inspection-types", map[string]any{"name": name + " HU", "interval_months": 24}, http.StatusCreated, &it)
	f.inspectionType = it.InspectionType.ID
	var insp struct {
		Inspection inspectionJSON `json:"inspection"`
	}
	c.call(http.MethodPost, base+"/inspections", map[string]any{
		"inspection_type_id": f.inspectionType, "inspection_date": "2026-10-01", "odometer_km": 1000, "result": "passed_with_defects",
		"notes": name + " notes", "defects": []map[string]any{{"description": name + " horn"}},
	}, http.StatusCreated, &insp)
	f.inspection, f.defect = insp.Inspection.ID, insp.Inspection.Defects[0].ID

	c.call(http.MethodPut, base+"/share", map[string]any{}, http.StatusCreated, nil)

	upload := func(path string) int64 {
		rec := c.upload(path, name+".pdf", testPDF, "")
		if rec.Code != http.StatusCreated {
			t.Fatalf("upload %s: %d %s", path, rec.Code, rec.Body)
		}
		var out struct {
			Attachment attachmentJSON `json:"attachment"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.Attachment.ID
	}
	f.logFile = upload("/service-logs/" + itoa(f.log) + "/attachments")
	f.repairFile = upload("/repairs/" + itoa(f.repair) + "/attachments")
	f.entryFile = upload("/spec-entries/" + itoa(f.entry) + "/attachments")
	f.accessoryFile = upload("/accessories/" + itoa(f.accessory) + "/attachments")

	rec := c.uploadFields("/library/documents", name+" manual.pdf", testPDF, map[string]string{"title": name + " manual", "vehicle_id": itoa(f.vehicle)})
	if rec.Code != http.StatusCreated {
		t.Fatalf("library upload: %d %s", rec.Code, rec.Body)
	}
	var doc libraryDocResp
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	f.libraryDoc = doc.ID
	c.e.indexLibrary(name + " torque table")
	var bm struct {
		Bookmark libraryBookmarkJSON `json:"bookmark"`
	}
	c.call(http.MethodPost, "/library/documents/"+itoa(f.libraryDoc)+"/bookmarks", map[string]any{"page": 1, "label": name + " table"}, http.StatusCreated, &bm)
	f.libraryBookmark = bm.Bookmark.ID
	return f
}

// accessRoute is how the route walk calls one route about fixture f.
type accessRoute struct {
	pattern string
	path    func(f garageFixture) string
	body    func(f garageFixture) any
	// list marks member routes whose responses must contain nothing of a
	// hidden vehicle; other member routes are the caller's own account.
	list bool
	// form, when set, sends a multipart upload of testPDF with these fields
	// instead of a JSON body.
	form func(f garageFixture) map[string]string
}

// send calls the route as c with fixture f's path and body.
func (r accessRoute) send(c *client, f garageFixture) *httptest.ResponseRecorder {
	method, _, _ := strings.Cut(r.pattern, " ")
	if r.form != nil {
		return c.uploadFields(r.path(f), "upload.pdf", testPDF, r.form(f))
	}
	var body any
	if r.body != nil {
		body = r.body(f)
	}
	return c.do(method, r.path(f), body)
}

func id(base string, field func(f garageFixture) int64, suffix string) func(f garageFixture) string {
	return func(f garageFixture) string { return base + itoa(field(f)) + suffix }
}

func fixed(path string) func(garageFixture) string { return func(garageFixture) string { return path } }

var (
	vehicleOf   = func(f garageFixture) int64 { return f.vehicle }
	meterOf     = func(f garageFixture) int64 { return f.meter }
	entryOf     = func(f garageFixture) int64 { return f.entry }
	logOf       = func(f garageFixture) int64 { return f.log }
	reminderOf  = func(f garageFixture) int64 { return f.reminder }
	repairOf    = func(f garageFixture) int64 { return f.repair }
	partOf      = func(f garageFixture) int64 { return f.part }
	workLogOf   = func(f garageFixture) int64 { return f.workLog }
	logFileOf   = func(f garageFixture) int64 { return f.logFile }
	accOf       = func(f garageFixture) int64 { return f.accessory }
	tyreSetOf   = func(f garageFixture) int64 { return f.tyreSet }
	tyreSwapOf  = func(f garageFixture) int64 { return f.tyreSwap }
	tyreTreadOf = func(f garageFixture) int64 { return f.tyreTread }
	fillUpOf    = func(f garageFixture) int64 { return f.fillUp }
	condRepOf   = func(f garageFixture) int64 { return f.conditionReport }
	findingOf   = func(f garageFixture) int64 { return f.finding }
	markOf      = func(f garageFixture) int64 { return f.damageMark }
	inspTypeOf  = func(f garageFixture) int64 { return f.inspectionType }
	inspOf      = func(f garageFixture) int64 { return f.inspection }
	defectOf    = func(f garageFixture) int64 { return f.defect }
	libraryOf   = func(f garageFixture) int64 { return f.libraryDoc }
	bookmarkOf  = func(f garageFixture) int64 { return f.libraryBookmark }
)

func odoReadingPath(f garageFixture) string {
	return "/vehicles/" + itoa(f.vehicle) + "/odometer-readings/" + itoa(f.odoReading)
}

func hourReadingPath(f garageFixture) string {
	return "/hour-meters/" + itoa(f.meter) + "/readings/" + itoa(f.hourReading)
}

// accessRoutes lists every API route. Routes about a vehicle's data run in
// this order against the editable vehicle, so deletes come last, children
// before their parents.
var accessRoutes = []accessRoute{
	{pattern: "GET /instance"}, {pattern: "GET /instance/logo"}, {pattern: "GET /shared/{token}"}, {pattern: "GET /shared/{token}/pdf"}, {pattern: "GET /shared/{token}/photo"},
	{pattern: "GET /setup/status"}, {pattern: "POST /setup"}, {pattern: "POST /auth/login"},
	{pattern: "POST /auth/logout"}, {pattern: "GET /auth/me"}, {pattern: "POST /auth/password"},
	{pattern: "PATCH /me/preferences"}, {pattern: "GET /me/sessions"}, {pattern: "DELETE /me/sessions/{id}"},
	{pattern: "DELETE /me/sessions"}, {pattern: "POST /me/device-link"}, {pattern: "POST /auth/device-link/claim"},
	{pattern: "GET /me/api-tokens"}, {pattern: "POST /me/api-tokens"}, {pattern: "DELETE /me/api-tokens/{id}"},
	{pattern: "GET /me/webdav"}, {pattern: "PUT /me/webdav"}, {pattern: "DELETE /me/webdav"},
	{pattern: "GET /me/email"}, {pattern: "PUT /me/email"}, {pattern: "POST /me/email/test"}, {pattern: "POST /me/email/confirmation"},
	{pattern: "POST /auth/password-reset"}, {pattern: "POST /auth/password-reset/complete"}, {pattern: "POST /auth/email/confirm"},
	{pattern: "POST /auth/invitation"}, {pattern: "POST /auth/invitation/username"}, {pattern: "POST /auth/invitation/accept"},
	{pattern: "POST /auth/mfa"}, {pattern: "POST /auth/mfa/passkey-options"}, {pattern: "POST /auth/passkey/options"},
	{pattern: "POST /auth/passkey"}, {pattern: "GET /me/mfa"}, {pattern: "POST /me/totp"}, {pattern: "DELETE /me/totp"},
	{pattern: "POST /me/totp/confirm"}, {pattern: "POST /me/recovery-codes"}, {pattern: "POST /me/passkeys/options"},
	{pattern: "POST /me/passkeys"}, {pattern: "PATCH /me/passkeys/{id}"}, {pattern: "DELETE /me/passkeys/{id}"},
	{pattern: "DELETE /users/{id}/mfa"}, {pattern: "DELETE /users/{id}/oidc"},
	{pattern: "POST /auth/oidc/start"}, {pattern: "GET /auth/oidc/callback"}, {pattern: "DELETE /me/oidc"},
	{pattern: "GET /users"}, {pattern: "POST /users"}, {pattern: "PATCH /users/{id}"}, {pattern: "POST /users/{id}/password"},
	{pattern: "POST /users/invitations"}, {pattern: "POST /users/{id}/invitation"}, {pattern: "DELETE /users/{id}/invitation"},
	{pattern: "DELETE /users/{id}"}, {pattern: "GET /users/{id}/vehicle-access"}, {pattern: "PUT /users/{id}/vehicle-access"},
	{pattern: "GET /roles"}, {pattern: "POST /roles"}, {pattern: "PATCH /roles/{id}"}, {pattern: "DELETE /roles/{id}"},
	{pattern: "GET /catalog/kba"}, {pattern: "GET /catalog/makes"}, {pattern: "GET /catalog/models"},
	{pattern: "GET /catalog/generations"}, {pattern: "GET /catalog/engines"}, {pattern: "GET /catalog/meta"},
	{pattern: "POST /catalog/update"},
	{pattern: "GET /vehicles", path: fixed("/vehicles?archived=all"), list: true},
	{pattern: "POST /vehicles"},
	{pattern: "GET /vehicles/{id}", path: id("/vehicles/", vehicleOf, "")},
	{pattern: "PATCH /vehicles/{id}", path: id("/vehicles/", vehicleOf, ""), body: func(garageFixture) any { return map[string]any{"chassis_code": "X"} }},
	{pattern: "POST /vehicles/{id}/archive", path: id("/vehicles/", vehicleOf, "/archive")},
	{pattern: "POST /vehicles/{id}/unarchive", path: id("/vehicles/", vehicleOf, "/unarchive")},
	{pattern: "PUT /vehicles/{id}/sale", path: id("/vehicles/", vehicleOf, "/sale"), body: func(garageFixture) any { return map[string]any{"sold_on": "2026-10-01", "odometer_km": 1200} }},
	{pattern: "POST /vehicles/{id}/odometer", path: id("/vehicles/", vehicleOf, "/odometer"), body: func(garageFixture) any { return map[string]any{"odometer_km": 1200} }},
	{pattern: "GET /vehicles/{id}/odometer-readings", path: id("/vehicles/", vehicleOf, "/odometer-readings")},
	{pattern: "POST /vehicles/{id}/hour-meters", path: id("/vehicles/", vehicleOf, "/hour-meters"), body: func(garageFixture) any { return map[string]any{"name": "Second", "hours": 1} }},
	{pattern: "PATCH /hour-meters/{id}", path: id("/hour-meters/", meterOf, ""), body: func(garageFixture) any { return map[string]any{"name": "Renamed"} }},
	{pattern: "POST /hour-meters/{id}/readings", path: id("/hour-meters/", meterOf, "/readings"), body: func(garageFixture) any { return map[string]any{"hours": 12} }},
	{pattern: "GET /hour-meters/{id}/readings", path: id("/hour-meters/", meterOf, "/readings")},
	{pattern: "PATCH /vehicles/{id}/odometer-readings/{reading_id}", path: odoReadingPath, body: func(garageFixture) any { return map[string]any{"odometer_km": 1001} }},
	{pattern: "DELETE /vehicles/{id}/odometer-readings/{reading_id}", path: odoReadingPath},
	{pattern: "PATCH /hour-meters/{id}/readings/{reading_id}", path: hourReadingPath, body: func(garageFixture) any { return map[string]any{"hours": 11} }},
	{pattern: "DELETE /hour-meters/{id}/readings/{reading_id}", path: hourReadingPath},
	{pattern: "GET /vehicles/{id}/access", path: id("/vehicles/", vehicleOf, "/access")},
	{pattern: "GET /vehicles/{id}/shared-with", path: id("/vehicles/", vehicleOf, "/shared-with")},
	{pattern: "PUT /vehicles/{id}/shared-with", path: id("/vehicles/", vehicleOf, "/shared-with"), body: func(garageFixture) any { return map[string]any{"username": "sharee", "level": "view"} }},
	{pattern: "GET /vehicles/{id}/share", path: id("/vehicles/", vehicleOf, "/share")},
	{pattern: "PUT /vehicles/{id}/share", path: id("/vehicles/", vehicleOf, "/share"), body: func(garageFixture) any { return map[string]any{"include_costs": true} }},
	{pattern: "POST /vehicles/{id}/share/renew", path: id("/vehicles/", vehicleOf, "/share/renew")},
	{pattern: "GET /vehicles/{id}/specs", path: id("/vehicles/", vehicleOf, "/specs")},
	{pattern: "PUT /vehicles/{id}/specs", path: id("/vehicles/", vehicleOf, "/specs"), body: func(garageFixture) any { return map[string]any{"engine_oil_spec": "VW 504 00"} }},
	{pattern: "POST /vehicles/{id}/autofill-specs", path: id("/vehicles/", vehicleOf, "/autofill-specs")},
	{pattern: "POST /vehicles/{id}/spec-entries", path: id("/vehicles/", vehicleOf, "/spec-entries"), body: func(garageFixture) any { return map[string]any{"label": "Wipers", "value": "600 mm"} }},
	{pattern: "PUT /vehicles/{id}/spec-entries/order", path: id("/vehicles/", vehicleOf, "/spec-entries/order"), body: func(f garageFixture) any { return map[string]any{"ids": []int64{f.entry}} }},
	{pattern: "PATCH /spec-entries/{id}", path: id("/spec-entries/", entryOf, ""), body: func(garageFixture) any { return map[string]any{"value": "2"} }},
	{pattern: "GET /service-categories"},
	{pattern: "POST /service-categories"}, {pattern: "PATCH /service-categories/{id}"},
	{pattern: "POST /service-categories/{id}/archive"}, {pattern: "POST /service-categories/{id}/unarchive"},
	{pattern: "DELETE /service-categories/{id}"},
	{pattern: "GET /service-logs", path: fixed("/service-logs"), list: true},
	{pattern: "POST /service-logs", path: fixed("/service-logs"), body: func(f garageFixture) any {
		return map[string]any{"vehicle_id": f.vehicle, "service_date": "2026-10-02", "odometer_km": 1300, "items": []any{}}
	}},
	{pattern: "GET /vehicles/{id}/service-item-defaults", path: id("/vehicles/", vehicleOf, "/service-item-defaults")},
	{pattern: "GET /service-logs/{id}", path: id("/service-logs/", logOf, "")},
	{pattern: "PUT /service-logs/{id}", path: id("/service-logs/", logOf, ""), body: func(f garageFixture) any {
		return map[string]any{"vehicle_id": f.vehicle, "service_date": "2026-10-01", "odometer_km": 1000, "items": []any{}}
	}},
	{pattern: "GET /reminders", path: fixed("/reminders"), list: true},
	{pattern: "POST /reminders", path: fixed("/reminders"), body: func(f garageFixture) any {
		return map[string]any{"vehicle_id": f.vehicle, "title": "Chain", "interval_km": 800}
	}},
	{pattern: "GET /reminders/{id}", path: id("/reminders/", reminderOf, "")},
	{pattern: "PATCH /reminders/{id}", path: id("/reminders/", reminderOf, ""), body: func(f garageFixture) any {
		return map[string]any{"vehicle_id": f.vehicle, "title": "Chain", "interval_km": 900}
	}},
	{pattern: "POST /reminders/{id}/done", path: id("/reminders/", reminderOf, "/done"), body: func(garageFixture) any { return map[string]any{"done_on": "2026-10-03", "odometer_km": 1300} }},
	{pattern: "POST /reminders/{id}/pause", path: id("/reminders/", reminderOf, "/pause")},
	{pattern: "POST /reminders/{id}/resume", path: id("/reminders/", reminderOf, "/resume")},
	{pattern: "GET /vehicles/{id}/service-plan", path: id("/vehicles/", vehicleOf, "/service-plan")},
	{pattern: "PUT /vehicles/{id}/service-plan", path: id("/vehicles/", vehicleOf, "/service-plan"), body: func(garageFixture) any { return map[string]any{"items": []any{}} }},
	{pattern: "POST /vehicles/{id}/autofill-service-plan", path: id("/vehicles/", vehicleOf, "/autofill-service-plan")},
	{pattern: "POST /vehicles/{id}/service-plan/reminders", path: id("/vehicles/", vehicleOf, "/service-plan/reminders"), body: func(garageFixture) any { return map[string]any{} }},
	{pattern: "GET /dashboard", path: fixed("/dashboard"), list: true},
	{pattern: "GET /search", path: fixed("/search?q=project"), list: true},
	{pattern: "GET /repairs", path: fixed("/repairs?status=planned&status=in_progress&status=waiting_on_parts&status=completed"), list: true},
	{pattern: "POST /repairs", path: fixed("/repairs"), body: func(f garageFixture) any { return map[string]any{"vehicle_id": f.vehicle, "title": "Brakes"} }},
	{pattern: "GET /repairs/{id}", path: id("/repairs/", repairOf, "")},
	{pattern: "PATCH /repairs/{id}", path: id("/repairs/", repairOf, ""), body: func(garageFixture) any { return map[string]any{"symptom": "noise"} }},
	{pattern: "POST /repairs/{id}/status", path: id("/repairs/", repairOf, "/status"), body: func(garageFixture) any { return map[string]any{"status": "in_progress"} }},
	{pattern: "POST /repairs/{id}/parts", path: id("/repairs/", repairOf, "/parts"), body: func(garageFixture) any { return map[string]any{"name": "Pads"} }},
	{pattern: "PUT /repairs/{id}/parts/order", path: id("/repairs/", repairOf, "/parts/order"), body: func(f garageFixture) any { return map[string]any{"ids": []int64{f.part}} }},
	{pattern: "PUT /repairs/{id}/tools", path: id("/repairs/", repairOf, "/tools"), body: func(garageFixture) any { return map[string]any{"tool_ids": []int64{}} }},
	{pattern: "POST /repairs/{id}/work-log", path: id("/repairs/", repairOf, "/work-log"), body: func(garageFixture) any {
		return map[string]any{"logged_on": "2026-10-02", "note": "Replaced seal"}
	}},
	{pattern: "PATCH /repair-parts/{id}", path: id("/repair-parts/", partOf, ""), body: func(garageFixture) any { return map[string]any{"status": "ordered"} }},
	{pattern: "PATCH /repair-work-log/{id}", path: id("/repair-work-log/", workLogOf, ""), body: func(garageFixture) any {
		return map[string]any{"duration_minutes": 45}
	}},
	{pattern: "GET /repair-priorities", path: fixed("/repair-priorities"), list: true},
	{pattern: "POST /repair-priorities"}, {pattern: "PUT /repair-priorities/order"}, {pattern: "PATCH /repair-priorities/{id}"},
	{pattern: "DELETE /repair-priorities/{id}"},
	{pattern: "GET /repair-tags", path: fixed("/repair-tags"), list: true},
	// Tool inventory (#185): garage-wide, no vehicle data.
	{pattern: "GET /tool-storage"}, {pattern: "GET /tool-categories"}, {pattern: "GET /tools"}, {pattern: "GET /tools/{id}"},
	{pattern: "GET /tool-locations/{id}"}, {pattern: "GET /tool-units/{id}"}, {pattern: "GET /tool-compartments/{id}"},
	{pattern: "POST /tool-locations"}, {pattern: "PUT /tool-locations/order"}, {pattern: "PATCH /tool-locations/{id}"},
	{pattern: "DELETE /tool-locations/{id}"}, {pattern: "PUT /tool-locations/{id}/units/order"},
	{pattern: "POST /tool-units"}, {pattern: "PATCH /tool-units/{id}"}, {pattern: "DELETE /tool-units/{id}"},
	{pattern: "POST /tool-compartments"}, {pattern: "PATCH /tool-compartments/{id}"}, {pattern: "DELETE /tool-compartments/{id}"},
	{pattern: "POST /tools"}, {pattern: "PUT /tools/{id}"}, {pattern: "DELETE /tools/{id}"},
	{pattern: "PATCH /repair-tags/{id}"}, {pattern: "DELETE /repair-tags/{id}"},
	{pattern: "POST /service-logs/{id}/attachments", path: id("/service-logs/", logOf, "/attachments")},
	{pattern: "POST /repairs/{id}/attachments", path: id("/repairs/", repairOf, "/attachments")},
	{pattern: "POST /spec-entries/{id}/attachments", path: id("/spec-entries/", entryOf, "/attachments")},
	{pattern: "PUT /vehicles/{id}/avatar", path: id("/vehicles/", vehicleOf, "/avatar")},
	{pattern: "GET /vehicles/{id}/accessories", path: id("/vehicles/", vehicleOf, "/accessories")},
	{pattern: "POST /vehicles/{id}/accessories", path: id("/vehicles/", vehicleOf, "/accessories"), body: func(garageFixture) any {
		return map[string]any{"name": "Roof rack", "installed_on": "2026-09-02"}
	}},
	{pattern: "GET /accessories", path: fixed("/accessories"), list: true},
	{pattern: "GET /accessories/{id}", path: id("/accessories/", accOf, "")},
	{pattern: "PUT /accessories/{id}", path: id("/accessories/", accOf, ""), body: func(garageFixture) any {
		return map[string]any{"name": "Tow bar", "installed_on": "2026-09-01"}
	}},
	{pattern: "POST /accessories/{id}/attachments", path: id("/accessories/", accOf, "/attachments")},
	{pattern: "GET /vehicles/{id}/tyre-sets", path: id("/vehicles/", vehicleOf, "/tyre-sets")},
	{pattern: "POST /vehicles/{id}/tyre-sets", path: id("/vehicles/", vehicleOf, "/tyre-sets"), body: func(garageFixture) any {
		return map[string]any{"name": "Winter set", "season": "winter"}
	}},
	{pattern: "GET /tyre-sets/{id}", path: id("/tyre-sets/", tyreSetOf, "")},
	{pattern: "PUT /tyre-sets/{id}", path: id("/tyre-sets/", tyreSetOf, ""), body: func(garageFixture) any {
		return map[string]any{"name": "Summer set", "season": "summer"}
	}},
	{pattern: "GET /vehicles/{id}/spare-wheel", path: id("/vehicles/", vehicleOf, "/spare-wheel")},
	{pattern: "PUT /vehicles/{id}/spare-wheel", path: id("/vehicles/", vehicleOf, "/spare-wheel"), body: func(garageFixture) any {
		return map[string]any{"kind": "space_saver", "max_speed_kmh": 80}
	}},
	{pattern: "GET /vehicles/{id}/tyre-swaps", path: id("/vehicles/", vehicleOf, "/tyre-swaps")},
	{pattern: "POST /vehicles/{id}/tyre-swaps", path: id("/vehicles/", vehicleOf, "/tyre-swaps"), body: func(f garageFixture) any {
		return map[string]any{"unmounted_set_id": f.tyreSet, "swapped_on": "2026-10-02"}
	}},
	{pattern: "PUT /tyre-swaps/{id}", path: id("/tyre-swaps/", tyreSwapOf, ""), body: func(f garageFixture) any {
		return map[string]any{"mounted_set_id": f.tyreSet, "swapped_on": "2026-09-01"}
	}},
	{pattern: "POST /tyre-sets/{id}/attachments", path: id("/tyre-sets/", tyreSetOf, "/attachments")},
	{pattern: "GET /tyre-sets/{id}/tread", path: id("/tyre-sets/", tyreSetOf, "/tread")},
	{pattern: "POST /tyre-sets/{id}/tread", path: id("/tyre-sets/", tyreSetOf, "/tread"), body: func(garageFixture) any {
		return map[string]any{"measured_on": "2026-10-02", "front_left_mm": 6.0}
	}},
	{pattern: "PUT /tyre-tread/{id}", path: id("/tyre-tread/", tyreTreadOf, ""), body: func(garageFixture) any {
		return map[string]any{"measured_on": "2026-09-01", "front_left_mm": 7.0}
	}},
	{pattern: "PUT /vehicles/{id}/fuel-logging", path: id("/vehicles/", vehicleOf, "/fuel-logging"), body: func(garageFixture) any { return map[string]any{"enabled": true} }},
	{pattern: "GET /vehicles/{id}/fill-ups", path: id("/vehicles/", vehicleOf, "/fill-ups")},
	{pattern: "POST /vehicles/{id}/fill-ups", path: id("/vehicles/", vehicleOf, "/fill-ups"), body: func(garageFixture) any {
		return map[string]any{"fill_date": "2026-10-02", "volume_ml": 30000}
	}},
	{pattern: "GET /fill-ups/{id}", path: id("/fill-ups/", fillUpOf, "")},
	{pattern: "PUT /fill-ups/{id}", path: id("/fill-ups/", fillUpOf, ""), body: func(garageFixture) any {
		return map[string]any{"fill_date": "2026-10-01", "odometer_km": 1000, "volume_ml": 41000}
	}},
	{pattern: "GET /vehicles/{id}/condition-reports", path: id("/vehicles/", vehicleOf, "/condition-reports")},
	{pattern: "POST /vehicles/{id}/condition-reports", path: id("/vehicles/", vehicleOf, "/condition-reports"), body: func(garageFixture) any {
		return map[string]any{"report_date": "2026-10-02"}
	}},
	{pattern: "GET /condition-reports/{id}", path: id("/condition-reports/", condRepOf, "")},
	{pattern: "PUT /condition-reports/{id}", path: id("/condition-reports/", condRepOf, ""), body: func(garageFixture) any {
		return map[string]any{"report_date": "2026-10-01", "odometer_km": 1000}
	}},
	{pattern: "POST /condition-reports/{id}/areas/{area}/attachments", path: id("/condition-reports/", condRepOf, "/areas/brakes/attachments"), form: func(garageFixture) map[string]string { return nil }},
	{pattern: "POST /condition-reports/{id}/areas/{area}/findings", path: id("/condition-reports/", condRepOf, "/areas/leaks/findings"), body: func(garageFixture) any {
		return map[string]any{"description": "Damp gearbox"}
	}},
	{pattern: "PUT /condition-findings/{id}", path: id("/condition-findings/", findingOf, ""), body: func(garageFixture) any {
		return map[string]any{"description": "Pads worn", "fixed": false}
	}},
	{pattern: "POST /condition-findings/{id}/attachments", path: id("/condition-findings/", findingOf, "/attachments"), form: func(garageFixture) map[string]string { return nil }},
	{pattern: "POST /condition-findings/{id}/repair", path: id("/condition-findings/", findingOf, "/repair")},
	{pattern: "GET /vehicles/{id}/condition-findings", path: id("/vehicles/", vehicleOf, "/condition-findings")},
	{pattern: "GET /vehicles/{id}/damage-marks", path: id("/vehicles/", vehicleOf, "/damage-marks")},
	{pattern: "POST /vehicles/{id}/damage-marks", path: id("/vehicles/", vehicleOf, "/damage-marks"), body: func(garageFixture) any {
		return map[string]any{"view": "top", "x": 0.5, "y": 0.5, "kind": "damage"}
	}},
	{pattern: "GET /damage-marks/{id}", path: id("/damage-marks/", markOf, "")},
	{pattern: "PUT /damage-marks/{id}", path: id("/damage-marks/", markOf, ""), body: func(f garageFixture) any {
		return map[string]any{"view": "left", "x": 0.45, "y": 0.6, "kind": "rust", "finding_id": f.finding}
	}},
	{pattern: "POST /damage-marks/{id}/attachments", path: id("/damage-marks/", markOf, "/attachments"), form: func(garageFixture) map[string]string { return nil }},
	{pattern: "PUT /vehicles/{id}/inspection-tracking", path: id("/vehicles/", vehicleOf, "/inspection-tracking"), body: func(garageFixture) any { return map[string]any{"enabled": true} }},
	{pattern: "GET /vehicles/{id}/inspection-types", path: id("/vehicles/", vehicleOf, "/inspection-types")},
	{pattern: "POST /vehicles/{id}/inspection-types", path: id("/vehicles/", vehicleOf, "/inspection-types"), body: func(garageFixture) any {
		return map[string]any{"name": "AU", "interval_months": 24}
	}},
	{pattern: "PUT /inspection-types/{id}", path: id("/inspection-types/", inspTypeOf, ""), body: func(garageFixture) any {
		return map[string]any{"name": "HU", "interval_months": 24, "lead_days": 20}
	}},
	{pattern: "GET /vehicles/{id}/inspections", path: id("/vehicles/", vehicleOf, "/inspections")},
	{pattern: "POST /vehicles/{id}/inspections", path: id("/vehicles/", vehicleOf, "/inspections"), body: func(f garageFixture) any {
		return map[string]any{"inspection_type_id": f.inspectionType, "inspection_date": "2026-10-02", "result": "passed"}
	}},
	{pattern: "GET /inspections/{id}", path: id("/inspections/", inspOf, "")},
	{pattern: "PUT /inspections/{id}", path: id("/inspections/", inspOf, ""), body: func(f garageFixture) any {
		return map[string]any{"inspection_type_id": f.inspectionType, "inspection_date": "2026-10-01", "result": "passed_with_defects",
			"defects": []map[string]any{{"id": f.defect, "description": "Horn"}}}
	}},
	{pattern: "POST /inspections/{id}/attachments", path: id("/inspections/", inspOf, "/attachments"), form: func(garageFixture) map[string]string { return nil }},
	{pattern: "POST /inspection-defects/{id}/repair", path: id("/inspection-defects/", defectOf, "/repair")},
	{pattern: "GET /attachments/{id}", path: id("/attachments/", logFileOf, "")},
	{pattern: "PATCH /attachments/{id}", path: id("/attachments/", logFileOf, ""), body: func(garageFixture) any { return map[string]any{"caption": "receipt"} }},
	{pattern: "GET /library/documents", path: fixed("/library/documents"), list: true},
	{pattern: "GET /library/search", path: fixed("/library/search?q=torque"), list: true},
	{pattern: "GET /library/webdav/files", path: fixed("/library/webdav/files")},
	{pattern: "POST /library/webdav/import", path: fixed("/library/webdav/import"), body: func(f garageFixture) any {
		return map[string]any{"path": "manual.pdf", "vehicle_id": f.vehicle}
	}},
	{pattern: "POST /library/documents", path: fixed("/library/documents"), form: func(f garageFixture) map[string]string {
		return map[string]string{"title": "Wiring diagram", "vehicle_id": itoa(f.vehicle)}
	}},
	{pattern: "GET /library/documents/{id}", path: id("/library/documents/", libraryOf, "")},
	{pattern: "PATCH /library/documents/{id}", path: id("/library/documents/", libraryOf, ""), body: func(garageFixture) any { return map[string]any{"note": "workshop copy"} }},
	{pattern: "GET /library/documents/{id}/file", path: id("/library/documents/", libraryOf, "/file")},
	{pattern: "GET /library/documents/{id}/pages", path: id("/library/documents/", libraryOf, "/pages")},
	{pattern: "GET /library/documents/{id}/pages/{page}", path: id("/library/documents/", libraryOf, "/pages/1")},
	{pattern: "PUT /library/documents/{id}/pages/{page}/caption", path: id("/library/documents/", libraryOf, "/pages/1/caption"), body: func(garageFixture) any { return map[string]any{"caption": "Wheel bolts"} }},
	{pattern: "GET /library/documents/{id}/bookmarks", path: id("/library/documents/", libraryOf, "/bookmarks")},
	{pattern: "POST /library/documents/{id}/bookmarks", path: id("/library/documents/", libraryOf, "/bookmarks"), body: func(garageFixture) any { return map[string]any{"page": 1} }},
	{pattern: "PATCH /library/bookmarks/{id}", path: id("/library/bookmarks/", bookmarkOf, ""), body: func(garageFixture) any { return map[string]any{"label": "Torque"} }},
	{pattern: "POST /library/documents/{id}/reindex", path: id("/library/documents/", libraryOf, "/reindex")},
	{pattern: "GET /webhooks"}, {pattern: "POST /webhooks"}, {pattern: "GET /webhooks/{id}"}, {pattern: "PATCH /webhooks/{id}"},
	{pattern: "DELETE /webhooks/{id}"}, {pattern: "POST /webhooks/{id}/test"}, {pattern: "GET /webhooks/{id}/deliveries"},
	{pattern: "GET /settings/email"}, {pattern: "PUT /settings/email"}, {pattern: "POST /settings/email/test"},
	{pattern: "GET /settings/email/deliveries"},
	{pattern: "GET /shares"}, {pattern: "GET /settings/instance"}, {pattern: "PATCH /settings/instance"},
	{pattern: "PUT /settings/instance/logo"}, {pattern: "DELETE /settings/instance/logo"},
	{pattern: "GET /reports/costs", path: fixed("/reports/costs?from=2026-01-01&to=2026-12-31"), list: true},
	{pattern: "GET /vehicles/{id}/timeline", path: id("/vehicles/", vehicleOf, "/timeline")},
	{pattern: "GET /vehicles/{id}/history", path: id("/vehicles/", vehicleOf, "/history?format=json&download=0")},
	{pattern: "GET /vehicles/{id}/handover/documents", path: id("/vehicles/", vehicleOf, "/handover/documents")},
	{pattern: "GET /vehicles/{id}/handover", path: id("/vehicles/", vehicleOf, "/handover")},
	{pattern: "POST /vehicles/{id}/history/email", path: id("/vehicles/", vehicleOf, "/history/email")},
	{pattern: "POST /import/torq/preview"},
	{pattern: "POST /import/torq"},
	{pattern: "POST /vehicles/{id}/import/preview", path: id("/vehicles/", vehicleOf, "/import/preview"), body: func(garageFixture) any {
		return map[string]any{"services": []map[string]any{{"row_index": 0, "service_date": "2026-10-01"}}}
	}},
	{pattern: "POST /vehicles/{id}/import", path: id("/vehicles/", vehicleOf, "/import"), body: func(garageFixture) any {
		return map[string]any{"services": []map[string]any{{"row_index": 0, "service_date": "2026-10-01"}}}
	}},
	// Deletes: children first, the vehicle last.
	{pattern: "DELETE /attachments/{id}", path: id("/attachments/", logFileOf, "")},
	{pattern: "DELETE /library/bookmarks/{id}", path: id("/library/bookmarks/", bookmarkOf, "")},
	{pattern: "DELETE /library/documents/{id}", path: id("/library/documents/", libraryOf, "")},
	{pattern: "DELETE /vehicles/{id}/avatar", path: id("/vehicles/", vehicleOf, "/avatar")},
	{pattern: "DELETE /repair-parts/{id}", path: id("/repair-parts/", partOf, "")},
	{pattern: "DELETE /repair-work-log/{id}", path: id("/repair-work-log/", workLogOf, "")},
	{pattern: "DELETE /spec-entries/{id}", path: id("/spec-entries/", entryOf, "")},
	{pattern: "DELETE /hour-meters/{id}", path: id("/hour-meters/", meterOf, "")},
	{pattern: "DELETE /reminders/{id}", path: id("/reminders/", reminderOf, "")},
	{pattern: "DELETE /service-logs/{id}", path: id("/service-logs/", logOf, "")},
	{pattern: "DELETE /repairs/{id}", path: id("/repairs/", repairOf, "")},
	{pattern: "DELETE /accessories/{id}", path: id("/accessories/", accOf, "")},
	{pattern: "DELETE /fill-ups/{id}", path: id("/fill-ups/", fillUpOf, "")},
	{pattern: "DELETE /damage-marks/{id}", path: id("/damage-marks/", markOf, "")},
	{pattern: "DELETE /condition-findings/{id}", path: id("/condition-findings/", findingOf, "")},
	{pattern: "DELETE /condition-reports/{id}", path: id("/condition-reports/", condRepOf, "")},
	{pattern: "DELETE /inspections/{id}", path: id("/inspections/", inspOf, "")},
	{pattern: "DELETE /inspection-types/{id}", path: id("/inspection-types/", inspTypeOf, "")},
	{pattern: "DELETE /vehicles/{id}/spare-wheel", path: id("/vehicles/", vehicleOf, "/spare-wheel")},
	{pattern: "DELETE /tyre-tread/{id}", path: id("/tyre-tread/", tyreTreadOf, "")},
	{pattern: "DELETE /tyre-swaps/{id}", path: id("/tyre-swaps/", tyreSwapOf, "")},
	{pattern: "DELETE /tyre-sets/{id}", path: id("/tyre-sets/", tyreSetOf, "")},
	{pattern: "DELETE /vehicles/{id}/share", path: id("/vehicles/", vehicleOf, "/share")},
	{pattern: "DELETE /vehicles/{id}/shared-with/{user_id}", path: func(f garageFixture) string {
		return "/vehicles/" + itoa(f.vehicle) + "/shared-with/" + itoa(f.sharee)
	}},
	{pattern: "DELETE /vehicles/{id}", path: id("/vehicles/", vehicleOf, ""), body: func(garageFixture) any { return map[string]any{"confirm_name": "Alpha Alpha model"} }},
}

// accessUsers sets up a garage with an editable vehicle A and a hidden
// vehicle B and returns the admin plus users in a "Customer" role with every
// per-vehicle permission and no garage permission: scoped edits A, viewOnly
// only sees A; viewer has the built-in Viewer role.
func accessUsers(t *testing.T) (e *env, adm, scoped, viewOnly, viewer *client, a, b garageFixture) {
	e = newEnv(t)
	adm = e.admin()
	var cats struct {
		Items []categoryJSON `json:"items"`
	}
	adm.call(http.MethodGet, "/service-categories", nil, http.StatusOK, &cats)
	a = buildVehicle(t, adm, "Alpha", cats.Items[0].ID)
	b = buildVehicle(t, adm, "Bravo", cats.Items[0].ID)

	vehiclePerms := []string{}
	for _, p := range auth.Permissions {
		if p.Scope == auth.ScopeVehicle || p.Scope == auth.ScopeView {
			vehiclePerms = append(vehiclePerms, string(p.Key))
		}
	}
	var role struct {
		Role roleJSON `json:"role"`
	}
	adm.call(http.MethodPost, "/roles", map[string]any{"name": "Customer", "all_vehicles": false, "permissions": vehiclePerms}, http.StatusCreated, &role)
	var roles struct {
		Items []roleJSON `json:"items"`
	}
	adm.call(http.MethodGet, "/roles", nil, http.StatusOK, &roles)
	var viewerRole int64
	for _, r := range roles.Items {
		if r.BuiltinKey != nil && *r.BuiltinKey == "viewer" {
			viewerRole = r.ID
		}
	}
	var u struct {
		User userJSON `json:"user"`
	}
	newUser := func(name string, roleID int64, level string) *client {
		adm.call(http.MethodPost, "/users", map[string]any{"username": name, "display_name": name, "password": testPassword, "role_id": roleID}, http.StatusCreated, &u)
		if level != "" {
			adm.call(http.MethodPut, "/users/"+itoa(u.User.ID)+"/vehicle-access", map[string]any{
				"items": []map[string]any{{"vehicle_id": a.vehicle, "level": level}},
			}, http.StatusOK, nil)
		}
		return e.login(name, testPassword)
	}
	scoped = newUser("scoped", role.Role.ID, "edit")
	viewOnly = newUser("viewonly", role.Role.ID, "view")
	viewer = newUser("viewer", viewerRole, "")
	newUser("sharee", role.Role.ID, "")
	a.sharee, b.sharee = u.User.ID, u.User.ID
	return e, adm, scoped, viewOnly, viewer, a, b
}

// TestEveryRouteChecksAccess walks every registered route (SC-002, SC-003):
// administrator routes and garage-wide permissions refuse users without
// them, hidden vehicles answer not found, read-only access refuses changes,
// lists leave out hidden vehicles, and the editable vehicle passes.
func TestEveryRouteChecksAccess(t *testing.T) {
	e, _, scoped, viewOnly, viewer, a, b := accessUsers(t)

	routes := map[string]accessRoute{}
	for _, r := range accessRoutes {
		routes[r.pattern] = r
	}
	for _, p := range e.srv.patterns {
		if _, ok := routes[strings.Replace(p, " /api/v1", " ", 1)]; !ok {
			t.Errorf("%s is missing from accessRoutes: decide how the route walk calls it", p)
		}
	}

	for _, r := range accessRoutes {
		acc := e.srv.routeAccess[strings.Replace(r.pattern, " ", " /api/v1", 1)]
		method, _, _ := strings.Cut(r.pattern, " ")
		switch {
		case acc.level == levelPublic:
		case acc.level == levelAdmin || (acc.perm != "" && !acc.vehicle):
			// Refused before the handler runs, so any path does.
			path := strings.ReplaceAll(strings.SplitN(r.pattern, " ", 2)[1], "{id}", "1")
			for name, c := range map[string]*client{"scoped": scoped, "viewer": viewer} {
				if rec := c.do(method, path, map[string]any{}); rec.Code != http.StatusForbidden {
					t.Errorf("%s as %s: %d, want 403", r.pattern, name, rec.Code)
				}
			}
		case acc.vehicle:
			if rec := r.send(scoped, b); rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "Bravo") {
				t.Errorf("%s on a hidden vehicle: %d %s, want 404", r.pattern, rec.Code, rec.Body)
			}
			for name, c := range map[string]*client{"viewOnly": viewOnly, "viewer": viewer} {
				rec := r.send(c, a)
				switch {
				case acc.perm != "" && rec.Code != http.StatusForbidden:
					t.Errorf("%s as %s: %d, want 403", r.pattern, name, rec.Code)
				case acc.perm == "" && method == http.MethodGet && rec.Code != http.StatusOK:
					t.Errorf("%s as %s: %d, want 200; %s", r.pattern, name, rec.Code, rec.Body)
				}
			}
		case r.list:
			for name, c := range map[string]*client{"scoped": scoped, "viewOnly": viewOnly} {
				rec := c.do(method, r.path(a), nil)
				if rec.Code != http.StatusOK || strings.Contains(strings.ToLower(rec.Body.String()), "bravo") {
					t.Errorf("%s as %s shows the hidden vehicle: %d %s", r.pattern, name, rec.Code, rec.Body)
				}
			}
		}
	}

	// The editable vehicle passes every check, in table order.
	for _, r := range accessRoutes {
		acc := e.srv.routeAccess[strings.Replace(r.pattern, " ", " /api/v1", 1)]
		if !acc.vehicle {
			continue
		}
		if rec := r.send(scoped, a); rec.Code == http.StatusForbidden || rec.Code == http.StatusNotFound {
			if (r.pattern == "POST /vehicles/{id}/autofill-specs" || r.pattern == "POST /vehicles/{id}/autofill-service-plan") &&
				strings.Contains(rec.Body.String(), "specs.autofill_disabled") {
				continue
			}
			// The WebDAV import is off here; its handler checks the vehicle
			// first (see TestWebDAVImport for an enabled one).
			if r.pattern == "POST /library/webdav/import" && strings.Contains(rec.Body.String(), "webdav.disabled") {
				continue
			}
			t.Errorf("%s on the editable vehicle: %d %s", r.pattern, rec.Code, rec.Body)
		}
	}
}

// TestListsCoverVisibleVehicles checks the lists whose items carry no names:
// reminders, priority counts and the cost report count only vehicle A.
func TestListsCoverVisibleVehicles(t *testing.T) {
	_, adm, scoped, _, _, a, _ := accessUsers(t)

	var rems listResponse[reminderJSON]
	scoped.call(http.MethodGet, "/reminders", nil, http.StatusOK, &rems)
	// The reminder and the inspection type's reminder.
	if len(rems.Items) != 2 || rems.Items[0].VehicleID != a.vehicle || rems.Items[1].VehicleID != a.vehicle {
		t.Fatalf("reminders %+v", rems.Items)
	}

	count := func(c *client) (n int64) {
		var prios struct {
			Items []priorityJSON `json:"items"`
		}
		c.call(http.MethodGet, "/repair-priorities", nil, http.StatusOK, &prios)
		for _, p := range prios.Items {
			n += p.ProjectCount
		}
		return n
	}
	if count(adm) != 2 || count(scoped) != 1 {
		t.Fatalf("priority counts: admin %d, scoped %d", count(adm), count(scoped))
	}

	var costs struct {
		TotalCents int64 `json:"total_cents"`
		ByVehicle  []struct {
			VehicleID int64 `json:"vehicle_id"`
		} `json:"by_vehicle"`
	}
	scoped.call(http.MethodGet, "/reports/costs?from=2026-01-01&to=2026-12-31", nil, http.StatusOK, &costs)
	if costs.TotalCents != 2*43219+45000 || // service + fill-up + accessory
		len(costs.ByVehicle) != 1 || costs.ByVehicle[0].VehicleID != a.vehicle {
		t.Fatalf("costs %+v", costs)
	}
	adm.call(http.MethodGet, "/reports/costs?from=2026-01-01&to=2026-12-31", nil, http.StatusOK, &costs)
	if costs.TotalCents != 2*(2*43219+45000) {
		t.Fatalf("admin costs %+v", costs)
	}
}
