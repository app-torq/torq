package httpapi

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/app-torq/torq/internal/auth"
)

type inspectionTypeResp struct {
	InspectionType inspectionTypeJSON `json:"inspection_type"`
}

type inspectionResp struct {
	Inspection inspectionJSON `json:"inspection"`
}

// inspectionVehicle creates a vehicle with inspections on and a type "HU"
// (24 months) and returns it with the type.
func inspectionVehicle(t *testing.T, c *client) (vehicleJSON, inspectionTypeJSON) {
	t.Helper()
	v := createVehicle(t, c, 9000)
	var got vehicleResp
	c.call(http.MethodPut, "/vehicles/"+itoa(v.ID)+"/inspection-tracking", map[string]any{"enabled": true}, http.StatusOK, &got)
	if !got.Vehicle.InspectionTracking {
		t.Fatalf("switch %+v", got.Vehicle)
	}
	var ty inspectionTypeResp
	c.call(http.MethodPost, "/vehicles/"+itoa(v.ID)+"/inspection-types", map[string]any{"name": "HU", "interval_months": 24}, http.StatusCreated, &ty)
	return got.Vehicle, ty.InspectionType
}

// inspectionReminders returns the vehicle's reminders that follow an inspection type.
func inspectionReminders(t *testing.T, c *client, vehicleID int64) []reminderJSON {
	t.Helper()
	var rems listResponse[reminderJSON]
	c.call(http.MethodGet, "/reminders?vehicle_id="+itoa(vehicleID)+"&include_paused=true", nil, http.StatusOK, &rems)
	var out []reminderJSON
	for _, r := range rems.Items {
		if r.InspectionTypeID != nil {
			out = append(out, r)
		}
	}
	return out
}

