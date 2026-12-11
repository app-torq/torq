// Package webdav is the read-only WebDAV client the reference library imports
// PDFs with (#170). It talks only to the endpoint the administrator configured
// (Constitution III): redirects are refused, hrefs outside the user's root are
// dropped, and listings and downloads are size-capped. Passwords travel only
// in the Authorization header and never appear in errors.
package webdav

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Errors the HTTP layer maps to API codes.
var (
	// ErrUnauthorized: the server answered 401 or 403 (webdav.credentials_invalid).
	ErrUnauthorized = errors.New("webdav: credentials rejected")
	// ErrUnreachable: network error, timeout, redirect, 5xx or another
	// unexpected answer (webdav.unreachable).
	ErrUnreachable = errors.New("webdav: server unreachable")
	// ErrNotFound: the server answered 404 (not_found).
	ErrNotFound = errors.New("webdav: not found")
	// ErrPathInvalid: the relative path is not acceptable (webdav.path_invalid).
	ErrPathInvalid = errors.New("webdav: invalid path")
	// ErrListingTooLarge: the PROPFIND answer exceeds MaxListing (webdav.listing_too_large).
	ErrListingTooLarge = errors.New("webdav: listing too large")
	// ErrTooLarge: the file exceeds MaxFile (library.too_large).
	ErrTooLarge = errors.New("webdav: file too large")
)

// UserPlaceholder in the endpoint is replaced with the path-escaped user name.
const UserPlaceholder = "{user}"

// DefaultMaxListing caps a PROPFIND answer.
const DefaultMaxListing = 4 << 20

const (
	dialTimeout     = 15 * time.Second
	headerTimeout   = 30 * time.Second
	propfindTimeout = 30 * time.Second
	fetchTimeout    = 10 * time.Minute
)

const propfindBody = `<?xml version="1.0" encoding="utf-8"?>
<d:propfind xmlns:d="DAV:"><d:prop><d:resourcetype/><d:getcontentlength/><d:getcontenttype/><d:getlastmodified/><d:displayname/></d:prop></d:propfind>`

// Client reads folders and files below the configured endpoint.
type Client struct {
	endpoint string // raw, may contain UserPlaceholder
	http     *http.Client
	// MaxListing caps a PROPFIND answer in bytes.
	MaxListing int64
	// MaxFile caps a download in bytes.
	MaxFile int64
	// UserAgent is sent with every request.
	UserAgent string
}

var errRedirect = errors.New("redirects are not followed")

// New returns a client for endpoint (an absolute http(s) URL, optionally with
// {user}) that downloads at most maxFile bytes per file.
func New(endpoint string, maxFile int64) *Client {
	tr := http.DefaultTransport.(*http.Transport).Clone() //nolint:forcetypeassert // the default transport is always *http.Transport
	tr.DialContext = (&net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second}).DialContext
	tr.TLSHandshakeTimeout = dialTimeout
	tr.ResponseHeaderTimeout = headerTimeout
	return &Client{
		endpoint: endpoint,
		http: &http.Client{
			Transport:     tr,
			CheckRedirect: func(*http.Request, []*http.Request) error { return errRedirect },
		},
		MaxListing: DefaultMaxListing,
		MaxFile:    maxFile,
		UserAgent:  "torq",
	}
}

// TrustPEM makes the client trust the PEM certificates in pem in addition to
// the system's (TORQ_WEBDAV_CA_FILE), for a server with a private CA or a
// self-signed certificate.
func (c *Client) TrustPEM(pem []byte) error {
	pool, err := x509.SystemCertPool()
	if err != nil {
		pool = x509.NewCertPool()
	}
	if !pool.AppendCertsFromPEM(pem) {
		return errors.New("no PEM certificate found")
	}
	tr := c.http.Transport.(*http.Transport) //nolint:forcetypeassert // New always sets *http.Transport
	tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	return nil
}

// Entry is a folder or PDF in a listing.
type Entry struct {
	Name string
	// Path is relative to the user's root, without leading slash; folders
	// have no trailing slash.
	Path        string
	Folder      bool
	Size        int64
	Modified    time.Time // zero if the server didn't say
	ContentType string
}

// CleanPath validates a relative path from a client and returns it without
// leading or trailing slash; "" is the root.
func CleanPath(rel string) (string, error) {
	if rel == "" {
		return "", nil
	}
	if strings.HasPrefix(rel, "/") || strings.ContainsAny(rel, "\\\x00") || strings.Contains(rel, "://") {
		return "", ErrPathInvalid
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == ".." {
			return "", ErrPathInvalid
		}
	}
	clean := path.Clean(rel)
	if clean == "." {
		return "", nil
	}
	if strings.HasPrefix(clean, "/") {
		return "", ErrPathInvalid
	}
	for _, seg := range strings.Split(clean, "/") {
		if seg == ".." {
			return "", ErrPathInvalid
		}
	}
	return clean, nil
}

