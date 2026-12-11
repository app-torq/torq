package webdav

import (
	"bytes"
	"context"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	user = "kim müller"
	pass = "s3cret pass"
)

// fake is a tiny WebDAV server holding a fixed tree for one user below
// /remote.php/dav/files/<user>/.
type fake struct {
	t       *testing.T
	folders map[string]bool   // relative paths, "" is the root
	files   map[string][]byte // relative path → content
	types   map[string]string // content types, default application/octet-stream
	extra   string            // raw <d:response> elements added to every listing
	hits    atomic.Int32
}

func newFake(t *testing.T) *fake {
	return &fake{
		t:       t,
		folders: map[string]bool{"": true, "Cars": true, "Cars/Golf": true, "Manuals": true},
		files: map[string][]byte{
			"a.pdf":                        []byte("%PDF-1.4 a"),
			"B Handbuch Ölwechsel.PDF":     []byte("%PDF-1.4 umlaut"),
			"scan":                         []byte("%PDF-1.4 scan"),
			"notes.txt":                    []byte("not a pdf"),
			"Cars/Golf/Werkstatt #1 ?.pdf": []byte("%PDF-1.4 golf"),
			"Cars/Golf/photo.jpg":          []byte("jpeg"),
		},
		types: map[string]string{"scan": "application/pdf; charset=binary", "notes.txt": "text/plain"},
	}
}

func prefix() string { return "/remote.php/dav/files/" + user + "/" }

