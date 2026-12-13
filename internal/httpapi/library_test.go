package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/testutil"
)

// libraryDocResp and libraryPageResp are the wrapped single resources; the
// JSON tag on the embedded struct names the wrapper key.
type libraryDocResp struct {
	libraryDocumentJSON `json:"document"`
}

type libraryPageResp struct {
	libraryPageJSON `json:"page"`
}

// indexLibrary runs the library indexer until no document is waiting, with
// every document getting pages as its page texts.
func (e *env) indexLibrary(pages ...string) {
	e.t.Helper()
	ix := e.srv.library.Indexer
	ix.Extract = func(context.Context, string) ([]string, error) { return pages, nil }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { ix.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var waiting int
		if err := e.db.Reader.QueryRow(`SELECT COUNT(*) FROM library_documents WHERE status IN ('queued', 'indexing', 'ocr')`).Scan(&waiting); err != nil {
			e.t.Fatal(err)
		}
		if waiting == 0 {
			return
		}
		if time.Now().After(deadline) {
			e.t.Fatal("library documents still waiting for the indexer")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// uploadLibrary posts a library document and checks the answer against the
// contract.
func (c *client) uploadLibrary(name string, content []byte, fields map[string]string) *httptest.ResponseRecorder {
	c.e.t.Helper()
	rec := c.uploadFields("/library/documents", name, content, fields)
	if err := contract(c.e.t).checkResponse(http.MethodPost, "/api/v1/library/documents", rec.Code, rec.Header().Get("Content-Type"), rec.Body.Bytes()); err != nil {
		c.e.t.Errorf("POST /library/documents → %d does not match openapi.yaml: %v\nbody: %s", rec.Code, err, rec.Body)
	}
	return rec
}

func (c *client) createLibraryDocument(name string, fields map[string]string) libraryDocumentJSON {
	c.e.t.Helper()
	rec := c.uploadLibrary(name, testutil.MakePDF([]string{"page one"}, false), fields)
	if rec.Code != http.StatusCreated {
		c.e.t.Fatalf("upload %s: %d %s", name, rec.Code, rec.Body)
	}
	var doc libraryDocResp
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		c.e.t.Fatal(err)
	}
	return doc.libraryDocumentJSON
}

func responseCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var out struct {
		Error struct {
			Code   string            `json:"code"`
			Fields map[string]string `json:"fields"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %s: %v", rec.Body, err)
	}
	return out.Error.Code
}

func (e *env) libraryFile(id int64) string {
	e.t.Helper()
	doc, err := e.srv.library.Get(context.Background(), id)
	if err != nil {
		e.t.Fatal(err)
	}
	return e.srv.library.Path(doc)
}

func exists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Stat(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return err == nil
}

func TestLibraryDocuments(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 1000)
	pdf := testutil.MakePDF([]string{"brake caliper", "", "oil"}, false)

	rec := adm.uploadLibrary("Golf Manual.pdf", pdf, map[string]string{"title": " Workshop manual ", "note": "Chapter 4", "vehicle_id": itoa(v.ID)})
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	var doc libraryDocResp
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Status != "queued" || doc.Title != "Workshop manual" || doc.Note != "Chapter 4" || doc.FileName != "Golf Manual.pdf" ||
		doc.VehicleID == nil || *doc.VehicleID != v.ID || doc.SizeBytes != int64(len(pdf)) || doc.Source != "upload" ||
		doc.CreatedByID == nil || doc.IndexedAt != nil || !doc.CanEdit || !doc.CanDelete || doc.PageCount != 0 {
		t.Fatalf("created %+v", doc)
	}
	general := adm.createLibraryDocument("torque-table.pdf", nil)
	if general.VehicleID != nil || general.Title != "torque-table" {
		t.Fatalf("general %+v", general)
	}
	other := createVehicle(t, adm, 2000)
	adm.createLibraryDocument("other.pdf", map[string]string{"vehicle_id": itoa(other.ID)})

	list := func(query string) []string {
		t.Helper()
		var out struct {
			Items []libraryDocumentJSON `json:"items"`
		}
		adm.call(http.MethodGet, "/library/documents"+query, nil, http.StatusOK, &out)
		titles := []string{}
		for _, d := range out.Items {
			titles = append(titles, d.Title)
		}
		return titles
	}
	if got := strings.Join(list(""), ","); got != "other,torque-table,Workshop manual" {
		t.Errorf("all: %s", got)
	}
	if got := strings.Join(list("?vehicle_id="+itoa(v.ID)), ","); got != "torque-table,Workshop manual" {
		t.Errorf("vehicle: %s", got)
	}
	if got := strings.Join(list("?general=true"), ","); got != "torque-table" {
		t.Errorf("general: %s", got)
	}
	if code := adm.errorCode(http.MethodGet, "/library/documents?general=maybe", nil, http.StatusBadRequest); code != "request.malformed" {
		t.Errorf("bad general: %s", code)
	}

	base := "/library/documents/" + itoa(doc.ID)
	var got libraryDocResp
	adm.call(http.MethodGet, base, nil, http.StatusOK, &got)
	if got.ID != doc.ID || got.BookmarkCount != 0 {
		t.Fatalf("get %+v", got)
	}

	// Pages appear once indexed.
	var pages struct {
		Items []libraryPageJSON `json:"items"`
	}
	adm.call(http.MethodGet, base+"/pages", nil, http.StatusOK, &pages)
	if len(pages.Items) != 0 {
		t.Fatalf("pages before indexing %+v", pages.Items)
	}
	adm.errorCode(http.MethodGet, base+"/pages/1", nil, http.StatusNotFound)
	e.indexLibrary("Front brake caliper bolt 120 Nm", "", "Engine oil capacity")
	adm.call(http.MethodGet, base, nil, http.StatusOK, &got)
	if got.Status != "ready" || got.PageCount != 3 || got.PagesWithoutText != 1 || got.IndexedAt == nil {
		t.Fatalf("indexed %+v", got)
	}
	adm.call(http.MethodGet, base+"/pages", nil, http.StatusOK, &pages)
	if len(pages.Items) != 3 || !pages.Items[0].HasText || pages.Items[1].HasText || pages.Items[1].TextSource != "none" ||
		pages.Items[0].TextSource != "pdf" || pages.Items[0].Text != nil {
		t.Fatalf("pages %+v", pages.Items)
	}
	var page libraryPageResp
	adm.call(http.MethodGet, base+"/pages/3", nil, http.StatusOK, &page)
	if page.Page != 3 || page.Text == nil || *page.Text != "Engine oil capacity" || !page.HasText {
		t.Fatalf("page %+v", page)
	}
	adm.errorCode(http.MethodGet, base+"/pages/4", nil, http.StatusNotFound)
	adm.errorCode(http.MethodGet, base+"/pages/x", nil, http.StatusNotFound)

	// Reindex puts a ready document back into the queue.
	var queued libraryDocResp
	adm.call(http.MethodPost, base+"/reindex", nil, http.StatusAccepted, &queued)
	if queued.Status != "queued" || queued.PageCount != 3 {
		t.Fatalf("reindex %+v", queued)
	}
	e.indexLibrary("Front brake caliper bolt 120 Nm", "", "Engine oil capacity")

	// PATCH changes title and note and moves the document.
	var patched libraryDocResp
	adm.call(http.MethodPatch, base, map[string]any{"title": "Manual", "note": ""}, http.StatusOK, &patched)
	if patched.Title != "Manual" || patched.Note != "" || patched.VehicleID == nil {
		t.Fatalf("patched %+v", patched)
	}
	adm.call(http.MethodPatch, base, map[string]any{"vehicle_id": nil}, http.StatusOK, &patched)
	if patched.VehicleID != nil || patched.Title != "Manual" {
		t.Fatalf("moved to general %+v", patched)
	}
	adm.call(http.MethodPatch, base, map[string]any{"vehicle_id": other.ID}, http.StatusOK, &patched)
	if patched.VehicleID == nil || *patched.VehicleID != other.ID {
		t.Fatalf("moved to vehicle %+v", patched)
	}
	adm.errorCode(http.MethodPatch, base, map[string]any{"vehicle_id": 9999}, http.StatusNotFound)
	if code := adm.errorCode(http.MethodPatch, base, map[string]any{"title": " "}, http.StatusUnprocessableEntity); code != "validation.failed" {
		t.Errorf("empty title: %s", code)
	}
	if code := adm.errorCode(http.MethodPatch, base, map[string]any{"vehicle_id": 0}, http.StatusUnprocessableEntity); code != "validation.failed" {
		t.Errorf("vehicle 0: %s", code)
	}

	// DELETE removes the file.
	path := e.libraryFile(general.ID)
	if !exists(t, path) {
		t.Fatal("no file stored")
	}
	adm.call(http.MethodDelete, "/library/documents/"+itoa(general.ID), nil, http.StatusNoContent, nil)
	if exists(t, path) {
		t.Error("file left after delete")
	}
	adm.errorCode(http.MethodGet, "/library/documents/"+itoa(general.ID), nil, http.StatusNotFound)
}

func TestLibraryFile(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	pdf := testutil.MakePDF([]string{"one", "two"}, false)
	rec := adm.uploadLibrary("Ölwechsel.pdf", pdf, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	var doc libraryDocResp
	_ = json.Unmarshal(rec.Body.Bytes(), &doc)
	path := "/library/documents/" + itoa(doc.ID) + "/file"

	rec = adm.do(http.MethodGet, path, nil)
	h := rec.Header()
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), pdf) || h.Get("Content-Type") != "application/pdf" ||
		h.Get("Cache-Control") != "private, no-store" || h.Get("X-Content-Type-Options") != "nosniff" ||
		h.Get("Content-Disposition") != "inline; filename*=utf-8''%C3%96lwechsel.pdf" || h.Get("Accept-Ranges") != "bytes" {
		t.Fatalf("file: %d %v", rec.Code, h)
	}
	rec = adm.do(http.MethodGet, path+"?download=1", nil)
	if !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment;") {
		t.Errorf("download: %v", rec.Header())
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1"+path, nil)
	req.AddCookie(adm.cookie)
	req.Header.Set("Range", "bytes=0-7")
	rr := httptest.NewRecorder()
	e.h.ServeHTTP(rr, req)
	if rr.Code != http.StatusPartialContent || rr.Body.String() != string(pdf[:8]) || rr.Header().Get("Content-Range") == "" {
		t.Fatalf("range: %d %q %v", rr.Code, rr.Body, rr.Header())
	}

	if err := os.Remove(e.libraryFile(doc.ID)); err != nil {
		t.Fatal(err)
	}
	adm.errorCode(http.MethodGet, path, nil, http.StatusNotFound)
}

func TestLibraryUploadRejects(t *testing.T) {
	cfg := newEnv(t).cfg
	cfg.LibraryMaxUploadMB = 1
	e := newEnvWithConfig(t, cfg)
	adm := e.admin()
	v := createVehicle(t, adm, 1000)

	check := func(rec *httptest.ResponseRecorder, status int, code string) {
		t.Helper()
		if rec.Code != status || responseCode(t, rec) != code {
			t.Errorf("want %d %s, got %d %s", status, code, rec.Code, rec.Body)
		}
	}
	check(adm.uploadLibrary("x.pdf", []byte("PK\x03\x04 not a pdf"), nil), http.StatusUnsupportedMediaType, "library.not_pdf")
	check(adm.uploadLibrary("x.pdf", nil, nil), http.StatusUnsupportedMediaType, "library.not_pdf")
	big := append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte("x"), 3<<19)...)
	check(adm.uploadLibrary("big.pdf", big, nil), http.StatusRequestEntityTooLarge, "library.too_large")
	huge := append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte("x"), 3<<20)...)
	check(adm.uploadLibrary("huge.pdf", huge, nil), http.StatusRequestEntityTooLarge, "library.too_large")
	check(adm.uploadLibrary("x.pdf", testPDF, map[string]string{"vehicle_id": "abc"}), http.StatusUnprocessableEntity, "validation.failed")
	check(adm.uploadLibrary("x.pdf", testPDF, map[string]string{"vehicle_id": "9999"}), http.StatusNotFound, "not_found")
	check(adm.uploadLibrary("x.pdf", testPDF, map[string]string{"title": strings.Repeat("a", 201)}), http.StatusUnprocessableEntity, "validation.failed")

	// No file part at all.
	rec := adm.uploadFieldsOnly("/library/documents", map[string]string{"title": "x"})
	check(rec, http.StatusUnprocessableEntity, "validation.failed")
	if code := adm.errorCode(http.MethodPost, "/library/documents", map[string]any{"title": "x"}, http.StatusBadRequest); code != "request.malformed" {
		t.Errorf("JSON body: %s", code)
	}

	var list struct {
		Items []libraryDocumentJSON `json:"items"`
	}
	adm.call(http.MethodGet, "/library/documents", nil, http.StatusOK, &list)
	if len(list.Items) != 0 {
		t.Fatalf("rejected uploads stored: %+v", list.Items)
	}
	entries, _ := os.ReadDir(filepath.Join(cfg.DataDir, "tmp"))
	if len(entries) != 0 {
		t.Errorf("temporary files left: %v", entries)
	}
	_ = v
}

// uploadFieldsOnly posts a multipart form without a file.
func (c *client) uploadFieldsOnly(path string, fields map[string]string) *httptest.ResponseRecorder {
	c.e.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1"+path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Torq-Request", "1")
	req.AddCookie(c.cookie)
	rec := httptest.NewRecorder()
	c.e.h.ServeHTTP(rec, req)
	return rec
}

func TestLibraryDemoLocked(t *testing.T) {
	cfg := newEnv(t).cfg
	cfg.DemoMode = true
	e := newEnvWithConfig(t, cfg)
	adm := e.admin()
	if rec := adm.uploadLibrary("x.pdf", testPDF, nil); rec.Code != http.StatusForbidden || responseCode(t, rec) != "demo.uploads_locked" {
		t.Fatalf("demo upload: %d %s", rec.Code, rec.Body)
	}
}

// TestLibraryPermissions: vehicle documents follow the per-vehicle
// permissions, general ones need library.manage to change and library.view
// to read.
func TestLibraryPermissions(t *testing.T) {
	e, adm, scoped, viewOnly, _, a, b := accessUsers(t)
	general := adm.createLibraryDocument("general.pdf", map[string]string{"title": "General torque table"})
	e.indexLibrary("general torque table")

	// The Customer role has library.write on vehicle A, but no library.manage.
	if rec := scoped.uploadLibrary("x.pdf", testPDF, nil); rec.Code != http.StatusForbidden || responseCode(t, rec) != "auth.forbidden" {
		t.Errorf("general upload without library.manage: %d %s", rec.Code, rec.Body)
	}
	mine := scoped.createLibraryDocument("a.pdf", map[string]string{"vehicle_id": itoa(a.vehicle)})
	if !mine.CanEdit || !mine.CanDelete {
		t.Errorf("own vehicle document rights %+v", mine)
	}
	var doc libraryDocResp
	scoped.call(http.MethodGet, "/library/documents/"+itoa(general.ID), nil, http.StatusOK, &doc)
	if doc.CanEdit || doc.CanDelete {
		t.Errorf("general document rights for scoped %+v", doc)
	}
	scoped.errorCode(http.MethodPatch, "/library/documents/"+itoa(general.ID), map[string]any{"title": "x"}, http.StatusForbidden)
	scoped.errorCode(http.MethodDelete, "/library/documents/"+itoa(general.ID), nil, http.StatusForbidden)
	scoped.errorCode(http.MethodPost, "/library/documents/"+itoa(general.ID)+"/reindex", nil, http.StatusForbidden)
	scoped.call(http.MethodGet, "/library/documents/"+itoa(general.ID)+"/pages/1", nil, http.StatusOK, nil)

	// Moving needs write on both sides.
	path := "/library/documents/" + itoa(mine.ID)
	scoped.errorCode(http.MethodPatch, path, map[string]any{"vehicle_id": nil}, http.StatusForbidden)
	scoped.errorCode(http.MethodPatch, path, map[string]any{"vehicle_id": b.vehicle}, http.StatusNotFound)
	adm.call(http.MethodPatch, path, map[string]any{"vehicle_id": b.vehicle}, http.StatusOK, nil)
	scoped.errorCode(http.MethodGet, path, nil, http.StatusNotFound)
	adm.call(http.MethodPatch, path, map[string]any{"vehicle_id": a.vehicle}, http.StatusOK, nil)
	// A view-only assignment reads but can't change.
	viewOnly.call(http.MethodGet, path, nil, http.StatusOK, &doc)
	if doc.CanEdit || doc.CanDelete {
		t.Errorf("view-only rights %+v", doc)
	}
	if rec := viewOnly.uploadLibrary("x.pdf", testPDF, map[string]string{"vehicle_id": itoa(a.vehicle)}); rec.Code != http.StatusForbidden {
		t.Errorf("view-only upload: %d", rec.Code)
	}

	// A role with library.manage changes general documents.
	var role struct {
		Role roleJSON `json:"role"`
	}
	adm.call(http.MethodPost, "/roles", map[string]any{
		"name": "Librarian", "all_vehicles": false, "permissions": []string{"library.view", "library.manage"},
	}, http.StatusCreated, &role)
	var u struct {
		User userJSON `json:"user"`
	}
	adm.call(http.MethodPost, "/users", map[string]any{"username": "librarian", "display_name": "L", "password": testPassword, "role_id": role.Role.ID}, http.StatusCreated, &u)
	librarian := e.login("librarian", testPassword)
	created := librarian.createLibraryDocument("l.pdf", nil)
	if !created.CanEdit || !created.CanDelete {
		t.Errorf("librarian rights %+v", created)
	}
	librarian.call(http.MethodPatch, "/library/documents/"+itoa(general.ID), map[string]any{"note": "checked"}, http.StatusOK, nil)
	// It sees no vehicles, so only general documents.
	var list struct {
		Items []libraryDocumentJSON `json:"items"`
	}
	librarian.call(http.MethodGet, "/library/documents", nil, http.StatusOK, &list)
	for _, d := range list.Items {
		if d.VehicleID != nil {
			t.Errorf("librarian sees a vehicle document %+v", d)
		}
	}
	if len(list.Items) != 2 {
		t.Errorf("librarian list %+v", list.Items)
	}
	librarian.call(http.MethodDelete, "/library/documents/"+itoa(created.ID), nil, http.StatusNoContent, nil)

	// Without library.view the area is hidden.
	adm.call(http.MethodPost, "/roles", map[string]any{
		"name": "Blind", "all_vehicles": true, "permissions": []string{"service_logs.view"},
	}, http.StatusCreated, &role)
	adm.call(http.MethodPost, "/users", map[string]any{"username": "blind", "display_name": "B", "password": testPassword, "role_id": role.Role.ID}, http.StatusCreated, &u)
	blind := e.login("blind", testPassword)
	blind.errorCode(http.MethodGet, "/library/documents", nil, http.StatusForbidden)
	blind.errorCode(http.MethodGet, "/library/search?q=torque", nil, http.StatusForbidden)
	blind.errorCode(http.MethodGet, "/library/documents/"+itoa(general.ID), nil, http.StatusForbidden)
	blind.errorCode(http.MethodGet, "/library/documents/"+itoa(a.libraryDoc)+"/file", nil, http.StatusForbidden)
}

func TestLibrarySearch(t *testing.T) {
	e, adm, scoped, _, _, a, b := accessUsers(t)
	adm.createLibraryDocument("general.pdf", map[string]string{"title": "Torque table"})
	e.indexLibrary("Wheel bolts torque 120 Nm")

	var res struct {
		Items     []librarySearchHitJSON `json:"items"`
		Truncated bool                   `json:"truncated"`
	}
	scoped.call(http.MethodGet, "/library/search?q=torque", nil, http.StatusOK, &res)
	titles := map[string]bool{}
	for _, h := range res.Items {
		titles[h.DocumentTitle] = true
		if h.Match != "text" || h.Page != 1 || h.Excerpt == "" {
			t.Errorf("hit %+v", h)
		}
	}
	if !titles["Alpha manual"] || !titles["Torque table"] || titles["Bravo manual"] || res.Truncated {
		t.Errorf("scoped hits %+v", res)
	}
	adm.call(http.MethodGet, "/library/search?q=torq&vehicle_id="+itoa(b.vehicle), nil, http.StatusOK, &res)
	if len(res.Items) != 2 {
		t.Errorf("vehicle filter %+v", res.Items)
	}
	for _, h := range res.Items {
		if h.VehicleID != nil && *h.VehicleID != b.vehicle {
			t.Errorf("filtered hit %+v", h)
		}
	}
	// A hidden vehicle filter leaves only general documents.
	scoped.call(http.MethodGet, "/library/search?q=torque&vehicle_id="+itoa(b.vehicle), nil, http.StatusOK, &res)
	if len(res.Items) != 1 || res.Items[0].VehicleID != nil {
		t.Errorf("hidden vehicle filter %+v", res.Items)
	}
	adm.call(http.MethodGet, "/library/search?q=torque&limit=1", nil, http.StatusOK, &res)
	if len(res.Items) != 1 || !res.Truncated {
		t.Errorf("limit %+v", res)
	}
	// Document filter: only the listed documents; a hidden one stays hidden.
	adm.call(http.MethodGet, "/library/search?q=torque&document_id="+itoa(b.libraryDoc)+"&document_id="+itoa(b.libraryDoc), nil, http.StatusOK, &res)
	if len(res.Items) != 1 || res.Items[0].DocumentID != b.libraryDoc {
		t.Errorf("document filter %+v", res.Items)
	}
	scoped.call(http.MethodGet, "/library/search?q=torque&document_id="+itoa(b.libraryDoc), nil, http.StatusOK, &res)
	if len(res.Items) != 0 {
		t.Errorf("hidden document filter %+v", res.Items)
	}
	scoped.call(http.MethodGet, "/library/search?q=torque&document_id="+itoa(a.libraryDoc)+"&document_id="+itoa(b.libraryDoc), nil, http.StatusOK, &res)
	if len(res.Items) != 1 || res.Items[0].DocumentID != a.libraryDoc {
		t.Errorf("partly hidden document filter %+v", res.Items)
	}
	// general=true keeps only general documents.
	adm.call(http.MethodGet, "/library/search?q=torque&general=true", nil, http.StatusOK, &res)
	if len(res.Items) != 1 || res.Items[0].VehicleID != nil || res.Items[0].DocumentTitle != "Torque table" {
		t.Errorf("general only %+v", res.Items)
	}
	adm.call(http.MethodGet, "/library/search?q=torque&general=false", nil, http.StatusOK, &res)
	if len(res.Items) != 3 {
		t.Errorf("general=false %+v", res.Items)
	}
	adm.call(http.MethodGet, "/library/search?q=torque&general=1&document_id="+itoa(a.libraryDoc), nil, http.StatusOK, &res)
	if len(res.Items) != 0 {
		t.Errorf("general with a vehicle document %+v", res.Items)
	}
	tooMany := "q=torque"
	for i := 1; i <= 51; i++ {
		tooMany += "&document_id=" + itoa(int64(i))
	}
	for q, field := range map[string]string{
		"q=torque&document_id=0":   "document_id",
		"q=torque&document_id=abc": "document_id",
		tooMany:                    "document_id",
		"q=torque&general=maybe":   "general",
	} {
		var bad struct {
			Error struct {
				Code   string            `json:"code"`
				Fields map[string]string `json:"fields"`
			} `json:"error"`
		}
		adm.call(http.MethodGet, "/library/search?"+q, nil, http.StatusUnprocessableEntity, &bad)
		if bad.Error.Code != "validation.failed" || bad.Error.Fields[field] == "" {
			t.Errorf("%.40q: %+v", q, bad.Error)
		}
	}
	for _, q := range []string{"", "q=", "q=x", "q=torque&limit=0", "q=torque&limit=101", "q=torque&vehicle_id=-1"} {
		if code := adm.errorCode(http.MethodGet, "/library/search?"+q, nil, http.StatusUnprocessableEntity); code != "validation.failed" {
			t.Errorf("%q: %s", q, code)
		}
	}
	_ = a
}

// TestLibraryVehicleDelete: deleting a vehicle removes its documents and
// their files, together with its attachments; general documents stay.
func TestLibraryVehicleDelete(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 1000)
	doc := adm.createLibraryDocument("v.pdf", map[string]string{"vehicle_id": itoa(v.ID)})
	general := adm.createLibraryDocument("g.pdf", nil)
	docFile, generalFile := e.libraryFile(doc.ID), e.libraryFile(general.ID)

	var rep repairResp
	adm.call(http.MethodPost, "/repairs", map[string]any{"vehicle_id": v.ID, "title": "Brakes"}, http.StatusCreated, &rep)
	rec := adm.upload("/repairs/"+itoa(rep.Repair.ID)+"/attachments", "r.pdf", testPDF, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("attachment: %d %s", rec.Code, rec.Body)
	}
	var att struct {
		Attachment attachmentJSON `json:"attachment"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &att)
	a, err := store.New(e.db.Reader).GetAttachment(context.Background(), att.Attachment.ID)
	if err != nil {
		t.Fatal(err)
	}
	attFile := filepath.Join(e.cfg.DataDir, "attachments", filepath.FromSlash(a.StorageKey))

	adm.call(http.MethodDelete, "/vehicles/"+itoa(v.ID), map[string]any{"confirm_name": v.Make + " " + v.Model}, http.StatusNoContent, nil)
	if exists(t, docFile) || exists(t, attFile) {
		t.Errorf("files left: library %v, attachment %v", exists(t, docFile), exists(t, attFile))
	}
	if !exists(t, generalFile) {
		t.Error("general document file removed")
	}
	adm.errorCode(http.MethodGet, "/library/documents/"+itoa(doc.ID), nil, http.StatusNotFound)
	adm.call(http.MethodGet, "/library/documents/"+itoa(general.ID), nil, http.StatusOK, nil)
}

type libraryBookmarkResp struct {
	Bookmark libraryBookmarkJSON `json:"bookmark"`
}

// TestLibraryCaptions: captions are set and cleared per page, are searchable
// at once and need an indexed page within page_count.
func TestLibraryCaptions(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	v := createVehicle(t, adm, 1000)
	doc := adm.createLibraryDocument("m.pdf", map[string]string{"vehicle_id": itoa(v.ID)})
	base := "/library/documents/" + itoa(doc.ID) + "/pages/"

	if code := adm.errorCode(http.MethodPut, base+"1/caption", map[string]any{"caption": "x"}, http.StatusConflict); code != "library.not_indexed" {
		t.Errorf("before indexing: %s", code)
	}
	e.indexLibrary("Engine oil", "Wheel bolts")

	var page libraryPageResp
	adm.call(http.MethodPut, base+"2/caption", map[string]any{"caption": "  Sparkplug gap chart "}, http.StatusOK, &page)
	if page.Page != 2 || page.Caption != "Sparkplug gap chart" || page.Text != nil || !page.HasText || page.TextSource != "pdf" {
		t.Fatalf("caption %+v", page)
	}
	adm.call(http.MethodGet, base+"2", nil, http.StatusOK, &page)
	if page.Caption != "Sparkplug gap chart" || page.Text == nil || *page.Text != "Wheel bolts" {
		t.Fatalf("page after caption %+v", page)
	}

	var res struct {
		Items []librarySearchHitJSON `json:"items"`
	}
	adm.call(http.MethodGet, "/library/search?q=sparkplug", nil, http.StatusOK, &res)
	if len(res.Items) != 1 || res.Items[0].Page != 2 || res.Items[0].Match != "caption" || !strings.Contains(res.Items[0].Excerpt, "Sparkplug") {
		t.Fatalf("caption search %+v", res.Items)
	}

	adm.call(http.MethodPut, base+"2/caption", map[string]any{"caption": ""}, http.StatusOK, &page)
	if page.Caption != "" {
		t.Fatalf("cleared %+v", page)
	}
	adm.call(http.MethodGet, "/library/search?q=sparkplug", nil, http.StatusOK, &res)
	if len(res.Items) != 0 {
		t.Errorf("cleared caption still found %+v", res.Items)
	}

	adm.errorCode(http.MethodPut, base+"3/caption", map[string]any{"caption": "x"}, http.StatusNotFound)
	adm.errorCode(http.MethodPut, base+"0/caption", map[string]any{"caption": "x"}, http.StatusNotFound)
	adm.errorCode(http.MethodPut, "/library/documents/9999/pages/1/caption", map[string]any{"caption": "x"}, http.StatusNotFound)
	for _, body := range []map[string]any{{"caption": strings.Repeat("a", 501)}, {}} {
		if code := adm.errorCode(http.MethodPut, base+"1/caption", body, http.StatusUnprocessableEntity); code != "validation.failed" {
			t.Errorf("%v: %s", body, code)
		}
	}
	adm.call(http.MethodPut, base+"1/caption", map[string]any{"caption": strings.Repeat("ä", 500)}, http.StatusOK, nil)
}

func TestLibraryBookmarks(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	doc := adm.createLibraryDocument("m.pdf", nil)
	base := "/library/documents/" + itoa(doc.ID)
	bookmarks := func() []libraryBookmarkJSON {
		t.Helper()
		var out struct {
			Items []libraryBookmarkJSON `json:"items"`
		}
		adm.call(http.MethodGet, base+"/bookmarks", nil, http.StatusOK, &out)
		return out.Items
	}

	// Before indexing the page count is unknown, so any page from 1 is taken.
	var early libraryBookmarkResp
	adm.call(http.MethodPost, base+"/bookmarks", map[string]any{"page": 7}, http.StatusCreated, &early)
	e.indexLibrary("one", "two", "three")

	var b libraryBookmarkResp
	adm.call(http.MethodPost, base+"/bookmarks", map[string]any{"page": 3, "label": " Torque table "}, http.StatusCreated, &b)
	if b.Bookmark.Page != 3 || b.Bookmark.Label != "Torque table" || b.Bookmark.ID == 0 || b.Bookmark.CreatedAt == "" {
		t.Fatalf("created %+v", b.Bookmark)
	}
	var first libraryBookmarkResp
	adm.call(http.MethodPost, base+"/bookmarks", map[string]any{"page": 1}, http.StatusCreated, &first)
	for _, body := range []map[string]any{{"page": 4}, {"page": 0}, {}, {"page": 1, "label": strings.Repeat("a", 201)}} {
		if code := adm.errorCode(http.MethodPost, base+"/bookmarks", body, http.StatusUnprocessableEntity); code != "validation.failed" {
			t.Errorf("%v: %s", body, code)
		}
	}
	adm.errorCode(http.MethodPost, "/library/documents/9999/bookmarks", map[string]any{"page": 1}, http.StatusNotFound)

	got := bookmarks()
	if len(got) != 3 || got[0].ID != first.Bookmark.ID || got[1].ID != b.Bookmark.ID || got[2].ID != early.Bookmark.ID {
		t.Fatalf("list %+v", got)
	}
	var d libraryDocResp
	adm.call(http.MethodGet, base, nil, http.StatusOK, &d)
	if d.BookmarkCount != 3 {
		t.Errorf("bookmark_count %d", d.BookmarkCount)
	}

	path := "/library/bookmarks/" + itoa(b.Bookmark.ID)
	var patched libraryBookmarkResp
	adm.call(http.MethodPatch, path, map[string]any{"label": "Wheels"}, http.StatusOK, &patched)
	if patched.Bookmark.Page != 3 || patched.Bookmark.Label != "Wheels" {
		t.Fatalf("label patched %+v", patched.Bookmark)
	}
	adm.call(http.MethodPatch, path, map[string]any{"page": 2}, http.StatusOK, &patched)
	if patched.Bookmark.Page != 2 || patched.Bookmark.Label != "Wheels" {
		t.Fatalf("page patched %+v", patched.Bookmark)
	}
	adm.errorCode(http.MethodPatch, path, map[string]any{"page": 9}, http.StatusUnprocessableEntity)
	// The early bookmark is beyond the page count now and must be moved to be changed.
	adm.errorCode(http.MethodPatch, "/library/bookmarks/"+itoa(early.Bookmark.ID), map[string]any{"label": "x"}, http.StatusUnprocessableEntity)

	adm.call(http.MethodDelete, path, nil, http.StatusNoContent, nil)
	adm.errorCode(http.MethodPatch, path, map[string]any{"label": "x"}, http.StatusNotFound)
	adm.errorCode(http.MethodDelete, path, nil, http.StatusNotFound)
	adm.call(http.MethodGet, base, nil, http.StatusOK, &d)
	if d.BookmarkCount != 2 || len(bookmarks()) != 2 {
		t.Errorf("after delete: count %d", d.BookmarkCount)
	}

	// Deleting the document takes its bookmarks along.
	adm.call(http.MethodDelete, base, nil, http.StatusNoContent, nil)
	adm.errorCode(http.MethodDelete, "/library/bookmarks/"+itoa(first.Bookmark.ID), nil, http.StatusNotFound)
}

// TestLibraryBookmarkPermissions: viewers read bookmarks but can't change
// them; general documents need library.manage.
func TestLibraryBookmarkPermissions(t *testing.T) {
	e, adm, scoped, viewOnly, viewer, a, b := accessUsers(t)
	general := adm.createLibraryDocument("g.pdf", nil)
	e.indexLibrary("general page")
	var gb libraryBookmarkResp
	adm.call(http.MethodPost, "/library/documents/"+itoa(general.ID)+"/bookmarks", map[string]any{"page": 1}, http.StatusCreated, &gb)

	docA := "/library/documents/" + itoa(a.libraryDoc)
	for name, c := range map[string]*client{"viewer": viewer, "viewOnly": viewOnly} {
		var list struct {
			Items []libraryBookmarkJSON `json:"items"`
		}
		c.call(http.MethodGet, docA+"/bookmarks", nil, http.StatusOK, &list)
		if len(list.Items) != 1 {
			t.Errorf("%s list %+v", name, list.Items)
		}
		c.errorCode(http.MethodPost, docA+"/bookmarks", map[string]any{"page": 1}, http.StatusForbidden)
		c.errorCode(http.MethodPatch, "/library/bookmarks/"+itoa(a.libraryBookmark), map[string]any{"label": "x"}, http.StatusForbidden)
		c.errorCode(http.MethodDelete, "/library/bookmarks/"+itoa(a.libraryBookmark), nil, http.StatusForbidden)
		c.errorCode(http.MethodPut, docA+"/pages/1/caption", map[string]any{"caption": "x"}, http.StatusForbidden)
	}

	// scoped writes on vehicle A, not on general documents or hidden vehicle B.
	scoped.call(http.MethodPost, docA+"/bookmarks", map[string]any{"page": 1}, http.StatusCreated, nil)
	scoped.call(http.MethodPut, docA+"/pages/1/caption", map[string]any{"caption": "mine"}, http.StatusOK, nil)
	scoped.call(http.MethodGet, "/library/documents/"+itoa(general.ID)+"/bookmarks", nil, http.StatusOK, nil)
	scoped.errorCode(http.MethodPost, "/library/documents/"+itoa(general.ID)+"/bookmarks", map[string]any{"page": 1}, http.StatusForbidden)
	scoped.errorCode(http.MethodPatch, "/library/bookmarks/"+itoa(gb.Bookmark.ID), map[string]any{"label": "x"}, http.StatusForbidden)
	scoped.errorCode(http.MethodDelete, "/library/bookmarks/"+itoa(gb.Bookmark.ID), nil, http.StatusForbidden)
	scoped.errorCode(http.MethodPut, "/library/documents/"+itoa(general.ID)+"/pages/1/caption", map[string]any{"caption": "x"}, http.StatusForbidden)
	scoped.errorCode(http.MethodGet, "/library/documents/"+itoa(b.libraryDoc)+"/bookmarks", nil, http.StatusNotFound)
	scoped.errorCode(http.MethodPatch, "/library/bookmarks/"+itoa(b.libraryBookmark), map[string]any{"label": "x"}, http.StatusNotFound)

	// The administrator changes general documents.
	adm.call(http.MethodPatch, "/library/bookmarks/"+itoa(gb.Bookmark.ID), map[string]any{"label": "General"}, http.StatusOK, nil)
	adm.call(http.MethodPut, "/library/documents/"+itoa(general.ID)+"/pages/1/caption", map[string]any{"caption": "General"}, http.StatusOK, nil)
}

func TestLibraryBookmarksDemoLocked(t *testing.T) {
	cfg := newEnv(t).cfg
	cfg.DemoMode = true
	e := newEnvWithConfig(t, cfg)
	adm := e.admin()
	for _, r := range []struct{ method, path string }{
		{http.MethodPost, "/library/documents/1/bookmarks"},
		{http.MethodPatch, "/library/bookmarks/1"},
		{http.MethodDelete, "/library/bookmarks/1"},
		{http.MethodPut, "/library/documents/1/pages/1/caption"},
	} {
		if code := adm.errorCode(r.method, r.path, map[string]any{}, http.StatusForbidden); code != "demo.uploads_locked" {
			t.Errorf("%s %s: %s", r.method, r.path, code)
		}
	}
}

// garageLibraryHit is a /search hit with a nullable vehicle.
type garageLibraryHit struct {
	Kind    string `json:"kind"`
	ID      int64  `json:"id"`
	Vehicle *struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"vehicle"`
	Date         *string `json:"date"`
	Title        string  `json:"title"`
	MatchedField string  `json:"matched_field"`
	Excerpt      string  `json:"excerpt"`
	Page         *int64  `json:"page"`
}

// TestGarageSearchLibraryKind: GET /search returns library pages only when
// kinds names library, for callers with library.view.
func TestGarageSearchLibraryKind(t *testing.T) {
	e, adm, scoped, _, _, a, b := accessUsers(t)
	general := adm.createLibraryDocument("g.pdf", map[string]string{"title": "General torque guide"})
	e.indexLibrary("General torque values")

	search := func(c *client, query string) []garageLibraryHit {
		t.Helper()
		var out struct {
			Items []garageLibraryHit `json:"items"`
		}
		c.call(http.MethodGet, "/search?"+query, nil, http.StatusOK, &out)
		return out.Items
	}
	libraryHits := func(hits []garageLibraryHit) map[int64]garageLibraryHit {
		out := map[int64]garageLibraryHit{}
		for _, h := range hits {
			if h.Kind == "library" {
				out[h.ID] = h
			}
		}
		return out
	}

	if got := libraryHits(search(adm, "q=torque")); len(got) != 0 {
		t.Errorf("library hits without kinds=library: %+v", got)
	}
	if got := libraryHits(search(adm, "q=torque&kinds=vehicle,service,project,accessory,spec")); len(got) != 0 {
		t.Errorf("library hits with other kinds: %+v", got)
	}

	all := search(adm, "q=torque&kinds=library")
	got := libraryHits(all)
	if len(all) != 3 || len(got) != 3 {
		t.Fatalf("kinds=library: %+v", all)
	}
	g := got[general.ID]
	if g.Vehicle != nil || g.Title != "General torque guide" || g.Page == nil || *g.Page != 1 || g.Date != nil ||
		g.MatchedField != "text" || !strings.Contains(g.Excerpt, "torque") {
		t.Errorf("general hit %+v", g)
	}
	h := got[a.libraryDoc]
	if h.Vehicle == nil || h.Vehicle.ID != a.vehicle || h.Vehicle.Name != "Alpha Alpha model" || h.Title != "Alpha manual" || h.Page == nil || *h.Page != 1 {
		t.Errorf("vehicle hit %+v", h)
	}

	// A caption match is reported as such.
	adm.call(http.MethodPut, "/library/documents/"+itoa(a.libraryDoc)+"/pages/1/caption", map[string]any{"caption": "Camshaft timing"}, http.StatusOK, nil)
	hits := search(adm, "q=camshaft&kinds=library,vehicle")
	if len(hits) != 1 || hits[0].Kind != "library" || hits[0].MatchedField != "caption" || hits[0].ID != a.libraryDoc {
		t.Errorf("caption hit %+v", hits)
	}

	// The vehicle filter keeps that vehicle's documents and the general ones.
	got = libraryHits(search(adm, "q=torque&kinds=library&vehicle_id="+itoa(b.vehicle)))
	if _, ok := got[b.libraryDoc]; len(got) != 2 || !ok || got[general.ID].ID != general.ID {
		t.Errorf("vehicle filter %+v", got)
	}

	// Hidden vehicles stay hidden.
	got = libraryHits(search(scoped, "q=torque&kinds=library"))
	if _, ok := got[b.libraryDoc]; ok || len(got) != 2 {
		t.Errorf("scoped %+v", got)
	}
	if hits := search(scoped, "q=torque&kinds=library&vehicle_id="+itoa(b.vehicle)); len(hits) != 0 {
		t.Errorf("hidden vehicle filter %+v", hits)
	}

	var role struct {
		Role roleJSON `json:"role"`
	}
	var u struct {
		User userJSON `json:"user"`
	}
	newUser := func(name string, allVehicles bool, perms []string) *client {
		adm.call(http.MethodPost, "/roles", map[string]any{"name": name, "all_vehicles": allVehicles, "permissions": perms}, http.StatusCreated, &role)
		adm.call(http.MethodPost, "/users", map[string]any{"username": strings.ToLower(name), "display_name": name, "password": testPassword, "role_id": role.Role.ID}, http.StatusCreated, &u)
		return e.login(strings.ToLower(name), testPassword)
	}
	// Without library.view the kind is left out silently.
	blind := newUser("Blind", true, []string{"service_logs.view"})
	if hits := search(blind, "q=torque&kinds=library"); len(hits) != 0 {
		t.Errorf("without library.view %+v", hits)
	}
	// A role without vehicles still finds the general documents.
	librarian := newUser("Librarian", false, []string{"library.view"})
	hits = search(librarian, "q=torque&kinds=library,vehicle")
	if len(hits) != 1 || hits[0].ID != general.ID || hits[0].Vehicle != nil {
		t.Errorf("librarian %+v", hits)
	}
	if code := adm.errorCode(http.MethodGet, "/search?q=torque&kinds=library,manual", nil, http.StatusUnprocessableEntity); code != "validation.failed" {
		t.Errorf("unknown kind: %s", code)
	}
}
