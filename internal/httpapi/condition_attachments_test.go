package httpapi

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/app-torq/torq/internal/attachments"
	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/store"
)

var testPNG = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 64)...)

// conditionFiles are files on a condition report area, a finding and an
// inspection of one vehicle, made through the store until their routes exist.
type conditionFiles struct {
	vehicle, areaPhoto, findingPhoto, inspectionFile int64
}

func addConditionFiles(t *testing.T, e *env, vehicleID int64) conditionFiles {
	t.Helper()
	ctx := context.Background()
	w := store.New(e.srv.DB.Writer)
	rep, err := w.CreateConditionReport(ctx, store.CreateConditionReportParams{VehicleID: vehicleID, ReportDate: "2026-10-01", CreatedAt: "x", UpdatedAt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	area, err := w.CreateConditionReportArea(ctx, store.CreateConditionReportAreaParams{ReportID: rep.ID, Area: "body_paint", Rating: "fair"})
	if err != nil {
		t.Fatal(err)
	}
	finding, err := w.CreateConditionFinding(ctx, store.CreateConditionFindingParams{AreaID: area.ID, Description: "Chip", SortOrder: 1, CreatedAt: "x", UpdatedAt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	typ, err := w.CreateInspectionType(ctx, store.CreateInspectionTypeParams{VehicleID: vehicleID, Name: "MOT", IntervalMonths: 12, LeadDays: 30, CreatedAt: "x", UpdatedAt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	insp, err := w.CreateInspection(ctx, store.CreateInspectionParams{InspectionTypeID: typ.ID, VehicleID: vehicleID, InspectionDate: "2026-10-01", Result: "passed", CreatedAt: "x", UpdatedAt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	save := func(o attachments.Owner, name string, b []byte) int64 {
		a, err := e.srv.files.Save(ctx, bytes.NewReader(b), name, o, attachments.PurposeFile, "", 0)
		if err != nil {
			t.Fatal(err)
		}
		return a.ID
	}
	return conditionFiles{
		vehicle:        vehicleID,
		areaPhoto:      save(attachments.Owner{ConditionAreaID: area.ID}, "door.png", testPNG),
		findingPhoto:   save(attachments.Owner{ConditionFindingID: finding.ID, Phase: attachments.PhaseBefore}, "chip.png", testPNG),
		inspectionFile: save(attachments.Owner{InspectionID: insp.ID}, "report.pdf", testPDF),
	}
}

func setInspectionTracking(t *testing.T, e *env, vehicleID int64, on bool) {
	t.Helper()
	var v int64
	if on {
		v = 1
	}
	if err := store.New(e.srv.DB.Writer).SetVehicleInspectionTracking(context.Background(), store.SetVehicleInspectionTrackingParams{
		InspectionTracking: v, UpdatedAt: "x", ID: vehicleID,
	}); err != nil {
		t.Fatal(err)
	}
}

// Files of condition reports and inspections follow their records'
// permissions; finding photos have a phase (#186).
func TestConditionAndInspectionAttachments(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	f := addConditionFiles(t, e, createVehicle(t, adm, 1000).ID)
	setInspectionTracking(t, e, f.vehicle, true)
	path := func(id int64) string { return "/attachments/" + itoa(id) }

	var out struct {
		Attachment attachmentJSON `json:"attachment"`
	}
	adm.call(http.MethodPatch, path(f.findingPhoto), map[string]any{"phase": "after"}, http.StatusOK, &out)
	if out.Attachment.Phase == nil || *out.Attachment.Phase != "after" {
		t.Fatalf("phase %+v", out.Attachment)
	}
	// Caption and phase change together; a body without phase still sets
	// the caption alone.
	adm.call(http.MethodPatch, path(f.findingPhoto), map[string]any{"caption": "Chip", "phase": "before"}, http.StatusOK, &out)
	if *out.Attachment.Phase != "before" || out.Attachment.Caption != "Chip" {
		t.Fatalf("caption and phase %+v", out.Attachment)
	}
	adm.call(http.MethodPatch, path(f.findingPhoto), map[string]any{"phase": "after"}, http.StatusOK, &out)
	if out.Attachment.Caption != "Chip" {
		t.Fatalf("phase-only patch changed the caption %+v", out.Attachment)
	}
	adm.call(http.MethodPatch, path(f.findingPhoto), map[string]any{"caption": "Door"}, http.StatusOK, &out)
	if *out.Attachment.Phase != "after" || out.Attachment.Caption != "Door" {
		t.Fatalf("caption-only patch %+v", out.Attachment)
	}
	for id, phase := range map[int64]string{f.findingPhoto: "during", f.areaPhoto: "before", f.inspectionFile: "after"} {
		rec := adm.do(http.MethodPatch, path(id), map[string]any{"phase": phase})
		if rec.Code != http.StatusUnprocessableEntity || !bytes.Contains(rec.Body.Bytes(), []byte(`"phase":"validation.invalid"`)) {
			t.Errorf("phase %q on %d: %d %s", phase, id, rec.Code, rec.Body)
		}
	}
	var area struct {
		Attachment attachmentJSON `json:"attachment"`
	}
	adm.call(http.MethodPatch, path(f.areaPhoto), map[string]any{"caption": "Door"}, http.StatusOK, &area)
	if area.Attachment.Phase != nil {
		t.Fatalf("area photo has a phase %+v", area.Attachment)
	}

	// Without the area's view permission the files are hidden.
	blind := roleUser(t, e, adm, "Blind", without(auth.PermConditionReportsView, auth.PermConditionReportsWrite, auth.PermConditionReportsDelete,
		auth.PermInspectionsView, auth.PermInspectionsWrite, auth.PermInspectionsDelete))
	for _, id := range []int64{f.areaPhoto, f.findingPhoto, f.inspectionFile} {
		if code := blind.errorCode(http.MethodGet, path(id), nil, http.StatusForbidden); code != "auth.forbidden" {
			t.Errorf("get %d without view: %q", id, code)
		}
	}
	// Seeing allows reading; changing needs write, deleting needs delete.
	reader := roleUser(t, e, adm, "Reader", without(auth.PermConditionReportsWrite, auth.PermConditionReportsDelete,
		auth.PermInspectionsWrite, auth.PermInspectionsDelete))
	for _, id := range []int64{f.areaPhoto, f.findingPhoto, f.inspectionFile} {
		if rec := reader.do(http.MethodGet, path(id), nil); rec.Code != http.StatusOK {
			t.Errorf("get %d: %d", id, rec.Code)
		}
		if code := reader.errorCode(http.MethodPatch, path(id), map[string]any{"caption": "x"}, http.StatusForbidden); code != "auth.forbidden" {
			t.Errorf("patch %d without write: %q", id, code)
		}
	}
	writer := roleUser(t, e, adm, "Writer", without(auth.PermConditionReportsDelete, auth.PermInspectionsDelete))
	for _, id := range []int64{f.areaPhoto, f.inspectionFile} {
		writer.call(http.MethodPatch, path(id), map[string]any{"caption": "ok"}, http.StatusOK, nil)
		if code := writer.errorCode(http.MethodDelete, path(id), nil, http.StatusForbidden); code != "auth.forbidden" {
			t.Errorf("delete %d without delete: %q", id, code)
		}
	}

	// Inspection files are read-only while inspections are switched off.
	setInspectionTracking(t, e, f.vehicle, false)
	if rec := adm.do(http.MethodGet, path(f.inspectionFile), nil); rec.Code != http.StatusOK {
		t.Errorf("get with tracking off: %d", rec.Code)
	}
	for _, m := range []string{http.MethodPatch, http.MethodDelete} {
		if code := adm.errorCode(m, path(f.inspectionFile), map[string]any{"caption": "x"}, http.StatusConflict); code != "inspections.tracking_off" {
			t.Errorf("%s with tracking off: %q", m, code)
		}
	}
	setInspectionTracking(t, e, f.vehicle, true)
	adm.call(http.MethodDelete, path(f.inspectionFile), nil, http.StatusNoContent, nil)
	adm.call(http.MethodDelete, path(f.findingPhoto), nil, http.StatusNoContent, nil)
}

// Deleting a vehicle removes the files of its condition reports and
// inspections (#186).
func TestVehicleDeleteRemovesConditionFiles(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 1000)
	f := addConditionFiles(t, e, v.ID)
	ctx := context.Background()
	var keys []string
	for _, id := range []int64{f.areaPhoto, f.findingPhoto, f.inspectionFile} {
		a, err := e.srv.files.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, a.StorageKey)
	}
	adm.call(http.MethodDelete, "/vehicles/"+itoa(v.ID), map[string]any{"confirm_name": "Mercedes-Benz C 220 CDI"}, http.StatusNoContent, nil)
	for _, k := range keys {
		if _, err := os.Stat(filepath.Join(e.srv.files.Dir, filepath.FromSlash(k))); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("file %s left behind: %v", k, err)
		}
	}
}