func escapedHref(rel string, folder bool) string {
	segs := []string{"remote.php", "dav", "files", user}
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

func (f *fake) response(rel string) string {
	if f.folders[rel] {
		return fmt.Sprintf(`<d:response><d:href>%s</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype><d:getlastmodified>Tue, 01 Dec 2026 10:00:00 GMT</d:getlastmodified></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat><d:propstat><d:prop><d:getcontentlength/><d:getcontenttype/></d:prop><d:status>HTTP/1.1 404 Not Found</d:status></d:propstat></d:response>`, escapedHref(rel, true))
	}
	ct := f.types[rel]
	if ct == "" {
		ct = "application/octet-stream"
	}
	return fmt.Sprintf(`<d:response><d:href>%s</d:href><d:propstat><d:prop><d:resourcetype/><d:getcontentlength>%d</d:getcontentlength><d:getcontenttype>%s</d:getcontenttype><d:getlastmodified>Wed, 02 Dec 2026 11:30:00 GMT</d:getlastmodified></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`, escapedHref(rel, false), len(f.files[rel]), ct)
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.hits.Add(1)
	if u, p, ok := r.BasicAuth(); !ok || u != user || p != pass {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if !strings.HasPrefix(r.URL.Path, prefix()) {
		http.NotFound(w, r)
		return
	}
	rel := strings.Trim(strings.TrimPrefix(r.URL.Path, prefix()), "/")
	switch r.Method {
	case "PROPFIND":
		if r.Header.Get("Content-Type") == "" || !strings.Contains(readAll(r.Body), "getcontentlength") {
			f.t.Error("PROPFIND without body")
		}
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
				if p != "" && parentOf(p) == rel {
					children = append(children, p)
				}
			}
			for p := range f.files {
				if parentOf(p) == rel {
					children = append(children, p)
				}
			}
			sort.Strings(children)
			for _, p := range children {
				b.WriteString(f.response(p))
			}
			b.WriteString(f.extra)
		}
		b.WriteString(`</d:multistatus>`)
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = io.WriteString(w, b.String())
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

func readAll(r io.Reader) string { b, _ := io.ReadAll(r); return string(b) }

func parentOf(p string) string {
	d := path.Dir(p)
	if d == "." {
		return ""
	}
	return d
}

func setup(t *testing.T) (*fake, *httptest.Server, *Client) {
	t.Helper()
	f := newFake(t)
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, srv, New(srv.URL+"/remote.php/dav/files/{user}", 1<<20)
}

type item struct {
	path   string
	folder bool
}

func items(es []Entry) []item {
	out := make([]item, len(es))
	for i, e := range es {
		out[i] = item{e.Path, e.Folder}
	}
	return out
}

func TestListRoot(t *testing.T) {
	_, _, c := setup(t)
	es, err := c.List(context.Background(), user, pass, "")
	if err != nil {
		t.Fatal(err)
	}
	want := []item{{"Cars", true}, {"Manuals", true}, {"a.pdf", false}, {"B Handbuch Ölwechsel.PDF", false}, {"scan", false}}
	if fmt.Sprint(items(es)) != fmt.Sprint(want) {
		t.Fatalf("got %v, want %v", items(es), want)
	}
	a := es[2]
	if a.Name != "a.pdf" || a.Size != 10 || a.ContentType != "application/octet-stream" ||
		!a.Modified.Equal(time.Date(2026, 12, 2, 11, 30, 0, 0, time.UTC)) {
		t.Fatalf("entry %+v", a)
	}
	if es[0].Name != "Cars" || es[0].Modified.IsZero() {
		t.Fatalf("folder %+v", es[0])
	}
}

func TestListSubfolderAndFetch(t *testing.T) {
	_, _, c := setup(t)
	es, err := c.List(context.Background(), user, pass, "Cars/Golf/")
	if err != nil {
		t.Fatal(err)
	}
	if len(es) != 1 || es[0].Path != "Cars/Golf/Werkstatt #1 ?.pdf" || es[0].Name != "Werkstatt #1 ?.pdf" {
		t.Fatalf("got %+v", es)
	}
	var buf bytes.Buffer
	n, err := c.Fetch(context.Background(), user, pass, es[0].Path, &buf)
	if err != nil || n != int64(buf.Len()) || buf.String() != "%PDF-1.4 golf" {
		t.Fatalf("fetch %d %q %v", n, buf.String(), err)
	}

	// Umlauts and spaces survive the round trip as well.
	root, err := c.List(context.Background(), user, pass, "")
	if err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if _, err := c.Fetch(context.Background(), user, pass, root[3].Path, &buf); err != nil || buf.String() != "%PDF-1.4 umlaut" {
		t.Fatalf("fetch %q %v", buf.String(), err)
	}
}

func TestListDropsForeignHrefs(t *testing.T) {
	f, srv, c := setup(t)
	resp := func(href string) string {
		return `<d:response><d:href>` + href + `</d:href><d:propstat><d:prop><d:resourcetype/><d:getcontenttype>application/pdf</d:getcontenttype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`
	}
	f.extra = resp("http://other.example"+escapedHref("evil.pdf", false)) +
		resp("/remote.php/dav/files/someone/evil.pdf") +
		resp(escapedHref("", true)+"..%2Fevil.pdf") +
		resp(escapedHref("", true)+"x/../../evil.pdf") +
		resp(escapedHref("", true)+"Cars/nested.pdf") +
		resp("/remote.php/dav/files/kim%20m%C3%BCller-other/evil.pdf") +
		// absolute URL on the same host is fine, as is a 404-only propstat being skipped
		resp(srv.URL+escapedHref("absolute.pdf", false)) +
		`<d:response><d:href>` + escapedHref("gone.pdf", false) + `</d:href><d:propstat><d:prop/><d:status>HTTP/1.1 404 Not Found</d:status></d:propstat></d:response>`
	es, err := c.List(context.Background(), user, pass, "")
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, e := range es {
		paths = append(paths, e.Path)
	}
	if got := strings.Join(paths, "|"); got != "Cars|Manuals|a.pdf|absolute.pdf|B Handbuch Ölwechsel.PDF|scan" {
		t.Fatalf("got %s", got)
	}
}

func TestUserEscaping(t *testing.T) {
	var gotPath atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath.Store(r.URL.EscapedPath())
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = io.WriteString(w, `<d:multistatus xmlns:d="DAV:"/>`)
	}))
	defer srv.Close()
	c := New(srv.URL+"/dav/{user}/files", 1)
	if err := c.Check(context.Background(), "a/b ü?", "x"); err != nil {
		t.Fatal(err)
	}
	if got := gotPath.Load(); got != "/dav/a%2Fb%20%C3%BC%3F/files/" {
		t.Fatalf("path %v", got)
	}
	for _, u := range []string{"", ".", ".."} {
		if err := c.Check(context.Background(), u, "x"); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("user %q: %v", u, err)
		}
	}
	// Without the placeholder the endpoint is used as is.
	c = New(srv.URL+"/shared", 1)
	if err := c.Check(context.Background(), "kim", "x"); err != nil || gotPath.Load() != "/shared/" {
		t.Fatalf("%v %v", gotPath.Load(), err)
	}
}

