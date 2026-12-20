package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/attachments"
	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/reports"
)

type handoverDocsResp struct {
	Documents []handoverDocumentJSON `json:"documents"`
}

// handoverFixture adds files to vehicle a of accessUsers so every section
// has one, plus files the package must leave out.
type handoverFixture struct {
	inspectionFile, tyreFile, workLogFile, duplicateFile, badNameFile, longNameFile int64
	avatar, findingPhoto, markPhoto                                                 int64
}

func uploadID(t *testing.T, c *client, path, name string, content []byte, fields map[string]string) int64 {
	t.Helper()
	rec := c.uploadFields(path, name, content, fields)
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

func buildHandover(t *testing.T, e *env, adm *client, a garageFixture) handoverFixture {
	t.Helper()
	var f handoverFixture
	f.inspectionFile = uploadID(t, adm, "/inspections/"+itoa(a.inspection)+"/attachments", "report.pdf", testPDF, nil)
	f.tyreFile = uploadID(t, adm, "/tyre-sets/"+itoa(a.tyreSet)+"/attachments", "tyre.pdf", testPDF, nil)
	f.workLogFile = uploadID(t, adm, "/repairs/"+itoa(a.repair)+"/attachments", "worklog.png", testPNG, map[string]string{"work_log_entry_id": itoa(a.workLog)})
	f.duplicateFile = uploadID(t, adm, "/service-logs/"+itoa(a.log)+"/attachments", "Alpha.pdf", []byte("%PDF-1.7\nsecond copy\n"), nil)
	f.badNameFile = uploadID(t, adm, "/accessories/"+itoa(a.accessory)+"/attachments", `bad:na*me?<>|".pdf`, testPDF, nil)
	f.longNameFile = uploadID(t, adm, "/accessories/"+itoa(a.accessory)+"/attachments", strings.Repeat("ü", 120)+".pdf", testPDF, nil)
	f.findingPhoto = uploadID(t, adm, "/condition-findings/"+itoa(a.finding)+"/attachments", "finding.png", testPNG, nil)
	f.markPhoto = uploadID(t, adm, "/damage-marks/"+itoa(a.damageMark)+"/attachments", "mark.png", testPNG, nil)
	avatar, err := e.srv.files.Save(context.Background(), bytes.NewReader(testPNG), "car.png", attachments.Owner{VehicleID: a.vehicle}, attachments.PurposeAvatar, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	f.avatar = avatar.ID
	return f
}

// unzip reads a handover package response.
func unzip(t *testing.T, rec *httptest.ResponseRecorder) (*zip.Reader, map[string][]byte) {
	t.Helper()
	body := rec.Body.Bytes()
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("package: %d %s %.300s", rec.Code, rec.Header().Get("Content-Type"), body)
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		files[f.Name] = b
	}
	return zr, files
}

func docIDs(docs []handoverDocumentJSON, kind string) []string {
	var out []string
	for _, d := range docs {
		if d.Kind == kind {
			out = append(out, itoa(d.ID))
		}
	}
	return out
}

func TestHandoverDocuments(t *testing.T) {
	e, adm, _, _, _, a, _ := accessUsers(t)
	f := buildHandover(t, e, adm, a)

	var resp handoverDocsResp
	adm.call(http.MethodGet, "/vehicles/"+itoa(a.vehicle)+"/handover/documents", nil, http.StatusOK, &resp)
	byID := map[int64]handoverDocumentJSON{}
	var sections []string
	for _, d := range resp.Documents {
		if d.Kind == "attachment" {
			byID[d.ID] = d
		}
		if len(sections) == 0 || sections[len(sections)-1] != d.Section {
			sections = append(sections, d.Section)
		}
	}
	if !slices.Equal(sections, handoverSections) {
		t.Errorf("sections %v, want %v in that order", sections, handoverSections)
	}
	date := func(d handoverDocumentJSON) string {
		if d.EntryDate == nil {
			return "<nil>"
		}
		return *d.EntryDate
	}
	for _, want := range []struct {
		id                  int64
		section, title, day string
	}{
		{a.repairFile, "repairs", "Alpha project", "<nil>"},
		{f.workLogFile, "repairs", "Alpha project", "<nil>"},
		{f.inspectionFile, "inspections", "Alpha HU", "2026-10-01"},
		{a.entryFile, "specs", "Alpha label", "<nil>"},
		{a.accessoryFile, "accessories", "Alpha tow bar", "2026-09-01"},
		{f.tyreFile, "tyres", "Alpha summer tyres", "<nil>"},
	} {
		d, ok := byID[want.id]
		if !ok {
			t.Errorf("file %d (%s) not listed", want.id, want.section)
			continue
		}
		if d.Section != want.section || d.EntryTitle != want.title || date(d) != want.day {
			t.Errorf("file %d: %+v (date %s), want %s %q %s", want.id, d, date(d), want.section, want.title, want.day)
		}
	}
	if d := byID[a.logFile]; d.Section != "service_logs" || d.EntryTitle == "" || date(d) != "2026-10-01" || d.FileName != "Alpha.pdf" || d.MimeType != "application/pdf" || d.SizeBytes != int64(len(testPDF)) {
		t.Errorf("service entry file: %+v", d)
	}
	for _, id := range []int64{f.avatar, f.findingPhoto, f.markPhoto} {
		if _, ok := byID[id]; ok {
			t.Errorf("file %d listed", id)
		}
	}
	if lib := docIDs(resp.Documents, "library"); !slices.Equal(lib, []string{itoa(a.libraryDoc)}) {
		t.Errorf("library %v", lib)
	}
}

func TestHandoverPackage(t *testing.T) {
	e, adm, _, _, _, a, _ := accessUsers(t)
	buildHandover(t, e, adm, a)
	base := "/vehicles/" + itoa(a.vehicle) + "/handover"
	var resp handoverDocsResp
	adm.call(http.MethodGet, base+"/documents", nil, http.StatusOK, &resp)
	serviceTitle := ""
	for _, d := range resp.Documents {
		if d.Kind == "attachment" && d.ID == a.logFile {
			serviceTitle = d.EntryTitle
		}
	}

	path := base + "?attachment_ids=" + strings.Join(docIDs(resp.Documents, "attachment"), ",") + "&library_document_ids=" + itoa(a.libraryDoc)
	rec := adm.do(http.MethodGet, path, nil)
	name := "torq-alpha-alpha-model-" + e.srv.Clock.Today()
	if cd := rec.Header().Get("Content-Disposition"); cd != `attachment; filename="`+name+`-handover.zip"` {
		t.Errorf("Content-Disposition %q", cd)
	}
	zr, files := unzip(t, rec)
	if !bytes.HasPrefix(files[name+".pdf"], []byte("%PDF")) {
		t.Error("no history PDF at the root")
	}
	var h reports.History
	if err := json.Unmarshal(files[name+".json"], &h); err != nil || h.Vehicle.Make != "Alpha" {
		t.Errorf("history JSON: %v %+v", err, h.Vehicle)
	}
	roots := 0
	for _, zf := range zr.File {
		if !strings.Contains(zf.Name, "/") && strings.HasSuffix(zf.Name, ".json") {
			roots++
			if zf.Method != zip.Store {
				t.Errorf("history JSON compressed with method %d", zf.Method)
			}
		}
	}
	if roots != 1 {
		t.Errorf("%d JSON files at the root", roots)
	}

	want := map[string][]byte{
		"Service logbook/2026-10-01 " + serviceTitle + " - Alpha.pdf":     testPDF,
		"Service logbook/2026-10-01 " + serviceTitle + " - Alpha (2).pdf": []byte("%PDF-1.7\nsecond copy\n"),
		"Repairs/Alpha project - Alpha.pdf":                               testPDF,
		"Repairs/Alpha project - worklog.png":                             testPNG,
		"Inspections/2026-10-01 Alpha HU - report.pdf":                    testPDF,
		"Spec sheet/Alpha label - Alpha.pdf":                              testPDF,
		"Accessories/2026-09-01 Alpha tow bar - Alpha.pdf":                testPDF,
		"Accessories/2026-09-01 Alpha tow bar - bad_na_me_____.pdf":       testPDF,
		"Tyres/Alpha summer tyres - tyre.pdf":                             testPDF,
		"Reference library/Alpha manual.pdf":                              testPDF,
	}
	for p, content := range want {
		got, ok := files[p]
		if !ok {
			t.Errorf("package lacks %q", p)
			continue
		}
		if !bytes.Equal(got, content) {
			t.Errorf("%s: %d bytes differ", p, len(got))
		}
	}
	var long string
	for p := range files {
		if strings.HasPrefix(p, "Accessories/2026-09-01 Alpha tow bar - üü") {
			long = strings.TrimPrefix(p, "Accessories/")
		}
	}
	if len(long) > 150 || !strings.HasSuffix(long, "ü.pdf") {
		t.Errorf("long name %q (%d bytes)", long, len(long))
	}
	if len(files) != len(want)+3 {
		names := make([]string, 0, len(files))
		for p := range files {
			names = append(names, p)
		}
		t.Errorf("package has %d files: %v", len(files), names)
	}

	// Without ids: the PDF and the JSON only.
	rec = adm.do(http.MethodGet, base+"?include_costs=false", nil)
	if _, files = unzip(t, rec); len(files) != 2 || bytes.Contains(files[name+".json"], []byte("43219")) {
		t.Errorf("no ids: %d files", len(files))
	}
}

func TestHandoverRefusals(t *testing.T) {
	e, adm, _, _, _, a, b := accessUsers(t)
	f := buildHandover(t, e, adm, a)
	base := "/vehicles/" + itoa(a.vehicle) + "/handover"
	for _, q := range []string{"?attachment_ids=" + itoa(b.logFile), "?attachment_ids=" + itoa(f.avatar), "?attachment_ids=" + itoa(f.findingPhoto),
		"?library_document_ids=" + itoa(b.libraryDoc), "?library_document_ids=999999", "?attachment_ids=999999"} {
		if code := adm.errorCode(http.MethodGet, base+q, nil, http.StatusNotFound); code != "not_found" {
			t.Errorf("%s: %s", q, code)
		}
	}
	for _, q := range []string{"?attachment_ids=1,x", "?attachment_ids=-1", "?library_document_ids=,", "?include_notes=maybe"} {
		if code := adm.errorCode(http.MethodGet, base+q, nil, http.StatusBadRequest); code != "request.malformed" {
			t.Errorf("%s: %s", q, code)
		}
	}

	ids := func(c *client) map[string][]string {
		var resp handoverDocsResp
		c.call(http.MethodGet, base+"/documents", nil, http.StatusOK, &resp)
		out := map[string][]string{}
		for _, d := range resp.Documents {
			out[d.Section] = append(out[d.Section], itoa(d.ID))
		}
		return out
	}
	noRepairs := roleUser(t, e, adm, "NoRepairs", without(auth.PermRepairsView))
	if got := ids(noRepairs); len(got["repairs"]) != 0 || len(got["service_logs"]) == 0 {
		t.Errorf("without repairs.view: %v", got)
	}
	if code := noRepairs.errorCode(http.MethodGet, base+"?attachment_ids="+itoa(a.repairFile), nil, http.StatusNotFound); code != "not_found" {
		t.Errorf("repair file without repairs.view: %s", code)
	}
	noFiles := roleUser(t, e, adm, "NoFiles", without(auth.PermAttachmentsView))
	if got := ids(noFiles); len(got) != 1 || len(got["library"]) != 1 {
		t.Errorf("without attachments.view: %v", got)
	}
	if code := noFiles.errorCode(http.MethodGet, base+"?attachment_ids="+itoa(a.entryFile), nil, http.StatusNotFound); code != "not_found" {
		t.Errorf("spec file without attachments.view: %s", code)
	}
	noLibrary := roleUser(t, e, adm, "NoLibrary", without(auth.PermLibraryView))
	if got := ids(noLibrary); len(got["library"]) != 0 || len(got["specs"]) == 0 {
		t.Errorf("without library.view: %v", got)
	}
	if code := noLibrary.errorCode(http.MethodGet, base+"?library_document_ids="+itoa(a.libraryDoc), nil, http.StatusNotFound); code != "not_found" {
		t.Errorf("library document without library.view: %s", code)
	}
	noInspections := roleUser(t, e, adm, "NoInspections", without(auth.PermInspectionsView))
	if got := ids(noInspections); len(got["inspections"]) != 0 {
		t.Errorf("without inspections.view: %v", got)
	}
	noExport := roleUser(t, e, adm, "NoExport", without(auth.PermHistoryExport))
	for _, p := range []string{base, base + "/documents"} {
		if code := noExport.errorCode(http.MethodGet, p, nil, http.StatusForbidden); code != "auth.forbidden" {
			t.Errorf("%s without history.export: %s", p, code)
		}
	}
}

func TestHandoverMissingFileAndLanguage(t *testing.T) {
	e, adm, _, _, _, a, _ := accessUsers(t)
	f := buildHandover(t, e, adm, a)
	adm.call(http.MethodPatch, "/me/preferences", map[string]any{"locale": "de"}, http.StatusOK, nil)

	gone, err := e.srv.files.Get(context.Background(), f.tyreFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(e.srv.files.Dir, filepath.FromSlash(gone.StorageKey))); err != nil {
		t.Fatal(err)
	}
	rec := adm.do(http.MethodGet, "/vehicles/"+itoa(a.vehicle)+"/handover?attachment_ids="+itoa(f.tyreFile)+","+itoa(f.inspectionFile)+"&library_document_ids="+itoa(a.libraryDoc), nil)
	_, files := unzip(t, rec)
	for _, p := range []string{"Prüfungen/2026-10-01 Alpha HU - report.pdf", "Bibliothek/Alpha manual.pdf"} {
		if _, ok := files[p]; !ok {
			t.Errorf("package lacks %q", p)
		}
	}
	missing := string(files["missing-files.txt"])
	if !strings.HasPrefix(missing, "Diese Dateien") || !strings.Contains(missing, "Reifen/Alpha summer tyres - tyre.pdf") {
		t.Errorf("missing-files.txt: %q", missing)
	}
	if _, ok := files["Reifen/Alpha summer tyres - tyre.pdf"]; ok {
		t.Error("missing file in the package")
	}
}

func TestHandoverNames(t *testing.T) {
	n := handoverNames{}
	for _, c := range []struct{ name, want string }{
		{"a.pdf", "F/a.pdf"},
		{"A.pdf", "F/A (2).pdf"},
		{" ..hidden.pdf. ", "F/hidden.pdf"},
		{"x/y\\z\x01.pdf", "F/x_y_z_.pdf"},
		{"noext", "F/noext"},
		{"noext", "F/noext (2)"},
	} {
		if got := n.add("F", c.name); got != c.want {
			t.Errorf("add(%q) = %q, want %q", c.name, got, c.want)
		}
	}
	long := strings.Repeat("ab", 100) + ".pdf"
	if got := n.add("F", long); len(got) != len("F/")+150 || !strings.HasSuffix(got, ".pdf") {
		t.Errorf("long: %q", got)
	}
	date, title := "2026-05-02", "Oil change"
	if got := handoverFileName(handoverDocumentJSON{Kind: "attachment", EntryDate: &date, EntryTitle: title, FileName: "x.pdf"}); got != "2026-05-02 Oil change - x.pdf" {
		t.Errorf("file name %q", got)
	}
	if got := handoverFileName(handoverDocumentJSON{Kind: "attachment", FileName: "x.pdf"}); got != "x.pdf" {
		t.Errorf("file name without entry %q", got)
	}
	if got := handoverFileName(handoverDocumentJSON{Kind: "library", EntryTitle: "Manual", FileName: "Golf.pdf"}); got != "Manual - Golf.pdf" {
		t.Errorf("library name %q", got)
	}
}
