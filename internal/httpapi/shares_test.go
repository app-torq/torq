package httpapi

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/auth"
)

// Share links (#38, specs/007-vehicle-share-link).

type shareResp struct {
	Share *shareJSON `json:"share"`
}

// sharedVehicle creates a vehicle with every kind of data the public record
// must leave out unless included: a license plate, a VIN, notes, costs, an
// attachment and a repair.
func sharedVehicle(t *testing.T, e *env, c *client) int64 {
	t.Helper()
	var out vehicleResp
	c.call(http.MethodPost, "/vehicles", map[string]any{
		"make": "Mercedes-Benz", "model": "C 220 CDI", "license_plate": "HH-SC 4711", "vin": "WDB2030161A987654",
		"current_odometer_km": 210000,
	}, http.StatusCreated, &out)
	id := out.Vehicle.ID
	cats := categoryIDs(t, c)
	var log struct {
		ServiceLog struct {
			ID int64 `json:"id"`
		} `json:"service_log"`
	}
	c.call(http.MethodPost, "/service-logs", map[string]any{
		"vehicle_id": id, "service_date": "2026-09-01", "odometer_km": 212000, "notes": "Paid cash to Klaus, call 0170-5550199",
		"items": []map[string]any{{"category_id": cats["engine_oil"], "brand": "Mobil 1", "specification": "MB 229.51", "cost_cents": 8765}},
	}, http.StatusCreated, &log)
	c.call(http.MethodPost, "/repairs", map[string]any{"vehicle_id": id, "title": "Secret repair project"}, http.StatusCreated, nil)
	c.call(http.MethodPost, "/reminders", map[string]any{"vehicle_id": id, "service_category_id": cats["engine_oil"], "interval_km": 15000}, http.StatusCreated, nil)

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "invoice-klaus.png")
	_, _ = fw.Write(append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...))
	_ = mw.Close()
	r := httptest.NewRequest(http.MethodPost, "/api/v1/service-logs/"+itoa(log.ServiceLog.ID)+"/attachments", &buf)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r.Header.Set("X-Torq-Request", "1")
	r.AddCookie(c.cookie)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	if rec.Code != http.StatusCreated {
		t.Fatalf("attachment %d %s", rec.Code, rec.Body)
	}
	c.call(http.MethodPut, "/vehicles/"+itoa(id)+"/specs", map[string]any{"engine_oil_spec": "MB 229.51", "engine_oil_capacity_ml": 6500}, http.StatusOK, nil)
	return id
}

