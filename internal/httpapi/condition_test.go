package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/auth"
)

type conditionReportResp struct {
	ConditionReport conditionReportJSON `json:"condition_report"`
}

type conditionListResp struct {
	ConditionReports []conditionReportSummaryJSON `json:"condition_reports"`
}

type findingResp struct {
	Finding conditionFindingJSON `json:"finding"`
}

type findingRepairResp struct {
	Repair  repairJSON           `json:"repair"`
	Finding conditionFindingJSON `json:"finding"`
}

func reportArea(t *testing.T, r conditionReportJSON, area string) conditionAreaJSON {
	t.Helper()
	for _, a := range r.Areas {
		if a.Area == area {
			return a
		}
	}
	t.Fatalf("no area %s in %+v", area, r.Areas)
	return conditionAreaJSON{}
}

// conditionReadings returns the vehicle's odometer readings from condition reports.
func conditionReadings(t *testing.T, c *client, vehicleID int64) []readingJSON {
	t.Helper()
	var rs listResponse[readingJSON]
	c.call(http.MethodGet, "/vehicles/"+itoa(vehicleID)+"/odometer-readings", nil, http.StatusOK, &rs)
	var out []readingJSON
	for _, r := range rs.Items {
		if r.Source == "condition_report" {
			out = append(out, r)
		}
	}
	return out
}

// uploadPhoto uploads content to path with fields and returns the attachment.
func uploadPhoto(t *testing.T, c *client, path string, content []byte, fields map[string]string, want int) attachmentJSON {
	t.Helper()
	rec := c.uploadFields(path, "photo.png", content, fields)
	if rec.Code != want {
		t.Fatalf("upload %s: %d %s", path, rec.Code, rec.Body)
	}
	var out struct {
		Attachment attachmentJSON `json:"attachment"`
	}
	if want == http.StatusCreated {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
	}
	return out.Attachment
}

