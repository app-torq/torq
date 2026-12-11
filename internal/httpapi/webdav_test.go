package httpapi

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/testutil"
)

const (
	davUser = "kim"
	davPass = "app password 1"
)

// davFake is a minimal WebDAV server with one account below /dav/kim/.
type davFake struct {
	folders map[string]bool   // relative paths, "" is the root
	files   map[string][]byte // relative path → content
	down    atomic.Bool       // answer 503 to everything
}

func newDAVFake(t *testing.T) (*davFake, string) {
	t.Helper()
	f := &davFake{
		folders: map[string]bool{"": true, "Cars": true},
		files: map[string][]byte{
			"manual.pdf":      testutil.MakePDF([]string{"golf torque table"}, false),
			"fake.pdf":        []byte("not a pdf at all"),
			"notes.txt":       []byte("text"),
			"Cars/wiring.pdf": testutil.MakePDF([]string{"wiring"}, false),
			"big.pdf":         append([]byte("%PDF-1.4\n"), bytes.Repeat([]byte("x"), 2<<20)...),
		},
	}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, srv.URL + "/dav/{user}/"
}

func davHref(rel string, folder bool) string {
	segs := []string{"dav", davUser}
	if rel != "" {
		segs = append(segs, strings.Split(rel, "/")...)
	}
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	h := "/" + strings.Join(segs, "/")
	if folder {
		h += "/"
	}
	return h
}

func (f *davFake) response(rel string) string {
	if f.folders[rel] {
		return fmt.Sprintf(`<d:response><d:href>%s</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`, davHref(rel, true))
	}
	return fmt.Sprintf(`<d:response><d:href>%s</d:href><d:propstat><d:prop><d:resourcetype/><d:getcontentlength>%d</d:getcontentlength><d:getlastmodified>Wed, 02 Dec 2026 11:30:00 GMT</d:getlastmodified></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`, davHref(rel, false), len(f.files[rel]))
}