// publicGet opens a share link like a visitor, from ip, optionally with a language.
func publicGet(e *env, ip, token, lang string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/shared/"+token, nil)
	r.RemoteAddr = ip + ":1234"
	if lang != "" {
		r.Header.Set("Accept-Language", lang)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	if err := contract(e.t).checkResponse(http.MethodGet, r.URL.Path, rec.Code, rec.Header().Get("Content-Type"), rec.Body.Bytes()); err != nil {
		e.t.Errorf("shared record does not match openapi.yaml: %v\n%s", err, rec.Body)
	}
	return rec
}

func TestShareRecordShowsOnlyAllowedData(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	id := sharedVehicle(t, e, c)
	path := "/vehicles/" + itoa(id) + "/share"

	var got shareResp
	c.call(http.MethodGet, path, nil, http.StatusOK, &got)
	if got.Share != nil {
		t.Fatal("vehicle shared by default")
	}
	c.call(http.MethodPut, path, map[string]any{}, http.StatusCreated, &got)
	sh := got.Share
	if len(sh.Token) != 43 || sh.Path != "/s/"+sh.Token || sh.IncludeCosts || sh.IncludeVIN || sh.IncludeLicensePlate {
		t.Fatalf("share %+v", sh)
	}

	rec := publicGet(e, "198.51.100.1", sh.Token, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("public %d %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	for _, hidden := range []string{"HH-SC 4711", "WDB2030161A987654", "Klaus", "0170", "8765", "invoice", "Secret repair", "marek", "Marek", `"vehicle_id"`, `"id":` + itoa(id) + ","} {
		if strings.Contains(body, hidden) {
			t.Errorf("public record contains %q", hidden)
		}
	}
	var pub publicRecordJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &pub); err != nil {
		t.Fatal(err)
	}
	if pub.Vehicle.Make != "Mercedes-Benz" || len(pub.ServiceLogs) != 1 || pub.ServiceLogs[0].Items[0].Brand != "Mobil 1" ||
		pub.ServiceLogs[0].Items[0].CostCents != nil || len(pub.Reminders) != 1 || pub.Reminders[0].Name != "Engine Oil & Filter" ||
		pub.Specs["engine_oil_spec"] != "MB 229.51" {
		t.Fatalf("record %+v", pub)
	}
	h := rec.Header()
	if h.Get("Cache-Control") != "no-store" || h.Get("X-Robots-Tag") != "noindex, nofollow, noarchive" || h.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("headers %v", h)
	}

	// German names with a German browser; the page shell gets the same headers.
	var de publicRecordJSON
	_ = json.Unmarshal(publicGet(e, "198.51.100.1", sh.Token, "de-AT,de;q=0.9,en;q=0.5").Body.Bytes(), &de)
	if len(de.Reminders) != 1 || de.Reminders[0].Name == pub.Reminders[0].Name {
		t.Errorf("not localized: %q", de.Reminders[0].Name)
	}
	page := httptest.NewRecorder()
	e.h.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/s/"+sh.Token, nil))
	if page.Code != http.StatusOK || page.Header().Get("Cache-Control") != "no-store" || page.Header().Get("X-Robots-Tag") == "" {
		t.Fatalf("page %d %v", page.Code, page.Header())
	}

	// Options: same token, the data appears.
	c.call(http.MethodPut, path, map[string]any{"include_costs": true, "include_vin": true, "include_license_plate": true}, http.StatusOK, &got)
	if got.Share.Token != sh.Token {
		t.Fatal("options changed the token")
	}
	body = publicGet(e, "198.51.100.1", sh.Token, "").Body.String()
	for _, shown := range []string{"HH-SC 4711", "WDB2030161A987654", "8765"} {
		if !strings.Contains(body, shown) {
			t.Errorf("included %q missing", shown)
		}
	}
	// Notes, attachments and repairs stay out whatever the options say.
	for _, hidden := range []string{"Klaus", "invoice", "Secret repair"} {
		if strings.Contains(body, hidden) {
			t.Errorf("public record contains %q with all options on", hidden)
		}
	}
	// A partial update keeps the other options.
	c.call(http.MethodPut, path, map[string]any{"include_costs": false}, http.StatusOK, &got)
	if got.Share.IncludeCosts || !got.Share.IncludeVIN || !got.Share.IncludeLicensePlate {
		t.Fatalf("partial update %+v", got.Share)
	}

	// Signed in, the record names the vehicle for "Open in torq".
	r := httptest.NewRequest(http.MethodGet, "/api/v1/shared/"+sh.Token, nil)
	r.AddCookie(c.cookie)
	signed := httptest.NewRecorder()
	e.h.ServeHTTP(signed, r)
	var withID publicRecordJSON
	_ = json.Unmarshal(signed.Body.Bytes(), &withID)
	if withID.VehicleID == nil || *withID.VehicleID != id {
		t.Fatalf("signed in: %s", signed.Body)
	}
}