func TestInspectionsCRUD(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 9000)
	vpath := "/vehicles/" + itoa(v.ID)
	if v.InspectionTracking {
		t.Fatal("inspections on by default")
	}
	// Off: writes are refused, reads work.
	if code := adm.errorCode(http.MethodPost, vpath+"/inspection-types", map[string]any{"name": "HU", "interval_months": 24}, http.StatusConflict); code != "inspections.tracking_off" {
		t.Fatalf("type while off %q", code)
	}
	adm.call(http.MethodGet, vpath+"/inspection-types", nil, http.StatusOK, nil)
	if code := adm.errorCode(http.MethodPut, vpath+"/inspection-tracking", map[string]any{}, http.StatusUnprocessableEntity); code != "validation.failed" {
		t.Fatalf("switch without enabled %q", code)
	}

	v2, ty := inspectionVehicle(t, adm)
	vpath = "/vehicles/" + itoa(v2.ID)
	if ty.Name != "HU" || ty.LeadDays != 30 || ty.LatestInspectionID != nil || ty.NextDueDate != nil {
		t.Fatalf("type %+v", ty)
	}
	if code := adm.errorCode(http.MethodPost, vpath+"/inspection-types", map[string]any{"name": "hu", "interval_months": 12}, http.StatusConflict); code != "inspections.type_name_taken" {
		t.Fatalf("duplicate %q", code)
	}
	var bad validationResp
	adm.call(http.MethodPost, vpath+"/inspection-types", map[string]any{"name": "AU", "interval_months": 121}, http.StatusUnprocessableEntity, &bad)
	if bad.Error.Fields["interval_months"] != "validation.range" {
		t.Fatalf("interval %+v", bad.Error)
	}

	var created inspectionResp
	adm.call(http.MethodPost, vpath+"/inspections", map[string]any{
		"inspection_type_id": ty.ID, "inspection_date": "2026-10-01", "odometer_km": 9500, "result": "passed_with_defects",
		"notes": "Report in the folder", "defects": []map[string]any{{"description": "Left low beam misaligned"}, {"description": "Brake hose cracked"}},
	}, http.StatusCreated, &created)
	in := created.Inspection
	if in.InspectionTypeName != "HU" || in.NextDueDate == nil || *in.NextDueDate != "2028-10-01" || len(in.Defects) != 2 ||
		in.Defects[0].RepairID != nil || in.Attachments == nil || in.OdometerKm == nil || *in.OdometerKm != 9500 {
		t.Fatalf("created %+v", in)
	}
	adm.call(http.MethodPost, vpath+"/inspections", map[string]any{
		"inspection_type_id": ty.ID, "inspection_date": "2026-10-02", "result": "passed", "next_due_date": "2026-10-01",
	}, http.StatusUnprocessableEntity, &bad)
	if bad.Error.Fields["next_due_date"] != "inspections.next_due_before_inspection" {
		t.Fatalf("next due %+v", bad.Error)
	}
	adm.call(http.MethodPost, vpath+"/inspections", map[string]any{"inspection_type_id": ty.ID, "inspection_date": "2026-10-02", "result": "ok"}, http.StatusUnprocessableEntity, &bad)
	if bad.Error.Fields["result"] != "validation.invalid_choice" {
		t.Fatalf("result %+v", bad.Error)
	}

	// The odometer is raised and the reading names the inspection.
	var got vehicleResp
	adm.call(http.MethodGet, vpath, nil, http.StatusOK, &got)
	if got.Vehicle.CurrentOdometerKm != 9500 || !got.Vehicle.InspectionTracking {
		t.Fatalf("vehicle %+v", got.Vehicle)
	}
	var rs listResponse[readingJSON]
	adm.call(http.MethodGet, vpath+"/odometer-readings", nil, http.StatusOK, &rs)
	found := false
	for _, r := range rs.Items {
		found = found || (r.Source == "inspection" && r.InspectionID != nil && *r.InspectionID == in.ID)
	}
	if !found {
		t.Fatalf("readings %+v", rs.Items)
	}

	// A PDF of the report.
	path := "/inspections/" + itoa(in.ID)
	if rec := adm.upload(path+"/attachments", "report.pdf", testPDF, "HU report"); rec.Code != http.StatusCreated {
		t.Fatalf("upload %d %s", rec.Code, rec.Body)
	}
	var one inspectionResp
	adm.call(http.MethodGet, path, nil, http.StatusOK, &one)
	if len(one.Inspection.Attachments) != 1 || one.Inspection.Attachments[0].Caption != "HU report" {
		t.Fatalf("attachments %+v", one.Inspection.Attachments)
	}

	// Replace keeps listed defects and drops the others.
	var replaced inspectionResp
	adm.call(http.MethodPut, path, map[string]any{
		"inspection_type_id": ty.ID, "inspection_date": "2026-10-01", "odometer_km": 9500, "result": "failed", "next_due_date": "2026-11-01",
		"defects": []map[string]any{{"id": in.Defects[1].ID, "description": "Brake hose cracked, front left"}, {"description": "Horn"}},
	}, http.StatusOK, &replaced)
	r := replaced.Inspection
	if r.Result != "failed" || *r.NextDueDate != "2026-11-01" || len(r.Defects) != 2 || r.Defects[0].ID != in.Defects[1].ID || r.Notes != "" {
		t.Fatalf("replaced %+v", r)
	}
	adm.call(http.MethodPut, path, map[string]any{
		"inspection_type_id": ty.ID, "inspection_date": "2026-10-01", "result": "failed", "defects": []map[string]any{{"id": in.Defects[0].ID, "description": "x"}},
	}, http.StatusUnprocessableEntity, &bad)
	if bad.Error.Fields["defects.0.id"] != "validation.invalid" {
		t.Fatalf("foreign defect %+v", bad.Error)
	}

	var list struct {
		Inspections []inspectionJSON `json:"inspections"`
	}
	adm.call(http.MethodGet, vpath+"/inspections", nil, http.StatusOK, &list)
	if len(list.Inspections) != 1 || len(list.Inspections[0].Attachments) != 1 || len(list.Inspections[0].Defects) != 2 {
		t.Fatalf("list %+v", list)
	}
	var types struct {
		InspectionTypes []inspectionTypeJSON `json:"inspection_types"`
	}
	adm.call(http.MethodGet, vpath+"/inspection-types", nil, http.StatusOK, &types)
	if len(types.InspectionTypes) != 1 || *types.InspectionTypes[0].LatestInspectionID != in.ID || *types.InspectionTypes[0].NextDueDate != "2026-11-01" {
		t.Fatalf("types %+v", types)
	}

	// Switched off: writes refused (files too), records kept.
	adm.call(http.MethodPut, vpath+"/inspection-tracking", map[string]any{"enabled": false}, http.StatusOK, nil)
	if code := adm.errorCode(http.MethodDelete, path, nil, http.StatusConflict); code != "inspections.tracking_off" {
		t.Fatalf("delete while off %q", code)
	}
	if rec := adm.upload(path+"/attachments", "report.pdf", testPDF, ""); rec.Code != http.StatusConflict {
		t.Fatalf("upload while off %d", rec.Code)
	}
	if code := adm.errorCode(http.MethodDelete, "/attachments/"+itoa(one.Inspection.Attachments[0].ID), nil, http.StatusConflict); code != "inspections.tracking_off" {
		t.Fatalf("delete file while off %q", code)
	}
	adm.call(http.MethodGet, path, nil, http.StatusOK, nil)
	adm.call(http.MethodPut, vpath+"/inspection-tracking", map[string]any{"enabled": true}, http.StatusOK, nil)

	adm.call(http.MethodDelete, path, nil, http.StatusNoContent, nil)
	adm.call(http.MethodGet, path, nil, http.StatusNotFound, nil)
	adm.call(http.MethodPut, "/inspection-types/"+itoa(ty.ID), map[string]any{"name": "TÜV", "interval_months": 24}, http.StatusOK, nil)
	adm.call(http.MethodDelete, "/inspection-types/"+itoa(ty.ID), nil, http.StatusNoContent, nil)
	adm.call(http.MethodGet, vpath+"/inspection-types", nil, http.StatusOK, &types)
	if len(types.InspectionTypes) != 0 {
		t.Fatalf("types after delete %+v", types)
	}
}