func TestConditionReportsCRUD(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 9000)
	vpath := "/vehicles/" + itoa(v.ID)
	base := vpath + "/condition-reports"

	var list conditionListResp
	adm.call(http.MethodGet, base, nil, http.StatusOK, &list)
	if len(list.ConditionReports) != 0 {
		t.Fatalf("empty list %+v", list)
	}

	var created conditionReportResp
	adm.call(http.MethodPost, base, map[string]any{
		"report_date": "2026-10-20", "odometer_km": 9500, "title": " Before winter ", "notes": "Walk-around",
		"areas":        []map[string]any{{"area": "brakes", "rating": "poor", "note": "Pads low"}, {"area": "body_paint", "rating": "good"}},
		"measurements": map[string]any{"pad_front_mm": 3.5, "tread_front_left_mm": 6.2},
	}, http.StatusCreated, &created)
	rep := created.ConditionReport
	if rep.VehicleID != v.ID || rep.Title != "Before winter" || rep.Notes != "Walk-around" || rep.OdometerKm == nil || *rep.OdometerKm != 9500 ||
		rep.Measurements.PadFrontMm == nil || *rep.Measurements.PadFrontMm != 3.5 || rep.Measurements.DiscFrontMm != nil {
		t.Fatalf("created %+v", rep)
	}
	wantAreas := []string{"body_paint", "interior", "underbody_rust", "leaks", "tyres", "brakes"}
	if len(rep.Areas) != len(wantAreas) {
		t.Fatalf("areas %+v", rep.Areas)
	}
	for i, a := range rep.Areas {
		if a.Area != wantAreas[i] || a.Attachments == nil || a.Findings == nil {
			t.Fatalf("area %d %+v", i, a)
		}
	}
	if a := reportArea(t, rep, "brakes"); a.Rating != "poor" || a.Note != "Pads low" {
		t.Fatalf("brakes %+v", a)
	}
	if rep.Ratings != (conditionRatingsJSON{Good: 1, Poor: 1, NotChecked: 4}) {
		t.Fatalf("ratings %+v", rep.Ratings)
	}

	// The odometer is raised and the reading names the report.
	var got vehicleResp
	adm.call(http.MethodGet, vpath, nil, http.StatusOK, &got)
	if got.Vehicle.CurrentOdometerKm != 9500 {
		t.Fatalf("odometer %d", got.Vehicle.CurrentOdometerKm)
	}
	rs := conditionReadings(t, adm, v.ID)
	if len(rs) != 1 || rs[0].ConditionReportID == nil || *rs[0].ConditionReportID != rep.ID || rs[0].OdometerKm != 9500 {
		t.Fatalf("readings %+v", rs)
	}

	// Findings.
	path := "/condition-reports/" + itoa(rep.ID)
	var f1, f2 findingResp
	adm.call(http.MethodPost, path+"/areas/brakes/findings", map[string]any{"description": "Front pads at 3 mm"}, http.StatusCreated, &f1)
	adm.call(http.MethodPost, path+"/areas/brakes/findings", map[string]any{"description": "Disc lip", "fixed": true}, http.StatusCreated, &f2)
	if f1.Finding.Area != "brakes" || f1.Finding.Fixed || f1.Finding.RepairID != nil || f1.Finding.Repair != nil || !f2.Finding.Fixed {
		t.Fatalf("findings %+v %+v", f1.Finding, f2.Finding)
	}
	if code := adm.errorCode(http.MethodPost, path+"/areas/roof/findings", map[string]any{"description": "x"}, http.StatusNotFound); code != "not_found" {
		t.Fatalf("unknown area %q", code)
	}
	var bad validationResp
	adm.call(http.MethodPost, path+"/areas/leaks/findings", map[string]any{"description": " "}, http.StatusUnprocessableEntity, &bad)
	if bad.Error.Fields["description"] != "validation.required" {
		t.Fatalf("empty finding %+v", bad.Error)
	}
	fpath := "/condition-findings/" + itoa(f1.Finding.ID)
	var upd findingResp
	adm.call(http.MethodPut, fpath, map[string]any{"description": "Front pads at 2 mm", "fixed": true}, http.StatusOK, &upd)
	if !upd.Finding.Fixed || upd.Finding.Description != "Front pads at 2 mm" {
		t.Fatalf("updated %+v", upd.Finding)
	}
	// fixed omitted keeps it.
	adm.call(http.MethodPut, fpath, map[string]any{"description": "Front pads at 2 mm"}, http.StatusOK, &upd)
	if !upd.Finding.Fixed {
		t.Fatalf("fixed dropped %+v", upd.Finding)
	}
	adm.call(http.MethodDelete, "/condition-findings/"+itoa(f2.Finding.ID), nil, http.StatusNoContent, nil)

	// Replace: listed areas change, others and findings stay.
	var replaced conditionReportResp
	adm.call(http.MethodPut, path, map[string]any{
		"report_date": "2026-10-21", "odometer_km": 9600, "areas": []map[string]any{{"area": "leaks", "rating": "fair", "note": "Damp"}},
		"measurements": map[string]any{"disc_front_mm": 24},
	}, http.StatusOK, &replaced)
	rep = replaced.ConditionReport
	if rep.ReportDate != "2026-10-21" || rep.Title != "" || rep.Measurements.PadFrontMm != nil || rep.Measurements.DiscFrontMm == nil {
		t.Fatalf("replaced %+v", rep)
	}
	if a := reportArea(t, rep, "brakes"); a.Rating != "poor" || len(a.Findings) != 1 || a.Findings[0].ID != f1.Finding.ID {
		t.Fatalf("brakes after replace %+v", a)
	}
	if a := reportArea(t, rep, "leaks"); a.Rating != "fair" || a.Note != "Damp" {
		t.Fatalf("leaks after replace %+v", a)
	}
	if rs := conditionReadings(t, adm, v.ID); len(rs) != 1 || rs[0].OdometerKm != 9600 {
		t.Fatalf("readings after replace %+v", rs)
	}

	// List summary.
	adm.call(http.MethodPost, base, map[string]any{"report_date": "2026-04-01"}, http.StatusCreated, nil)
	adm.call(http.MethodGet, base, nil, http.StatusOK, &list)
	if len(list.ConditionReports) != 2 || list.ConditionReports[0].ID != rep.ID {
		t.Fatalf("list %+v", list)
	}
	s := list.ConditionReports[0]
	if s.Findings != 1 || s.OpenFindings != 0 || s.Ratings != (conditionRatingsJSON{Fair: 1, Poor: 1, Good: 1, NotChecked: 3}) ||
		len(s.Areas) != 6 || s.Areas[3] != (conditionAreaRatingJSON{Area: "leaks", Rating: "fair"}) {
		t.Fatalf("summary %+v", s)
	}

	// Validation.
	adm.call(http.MethodPost, base, map[string]any{
		"report_date": "2026-10-31", "title": strings.Repeat("x", 121),
		"areas":        []map[string]any{{"area": "roof"}},
		"measurements": map[string]any{"tread_rear_mm": 50.1, "disc_rear_mm": 100.1, "pad_rear_mm": 50},
	}, http.StatusUnprocessableEntity, &bad)
	if bad.Error.Fields["report_date"] != "validation.future_date" || bad.Error.Fields["title"] != "validation.length" ||
		bad.Error.Fields["areas"] != "validation.invalid_choice" || bad.Error.Fields["measurements.tread_rear_mm"] != "validation.range" ||
		bad.Error.Fields["measurements.disc_rear_mm"] != "validation.range" || bad.Error.Fields["measurements.pad_rear_mm"] != "" {
		t.Fatalf("validation %+v", bad.Error)
	}

	// Delete takes the reading and findings with it.
	adm.call(http.MethodDelete, path, nil, http.StatusNoContent, nil)
	if rs := conditionReadings(t, adm, v.ID); len(rs) != 0 {
		t.Fatalf("readings after delete %+v", rs)
	}
	adm.errorCode(http.MethodGet, path, nil, http.StatusNotFound)
	adm.errorCode(http.MethodPut, fpath, map[string]any{"description": "x"}, http.StatusNotFound)
}