func TestShareMissesLookAlikeAndAreThrottled(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	id := sharedVehicle(t, e, c)
	var first, second shareResp
	c.call(http.MethodPut, "/vehicles/"+itoa(id)+"/share", map[string]any{}, http.StatusCreated, &first)
	c.call(http.MethodPost, "/vehicles/"+itoa(id)+"/share/renew", nil, http.StatusOK, &second)

	revoked := publicGet(e, "203.0.113.1", first.Share.Token, "")
	unknown := publicGet(e, "203.0.113.2", strings.Repeat("A", 43), "")
	malformed := publicGet(e, "203.0.113.3", "not-a-token", "")
	for _, rec := range []*httptest.ResponseRecorder{revoked, unknown, malformed} {
		if rec.Code != http.StatusNotFound || rec.Body.String() != revoked.Body.String() {
			t.Fatalf("miss %d %s", rec.Code, rec.Body)
		}
	}

	// Ten failures from one address, then it has to wait; others don't.
	for range 9 {
		publicGet(e, "203.0.113.50", strings.Repeat("B", 43), "")
	}
	if rec := publicGet(e, "203.0.113.50", strings.Repeat("B", 43), ""); rec.Code != http.StatusNotFound {
		t.Fatalf("10th failure %d", rec.Code)
	}
	blocked := publicGet(e, "203.0.113.50", second.Share.Token, "")
	if blocked.Code != http.StatusTooManyRequests || !strings.Contains(blocked.Body.String(), "auth.throttled") {
		t.Fatalf("blocked %d %s", blocked.Code, blocked.Body)
	}
	if rec := publicGet(e, "203.0.113.51", second.Share.Token, ""); rec.Code != http.StatusOK {
		t.Fatalf("other address %d", rec.Code)
	}
	c.call(http.MethodGet, "/vehicles/"+itoa(id)+"/share", nil, http.StatusOK, nil)
}

func TestShareRevokeRenewArchive(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	id := sharedVehicle(t, e, c)
	path := "/vehicles/" + itoa(id) + "/share"
	ok := func(token string) bool { return publicGet(e, "192.0.2.1", token, "").Code == http.StatusOK }

	if code := c.errorCode(http.MethodPost, path+"/renew", nil, http.StatusNotFound); code != "not_found" {
		t.Fatalf("renew without link: %s", code)
	}
	var a, b shareResp
	c.call(http.MethodPut, path, map[string]any{}, http.StatusCreated, &a)
	c.call(http.MethodPost, path+"/renew", nil, http.StatusOK, &b)
	if ok(a.Share.Token) || !ok(b.Share.Token) {
		t.Fatal("renew did not replace the token")
	}

	c.call(http.MethodPost, "/vehicles/"+itoa(id)+"/archive", nil, http.StatusOK, nil)
	if ok(b.Share.Token) {
		t.Fatal("archived vehicle shared")
	}
	c.call(http.MethodPost, "/vehicles/"+itoa(id)+"/unarchive", nil, http.StatusOK, nil)
	if !ok(b.Share.Token) {
		t.Fatal("restored vehicle not shared again")
	}

	c.call(http.MethodDelete, path, nil, http.StatusNoContent, nil)
	c.call(http.MethodDelete, path, nil, http.StatusNoContent, nil)
	if ok(b.Share.Token) {
		t.Fatal("turned-off link works")
	}
	var fresh shareResp
	c.call(http.MethodPut, path, map[string]any{}, http.StatusCreated, &fresh)
	if fresh.Share.Token == a.Share.Token || fresh.Share.Token == b.Share.Token || !ok(fresh.Share.Token) {
		t.Fatal("turning on again reused a token")
	}

	c.call(http.MethodDelete, "/vehicles/"+itoa(id), map[string]string{"confirm_name": "Mercedes-Benz C 220 CDI"}, http.StatusNoContent, nil)
	if ok(fresh.Share.Token) {
		t.Fatal("deleted vehicle shared")
	}
}

