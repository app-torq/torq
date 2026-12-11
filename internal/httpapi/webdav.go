package httpapi

import (
	"database/sql"
	"errors"
	"io"
	"math"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/library"
	"github.com/app-torq/torq/internal/library/webdav"
	"github.com/app-torq/torq/internal/store"
)

// webdavPurpose binds sealed WebDAV passwords to their use (see mfa.Box.SealFor).
const webdavPurpose = "webdav"

// Limits of the stored WebDAV credentials.
const (
	maxWebDAVUsername = 200
	maxWebDAVPassword = 1000
	// webdavFreeFailures is how many failed credential checks a user gets
	// before the throttle starts blocking.
	webdavFreeFailures = 10
)

// webdavCredentialsJSON is a user's WebDAV account; the password is never sent.
type webdavCredentialsJSON struct {
	Configured bool    `json:"configured"`
	Username   *string `json:"username,omitempty"`
	VerifiedAt *string `json:"verified_at,omitempty"`
}

type webdavEntryJSON struct {
	Name       string  `json:"name"`
	Path       string  `json:"path"`
	Type       string  `json:"type"`
	SizeBytes  *int64  `json:"size_bytes,omitempty"`
	ModifiedAt *string `json:"modified_at,omitempty"`
}

var errWebDAVDisabled = &apperr.Error{Status: http.StatusNotFound, Code: "webdav.disabled"}

func errWebDAVNotConfigured() error { return apperr.Conflict("webdav.not_configured", nil) }

// errImportStopped ends a download whose content the library refused.
var errImportStopped = errors.New("webdav import stopped")

// isWebDAVErr reports whether err comes from the WebDAV client rather than
// from writing the download.
func isWebDAVErr(err error) bool {
	for _, e := range []error{webdav.ErrUnauthorized, webdav.ErrUnreachable, webdav.ErrNotFound,
		webdav.ErrPathInvalid, webdav.ErrListingTooLarge, webdav.ErrTooLarge} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

// webdavErr maps the WebDAV client's errors to API codes. The client's
// errors never contain the password.
func (s *Server) webdavErr(err error) error {
	switch {
	case errors.Is(err, webdav.ErrUnauthorized):
		return apperr.Unprocessable("webdav.credentials_invalid", nil)
	case errors.Is(err, webdav.ErrNotFound):
		return apperr.NotFound()
	case errors.Is(err, webdav.ErrPathInvalid):
		return apperr.Unprocessable("webdav.path_invalid", nil)
	case errors.Is(err, webdav.ErrListingTooLarge):
		return apperr.BadGateway("webdav.listing_too_large")
	case errors.Is(err, webdav.ErrTooLarge):
		return s.libraryTooLarge()
	case errors.Is(err, webdav.ErrUnreachable):
		s.Log.Warn("webdav server unreachable", "err", err)
		return apperr.BadGateway("webdav.unreachable")
	}
	return err
}

func (s *Server) writeWebDAVCredentials(w http.ResponseWriter, r *http.Request) error {
	c, err := store.New(s.DB.Reader).GetWebDAVCredentials(r.Context(), currentUser(r).ID)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusOK, webdavCredentialsJSON{Configured: false})
		return nil
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, webdavCredentialsJSON{Configured: true, Username: &c.Username, VerifiedAt: &c.VerifiedAt})
	return nil
}

func (s *Server) getMyWebDAV(w http.ResponseWriter, r *http.Request) error {
	if s.webdav == nil {
		return errWebDAVDisabled
	}
	return s.writeWebDAVCredentials(w, r)
}