func TestConditionPhotos(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 9000)
	var created conditionReportResp
	adm.call(http.MethodPost, "/vehicles/"+itoa(v.ID)+"/condition-reports", map[string]any{"report_date": "2026-10-20"}, http.StatusCreated, &created)
	path := "/condition-reports/" + itoa(created.ConditionReport.ID)

	area := uploadPhoto(t, adm, path+"/areas/body_paint/attachments", testPNG, map[string]string{"caption": "Door"}, http.StatusCreated)
	if area.Phase != nil {
		t.Fatalf("area photo has a phase %+v", area)
	}
	rec := adm.uploadFields(path+"/areas/body_paint/attachments", "report.pdf", testPDF, nil)
	if rec.Code != http.StatusUnsupportedMediaType || !strings.Contains(rec.Body.String(), "attachment.not_image") {
		t.Fatalf("pdf on an area: %d %s", rec.Code, rec.Body)
	}
	if rec := adm.uploadFields(path+"/areas/roof/attachments", "photo.png", testPNG, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown area: %d %s", rec.Code, rec.Body)
	}

	var f findingResp
	adm.call(http.MethodPost, path+"/areas/body_paint/findings", map[string]any{"description": "Scratch on door"}, http.StatusCreated, &f)
	fpath := "/condition-findings/" + itoa(f.Finding.ID)
	before := uploadPhoto(t, adm, fpath+"/attachments", testPNG, nil, http.StatusCreated)
	if before.Phase == nil || *before.Phase != "before" {
		t.Fatalf("open finding photo %+v", before)
	}
	override := uploadPhoto(t, adm, fpath+"/attachments", testPNG, map[string]string{"phase": "after"}, http.StatusCreated)
	if override.Phase == nil || *override.Phase != "after" {
		t.Fatalf("phase override %+v", override)
	}
	if rec := adm.uploadFields(fpath+"/attachments", "photo.png", testPNG, map[string]string{"phase": "during"}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad phase: %d %s", rec.Code, rec.Body)
	}
	if rec := adm.uploadFields(fpath+"/attachments", "report.pdf", testPDF, nil); rec.Code != http.StatusUnsupportedMediaType || !strings.Contains(rec.Body.String(), "attachment.not_image") {
		t.Fatalf("pdf on a finding: %d %s", rec.Code, rec.Body)
	}
	adm.call(http.MethodPut, fpath, map[string]any{"description": "Scratch on door", "fixed": true}, http.StatusOK, nil)
	after := uploadPhoto(t, adm, fpath+"/attachments", testPNG, nil, http.StatusCreated)
	if after.Phase == nil || *after.Phase != "after" {
		t.Fatalf("fixed finding photo %+v", after)
	}
	override = uploadPhoto(t, adm, fpath+"/attachments", testPNG, map[string]string{"phase": "before"}, http.StatusCreated)
	if override.Phase == nil || *override.Phase != "before" {
		t.Fatalf("phase override on a fixed finding %+v", override)
	}

	var got conditionReportResp
	adm.call(http.MethodGet, path, nil, http.StatusOK, &got)
	body := reportArea(t, got.ConditionReport, "body_paint")
	if len(body.Attachments) != 1 || body.Attachments[0].ID != area.ID || len(body.Findings) != 1 || len(body.Findings[0].Attachments) != 4 {
		t.Fatalf("photos on the report %+v", body)
	}

	// Without attachments.view the photos aren't listed.
	blind := roleUser(t, e, adm, "NoFiles", without(auth.PermAttachmentsView))
	blind.call(http.MethodGet, path, nil, http.StatusOK, &got)
	body = reportArea(t, got.ConditionReport, "body_paint")
	if len(body.Attachments) != 0 || len(body.Findings[0].Attachments) != 0 {
		t.Fatalf("photos without attachments.view %+v", body)
	}

	// Deleting the report removes the files.
	adm.call(http.MethodDelete, path, nil, http.StatusNoContent, nil)
	for _, id := range []int64{area.ID, before.ID, after.ID} {
		adm.errorCode(http.MethodGet, "/attachments/"+itoa(id), nil, http.StatusNotFound)
	}
}