func TestShareAdminListAndSwitch(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	adm.call(http.MethodPost, "/users", map[string]string{"username": "lena", "display_name": "Lena", "password": testPassword, "role": "member"}, http.StatusCreated, nil)
	member := e.login("lena", testPassword)
	id := sharedVehicle(t, e, adm)

	var sh shareResp
	member.call(http.MethodPut, "/vehicles/"+itoa(id)+"/share", map[string]any{}, http.StatusCreated, &sh)
	member.errorCode(http.MethodGet, "/shares", nil, http.StatusForbidden)
	var list struct {
		Items []shareListItemJSON `json:"items"`
	}
	adm.call(http.MethodGet, "/shares", nil, http.StatusOK, &list)
	if len(list.Items) != 1 || list.Items[0].VehicleID != id || list.Items[0].CreatedByName == nil || *list.Items[0].CreatedByName != "Lena" {
		t.Fatalf("list %+v", list.Items)
	}
	raw, _ := json.Marshal(list)
	if strings.Contains(string(raw), sh.Share.Token) {
		t.Fatal("admin list contains the token")
	}

	var info struct {
		PublicLinks bool `json:"public_links"`
	}
	e.client().call(http.MethodGet, "/instance", nil, http.StatusOK, &info)
	if !info.PublicLinks {
		t.Fatal("public_links off by default")
	}
	adm.call(http.MethodPatch, "/settings/instance", map[string]any{"public_links_enabled": false}, http.StatusOK, nil)
	e.client().call(http.MethodGet, "/instance", nil, http.StatusOK, &info)
	if info.PublicLinks || publicGet(e, "192.0.2.9", sh.Share.Token, "").Code != http.StatusNotFound {
		t.Fatal("switch did not stop the link")
	}
	if code := member.errorCode(http.MethodPost, "/vehicles/"+itoa(id)+"/share/renew", nil, http.StatusConflict); code != "share.disabled" {
		t.Fatalf("renew while off: %s", code)
	}
	adm.call(http.MethodPatch, "/settings/instance", map[string]any{"public_links_enabled": true}, http.StatusOK, nil)
	if publicGet(e, "192.0.2.9", sh.Share.Token, "").Code != http.StatusOK {
		t.Fatal("link not back after switching on")
	}
}

func TestSharedRecordExcludesCompletedRepairWorkLogs(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	id := sharedVehicle(t, e, c)

	var rep repairResp
	c.call(http.MethodPost, "/repairs", map[string]any{
		"vehicle_id": id,
		"title":      "Completed gearbox overhaul",
	}, http.StatusCreated, &rep)
	c.call(http.MethodPost, "/repairs/"+itoa(rep.Repair.ID)+"/work-log", map[string]any{
		"logged_on":        "2026-09-02",
		"note":             "Private work log entry note for gearbox",
		"duration_minutes": 135,
	}, http.StatusCreated, nil)
	c.call(http.MethodPost, "/repairs/"+itoa(rep.Repair.ID)+"/status", map[string]any{
		"status":                 "completed",
		"completed_on":           "2026-09-03",
		"completion_odometer_km": 213000,
	}, http.StatusOK, nil)

	var sh shareResp
	c.call(http.MethodPut, "/vehicles/"+itoa(id)+"/share", map[string]any{
		"include_costs": true, "include_vin": true, "include_license_plate": true, "include_accessories": true,
	}, http.StatusCreated, &sh)

	jsonRec := publicGet(e, "198.51.100.10", sh.Share.Token, "")
	if jsonRec.Code != http.StatusOK {
		t.Fatalf("public json %d %s", jsonRec.Code, jsonRec.Body)
	}
	pdfRec := publicPDF(e, "198.51.100.10", sh.Share.Token, "", "")
	pdfBody := pdfText(t, pdfRec)

	for _, secret := range []string{"Completed gearbox overhaul", "Private work log entry note", "2 h 15 min", "Work log", "Time logged"} {
		if strings.Contains(jsonRec.Body.String(), secret) {
			t.Errorf("public JSON contains %q", secret)
		}
		if strings.Contains(pdfBody, secret) {
			t.Errorf("public PDF contains %q", secret)
		}
	}
	if strings.Contains(jsonRec.Body.String(), `"work_log"`) || strings.Contains(jsonRec.Body.String(), `"total_minutes"`) {
		t.Errorf("public JSON exposed repair work log fields: %s", jsonRec.Body.String())
	}
}