func TestCheck(t *testing.T) {
	f, _, c := setup(t)
	if err := c.Check(context.Background(), user, pass); err != nil {
		t.Fatal(err)
	}
	err := c.Check(context.Background(), user, "wrong")
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("got %v", err)
	}
	if _, err := c.List(context.Background(), user, "wrong", ""); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("list %v", err)
	}
	if _, err := c.List(context.Background(), user, pass, "Missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing %v", err)
	}
	if _, err := c.Fetch(context.Background(), user, pass, "missing.pdf", io.Discard); !errors.Is(err, ErrNotFound) {
		t.Fatalf("fetch missing %v", err)
	}
	if f.hits.Load() == 0 {
		t.Fatal("no requests")
	}
}

func TestStatusErrors(t *testing.T) {
	for _, code := range []int{http.StatusForbidden, http.StatusInternalServerError, http.StatusOK, http.StatusTeapot} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }))
		err := New(srv.URL, 1).Check(context.Background(), "kim", pass)
		want := ErrUnreachable
		if code == http.StatusForbidden {
			want = ErrUnauthorized
		}
		if !errors.Is(err, want) {
			t.Errorf("%d: %v", code, err)
		}
		if err != nil && strings.Contains(err.Error(), pass) {
			t.Errorf("%d: password in error %v", code, err)
		}
		srv.Close()
	}
	// Garbage instead of a multistatus.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = io.WriteString(w, "<html>")
	}))
	defer srv.Close()
	if _, err := New(srv.URL, 1).List(context.Background(), "kim", pass, ""); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("garbage %v", err)
	}
	// Nothing listening.
	if err := New("http://127.0.0.1:1/", 1).Check(context.Background(), "kim", pass); !errors.Is(err, ErrUnreachable) || strings.Contains(err.Error(), pass) {
		t.Fatalf("closed port %v", err)
	}
}

func TestRedirectRefused(t *testing.T) {
	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		targetHits.Add(1)
		w.WriteHeader(http.StatusMultiStatus)
	}))
	defer target.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/steal", http.StatusMovedPermanently)
	}))
	defer srv.Close()
	c := New(srv.URL, 1<<20)
	if err := c.Check(context.Background(), "kim", pass); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("check %v", err)
	}
	if _, err := c.List(context.Background(), "kim", pass, "x"); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("list %v", err)
	}
	if _, err := c.Fetch(context.Background(), "kim", pass, "x.pdf", io.Discard); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("fetch %v", err)
	}
	if targetHits.Load() != 0 {
		t.Fatal("followed a redirect")
	}
}

func TestListingTooLarge(t *testing.T) {
	_, _, c := setup(t)
	c.MaxListing = 200
	if _, err := c.List(context.Background(), user, pass, ""); !errors.Is(err, ErrListingTooLarge) {
		t.Fatalf("got %v", err)
	}
	// Without Content-Length the cap still holds.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusMultiStatus)
		for range 100 {
			_, _ = io.WriteString(w, strings.Repeat(" ", 100))
			w.(http.Flusher).Flush()
		}
	}))
	defer srv.Close()
	c = New(srv.URL, 1)
	c.MaxListing = 5000
	if _, err := c.List(context.Background(), "kim", pass, ""); !errors.Is(err, ErrListingTooLarge) {
		t.Fatalf("chunked %v", err)
	}
}