func (f *davFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if f.down.Load() {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	if u, p, ok := r.BasicAuth(); !ok || u != davUser || p != davPass {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	prefix := "/dav/" + davUser + "/"
	if !strings.HasPrefix(r.URL.Path, prefix) {
		http.NotFound(w, r)
		return
	}
	rel := strings.Trim(strings.TrimPrefix(r.URL.Path, prefix), "/")
	switch r.Method {
	case "PROPFIND":
		if !f.folders[rel] && f.files[rel] == nil {
			http.NotFound(w, r)
			return
		}
		var b strings.Builder
		b.WriteString(`<?xml version="1.0"?><d:multistatus xmlns:d="DAV:">`)
		b.WriteString(f.response(rel))
		if r.Header.Get("Depth") == "1" && f.folders[rel] {
			var children []string
			for p := range f.folders {
				if p != "" && davParent(p) == rel {
					children = append(children, p)
				}
			}
			for p := range f.files {
				if davParent(p) == rel {
					children = append(children, p)
				}
			}
			sort.Strings(children)
			for _, p := range children {
				b.WriteString(f.response(p))
			}
		}
		b.WriteString(`</d:multistatus>`)
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(b.String()))
	case http.MethodGet:
		data, ok := f.files[rel]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func davParent(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[:i]
	}
	return ""
}

// webdavEnv is an env with the WebDAV import pointed at a fake server and a
// library limit of 1 MB.
func webdavEnv(t *testing.T) (*env, *davFake) {
	t.Helper()
	fake, endpoint := newDAVFake(t)
	cfg := newEnv(t).cfg
	cfg.WebDAVEnabled, cfg.WebDAVEndpoint = true, endpoint
	cfg.LibraryMaxUploadMB = 1
	return newEnvWithConfig(t, cfg), fake
}

type webdavCreds struct {
	Configured bool    `json:"configured"`
	Username   *string `json:"username"`
	VerifiedAt *string `json:"verified_at"`
}

type webdavListing struct {
	Path  string            `json:"path"`
	Items []webdavEntryJSON `json:"items"`
}

func TestWebDAVDisabled(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	for _, r := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/me/webdav", nil},
		{http.MethodPut, "/me/webdav", map[string]any{"username": davUser, "password": davPass}},
		{http.MethodGet, "/library/webdav/files", nil},
		{http.MethodPost, "/library/webdav/import", map[string]any{"path": "manual.pdf"}},
	} {
		if code := adm.errorCode(r.method, r.path, r.body, http.StatusNotFound); code != "webdav.disabled" {
			t.Errorf("%s %s: %s", r.method, r.path, code)
		}
	}
	// Removing stored credentials still works, also without a stored row.
	adm.call(http.MethodDelete, "/me/webdav", nil, http.StatusNoContent, nil)
}

// TestWebDAVDeleteWhileDisabled: credentials stored while the integration
// was on can be removed after it was turned off.
func TestWebDAVDeleteWhileDisabled(t *testing.T) {
	e, _ := webdavEnv(t)
	e.admin().call(http.MethodPut, "/me/webdav", map[string]any{"username": davUser, "password": davPass}, http.StatusOK, nil)
	cfg := e.cfg
	cfg.WebDAVEnabled = false
	off := &env{t: t, db: e.db, clock: e.clock, cfg: cfg}
	off.srv = NewServer(Deps{Config: cfg, DB: e.db, Clock: e.clock, Log: e.srv.Log, Version: "test", Dist: e.srv.Dist, Box: e.srv.box})
	off.h = off.srv.Handler()
	adm := off.login("marek", testPassword)
	adm.call(http.MethodDelete, "/me/webdav", nil, http.StatusNoContent, nil)
	var n int
	if err := e.db.Reader.QueryRow(`SELECT COUNT(*) FROM webdav_credentials`).Scan(&n); err != nil || n != 0 {
		t.Errorf("credentials left: %d %v", n, err)
	}
}

func TestWebDAVCredentials(t *testing.T) {
	e, fake := webdavEnv(t)
	adm := e.admin()

	var creds webdavCreds
	adm.call(http.MethodGet, "/me/webdav", nil, http.StatusOK, &creds)
	if creds.Configured || creds.Username != nil {
		t.Fatalf("before: %+v", creds)
	}
	if code := adm.errorCode(http.MethodPut, "/me/webdav", map[string]any{"username": " ", "password": ""}, http.StatusUnprocessableEntity); code != "validation.failed" {
		t.Errorf("empty: %s", code)
	}
	if code := adm.errorCode(http.MethodPut, "/me/webdav", map[string]any{"username": davUser, "password": "wrong"}, http.StatusUnprocessableEntity); code != "webdav.credentials_invalid" {
		t.Errorf("wrong password: %s", code)
	}
	var n int
	if err := e.db.Reader.QueryRow(`SELECT COUNT(*) FROM webdav_credentials`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("stored after a failed check: %d %v", n, err)
	}

	fake.down.Store(true)
	if code := adm.errorCode(http.MethodPut, "/me/webdav", map[string]any{"username": davUser, "password": davPass}, http.StatusBadGateway); code != "webdav.unreachable" {
		t.Errorf("down: %s", code)
	}
	fake.down.Store(false)

	rec := adm.do(http.MethodPut, "/me/webdav", map[string]any{"username": " " + davUser + " ", "password": davPass})
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), davPass) {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	var sealed []byte
	if err := e.db.Reader.QueryRow(`SELECT password_sealed FROM webdav_credentials`).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte(davPass)) {
		t.Error("password stored in plain text")
	}
	adm.call(http.MethodGet, "/me/webdav", nil, http.StatusOK, &creds)
	if !creds.Configured || creds.Username == nil || *creds.Username != davUser || creds.VerifiedAt == nil || *creds.VerifiedAt != clock.Timestamp(e.clock.Now()) {
		t.Errorf("after: %+v", creds)
	}

	adm.call(http.MethodDelete, "/me/webdav", nil, http.StatusNoContent, nil)
	adm.call(http.MethodGet, "/me/webdav", nil, http.StatusOK, &creds)
	if creds.Configured {
		t.Errorf("after delete: %+v", creds)
	}
}

