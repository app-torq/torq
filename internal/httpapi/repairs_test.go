package httpapi

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type repairResp struct {
	Repair repairJSON `json:"repair"`
}

func (c *client) uploadFields(path, filename string, content []byte, fields map[string]string) *httptest.ResponseRecorder {
	c.e.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	fw, _ := mw.CreateFormFile("file", filename)
	_, _ = fw.Write(content)
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1"+path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Torq-Request", "1")
	if c.cookie != nil {
		req.AddCookie(c.cookie)
	}
	rec := httptest.NewRecorder()
	c.e.h.ServeHTTP(rec, req)
	return rec
}

func (c *client) upload(path, filename string, content []byte, caption string) *httptest.ResponseRecorder {
	c.e.t.Helper()
	var fields map[string]string
	if caption != "" {
		fields = map[string]string{"caption": caption}
	}
	return c.uploadFields(path, filename, content, fields)
}

var testPDF = []byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\n")

func TestRepairContract(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	v := createVehicle(t, c, 215200)

	var created repairResp
	c.call(http.MethodPost, "/repairs", map[string]any{
		"vehicle_id": v.ID, "title": "Injector seal replacement", "symptom": "rough idle, P0201",
		"fault_codes":  []string{"P0201", "p0300"},
		"torque_specs": []map[string]any{{"label": "Injector clamp bolt", "value_nm": 7, "note": "+ 90°"}},
	}, http.StatusCreated, &created)
	r := created.Repair
	if r.Status != "planned" || len(r.FaultCodes) != 2 || len(r.TorqueSpecs) != 1 || r.PartStatusCounts["needed"] != 0 {
		t.Fatalf("created %+v", r)
	}
	base := "/repairs/" + itoa(r.ID)

	for _, name := range []string{"Seal", "Bolt"} {
		c.call(http.MethodPost, base+"/parts", map[string]any{"name": name, "quantity": 4, "unit_cost_cents": 250, "oem_part_number": "A611-" + name}, http.StatusCreated, nil)
	}
	var part struct {
		Part partJSON `json:"part"`
	}
	c.call(http.MethodPost, base+"/parts", map[string]any{"name": "Return line", "unit_cost_cents": 1999}, http.StatusCreated, &part)
	if part.Part.LineTotalCents != 1999 || part.Part.Status != "needed" {
		t.Fatalf("part %+v", part.Part)
	}
	c.call(http.MethodPatch, "/repair-parts/"+itoa(part.Part.ID), map[string]any{"status": "ordered"}, http.StatusOK, &part)
	if part.Part.Status != "ordered" || part.Part.Name != "Return line" {
		t.Fatalf("patched part %+v", part.Part)
	}

	// PATCH keeps omitted lists, replaces provided ones.
	var got repairResp
	c.call(http.MethodPatch, base, map[string]any{"root_cause": "worn copper seals", "special_tools": "E12 Torx\nInjector puller"}, http.StatusOK, &got)
	if len(got.Repair.FaultCodes) != 2 || got.Repair.RootCause != "worn copper seals" || got.Repair.PartsTotalCents != 4*250*2+1999 {
		t.Fatalf("patched %+v", got.Repair)
	}
	c.call(http.MethodPatch, base, map[string]any{"fault_codes": []string{"P0201"}}, http.StatusOK, &got)
	if len(got.Repair.FaultCodes) != 1 {
		t.Fatalf("fault codes %v", got.Repair.FaultCodes)
	}
	if code := c.errorCode(http.MethodPatch, base, map[string]any{"status": "completed"}, http.StatusBadRequest); code != "repair.status_use_status_endpoint" {
		t.Fatalf("code %q", code)
	}

	c.call(http.MethodPost, base+"/status", map[string]any{"status": "waiting_on_parts"}, http.StatusOK, nil)
	var list listResponse[repairSummaryJSON]
	c.call(http.MethodGet, "/repairs?status=planned&status=waiting_on_parts", nil, http.StatusOK, &list)
	if list.Total != 1 || list.Items[0].PartStatusCounts["ordered"] != 1 {
		t.Fatalf("list %+v", list)
	}
	c.call(http.MethodGet, "/repairs?q=P0201", nil, http.StatusOK, &list)
	if list.Total != 1 {
		t.Fatal("fault code search failed")
	}
	c.call(http.MethodGet, "/repairs?q=A611-Bolt", nil, http.StatusOK, &list)
	if list.Total != 1 {
		t.Fatal("part number search failed")
	}

	if code := c.errorCode(http.MethodPost, base+"/status", map[string]any{"status": "completed", "completed_on": "2026-10-30"}, http.StatusUnprocessableEntity); code != "validation.failed" {
		t.Fatalf("code %q", code)
	}
	var done struct {
		Repair  repairJSON  `json:"repair"`
		Vehicle vehicleJSON `json:"vehicle"`
	}
	c.call(http.MethodPost, base+"/status", map[string]any{"status": "completed", "completed_on": "2026-10-30", "completion_odometer_km": 216000}, http.StatusOK, &done)
	if done.Vehicle.CurrentOdometerKm != 216000 || done.Repair.Status != "completed" {
		t.Fatalf("done %+v %+v", done.Repair.Status, done.Vehicle.CurrentOdometerKm)
	}

	// Dashboard open repairs excludes completed ones.
	var dash struct {
		OpenRepairs []repairSummaryJSON `json:"open_repairs"`
	}
	c.call(http.MethodGet, "/dashboard", nil, http.StatusOK, &dash)
	if len(dash.OpenRepairs) != 0 {
		t.Fatalf("open repairs %+v", dash.OpenRepairs)
	}

	// Attachment upload, serving headers, file cleanup on owner delete.
	rec := c.upload(base+"/attachments", "manual.pdf", testPDF, "before")
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload %d %s", rec.Code, rec.Body)
	}
	var att struct {
		Attachment attachmentJSON `json:"attachment"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &att)
	if att.Attachment.Caption != "before" || att.Attachment.MimeType != "application/pdf" {
		t.Fatalf("attachment %+v", att.Attachment)
	}
	serve := c.do(http.MethodGet, "/attachments/"+itoa(att.Attachment.ID), nil)
	h := serve.Header()
	if serve.Code != 200 || h.Get("Content-Type") != "application/pdf" || h.Get("X-Content-Type-Options") != "nosniff" ||
		h.Get("Content-Security-Policy") != "sandbox" || !strings.HasPrefix(h.Get("Content-Disposition"), "inline") {
		t.Fatalf("serve %d %v", serve.Code, h)
	}
	if rec := c.upload(base+"/attachments", "evil.png", []byte("<html><script>x</script></html>"), ""); rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("html upload: %d", rec.Code)
	}
	files := func() int {
		n := 0
		_ = filepath.Walk(filepath.Join(e.cfg.DataDir, "attachments"), func(_ string, info os.FileInfo, _ error) error {
			if info != nil && !info.IsDir() {
				n++
			}
			return nil
		})
		return n
	}
	if files() != 1 {
		t.Fatalf("files on disk: %d", files())
	}
	c.call(http.MethodDelete, base, nil, http.StatusNoContent, nil)
	if files() != 0 {
		t.Fatal("attachment file not removed with repair")
	}
	c.errorCode(http.MethodGet, "/attachments/"+itoa(att.Attachment.ID), nil, http.StatusNotFound)

	// Reopened/completed odometer reading is removed when the repair is deleted; odometer is not lowered.
	var veh vehicleResp
	c.call(http.MethodGet, "/vehicles/"+itoa(v.ID), nil, http.StatusOK, &veh)
	if veh.Vehicle.CurrentOdometerKm != 216000 {
		t.Fatalf("odometer lowered to %d", veh.Vehicle.CurrentOdometerKm)
	}
}

func TestAvatarUpload(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	v := createVehicle(t, c, 1)
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)
	req := func() *httptest.ResponseRecorder {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("file", "car.png")
		_, _ = fw.Write(png)
		_ = mw.Close()
		r := httptest.NewRequest(http.MethodPut, "/api/v1/vehicles/"+itoa(v.ID)+"/avatar", &buf)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		r.Header.Set("X-Torq-Request", "1")
		r.AddCookie(c.cookie)
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, r)
		return rec
	}
	for i := 0; i < 2; i++ { // second upload replaces the first
		if rec := req(); rec.Code != http.StatusOK {
			t.Fatalf("avatar %d %s", rec.Code, rec.Body)
		}
	}
	var got vehicleResp
	c.call(http.MethodGet, "/vehicles/"+itoa(v.ID), nil, http.StatusOK, &got)
	if got.Vehicle.AvatarURL == nil {
		t.Fatal("avatar_url missing")
	}
	c.call(http.MethodDelete, "/vehicles/"+itoa(v.ID)+"/avatar", nil, http.StatusNoContent, nil)
	c.call(http.MethodGet, "/vehicles/"+itoa(v.ID), nil, http.StatusOK, &got)
	if got.Vehicle.AvatarURL != nil {
		t.Fatal("avatar not removed")
	}
}

// TestRepairInputBounds: out-of-range numbers are validation errors, not
// database failures.
func TestRepairInputBounds(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	v := createVehicle(t, c, 215200)
	var created repairResp
	c.call(http.MethodPost, "/repairs", map[string]any{"vehicle_id": v.ID, "title": "Bounds"}, http.StatusCreated, &created)
	base := "/repairs/" + itoa(created.Repair.ID)
	for _, body := range []map[string]any{
		{"name": "Many", "quantity": 1_000_001},
		{"name": "Dear", "unit_cost_cents": int64(10_000_000_001)},
	} {
		c.errorCode(http.MethodPost, base+"/parts", body, http.StatusUnprocessableEntity)
	}
	c.call(http.MethodPost, base+"/status", map[string]any{"status": "completed", "completed_on": "2026-10-30", "completion_odometer_km": 216000}, http.StatusOK, nil)
	c.errorCode(http.MethodPatch, base, map[string]any{"title": "Bounds", "completion_odometer_km": -5}, http.StatusUnprocessableEntity)
}

func TestWorkLogHTTP(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	v := createVehicle(t, c, 215200)

	var p1, p2 repairResp
	c.call(http.MethodPost, "/repairs", map[string]any{"vehicle_id": v.ID, "title": "Project One"}, http.StatusCreated, &p1)
	c.call(http.MethodPost, "/repairs", map[string]any{"vehicle_id": v.ID, "title": "Project Two"}, http.StatusCreated, &p2)
	if len(p1.Repair.WorkLog) != 0 || p1.Repair.TotalMinutes != 0 {
		t.Fatalf("initial work_log %+v total=%d", p1.Repair.WorkLog, p1.Repair.TotalMinutes)
	}
	base1 := "/repairs/" + itoa(p1.Repair.ID)

	type entryResp struct {
		Entry workLogEntryJSON `json:"entry"`
	}
	// Works on planned project.
	var e1, e2, other entryResp
	c.call(http.MethodPost, base1+"/work-log", map[string]any{
		"logged_on": "2026-10-20", "note": "Pulled valve cover", "duration_minutes": 90,
	}, http.StatusCreated, &e1)
	c.call(http.MethodPost, base1+"/work-log", map[string]any{
		"logged_on": "2026-10-15", "note": "Ordered gasket set",
	}, http.StatusCreated, &e2)
	c.call(http.MethodPost, "/repairs/"+itoa(p2.Repair.ID)+"/work-log", map[string]any{
		"logged_on": "2026-10-21", "note": "Other project work", "duration_minutes": 45,
	}, http.StatusCreated, &other)

	// Detail sorts oldest first and sums durations; list includes total_minutes.
	var got repairResp
	c.call(http.MethodGet, base1, nil, http.StatusOK, &got)
	if got.Repair.TotalMinutes != 90 || len(got.Repair.WorkLog) != 2 || got.Repair.WorkLog[0].ID != e2.Entry.ID || got.Repair.WorkLog[1].ID != e1.Entry.ID {
		t.Fatalf("detail %+v", got.Repair)
	}
	var list listResponse[repairSummaryJSON]
	c.call(http.MethodGet, "/repairs?vehicle_id="+itoa(v.ID), nil, http.StatusOK, &list)
	totals := map[int64]int64{}
	for _, it := range list.Items {
		totals[it.ID] = it.TotalMinutes
	}
	if totals[p1.Repair.ID] != 90 || totals[p2.Repair.ID] != 45 {
		t.Fatalf("list totals %+v", totals)
	}

	// Complete project: work log edits/adds/deletes still work on completed projects.
	c.call(http.MethodPost, base1+"/status", map[string]any{
		"status": "completed", "completed_on": "2026-10-30", "completion_odometer_km": 216000,
	}, http.StatusOK, nil)
	var e3 entryResp
	c.call(http.MethodPost, base1+"/work-log", map[string]any{
		"logged_on": "2026-10-30", "note": "Final test drive", "duration_minutes": 30,
	}, http.StatusCreated, &e3)

	// PATCH preserves omitted fields and clears duration_minutes when explicit null.
	var patched entryResp
	c.call(http.MethodPatch, "/repair-work-log/"+itoa(e1.Entry.ID), map[string]any{"note": "Pulled & cleaned valve cover"}, http.StatusOK, &patched)
	if patched.Entry.LoggedOn != "2026-10-20" || patched.Entry.DurationMinutes == nil || *patched.Entry.DurationMinutes != 90 || patched.Entry.Note != "Pulled & cleaned valve cover" {
		t.Fatalf("patched %+v", patched.Entry)
	}
	c.call(http.MethodPatch, "/repair-work-log/"+itoa(e1.Entry.ID), map[string]any{"duration_minutes": nil}, http.StatusOK, &patched)
	if patched.Entry.DurationMinutes != nil {
		t.Fatalf("expected cleared duration, got %+v", patched.Entry)
	}

	// Upload photo linked to work log entry.
	rec := c.uploadFields(base1+"/attachments", "cover.pdf", testPDF, map[string]string{
		"caption": "Valve cover", "work_log_entry_id": itoa(e1.Entry.ID),
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("linked upload %d %s", rec.Code, rec.Body)
	}
	var att struct {
		Attachment attachmentJSON `json:"attachment"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &att)
	if att.Attachment.WorkLogEntryID == nil || *att.Attachment.WorkLogEntryID != e1.Entry.ID {
		t.Fatalf("attachment %+v", att.Attachment)
	}

	// Reject entry from another project, nonexistent entry, and invalid ID without writing files.
	countFiles := func() int {
		n := 0
		_ = filepath.Walk(filepath.Join(e.cfg.DataDir, "attachments"), func(_ string, info os.FileInfo, _ error) error {
			if info != nil && !info.IsDir() {
				n++
			}
			return nil
		})
		return n
	}
	for _, tc := range []struct {
		id   string
		code string
	}{
		{itoa(other.Entry.ID), "repair.work_log_wrong_project"},
		{"999999", "repair.work_log_wrong_project"},
		{"0", "validation.positive"},
		{"-2", "validation.positive"},
		{"abc", "validation.positive"},
	} {
		bad := c.uploadFields(base1+"/attachments", "bad.pdf", testPDF, map[string]string{"work_log_entry_id": tc.id})
		if bad.Code != http.StatusUnprocessableEntity {
			t.Fatalf("work_log_entry_id=%s: status %d, want 422 (%s)", tc.id, bad.Code, bad.Body)
		}
		var errBody struct {
			Error struct {
				Code   string            `json:"code"`
				Fields map[string]string `json:"fields"`
			} `json:"error"`
		}
		_ = json.Unmarshal(bad.Body.Bytes(), &errBody)
		if errBody.Error.Code != "validation.failed" || errBody.Error.Fields["work_log_entry_id"] != tc.code {
			t.Fatalf("work_log_entry_id=%s: err=%+v, want %s", tc.id, errBody.Error, tc.code)
		}
	}
	if countFiles() != 1 {
		t.Fatalf("files on disk = %d, want 1", countFiles())
	}

	// Deleting the work log entry keeps the attachment on the project with work_log_entry_id cleared.
	c.call(http.MethodDelete, "/repair-work-log/"+itoa(e1.Entry.ID), nil, http.StatusNoContent, nil)
	c.call(http.MethodGet, base1, nil, http.StatusOK, &got)
	if len(got.Repair.Attachments) != 1 || got.Repair.Attachments[0].WorkLogEntryID != nil {
		t.Fatalf("attachments after entry delete: %+v", got.Repair.Attachments)
	}
	if got.Repair.TotalMinutes != 30 {
		t.Fatalf("total_minutes after delete = %d, want 30", got.Repair.TotalMinutes)
	}

	// Deleting the project cascades work log entries and attachment files.
	c.call(http.MethodDelete, base1, nil, http.StatusNoContent, nil)
	if countFiles() != 0 {
		t.Fatalf("files on disk after project delete = %d, want 0", countFiles())
	}
	c.errorCode(http.MethodPatch, "/repair-work-log/"+itoa(e2.Entry.ID), map[string]any{"note": "gone"}, http.StatusNotFound)
}