func TestRepairFromFinding(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 9000)
	var created conditionReportResp
	adm.call(http.MethodPost, "/vehicles/"+itoa(v.ID)+"/condition-reports", map[string]any{"report_date": "2026-10-20"}, http.StatusCreated, &created)
	rep := created.ConditionReport
	long := strings.Repeat("Rust starting at rear wheel arch left ", 5) + "and sill"
	var f findingResp
	adm.call(http.MethodPost, "/condition-reports/"+itoa(rep.ID)+"/areas/underbody_rust/findings", map[string]any{"description": long}, http.StatusCreated, &f)
	fpath := "/condition-findings/" + itoa(f.Finding.ID)
	photo := uploadPhoto(t, adm, fpath+"/attachments", testPNG, map[string]string{"caption": "Arch"}, http.StatusCreated)

	// Writing condition reports isn't enough: it takes repairs.write.
	noRepairs := roleUser(t, e, adm, "Inspector", without(auth.PermRepairsWrite, auth.PermRepairsDelete))
	if code := noRepairs.errorCode(http.MethodPost, fpath+"/repair", nil, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("without repairs.write %q", code)
	}

	var out findingRepairResp
	adm.call(http.MethodPost, fpath+"/repair", nil, http.StatusCreated, &out)
	r := out.Repair
	if r.Status != "planned" || r.Symptom != strings.TrimSpace(long) || r.VehicleID != v.ID {
		t.Fatalf("repair %+v", r.repairSummaryJSON)
	}
	if n := len([]rune(r.Title)); n > 120 || !strings.HasSuffix(r.Title, "…") || !strings.HasPrefix(long, strings.TrimSuffix(r.Title, "…")) {
		t.Fatalf("title %q (%d)", r.Title, n)
	}
	if len(r.Attachments) != 1 || r.Attachments[0].ID == photo.ID || r.Attachments[0].Caption != "Arch" || r.Attachments[0].Phase != nil {
		t.Fatalf("copied photos %+v", r.Attachments)
	}
	if r.Origin == nil || r.Origin.Kind != "condition_finding" || *r.Origin.ConditionReportID != rep.ID ||
		*r.Origin.ReportDate != "2026-10-20" || *r.Origin.Area != "underbody_rust" {
		t.Fatalf("origin %+v", r.Origin)
	}
	if out.Finding.RepairID == nil || *out.Finding.RepairID != r.ID || out.Finding.Repair == nil ||
		*out.Finding.Repair != (findingRepairJSON{ID: r.ID, Title: r.Title, Status: "planned"}) {
		t.Fatalf("finding %+v", out.Finding)
	}
	if code := adm.errorCode(http.MethodPost, fpath+"/repair", nil, http.StatusConflict); code != "condition.finding_has_repair" {
		t.Fatalf("second project %q", code)
	}

	// The project keeps its copy when the finding's photo goes.
	adm.call(http.MethodDelete, "/attachments/"+itoa(photo.ID), nil, http.StatusNoContent, nil)
	var got repairResp
	adm.call(http.MethodGet, "/repairs/"+itoa(r.ID), nil, http.StatusOK, &got)
	if len(got.Repair.Attachments) != 1 || got.Repair.Origin == nil {
		t.Fatalf("repair after photo delete %+v %+v", got.Repair.Attachments, got.Repair.Origin)
	}
	adm.call(http.MethodGet, "/attachments/"+itoa(got.Repair.Attachments[0].ID), nil, http.StatusOK, nil)

	// The origin needs condition_reports.view; the finding's repair needs repairs.view.
	noCondition := roleUser(t, e, adm, "Mechanic", without(auth.PermConditionReportsView, auth.PermConditionReportsWrite, auth.PermConditionReportsDelete))
	noCondition.call(http.MethodGet, "/repairs/"+itoa(r.ID), nil, http.StatusOK, &got)
	if got.Repair.Origin != nil {
		t.Fatalf("origin without condition_reports.view %+v", got.Repair.Origin)
	}
	noRepairView := roleUser(t, e, adm, "Surveyor", without(auth.PermRepairsView, auth.PermRepairsWrite, auth.PermRepairsDelete))
	var rep2 conditionReportResp
	noRepairView.call(http.MethodGet, "/condition-reports/"+itoa(rep.ID), nil, http.StatusOK, &rep2)
	fd := reportArea(t, rep2.ConditionReport, "underbody_rust").Findings[0]
	if fd.RepairID == nil || *fd.RepairID != r.ID || fd.Repair != nil {
		t.Fatalf("finding without repairs.view %+v", fd)
	}

	// Deleting the project frees the finding; deleting the report keeps a project.
	adm.call(http.MethodDelete, "/repairs/"+itoa(r.ID), nil, http.StatusNoContent, nil)
	adm.call(http.MethodPost, fpath+"/repair", nil, http.StatusCreated, &out)
	adm.call(http.MethodDelete, "/condition-reports/"+itoa(rep.ID), nil, http.StatusNoContent, nil)
	adm.call(http.MethodGet, "/repairs/"+itoa(out.Repair.ID), nil, http.StatusOK, &got)
	if got.Repair.Origin != nil || len(got.Repair.Attachments) != 0 {
		t.Fatalf("repair after report delete %+v %+v", got.Repair.Origin, got.Repair.Attachments)
	}
}