func TestWebDAVCredentialsThrottled(t *testing.T) {
	e, _ := webdavEnv(t)
	adm := e.admin()
	wrong := map[string]any{"username": davUser, "password": "guess"}
	for i := range webdavFreeFailures {
		if code := adm.errorCode(http.MethodPut, "/me/webdav", wrong, http.StatusUnprocessableEntity); code != "webdav.credentials_invalid" {
			t.Fatalf("attempt %d: %s", i+1, code)
		}
	}
	right := map[string]any{"username": davUser, "password": davPass}
	if code := adm.errorCode(http.MethodPut, "/me/webdav", right, http.StatusTooManyRequests); code != "auth.throttled" {
		t.Errorf("after %d failures: %s", webdavFreeFailures, code)
	}
}

func TestWebDAVFiles(t *testing.T) {
	e, _ := webdavEnv(t)
	adm := e.admin()
	if code := adm.errorCode(http.MethodGet, "/library/webdav/files", nil, http.StatusConflict); code != "webdav.not_configured" {
		t.Errorf("without credentials: %s", code)
	}
	adm.call(http.MethodPut, "/me/webdav", map[string]any{"username": davUser, "password": davPass}, http.StatusOK, nil)

	var list webdavListing
	adm.call(http.MethodGet, "/library/webdav/files", nil, http.StatusOK, &list)
	var got []string
	for _, it := range list.Items {
		got = append(got, it.Type+":"+it.Path)
	}
	if want := "folder:Cars file:big.pdf file:fake.pdf file:manual.pdf"; list.Path != "" || strings.Join(got, " ") != want {
		t.Errorf("root %q: %v, want %s", list.Path, got, want)
	}
	for _, it := range list.Items {
		if it.Type == "file" && (it.SizeBytes == nil || it.ModifiedAt == nil) {
			t.Errorf("file without size or date: %+v", it)
		}
		if it.Type == "folder" && it.SizeBytes != nil {
			t.Errorf("folder with size: %+v", it)
		}
	}
	adm.call(http.MethodGet, "/library/webdav/files?path=Cars/", nil, http.StatusOK, &list)
	if list.Path != "Cars" || len(list.Items) != 1 || list.Items[0].Path != "Cars/wiring.pdf" {
		t.Errorf("subfolder: %+v", list)
	}
	for _, p := range []string{"../etc", "/Cars", "Cars/../../x"} {
		if code := adm.errorCode(http.MethodGet, "/library/webdav/files?path="+url.QueryEscape(p), nil, http.StatusUnprocessableEntity); code != "webdav.path_invalid" {
			t.Errorf("%s: %s", p, code)
		}
	}
	adm.errorCode(http.MethodGet, "/library/webdav/files?path=Nope", nil, http.StatusNotFound)

	// A password that no longer decrypts has to be entered again.
	if _, err := e.db.Writer.Exec(`UPDATE webdav_credentials SET password_sealed = x'00112233445566778899aabbccddeeff0011'`); err != nil {
		t.Fatal(err)
	}
	if code := adm.errorCode(http.MethodGet, "/library/webdav/files", nil, http.StatusConflict); code != "webdav.not_configured" {
		t.Errorf("undecryptable: %s", code)
	}
}