func TestInspectionReminder(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v, ty := inspectionVehicle(t, adm)
	vpath := "/vehicles/" + itoa(v.ID)
	if rems := inspectionReminders(t, adm, v.ID); len(rems) != 0 {
		t.Fatalf("reminder without inspection %+v", rems)
	}
	// Today is 2026-10-30: due 2026-11-15 is within the 30 days lead.
	adm.call(http.MethodPost, vpath+"/inspections", map[string]any{
		"inspection_type_id": ty.ID, "inspection_date": "2024-11-15", "result": "passed", "next_due_date": "2026-11-15",
	}, http.StatusCreated, nil)
	rems := inspectionReminders(t, adm, v.ID)
	if len(rems) != 1 || rems[0].Title != "HU" || *rems[0].InspectionTypeID != ty.ID || rems[0].State != "due_soon" ||
		*rems[0].NextDueDate != "2026-11-15" || rems[0].Baseline.Source != "inspection" || rems[0].Baseline.Date != "2024-11-15" {
		t.Fatalf("reminder %+v", rems)
	}
	rpath := "/reminders/" + itoa(rems[0].ID)
	var dash struct {
		Attention []reminderJSON `json:"attention"`
		Vehicles  []vehicleJSON  `json:"vehicles"`
	}
	adm.call(http.MethodGet, "/dashboard", nil, http.StatusOK, &dash)
	if !slices.ContainsFunc(dash.Attention, func(r reminderJSON) bool { return r.ID == rems[0].ID }) {
		t.Fatalf("dashboard %+v", dash.Attention)
	}

	// Managed by the inspections: no edit, delete or done; pause is fine.
	if code := adm.errorCode(http.MethodPatch, rpath, map[string]any{"title": "x", "interval_months": 12}, http.StatusConflict); code != "reminders.inspection_managed" {
		t.Fatalf("patch %q", code)
	}
	if code := adm.errorCode(http.MethodDelete, rpath, nil, http.StatusConflict); code != "reminders.inspection_managed" {
		t.Fatalf("delete %q", code)
	}
	if code := adm.errorCode(http.MethodPost, rpath+"/done", map[string]any{}, http.StatusConflict); code != "reminders.inspection_managed" {
		t.Fatalf("done %q", code)
	}
	adm.call(http.MethodPost, rpath+"/pause", nil, http.StatusOK, nil)
	adm.call(http.MethodPost, rpath+"/resume", nil, http.StatusOK, nil)

	// A newer inspection moves it.
	var newer inspectionResp
	adm.call(http.MethodPost, vpath+"/inspections", map[string]any{
		"inspection_type_id": ty.ID, "inspection_date": "2026-10-20", "result": "passed",
	}, http.StatusCreated, &newer)
	rems = inspectionReminders(t, adm, v.ID)
	if len(rems) != 1 || *rems[0].NextDueDate != "2028-10-20" || rems[0].State != "upcoming" {
		t.Fatalf("moved %+v", rems)
	}

	// Switched off: hidden from lists, counts and GET.
	adm.call(http.MethodPost, vpath+"/inspections", map[string]any{
		"inspection_type_id": ty.ID, "inspection_date": "2026-10-25", "result": "failed", "next_due_date": "2026-10-25",
	}, http.StatusCreated, nil)
	var got vehicleResp
	adm.call(http.MethodGet, vpath, nil, http.StatusOK, &got)
	if got.Vehicle.ReminderCounts.Overdue != 1 {
		t.Fatalf("counts %+v", got.Vehicle.ReminderCounts)
	}
	adm.call(http.MethodPut, vpath+"/inspection-tracking", map[string]any{"enabled": false}, http.StatusOK, &got)
	if got.Vehicle.InspectionTracking || got.Vehicle.ReminderCounts.Overdue != 0 {
		t.Fatalf("vehicle while off %+v", got.Vehicle)
	}
	if rems := inspectionReminders(t, adm, v.ID); len(rems) != 0 {
		t.Fatalf("listed while off %+v", rems)
	}
	adm.call(http.MethodGet, rpath, nil, http.StatusNotFound, nil)
	adm.call(http.MethodPut, vpath+"/inspection-tracking", map[string]any{"enabled": true}, http.StatusOK, nil)
	adm.call(http.MethodGet, rpath, nil, http.StatusOK, nil)

	// No inspection, no reminder.
	adm.call(http.MethodDelete, "/inspection-types/"+itoa(ty.ID), nil, http.StatusNoContent, nil)
	adm.call(http.MethodGet, rpath, nil, http.StatusNotFound, nil)
}