// base returns the user's root URL, its path ending in "/".
func (c *Client) base(user string) (*url.URL, error) {
	raw := c.endpoint
	if strings.Contains(raw, UserPlaceholder) {
		if user == "" || user == "." || user == ".." {
			return nil, ErrUnauthorized
		}
		raw = strings.ReplaceAll(raw, UserPlaceholder, url.PathEscape(user))
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("%w: invalid endpoint", ErrUnreachable)
	}
	u.User, u.RawQuery, u.Fragment = nil, "", ""
	if !strings.HasSuffix(u.Path, "/") {
		u.Path += "/"
		if u.RawPath != "" {
			u.RawPath += "/"
		}
	}
	return u, nil
}

// target returns the URL of rel (already cleaned) below base.
func target(base *url.URL, rel string, folder bool) *url.URL {
	u := *base
	escaped := base.EscapedPath()
	if rel != "" {
		segs := strings.Split(rel, "/")
		for i, s := range segs {
			segs[i] = url.PathEscape(s)
		}
		escaped += strings.Join(segs, "/")
		if folder {
			escaped += "/"
		}
	}
	u.RawPath = escaped
	u.Path, _ = url.PathUnescape(escaped) // built from valid escapes
	return &u
}

func (c *Client) do(ctx context.Context, method string, u *url.URL, user, pass, depth string) (*http.Response, error) {
	if !c.configuredServer(u) {
		return nil, ErrPathInvalid
	}
	var body io.Reader
	if method == "PROPFIND" {
		body = strings.NewReader(propfindBody)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	req.SetBasicAuth(user, pass)
	req.Header.Set("User-Agent", c.UserAgent)
	if depth != "" {
		req.Header.Set("Depth", depth)
		req.Header.Set("Content-Type", "application/xml; charset=utf-8")
	}
	resp, err := c.http.Do(req) //nolint:gosec // the URL is the administrator-configured endpoint
	if err != nil {
		// *url.Error carries the URL without userinfo; the password is only
		// in the Authorization header.
		return nil, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	return resp, nil
}

// configuredServer reports whether u points at the administrator-configured
// endpoint's scheme and host. User input only ever fills escaped path
// segments; this check makes sure no request leaves for another server.
func (c *Client) configuredServer(u *url.URL) bool {
	e, err := url.Parse(strings.ReplaceAll(c.endpoint, UserPlaceholder, "x"))
	return err == nil && u.Scheme == e.Scheme && u.Host == e.Host
}

func statusErr(code int) error {
	switch code {
	case http.StatusUnauthorized, http.StatusForbidden:
		return ErrUnauthorized
	case http.StatusNotFound:
		return ErrNotFound
	default:
		return fmt.Errorf("%w: status %d", ErrUnreachable, code)
	}
}

// propfind runs a PROPFIND and returns the capped multistatus body.
func (c *Client) propfind(ctx context.Context, u *url.URL, user, pass, depth string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, propfindTimeout)
	defer cancel()
	resp, err := c.do(ctx, "PROPFIND", u, user, pass, depth)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusMultiStatus {
		return nil, statusErr(resp.StatusCode)
	}
	if resp.ContentLength > c.MaxListing {
		return nil, ErrListingTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, c.MaxListing+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	if int64(len(data)) > c.MaxListing {
		return nil, ErrListingTooLarge
	}
	return data, nil
}

// Check verifies the credentials with a PROPFIND Depth: 0 on the root.
func (c *Client) Check(ctx context.Context, user, pass string) error {
	base, err := c.base(user)
	if err != nil {
		return err
	}
	_, err = c.propfind(ctx, base, user, pass, "0")
	return err
}

type multistatus struct {
	Responses []davResponse `xml:"DAV: response"`
}

type davResponse struct {
	Href     string     `xml:"DAV: href"`
	Propstat []propstat `xml:"DAV: propstat"`
}

type propstat struct {
	Status string `xml:"DAV: status"`
	Prop   prop   `xml:"DAV: prop"`
}

type prop struct {
	ResourceType *struct {
		Collection *struct{} `xml:"DAV: collection"`
	} `xml:"DAV: resourcetype"`
	ContentLength string `xml:"DAV: getcontentlength"`
	ContentType   string `xml:"DAV: getcontenttype"`
	LastModified  string `xml:"DAV: getlastmodified"`
	DisplayName   string `xml:"DAV: displayname"`
}

func statusOK(s string) bool {
	f := strings.Fields(s)
	return len(f) >= 2 && f[1] == "200"
}

// segments splits an escaped path into decoded segments, dropping empty ones
// at the ends. ok is false when a segment doesn't decode or decodes to
// something that can't be a single name.
func segments(escaped string) (segs []string, ok bool) {
	for _, s := range strings.Split(strings.Trim(escaped, "/"), "/") {
		if s == "" {
			continue
		}
		d, err := url.PathUnescape(s)
		if err != nil || d == "" || d == "." || d == ".." || strings.ContainsAny(d, "/\\\x00") {
			return nil, false
		}
		segs = append(segs, d)
	}
	return segs, true
}

// relPath turns a server href into a path relative to base, or ok=false when
// it lies elsewhere.
func relPath(reqURL, base *url.URL, href string) (string, bool) {
	ref, err := url.Parse(strings.TrimSpace(href))
	if err != nil {
		return "", false
	}
	abs := reqURL.ResolveReference(ref)
	if !strings.EqualFold(abs.Scheme, base.Scheme) || !strings.EqualFold(abs.Host, base.Host) {
		return "", false
	}
	// Compared segment by segment after decoding, since servers differ in
	// which characters they escape.
	baseSegs, ok := segments(base.EscapedPath())
	if !ok {
		return "", false
	}
	segs, ok := segments(abs.EscapedPath())
	if !ok || len(segs) < len(baseSegs) {
		return "", false
	}
	for i, s := range baseSegs {
		if segs[i] != s {
			return "", false
		}
	}
	return strings.Join(segs[len(baseSegs):], "/"), true
}

func isPDF(name, contentType string) bool {
	if strings.HasSuffix(strings.ToLower(name), ".pdf") {
		return true
	}
	mt, _, err := mime.ParseMediaType(contentType)
	return err == nil && mt == "application/pdf"
}

// List returns the folders and PDFs directly inside rel, folders first, then
// by name.
func (c *Client) List(ctx context.Context, user, pass, rel string) ([]Entry, error) {
	rel, err := CleanPath(rel)
	if err != nil {
		return nil, err
	}
	base, err := c.base(user)
	if err != nil {
		return nil, err
	}
	u := target(base, rel, true)
	data, err := c.propfind(ctx, u, user, pass, "1")
	if err != nil {
		return nil, err
	}
	var ms multistatus
	if err := xml.NewDecoder(bytes.NewReader(data)).Decode(&ms); err != nil {
		return nil, fmt.Errorf("%w: bad multistatus: %w", ErrUnreachable, err)
	}
	parent := rel
	if parent == "" {
		parent = "."
	}
	entries := []Entry{}
	seen := map[string]bool{}
	for _, r := range ms.Responses {
		p, ok := relPath(u, base, r.Href)
		if !ok || p == rel || path.Dir(p) != parent || seen[p] {
			continue
		}
		var pr *prop
		for i := range r.Propstat {
			if statusOK(r.Propstat[i].Status) {
				pr = &r.Propstat[i].Prop
				break
			}
		}
		if pr == nil {
			continue
		}
		e := Entry{
			Name:        path.Base(p),
			Path:        p,
			Folder:      pr.ResourceType != nil && pr.ResourceType.Collection != nil,
			ContentType: strings.TrimSpace(pr.ContentType),
		}
		if !e.Folder {
			if !isPDF(e.Name, e.ContentType) {
				continue
			}
			e.Size, _ = strconv.ParseInt(strings.TrimSpace(pr.ContentLength), 10, 64)
		}
		if t, err := http.ParseTime(strings.TrimSpace(pr.LastModified)); err == nil {
			e.Modified = t.UTC()
		}
		seen[p] = true
		entries = append(entries, e)
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Folder != entries[j].Folder {
			return entries[i].Folder
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	return entries, nil
}

// writeErr remembers a failed write so it isn't mistaken for a network error.
type writeErr struct {
	w   io.Writer
	err error
}

func (we *writeErr) Write(p []byte) (int, error) {
	n, err := we.w.Write(p)
	if err != nil {
		we.err = err
	}
	return n, err
}

// Fetch downloads the file at rel into w and returns the bytes written. On
// ErrTooLarge, w may hold a partial file; the caller discards it.
func (c *Client) Fetch(ctx context.Context, user, pass, rel string, w io.Writer) (int64, error) {
	rel, err := CleanPath(rel)
	if err != nil {
		return 0, err
	}
	if rel == "" {
		return 0, ErrPathInvalid
	}
	base, err := c.base(user)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	resp, err := c.do(ctx, http.MethodGet, target(base, rel, false), user, pass, "")
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return 0, statusErr(resp.StatusCode)
	}
	if resp.ContentLength > c.MaxFile {
		return 0, ErrTooLarge
	}
	ww := &writeErr{w: w}
	n, err := io.Copy(ww, io.LimitReader(resp.Body, c.MaxFile+1))
	if ww.err != nil {
		return n, ww.err
	}
	if err != nil {
		return n, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	if n > c.MaxFile {
		return n, ErrTooLarge
	}
	return n, nil
}