func TestFetchTooLarge(t *testing.T) {
	var chunked atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !chunked.Load() {
			w.Header().Set("Content-Length", "1000")
			_, _ = w.Write(make([]byte, 1000))
			return
		}
		for range 10 {
			_, _ = w.Write(make([]byte, 100))
			w.(http.Flusher).Flush()
		}
	}))
	defer srv.Close()
	c := New(srv.URL, 999)
	var buf bytes.Buffer
	if _, err := c.Fetch(context.Background(), "kim", pass, "big.pdf", &buf); !errors.Is(err, ErrTooLarge) || buf.Len() != 0 {
		t.Fatalf("content-length: %v, %d bytes written", err, buf.Len())
	}
	chunked.Store(true)
	if _, err := c.Fetch(context.Background(), "kim", pass, "big.pdf", io.Discard); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("chunked: %v", err)
	}
	c.MaxFile = 1000
	if n, err := c.Fetch(context.Background(), "kim", pass, "big.pdf", io.Discard); err != nil || n != 1000 {
		t.Fatalf("exact limit: %d %v", n, err)
	}
}

func TestTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		// Reading the body lets the server notice the client hanging up.
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := New(srv.URL, 1).List(ctx, "kim", pass, ""); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("got %v", err)
	}
}

func TestCleanPath(t *testing.T) {
	for _, tc := range []struct {
		in, want string
		ok       bool
	}{
		{"", "", true},
		{".", "", true},
		{"Cars", "Cars", true},
		{"Cars/Golf/", "Cars/Golf", true},
		{"Cars//Golf/./a.pdf", "Cars/Golf/a.pdf", true},
		{"Ölwechsel 2026.pdf", "Ölwechsel 2026.pdf", true},
		{"a:b.pdf", "a:b.pdf", true},
		{"/etc/passwd", "", false},
		{"//other.example/x", "", false},
		{"..", "", false},
		{"../x", "", false},
		{"a/../b", "", false},
		{"a/..", "", false},
		{"a\\b", "", false},
		{"a\x00b", "", false},
		{"http://other.example/x.pdf", "", false},
	} {
		got, err := CleanPath(tc.in)
		if tc.ok && (err != nil || got != tc.want) {
			t.Errorf("%q: %q %v", tc.in, got, err)
		}
		if !tc.ok && !errors.Is(err, ErrPathInvalid) {
			t.Errorf("%q accepted as %q", tc.in, got)
		}
	}
	_, _, c := setup(t)
	if _, err := c.List(context.Background(), user, pass, "../x"); !errors.Is(err, ErrPathInvalid) {
		t.Fatalf("list %v", err)
	}
	if _, err := c.Fetch(context.Background(), user, pass, "", io.Discard); !errors.Is(err, ErrPathInvalid) {
		t.Fatalf("fetch root %v", err)
	}
}

// nextcloudListing is shaped like Nextcloud's answer to a PROPFIND Depth: 1,
// with its own namespaces and quota properties.
const nextcloudListing = `<?xml version="1.0"?>
<d:multistatus xmlns:d="DAV:" xmlns:s="http://sabredav.org/ns" xmlns:oc="http://owncloud.org/ns" xmlns:nc="http://nextcloud.org/ns">
 <d:response>
  <d:href>/remote.php/dav/files/kim/Werkstatt/</d:href>
  <d:propstat>
   <d:prop>
    <d:resourcetype><d:collection/></d:resourcetype>
    <d:getlastmodified>Mon, 30 Nov 2026 08:12:44 GMT</d:getlastmodified>
    <d:quota-used-bytes>1234567</d:quota-used-bytes>
    <d:quota-available-bytes>-3</d:quota-available-bytes>
    <d:displayname>Werkstatt</d:displayname>
   </d:prop>
   <d:status>HTTP/1.1 200 OK</d:status>
  </d:propstat>
  <d:propstat>
   <d:prop><d:getcontentlength/><d:getcontenttype/></d:prop>
   <d:status>HTTP/1.1 404 Not Found</d:status>
  </d:propstat>
 </d:response>
 <d:response>
  <d:href>/remote.php/dav/files/kim/Werkstatt/Reparaturleitfaden%20Golf%20VII.pdf</d:href>
  <d:propstat>
   <d:prop>
    <d:resourcetype/>
    <d:getcontentlength>2048576</d:getcontentlength>
    <d:getcontenttype>application/pdf</d:getcontenttype>
    <d:getlastmodified>Tue, 01 Dec 2026 17:45:00 GMT</d:getlastmodified>
    <d:displayname>Reparaturleitfaden Golf VII.pdf</d:displayname>
    <oc:fileid>4711</oc:fileid>
    <nc:has-preview>true</nc:has-preview>
   </d:prop>
   <d:status>HTTP/1.1 200 OK</d:status>
  </d:propstat>
  <d:propstat>
   <d:prop><d:quota-used-bytes/><d:quota-available-bytes/></d:prop>
   <d:status>HTTP/1.1 404 Not Found</d:status>
  </d:propstat>
 </d:response>
 <d:response>
  <d:href>/remote.php/dav/files/kim/Werkstatt/Bilder/</d:href>
  <d:propstat>
   <d:prop>
    <d:resourcetype><d:collection/></d:resourcetype>
    <d:getlastmodified>Mon, 30 Nov 2026 08:12:44 GMT</d:getlastmodified>
    <d:quota-used-bytes>0</d:quota-used-bytes>
    <d:quota-available-bytes>-3</d:quota-available-bytes>
   </d:prop>
   <d:status>HTTP/1.1 200 OK</d:status>
  </d:propstat>
 </d:response>
 <d:response>
  <d:href>/remote.php/dav/files/kim/Werkstatt/Notizen.md</d:href>
  <d:propstat>
   <d:prop>
    <d:resourcetype/>
    <d:getcontentlength>120</d:getcontentlength>
    <d:getcontenttype>text/markdown</d:getcontenttype>
   </d:prop>
   <d:status>HTTP/1.1 200 OK</d:status>
  </d:propstat>
 </d:response>
</d:multistatus>`