// putMyWebDAV checks the credentials against the configured server and
// stores them with the password sealed. Failed checks are throttled per user
// so the endpoint can't be used to guess passwords.
func (s *Server) putMyWebDAV(w http.ResponseWriter, r *http.Request) error {
	if s.webdav == nil {
		return errWebDAVDisabled
	}
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	in.Username = strings.TrimSpace(in.Username)
	var v apperr.Validation
	v.Check(in.Username == "", "username", "validation.required")
	v.Check(utf8.RuneCountInString(in.Username) > maxWebDAVUsername, "username", "validation.length")
	v.Check(in.Password == "", "password", "validation.required")
	v.Check(utf8.RuneCountInString(in.Password) > maxWebDAVPassword, "password", "validation.length")
	if err := v.Err(); err != nil {
		return err
	}

	me := currentUser(r)
	key := "webdav:" + strconv.FormatInt(me.ID, 10)
	// One check per user at a time, so a burst can't pass the throttle
	// together before any of it has failed.
	if !s.webdavGate.Enter(key) {
		return apperr.Throttled(1)
	}
	defer s.webdavGate.Leave(key)
	if wait := s.webdavThrottle.RetryAfter(key); wait > 0 {
		return apperr.Throttled(int(math.Ceil(wait.Seconds())))
	}
	if err := s.webdav.Check(r.Context(), in.Username, in.Password); err != nil {
		s.webdavThrottle.Fail(key)
		return s.webdavErr(err)
	}
	s.webdavThrottle.Succeed(key)

	now := clock.Timestamp(s.Clock.Now())
	if err := store.New(s.DB.Writer).UpsertWebDAVCredentials(r.Context(), store.UpsertWebDAVCredentialsParams{
		UserID: me.ID, Username: in.Username,
		PasswordSealed: s.box.SealFor(webdavPurpose, me.ID, []byte(in.Password)),
		VerifiedAt:     now, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		return err
	}
	return s.writeWebDAVCredentials(w, r)
}

// deleteMyWebDAV removes the caller's credentials; it works while the
// integration is off, so nobody is stuck with a stored password.
func (s *Server) deleteMyWebDAV(w http.ResponseWriter, r *http.Request) error {
	if err := store.New(s.DB.Writer).DeleteWebDAVCredentials(r.Context(), currentUser(r).ID); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// webdavLogin returns the caller's stored WebDAV user name and password.
func (s *Server) webdavLogin(r *http.Request) (user, pass string, err error) {
	id := currentUser(r).ID
	c, err := store.New(s.DB.Reader).GetWebDAVCredentials(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", errWebDAVNotConfigured()
	}
	if err != nil {
		return "", "", err
	}
	plain, err := s.box.OpenFor(webdavPurpose, id, c.PasswordSealed)
	if err != nil {
		// A replaced secret.key: the user has to enter the password again.
		s.Log.Warn("stored webdav password can't be decrypted", "user_id", id)
		return "", "", errWebDAVNotConfigured()
	}
	return c.Username, string(plain), nil
}

// listWebDAVFiles lists the folders and PDFs in one folder of the caller's
// WebDAV account.
func (s *Server) listWebDAVFiles(w http.ResponseWriter, r *http.Request) error {
	if s.webdav == nil {
		return errWebDAVDisabled
	}
	rel, err := webdav.CleanPath(r.URL.Query().Get("path"))
	if err != nil {
		return s.webdavErr(err)
	}
	user, pass, err := s.webdavLogin(r)
	if err != nil {
		return err
	}
	entries, err := s.webdav.List(r.Context(), user, pass, rel)
	if err != nil {
		return s.webdavErr(err)
	}
	items := make([]webdavEntryJSON, 0, len(entries))
	for _, e := range entries {
		item := webdavEntryJSON{Name: e.Name, Path: e.Path, Type: "file"}
		if e.Folder {
			item.Type = "folder"
		} else {
			size := e.Size
			item.SizeBytes = &size
		}
		if !e.Modified.IsZero() {
			m := e.Modified.UTC().Format(time.RFC3339)
			item.ModifiedAt = &m
		}
		items = append(items, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": rel, "items": items})
	return nil
}

// importWebDAVFile downloads one PDF from the caller's WebDAV account into
// the library. The download streams straight into the library's store, which
// checks the PDF header and the size limit as for uploads.
func (s *Server) importWebDAVFile(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Path      string `json:"path"`
		Title     string `json:"title"`
		VehicleID *int64 `json:"vehicle_id"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	var v apperr.Validation
	v.Check(in.Path == "", "path", "validation.required")
	v.Check(in.VehicleID != nil && *in.VehicleID <= 0, "vehicle_id", "validation.positive")
	if err := v.Err(); err != nil {
		return err
	}
	vehicle := sql.NullInt64{}
	if in.VehicleID != nil {
		vehicle = nid(*in.VehicleID)
	}
	if err := s.libraryGuard(r, vehicle, auth.PermLibraryWrite); err != nil {
		return err
	}
	if s.webdav == nil {
		return errWebDAVDisabled
	}
	rel, err := webdav.CleanPath(in.Path)
	if err != nil || rel == "" {
		return s.webdavErr(webdav.ErrPathInvalid)
	}
	user, pass, err := s.webdavLogin(r)
	if err != nil {
		return err
	}

	pr, pw := io.Pipe()
	fetched := make(chan error, 1)
	go func() {
		_, err := s.webdav.Fetch(r.Context(), user, pass, rel, pw)
		_ = pw.CloseWithError(err) // nil closes with io.EOF
		fetched <- err
	}()
	doc, err := s.library.Store(r.Context(), pr, library.NewDocument{
		VehicleID: in.VehicleID, Title: in.Title, FileName: path.Base(rel),
		Source: library.SourceWebDAV, SourcePath: rel, CreatedBy: currentUser(r).ID,
	})
	// Unblocks the download when the library stopped reading early.
	_ = pr.CloseWithError(errImportStopped)
	if fetchErr := <-fetched; isWebDAVErr(fetchErr) {
		return s.webdavErr(fetchErr)
	}
	if err != nil {
		return err
	}
	return s.writeLibraryDocument(w, r, http.StatusCreated, doc)
}