func TestWebDAVImport(t *testing.T) {
	e, _ := webdavEnv(t)
	adm := e.admin()
	if code := adm.errorCode(http.MethodPost, "/library/webdav/import", map[string]any{"path": "manual.pdf"}, http.StatusConflict); code != "webdav.not_configured" {
		t.Errorf("without credentials: %s", code)
	}
	adm.call(http.MethodPut, "/me/webdav", map[string]any{"username": davUser, "password": davPass}, http.StatusOK, nil)

	var doc libraryDocResp
	adm.call(http.MethodPost, "/library/webdav/import", map[string]any{"path": "manual.pdf"}, http.StatusCreated, &doc)
	if doc.Source != "webdav" || doc.SourcePath != "manual.pdf" || doc.Title != "manual" || doc.FileName != "manual.pdf" || doc.VehicleID != nil || doc.Status != "queued" {
		t.Errorf("imported %+v", doc.libraryDocumentJSON)
	}
	e.indexLibrary("golf torque table")
	adm.call(http.MethodGet, "/library/documents/"+itoa(doc.ID), nil, http.StatusOK, &doc)
	if doc.Status != "ready" || doc.PageCount != 1 {
		t.Errorf("indexed %+v", doc.libraryDocumentJSON)
	}
	var hits struct {
		Items []librarySearchHitJSON `json:"items"`
	}
	adm.call(http.MethodGet, "/library/search?q=torque", nil, http.StatusOK, &hits)
	if len(hits.Items) != 1 || hits.Items[0].DocumentID != doc.ID {
		t.Errorf("search %+v", hits.Items)
	}

	adm.call(http.MethodPost, "/library/webdav/import", map[string]any{"path": "Cars/wiring.pdf", "title": "Wiring"}, http.StatusCreated, &doc)
	if doc.Title != "Wiring" || doc.SourcePath != "Cars/wiring.pdf" {
		t.Errorf("titled %+v", doc.libraryDocumentJSON)
	}

	for _, c := range []struct {
		path   string
		status int
		code   string
	}{
		{"fake.pdf", http.StatusUnsupportedMediaType, "library.not_pdf"},
		{"big.pdf", http.StatusRequestEntityTooLarge, "library.too_large"},
		{"missing.pdf", http.StatusNotFound, "not_found"},
		{"../x.pdf", http.StatusUnprocessableEntity, "webdav.path_invalid"},
		{"Cars/..", http.StatusUnprocessableEntity, "webdav.path_invalid"},
		{"", http.StatusUnprocessableEntity, "validation.failed"},
	} {
		if code := adm.errorCode(http.MethodPost, "/library/webdav/import", map[string]any{"path": c.path}, c.status); code != c.code {
			t.Errorf("%q: %s, want %s", c.path, code, c.code)
		}
	}
	var n int
	if err := e.db.Reader.QueryRow(`SELECT COUNT(*) FROM library_documents`).Scan(&n); err != nil || n != 2 {
		t.Errorf("documents after failed imports: %d %v", n, err)
	}

	// A general document needs library.manage.
	var role struct {
		Role roleJSON `json:"role"`
	}
	adm.call(http.MethodPost, "/roles", map[string]any{
		"name": "Reader", "all_vehicles": true, "permissions": []string{"library.view", "library.write"},
	}, http.StatusCreated, &role)
	adm.call(http.MethodPost, "/users", map[string]any{"username": "reader", "display_name": "R", "password": testPassword, "role_id": role.Role.ID}, http.StatusCreated, nil)
	reader := e.login("reader", testPassword)
	reader.call(http.MethodPut, "/me/webdav", map[string]any{"username": davUser, "password": davPass}, http.StatusOK, nil)
	if code := reader.errorCode(http.MethodPost, "/library/webdav/import", map[string]any{"path": "manual.pdf"}, http.StatusForbidden); code != "auth.forbidden" {
		t.Errorf("general import without library.manage: %s", code)
	}
}

func TestWebDAVDemoLocked(t *testing.T) {
	_, endpoint := newDAVFake(t)
	cfg := newEnv(t).cfg
	cfg.DemoMode = true
	cfg.WebDAVEnabled, cfg.WebDAVEndpoint = true, endpoint
	e := newEnvWithConfig(t, cfg)
	adm := e.admin()
	if code := adm.errorCode(http.MethodPut, "/me/webdav", map[string]any{"username": davUser, "password": davPass}, http.StatusForbidden); code != "demo.accounts_locked" {
		t.Errorf("put: %s", code)
	}
	if code := adm.errorCode(http.MethodPost, "/library/webdav/import", map[string]any{"path": "manual.pdf"}, http.StatusForbidden); code != "demo.uploads_locked" {
		t.Errorf("import: %s", code)
	}
}