func TestNextcloudListing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/remote.php/dav/files/kim/Werkstatt/" || r.Header.Get("Depth") != "1" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = io.WriteString(w, nextcloudListing)
	}))
	defer srv.Close()
	es, err := New(srv.URL+"/remote.php/dav/files/{user}/", 1).List(context.Background(), "kim", pass, "Werkstatt")
	if err != nil {
		t.Fatal(err)
	}
	if len(es) != 2 {
		t.Fatalf("got %+v", es)
	}
	if e := es[0]; e.Path != "Werkstatt/Bilder" || !e.Folder || e.Name != "Bilder" {
		t.Fatalf("folder %+v", e)
	}
	e := es[1]
	if e.Path != "Werkstatt/Reparaturleitfaden Golf VII.pdf" || e.Folder || e.Size != 2048576 ||
		e.ContentType != "application/pdf" || !e.Modified.Equal(time.Date(2026, 12, 1, 17, 45, 0, 0, time.UTC)) {
		t.Fatalf("file %+v", e)
	}
}

func TestConfiguredServer(t *testing.T) {
	c := New("https://cloud.example.com/remote.php/dav/files/{user}/", 1<<20)
	for raw, want := range map[string]bool{
		"https://cloud.example.com/remote.php/dav/files/kim/a.pdf": true,
		"https://other.example.com/remote.php/dav/files/kim/":      false,
		"http://cloud.example.com/remote.php/dav/files/kim/":       false,
		"https://cloud.example.com:8443/":                          false,
	} {
		u, _ := url.Parse(raw)
		if got := c.configuredServer(u); got != want {
			t.Errorf("configuredServer(%s) = %v, want %v", raw, got, want)
		}
	}
}

func TestTrustPEM(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = io.WriteString(w, `<?xml version="1.0"?><d:multistatus xmlns:d="DAV:"><d:response><d:href>/</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response></d:multistatus>`)
	}))
	defer srv.Close()
	c := New(srv.URL+"/", 1<<20)
	if err := c.Check(t.Context(), "kim", "pw"); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("untrusted self-signed certificate: err = %v, want ErrUnreachable", err)
	}
	if err := c.TrustPEM([]byte("garbage")); err == nil {
		t.Fatal("TrustPEM accepted garbage")
	}
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := c.TrustPEM(ca); err != nil {
		t.Fatal(err)
	}
	if err := c.Check(t.Context(), "kim", "pw"); err != nil {
		t.Fatalf("trusted certificate: %v", err)
	}
}