func TestConditionPermissions(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 9000)
	base := "/vehicles/" + itoa(v.ID) + "/condition-reports"
	var created conditionReportResp
	adm.call(http.MethodPost, base, map[string]any{"report_date": "2026-10-20", "notes": "Seen at the dealer"}, http.StatusCreated, &created)
	path := "/condition-reports/" + itoa(created.ConditionReport.ID)
	var f findingResp
	adm.call(http.MethodPost, path+"/areas/leaks/findings", map[string]any{"description": "Oil"}, http.StatusCreated, &f)
	fpath := "/condition-findings/" + itoa(f.Finding.ID)

	// The built-in Viewer reads but doesn't change.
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
	adm.call(http.MethodPost, "/users", map[string]any{"username": "vera", "display_name": "Vera", "password": testPassword, "role_id": viewerRole}, http.StatusCreated, nil)
	viewer := e.login("vera", testPassword)
	viewer.call(http.MethodGet, base, nil, http.StatusOK, nil)
	viewer.call(http.MethodGet, path, nil, http.StatusOK, nil)
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, base, map[string]any{"report_date": "2026-10-20"}},
		{http.MethodPut, path, map[string]any{"report_date": "2026-10-20"}},
		{http.MethodDelete, path, nil},
		{http.MethodPost, path + "/areas/leaks/findings", map[string]any{"description": "x"}},
		{http.MethodPut, fpath, map[string]any{"description": "x"}},
		{http.MethodDelete, fpath, nil},
		{http.MethodPost, fpath + "/repair", nil},
	} {
		if code := viewer.errorCode(c.method, c.path, c.body, http.StatusForbidden); code != "auth.forbidden" {
			t.Errorf("viewer %s %s: %q", c.method, c.path, code)
		}
	}
	if rec := viewer.uploadFields(fpath+"/attachments", "photo.png", testPNG, nil); rec.Code != http.StatusForbidden {
		t.Errorf("viewer upload: %d", rec.Code)
	}

	// Without delete permission.
	noDelete := roleUser(t, e, adm, "NoDelete", without(auth.PermConditionReportsDelete))
	noDelete.call(http.MethodPut, fpath, map[string]any{"description": "Oil at sump"}, http.StatusOK, nil)
	noDelete.errorCode(http.MethodDelete, path, nil, http.StatusForbidden)

	// Notes the role doesn't see are hidden and kept on replace.
	blind := roleUser(t, e, adm, "Blind", without(auth.PermNotesView))
	var got conditionReportResp
	blind.call(http.MethodPut, path, map[string]any{"report_date": "2026-10-19", "notes": "overwritten"}, http.StatusOK, &got)
	if got.ConditionReport.Notes != "" {
		t.Fatalf("notes shown %+v", got.ConditionReport)
	}
	adm.call(http.MethodGet, path, nil, http.StatusOK, &got)
	if got.ConditionReport.Notes != "Seen at the dealer" || got.ConditionReport.ReportDate != "2026-10-19" {
		t.Fatalf("notes not kept %+v", got.ConditionReport)
	}
}

func TestRepairTitle(t *testing.T) {
	for in, want := range map[string]string{
		"  Rust at\nrear arch ":     "Rust at rear arch",
		strings.Repeat("a", 120):    strings.Repeat("a", 120),
		strings.Repeat("a", 130):    strings.Repeat("a", 119) + "…",
		strings.Repeat("word ", 30): strings.TrimSpace(strings.Repeat("word ", 24)) + "…",
	} {
		if got := repairTitle(in); got != want {
			t.Errorf("repairTitle(%q) = %q, want %q", in, got, want)
		}
	}
}
