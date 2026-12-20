package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/condition"
)

// damageMarkResp is a single-mark response; its mark is decoded into the
// pointer it was made with.
type damageMarkResp struct {
	DamageMark *damageMarkJSON `json:"damage_mark"`
}

func markInto(m *damageMarkJSON) *damageMarkResp { return &damageMarkResp{DamageMark: m} }

// markFields returns the field errors of a validation.failed response.
func markFields(t *testing.T, c *client, method, path string, body any) map[string]string {
	t.Helper()
	rec := c.do(method, path, body)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
	}
	var out struct {
		Error errorPayload `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Error.Code != "validation.failed" {
		t.Fatalf("code %q", out.Error.Code)
	}
	return out.Error.Fields
}

func TestDamageMarksCRUD(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 9000)
	base := "/vehicles/" + itoa(v.ID)

	var empty listResponse[damageMarkJSON]
	adm.call(http.MethodGet, base+"/damage-marks", nil, http.StatusOK, &empty)
	if len(empty.Items) != 0 {
		t.Fatalf("new vehicle has marks %+v", empty.Items)
	}

	var m damageMarkJSON
	adm.call(http.MethodPost, base+"/damage-marks", map[string]any{
		"view": "left", "x": 0.25, "y": 0.75, "kind": "rust", "note": "  Sill bubbling  ",
	}, http.StatusCreated, markInto(&m))
	if m.VehicleID != v.ID || m.View != "left" || m.X != 0.25 || m.Y != 0.75 || m.Kind != "rust" || m.Note != "Sill bubbling" ||
		m.Fixed || m.FindingID != nil || m.Finding != nil || m.Attachments == nil || len(m.Attachments) != 0 {
		t.Fatalf("created %+v", m)
	}
	path := "/damage-marks/" + itoa(m.ID)

	var got damageMarkJSON
	adm.call(http.MethodGet, path, nil, http.StatusOK, markInto(&got))
	if got.ID != m.ID || got.Note != "Sill bubbling" {
		t.Fatalf("get %+v", got)
	}

	// PUT replaces everything; omitted note and fixed take their defaults.
	adm.call(http.MethodPut, path, map[string]any{"view": "rear", "x": 0, "y": 1, "kind": "leak", "fixed": true}, http.StatusOK, markInto(&got))
	if got.View != "rear" || got.X != 0 || got.Y != 1 || got.Kind != "leak" || got.Note != "" || !got.Fixed {
		t.Fatalf("replaced %+v", got)
	}
	adm.call(http.MethodPut, path, map[string]any{"view": "rear", "x": 0, "y": 1, "kind": "leak"}, http.StatusOK, markInto(&got))
	if got.Fixed {
		t.Fatalf("fixed kept %+v", got)
	}

	var second damageMarkJSON
	adm.call(http.MethodPost, base+"/damage-marks", map[string]any{"view": "top", "x": 0.5, "y": 0.5, "kind": "damage"}, http.StatusCreated, markInto(&second))
	var list listResponse[damageMarkJSON]
	adm.call(http.MethodGet, base+"/damage-marks", nil, http.StatusOK, &list)
	if len(list.Items) != 2 || list.Items[0].ID != second.ID || list.Items[1].ID != m.ID {
		t.Fatalf("list %+v", list.Items)
	}

	adm.call(http.MethodDelete, path, nil, http.StatusNoContent, nil)
	adm.errorCode(http.MethodGet, path, nil, http.StatusNotFound)
	adm.errorCode(http.MethodPut, path, map[string]any{"view": "top", "x": 0.5, "y": 0.5, "kind": "damage"}, http.StatusNotFound)
	adm.errorCode(http.MethodDelete, path, nil, http.StatusNotFound)
	adm.errorCode(http.MethodGet, "/vehicles/999999/damage-marks", nil, http.StatusNotFound)
}

func TestDamageMarkValidation(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 9000)
	other := createVehicle(t, adm, 1000)
	base := "/vehicles/" + itoa(v.ID) + "/damage-marks"

	fields := markFields(t, adm, http.MethodPost, base, map[string]any{"view": "roof", "kind": "dent"})
	want := map[string]string{"view": "validation.invalid_choice", "x": "validation.required", "y": "validation.required", "kind": "validation.invalid_choice"}
	for k, code := range want {
		if fields[k] != code {
			t.Errorf("field %s: %q, want %q (%v)", k, fields[k], code, fields)
		}
	}
	long := make([]byte, condition.MaxMarkNote+1)
	for i := range long {
		long[i] = 'a'
	}
	fields = markFields(t, adm, http.MethodPost, base, map[string]any{"view": "top", "x": -0.1, "y": 1.5, "kind": "damage", "note": string(long)})
	if fields["x"] != "validation.range" || fields["y"] != "validation.range" || fields["note"] != "validation.length" {
		t.Errorf("fields %v", fields)
	}
	if code := adm.errorCode(http.MethodPost, base, map[string]any{"view": "top", "x": 0.5, "y": 0.5, "kind": "damage", "color": "red"}, http.StatusBadRequest); code != "request.malformed" {
		t.Errorf("unknown field: %q", code)
	}

	// A finding of another vehicle, or none at all, is refused.
	var rep conditionReportResp
	adm.call(http.MethodPost, "/vehicles/"+itoa(other.ID)+"/condition-reports", map[string]any{"report_date": "2026-10-20"}, http.StatusCreated, &rep)
	var f findingResp
	adm.call(http.MethodPost, "/condition-reports/"+itoa(rep.ConditionReport.ID)+"/areas/leaks/findings", map[string]any{"description": "Oil"}, http.StatusCreated, &f)
	for _, id := range []int64{f.Finding.ID, 999999} {
		fields = markFields(t, adm, http.MethodPost, base, map[string]any{"view": "top", "x": 0.5, "y": 0.5, "kind": "leak", "finding_id": id})
		if fields["finding_id"] != "validation.invalid" {
			t.Errorf("finding %d: %v", id, fields)
		}
	}
}

func TestDamageMarkFindingLink(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 9000)
	base := "/vehicles/" + itoa(v.ID)

	var older, newer conditionReportResp
	adm.call(http.MethodPost, base+"/condition-reports", map[string]any{"report_date": "2026-09-01", "title": "Spring check"}, http.StatusCreated, &older)
	adm.call(http.MethodPost, base+"/condition-reports", map[string]any{"report_date": "2026-10-20", "title": "Autumn check"}, http.StatusCreated, &newer)
	var oldF, rustF, paintF findingResp
	adm.call(http.MethodPost, "/condition-reports/"+itoa(older.ConditionReport.ID)+"/areas/leaks/findings", map[string]any{"description": "Oil drip"}, http.StatusCreated, &oldF)
	adm.call(http.MethodPost, "/condition-reports/"+itoa(newer.ConditionReport.ID)+"/areas/underbody_rust/findings", map[string]any{"description": "Sill rust"}, http.StatusCreated, &rustF)
	adm.call(http.MethodPost, "/condition-reports/"+itoa(newer.ConditionReport.ID)+"/areas/body_paint/findings", map[string]any{"description": "Door chip", "fixed": true}, http.StatusCreated, &paintF)

	var refs listResponse[conditionFindingRefJSON]
	adm.call(http.MethodGet, base+"/condition-findings", nil, http.StatusOK, &refs)
	// Newest report first, then in area display order.
	if len(refs.Items) != 3 || refs.Items[0].ID != paintF.Finding.ID || refs.Items[1].ID != rustF.Finding.ID || refs.Items[2].ID != oldF.Finding.ID {
		t.Fatalf("refs %+v", refs.Items)
	}
	r := refs.Items[0]
	if r.ReportID != newer.ConditionReport.ID || r.ReportDate != "2026-10-20" || r.ReportTitle != "Autumn check" || r.Area != "body_paint" ||
		r.Description != "Door chip" || !r.Fixed || r.RepairLogID != nil {
		t.Fatalf("ref %+v", r)
	}

	var m damageMarkJSON
	adm.call(http.MethodPost, base+"/damage-marks", map[string]any{
		"view": "left", "x": 0.3, "y": 0.8, "kind": "rust", "finding_id": rustF.Finding.ID,
	}, http.StatusCreated, markInto(&m))
	if m.FindingID == nil || *m.FindingID != rustF.Finding.ID || m.Finding == nil || m.Finding.Description != "Sill rust" ||
		m.Finding.ReportID != newer.ConditionReport.ID || m.Finding.Area != "underbody_rust" || m.Finding.Fixed {
		t.Fatalf("linked mark %+v", m)
	}
	var list listResponse[damageMarkJSON]
	adm.call(http.MethodGet, base+"/damage-marks", nil, http.StatusOK, &list)
	if len(list.Items) != 1 || list.Items[0].Finding == nil || list.Items[0].Finding.ID != rustF.Finding.ID {
		t.Fatalf("list %+v", list.Items)
	}

	// Deleting the report unlinks the mark; the mark stays.
	adm.call(http.MethodDelete, "/condition-reports/"+itoa(newer.ConditionReport.ID), nil, http.StatusNoContent, nil)
	var got damageMarkJSON
	adm.call(http.MethodGet, "/damage-marks/"+itoa(m.ID), nil, http.StatusOK, markInto(&got))
	if got.FindingID != nil || got.Finding != nil {
		t.Fatalf("still linked %+v", got)
	}
	adm.call(http.MethodGet, base+"/condition-findings", nil, http.StatusOK, &refs)
	if len(refs.Items) != 1 || refs.Items[0].ID != oldF.Finding.ID {
		t.Fatalf("refs after delete %+v", refs.Items)
	}
}

func TestDamageMarkPermissions(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 9000)
	base := "/vehicles/" + itoa(v.ID)
	var m damageMarkJSON
	adm.call(http.MethodPost, base+"/damage-marks", map[string]any{"view": "front", "x": 0.5, "y": 0.5, "kind": "damage"}, http.StatusCreated, markInto(&m))
	path := "/damage-marks/" + itoa(m.ID)
	photo := uploadPhoto(t, adm, path+"/attachments", testPNG, nil, http.StatusCreated)
	body := map[string]any{"view": "front", "x": 0.4, "y": 0.5, "kind": "damage"}

	// Seeing condition reports allows reading, not changing.
	reader := roleUser(t, e, adm, "Reader", without(auth.PermConditionReportsWrite, auth.PermConditionReportsDelete))
	reader.call(http.MethodGet, base+"/damage-marks", nil, http.StatusOK, nil)
	reader.call(http.MethodGet, base+"/condition-findings", nil, http.StatusOK, nil)
	reader.call(http.MethodGet, path, nil, http.StatusOK, nil)
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, base + "/damage-marks", body},
		{http.MethodPut, path, body},
		{http.MethodDelete, path, nil},
	} {
		if code := reader.errorCode(c.method, c.path, c.body, http.StatusForbidden); code != "auth.forbidden" {
			t.Errorf("reader %s %s: %q", c.method, c.path, code)
		}
	}
	if rec := reader.uploadFields(path+"/attachments", "photo.png", testPNG, nil); rec.Code != http.StatusForbidden {
		t.Errorf("reader upload: %d", rec.Code)
	}
	if rec := reader.do(http.MethodGet, "/attachments/"+itoa(photo.ID), nil); rec.Code != http.StatusOK {
		t.Errorf("reader photo: %d", rec.Code)
	}

	// Deleting needs condition_reports.delete.
	writer := roleUser(t, e, adm, "Writer", without(auth.PermConditionReportsDelete))
	writer.call(http.MethodPut, path, body, http.StatusOK, nil)
	if code := writer.errorCode(http.MethodDelete, path, nil, http.StatusForbidden); code != "auth.forbidden" {
		t.Errorf("writer delete: %q", code)
	}

	// Without condition_reports.view the map and its photos are refused.
	blind := roleUser(t, e, adm, "Blind", without(auth.PermConditionReportsView, auth.PermConditionReportsWrite, auth.PermConditionReportsDelete))
	for _, p := range []string{base + "/damage-marks", base + "/condition-findings", path} {
		if code := blind.errorCode(http.MethodGet, p, nil, http.StatusForbidden); code != "auth.forbidden" {
			t.Errorf("blind %s: %q", p, code)
		}
	}
	if code := blind.errorCode(http.MethodGet, "/attachments/"+itoa(photo.ID), nil, http.StatusForbidden); code != "auth.forbidden" {
		t.Errorf("blind photo: %q", code)
	}

	// Without attachments.view the photos aren't listed.
	noFiles := roleUser(t, e, adm, "NoFiles", without(auth.PermAttachmentsView))
	var got damageMarkJSON
	noFiles.call(http.MethodGet, path, nil, http.StatusOK, markInto(&got))
	var list listResponse[damageMarkJSON]
	noFiles.call(http.MethodGet, base+"/damage-marks", nil, http.StatusOK, &list)
	if len(got.Attachments) != 0 || len(list.Items) != 1 || len(list.Items[0].Attachments) != 0 {
		t.Fatalf("photos without attachments.view %+v %+v", got, list.Items)
	}

	// A user who can't see the vehicle gets not found.
	var role struct {
		Role roleJSON `json:"role"`
	}
	adm.call(http.MethodPost, "/roles", map[string]any{"name": "Outsider", "all_vehicles": false, "permissions": []string{
		string(auth.PermConditionReportsView), string(auth.PermConditionReportsWrite), string(auth.PermConditionReportsDelete),
	}}, http.StatusCreated, &role)
	adm.call(http.MethodPost, "/users", map[string]any{"username": "outsider", "display_name": "Outsider", "password": testPassword, "role_id": role.Role.ID}, http.StatusCreated, nil)
	outsider := e.login("outsider", testPassword)
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, base + "/damage-marks", nil},
		{http.MethodGet, base + "/condition-findings", nil},
		{http.MethodPost, base + "/damage-marks", body},
		{http.MethodGet, path, nil},
		{http.MethodPut, path, body},
		{http.MethodDelete, path, nil},
	} {
		outsider.errorCode(c.method, c.path, c.body, http.StatusNotFound)
	}
}

func TestDamageMarkPhotos(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 9000)
	base := "/vehicles/" + itoa(v.ID)
	var m, other damageMarkJSON
	adm.call(http.MethodPost, base+"/damage-marks", map[string]any{"view": "right", "x": 0.6, "y": 0.4, "kind": "damage"}, http.StatusCreated, markInto(&m))
	adm.call(http.MethodPost, base+"/damage-marks", map[string]any{"view": "top", "x": 0.1, "y": 0.1, "kind": "leak"}, http.StatusCreated, markInto(&other))
	path := "/damage-marks/" + itoa(m.ID)

	photo := uploadPhoto(t, adm, path+"/attachments", testPNG, map[string]string{"caption": "Dent"}, http.StatusCreated)
	if photo.Phase != nil || photo.Caption != "Dent" {
		t.Fatalf("photo %+v", photo)
	}
	if rec := adm.uploadFields(path+"/attachments", "report.pdf", testPDF, nil); rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("pdf on a mark: %d %s", rec.Code, rec.Body)
	}
	if rec := adm.uploadFields("/damage-marks/999999/attachments", "photo.png", testPNG, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown mark: %d %s", rec.Code, rec.Body)
	}

	var got damageMarkJSON
	adm.call(http.MethodGet, path, nil, http.StatusOK, markInto(&got))
	if len(got.Attachments) != 1 || got.Attachments[0].ID != photo.ID {
		t.Fatalf("mark photos %+v", got.Attachments)
	}
	var list listResponse[damageMarkJSON]
	adm.call(http.MethodGet, base+"/damage-marks", nil, http.StatusOK, &list)
	for _, it := range list.Items {
		want := 0
		if it.ID == m.ID {
			want = 1
		}
		if len(it.Attachments) != want {
			t.Fatalf("list photos of %d: %+v", it.ID, it.Attachments)
		}
	}

	// Deleting the mark removes its photos.
	adm.call(http.MethodDelete, path, nil, http.StatusNoContent, nil)
	adm.errorCode(http.MethodGet, "/attachments/"+itoa(photo.ID), nil, http.StatusNotFound)
}

func TestDamageMarkLimit(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 9000)
	if _, err := e.srv.DB.Writer.ExecContext(context.Background(), `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO damage_marks (vehicle_id, view, pos_x, pos_y, kind, created_at, updated_at)
		SELECT ?, 'top', 0.5, 0.5, 'damage', 'x', 'x' FROM n`, condition.MaxDamageMarks, v.ID); err != nil {
		t.Fatal(err)
	}
	if code := adm.errorCode(http.MethodPost, "/vehicles/"+itoa(v.ID)+"/damage-marks", map[string]any{
		"view": "top", "x": 0.5, "y": 0.5, "kind": "damage",
	}, http.StatusConflict); code != condition.CodeDamageMarksLimit {
		t.Fatalf("limit: %q", code)
	}
}