func TestRepairFromDefect(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v, ty := inspectionVehicle(t, adm)
	var created inspectionResp
	adm.call(http.MethodPost, "/vehicles/"+itoa(v.ID)+"/inspections", map[string]any{
		"inspection_type_id": ty.ID, "inspection_date": "2026-10-01", "result": "passed_with_defects",
		"defects": []map[string]any{{"description": "Brake hose cracked, front left"}},
	}, http.StatusCreated, &created)
	d := created.Inspection.Defects[0]
	dpath := "/inspection-defects/" + itoa(d.ID) + "/repair"

	noRepairs := roleUser(t, e, adm, "Inspector", without(auth.PermRepairsWrite, auth.PermRepairsDelete))
	if code := noRepairs.errorCode(http.MethodPost, dpath, nil, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("without repairs.write %q", code)
	}

	var out struct {
		Repair     repairJSON     `json:"repair"`
		Inspection inspectionJSON `json:"inspection"`
	}
	adm.call(http.MethodPost, dpath, nil, http.StatusCreated, &out)
	if out.Repair.Status != "planned" || out.Repair.Title != d.Description || out.Repair.Symptom != d.Description || out.Repair.VehicleID != v.ID {
		t.Fatalf("repair %+v", out.Repair.repairSummaryJSON)
	}
	o := out.Repair.Origin
	if o == nil || o.Kind != "inspection_defect" || *o.InspectionID != created.Inspection.ID || *o.InspectionDate != "2026-10-01" || *o.InspectionTypeName != "HU" {
		t.Fatalf("origin %+v", o)
	}
	ld := out.Inspection.Defects[0]
	if ld.RepairID == nil || *ld.RepairID != out.Repair.ID || ld.Repair == nil || ld.Repair.Status != "planned" {
		t.Fatalf("defect %+v", ld)
	}
	if code := adm.errorCode(http.MethodPost, dpath, nil, http.StatusConflict); code != "inspections.defect_has_repair" {
		t.Fatalf("second project %q", code)
	}

	// Without inspections.view the origin is hidden.
	blind := roleUser(t, e, adm, "Blind", without(auth.PermInspectionsView, auth.PermInspectionsWrite, auth.PermInspectionsDelete))
	rec := blind.do(http.MethodGet, "/repairs/"+itoa(out.Repair.ID), nil)
	var rep struct {
		Repair repairJSON `json:"repair"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil || rep.Repair.Origin != nil {
		t.Fatalf("origin without inspections.view %s", rec.Body)
	}
	if code := blind.errorCode(http.MethodGet, "/vehicles/"+itoa(v.ID)+"/inspections", nil, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("list without inspections.view %q", code)
	}

	noSwitch := roleUser(t, e, adm, "NoSwitch", without(auth.PermInspectionTrackingManage))
	if code := noSwitch.errorCode(http.MethodPut, "/vehicles/"+itoa(v.ID)+"/inspection-tracking", map[string]any{"enabled": false}, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("switch without inspection_tracking.manage %q", code)
	}
}