// TestShareRepairs covers #152: completed repair projects on a link only when
// included, with the diagnosis and costs only when those are included too.
func TestShareRepairs(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	id := sharedVehicle(t, e, c) // has a planned "Secret repair project"
	path := "/vehicles/" + itoa(id) + "/share"

	var rep repairResp
	c.call(http.MethodPost, "/repairs", map[string]any{
		"vehicle_id": id, "title": "Clutch replacement", "symptom": "Clutch slipping in 4th", "root_cause": "Worn friction disc",
		"procedure_notes": "SecretProcedure", "special_tools": "SecretTool", "fault_codes": []string{"P0868"},
		"torque_specs": []map[string]any{{"label": "SecretTorque", "value_nm": 55}},
	}, http.StatusCreated, &rep)
	base := "/repairs/" + itoa(rep.Repair.ID)
	c.call(http.MethodPost, base+"/parts", map[string]any{
		"name": "Clutch kit", "oem_part_number": "21207521", "aftermarket_brand": "LuK", "aftermarket_part_number": "624 3",
		"quantity": 2, "unit_cost_cents": 24555, "supplier_url": "https://secret-supplier.example",
	}, http.StatusCreated, nil)
	c.call(http.MethodPost, base+"/work-log", map[string]any{"logged_on": "2026-10-01", "note": "SecretWorkLog", "duration_minutes": 90}, http.StatusCreated, nil)
	c.call(http.MethodPost, base+"/status", map[string]any{"status": "completed", "completed_on": "2026-10-02", "completion_odometer_km": 213000}, http.StatusOK, nil)
	c.call(http.MethodPost, "/repairs", map[string]any{"vehicle_id": id, "title": "Ongoing door seal", "status": "in_progress"}, http.StatusCreated, nil)

	// New link: the options are off, and repairs stay out.
	var got shareResp
	c.call(http.MethodPut, path, map[string]any{"include_costs": true}, http.StatusCreated, &got)
	if got.Share.IncludeRepairs || got.Share.IncludeRepairDiagnosis || got.Share.IncludePhoto {
		t.Fatalf("new share %+v", got.Share)
	}
	token := got.Share.Token
	var pub publicRecordJSON
	rec := publicGet(e, "198.51.100.1", token, "")
	if err := json.Unmarshal(rec.Body.Bytes(), &pub); err != nil || pub.Repairs == nil || len(pub.Repairs) != 0 ||
		strings.Contains(rec.Body.String(), "Clutch replacement") {
		t.Fatalf("repairs without include_repairs: %s", rec.Body)
	}
	if text := pdfText(t, publicPDF(e, "198.51.100.1", token, "", "")); strings.Contains(text, "Clutch replacement") {
		t.Fatalf("public PDF shows repairs without include_repairs:\n%s", text)
	}

	// Repairs with costs, without diagnosis.
	c.call(http.MethodPut, path, map[string]any{"include_repairs": true}, http.StatusOK, &got)
	if !got.Share.IncludeRepairs || got.Share.IncludeRepairDiagnosis || !got.Share.IncludeCosts {
		t.Fatalf("share %+v", got.Share)
	}
	rec = publicGet(e, "198.51.100.1", token, "")
	body := rec.Body.String()
	pub = publicRecordJSON{}
	if err := json.Unmarshal(rec.Body.Bytes(), &pub); err != nil || len(pub.Repairs) != 1 {
		t.Fatalf("repairs: %s", body)
	}
	r := pub.Repairs[0]
	if r.Title != "Clutch replacement" || r.CompletedOn != "2026-10-02" || r.OdometerKm != 213000 || !r.OdometerRecorded ||
		r.Symptom != nil || r.RootCause != nil || len(r.Parts) != 1 || r.PartsTotalCents == nil || *r.PartsTotalCents != 49110 {
		t.Fatalf("repair %+v", r)
	}
	if p := r.Parts[0]; p.Name != "Clutch kit" || p.OEMPartNumber != "21207521" || p.AftermarketBrand != "LuK" ||
		p.AftermarketPartNumber != "624 3" || p.Quantity != 2 || p.UnitCostCents == nil || *p.UnitCostCents != 24555 {
		t.Fatalf("part %+v", p)
	}
	for _, hidden := range []string{"Secret repair", "Ongoing door seal", "SecretProcedure", "SecretTool", "P0868", "SecretTorque",
		"SecretWorkLog", "secret-supplier", "Clutch slipping", "Worn friction", `"status"`, `"fault_codes"`, `"procedure_notes"`, `"work_log"`} {
		if strings.Contains(body, hidden) {
			t.Errorf("public record contains %q", hidden)
		}
	}

	// Without costs the costs are null; with diagnosis, symptom and root cause appear.
	c.call(http.MethodPut, path, map[string]any{"include_costs": false, "include_repair_diagnosis": true}, http.StatusOK, &got)
	if !got.Share.IncludeRepairs || !got.Share.IncludeRepairDiagnosis {
		t.Fatalf("share %+v", got.Share)
	}
	pub = publicRecordJSON{}
	_ = json.Unmarshal(publicGet(e, "198.51.100.1", token, "").Body.Bytes(), &pub)
	if len(pub.Repairs) != 1 {
		t.Fatalf("repairs %+v", pub.Repairs)
	}
	r = pub.Repairs[0]
	if r.PartsTotalCents != nil || r.Parts[0].UnitCostCents != nil || r.Symptom == nil || *r.Symptom != "Clutch slipping in 4th" ||
		r.RootCause == nil || *r.RootCause != "Worn friction disc" {
		t.Fatalf("repair without costs, with diagnosis %+v", r)
	}

	text := pdfText(t, publicPDF(e, "198.51.100.1", token, "", ""))
	if !strings.Contains(text, "Clutch replacement") || !strings.Contains(text, "Clutch kit") || !strings.Contains(text, "Clutch slipping") {
		t.Fatalf("public PDF missing the repair:\n%s", text)
	}
	for _, hidden := range []string{"Ongoing door seal", "SecretProcedure", "SecretTool", "P0868", "SecretTorque", "SecretWorkLog", "245.55", "491.10"} {
		if strings.Contains(text, hidden) {
			t.Errorf("public PDF contains %q", hidden)
		}
	}

	// The diagnosis is stored but has no effect without repairs; omitted options keep their value.
	c.call(http.MethodPut, path, map[string]any{"include_repairs": false, "include_photo": true}, http.StatusOK, &got)
	if got.Share.IncludeRepairs || !got.Share.IncludeRepairDiagnosis || !got.Share.IncludePhoto || got.Share.IncludeCosts {
		t.Fatalf("share %+v", got.Share)
	}
	if body := publicGet(e, "198.51.100.1", token, "").Body.String(); strings.Contains(body, "Clutch") {
		t.Fatalf("repairs shown after turning them off: %s", body)
	}
}

// TestShareRepairsNeedRepairsView: only who sees repairs may publish them or
// see a link that shows them (#152).
func TestShareRepairsNeedRepairsView(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	id := sharedVehicle(t, e, adm)
	path := "/vehicles/" + itoa(id) + "/share"
	noRepairs := roleUser(t, e, adm, "NoRepairs", without(auth.PermRepairsView, auth.PermRepairsWrite, auth.PermRepairsDelete))

	for _, opt := range []string{"include_repairs", "include_repair_diagnosis"} {
		if code := noRepairs.errorCode(http.MethodPut, path, map[string]any{opt: true}, http.StatusForbidden); code != "auth.forbidden" {
			t.Fatalf("put %s without repairs.view = %q", opt, code)
		}
	}
	// The photo needs no extra permission.
	var got shareResp
	noRepairs.call(http.MethodPut, path, map[string]any{"include_photo": true}, http.StatusCreated, &got)
	if !got.Share.IncludePhoto {
		t.Fatalf("share %+v", got.Share)
	}
	adm.call(http.MethodPut, path, map[string]any{"include_repairs": true}, http.StatusOK, nil)
	if code := noRepairs.errorCode(http.MethodGet, path, nil, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("get share with include_repairs without repairs.view = %q", code)
	}
}
