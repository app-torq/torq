package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/library"
	"github.com/app-torq/torq/internal/search"
	"github.com/app-torq/torq/internal/store"
)

// libraryDocumentJSON is a document of the reference library (#170).
type libraryDocumentJSON struct {
	ID               int64   `json:"id"`
	VehicleID        *int64  `json:"vehicle_id"`
	Title            string  `json:"title"`
	Note             string  `json:"note"`
	FileName         string  `json:"file_name"`
	SizeBytes        int64   `json:"size_bytes"`
	PageCount        int64   `json:"page_count"`
	PagesWithoutText int64   `json:"pages_without_text"`
	Source           string  `json:"source"`
	SourcePath       string  `json:"source_path"`
	Status           string  `json:"status"`
	Failure          string  `json:"failure"`
	BookmarkCount    int64   `json:"bookmark_count"`
	CreatedByID      *int64  `json:"created_by_id"`
	CreatedAt        string  `json:"created_at"`
	UpdatedAt        string  `json:"updated_at"`
	IndexedAt        *string `json:"indexed_at"`
	CanEdit          bool    `json:"can_edit"`
	CanDelete        bool    `json:"can_delete"`
}

type libraryPageJSON struct {
	Page       int64   `json:"page"`
	HasText    bool    `json:"has_text"`
	TextSource string  `json:"text_source"`
	Caption    string  `json:"caption"`
	Text       *string `json:"text,omitempty"`
}

type libraryBookmarkJSON struct {
	ID        int64  `json:"id"`
	Page      int64  `json:"page"`
	Label     string `json:"label"`
	CreatedAt string `json:"created_at"`
}

func toLibraryBookmarkJSON(b store.LibraryBookmark) libraryBookmarkJSON {
	return libraryBookmarkJSON{ID: b.ID, Page: b.Page, Label: b.Label, CreatedAt: b.CreatedAt}
}

type librarySearchHitJSON struct {
	DocumentID    int64  `json:"document_id"`
	DocumentTitle string `json:"document_title"`
	VehicleID     *int64 `json:"vehicle_id"`
	Page          int64  `json:"page"`
	Excerpt       string `json:"excerpt"`
	Match         string `json:"match"`
}

// libraryRights says whether the caller may change and delete a document of
// the vehicle (or a general one).
func libraryRights(a auth.Access, vehicle sql.NullInt64) (edit, del bool) {
	if !a.Can(auth.PermLibraryView) {
		return false, false
	}
	if vehicle.Valid {
		return a.CanOn(auth.PermLibraryWrite, vehicle.Int64), a.CanOn(auth.PermLibraryDelete, vehicle.Int64)
	}
	manage := a.Can(auth.PermLibraryManage)
	return manage, manage
}

func toLibraryDocumentJSON(d store.LibraryDocument, bookmarks int64, a auth.Access) libraryDocumentJSON {
	edit, del := libraryRights(a, d.VehicleID)
	return libraryDocumentJSON{
		ID: d.ID, VehicleID: intPtr(d.VehicleID), Title: d.Title, Note: d.Note, FileName: d.FileName,
		SizeBytes: d.SizeBytes, PageCount: d.PageCount, PagesWithoutText: d.PagesWithoutText,
		Source: d.Source, SourcePath: d.SourcePath, Status: d.Status, Failure: d.Failure,
		BookmarkCount: bookmarks, CreatedByID: intPtr(d.CreatedBy), CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt,
		IndexedAt: strPtr(d.IndexedAt), CanEdit: edit, CanDelete: del,
	}
}

// writeLibraryDocument renders {"document": …} with its bookmark count.
func (s *Server) writeLibraryDocument(w http.ResponseWriter, r *http.Request, status int, d store.LibraryDocument) error {
	n, err := store.New(s.DB.Reader).CountLibraryBookmarks(r.Context(), d.ID)
	if err != nil {
		return err
	}
	writeJSON(w, status, map[string]any{"document": toLibraryDocumentJSON(d, n, currentUser(r).Access)})
	return nil
}

// libraryGuard checks the caller's access to a document of the vehicle, or
// to a general document when vehicle is not valid. Vehicle documents follow
// vehicleGuard with the per-vehicle permission p ("" for reads); general
// documents need library.view to read and library.manage for any change.
func (s *Server) libraryGuard(r *http.Request, vehicle sql.NullInt64, p auth.Permission) error {
	if vehicle.Valid {
		return s.vehicleGuard(r, vehicle.Int64, p)
	}
	if g, ok := r.Context().Value(guardKey{}).(*guardState); ok {
		g.checked = true
	}
	a := currentUser(r).Access
	if !a.Can(auth.PermLibraryView) || (p != "" && !a.Can(auth.PermLibraryManage)) {
		return apperr.Forbidden("auth.forbidden")
	}
	return nil
}

// routePerm is the permission of the per-vehicle route (see onVehicle).
func routePerm(r *http.Request) auth.Permission {
	if g, ok := r.Context().Value(guardKey{}).(*guardState); ok {
		return g.perm
	}
	return ""
}

// libraryDocument loads the {id} document and checks it for the route's
// permission.
func (s *Server) libraryDocument(r *http.Request) (store.LibraryDocument, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return store.LibraryDocument{}, err
	}
	doc, err := s.library.Get(r.Context(), id)
	if err != nil {
		return doc, err
	}
	return doc, s.libraryGuard(r, doc.VehicleID, routePerm(r))
}

func (s *Server) listLibraryDocuments(w http.ResponseWriter, r *http.Request) error {
	vehicleID, err := queryInt(r, "vehicle_id")
	if err != nil {
		return err
	}
	general := false
	if raw := r.URL.Query().Get("general"); raw != "" {
		if general, err = strconv.ParseBool(raw); err != nil {
			return badQuery()
		}
	}
	rows, err := s.library.List(r.Context(), library.Filter{VehicleID: vehicleID, GeneralOnly: general, Visible: visibleVehicles(r)})
	if err != nil {
		return err
	}
	a := currentUser(r).Access
	items := make([]libraryDocumentJSON, 0, len(rows))
	for _, d := range rows {
		items = append(items, toLibraryDocumentJSON(store.LibraryDocument{
			ID: d.ID, VehicleID: d.VehicleID, Title: d.Title, Note: d.Note, FileName: d.FileName, StorageKey: d.StorageKey,
			SizeBytes: d.SizeBytes, Sha256: d.Sha256, PageCount: d.PageCount, PagesWithoutText: d.PagesWithoutText,
			Source: d.Source, SourcePath: d.SourcePath, Status: d.Status, Failure: d.Failure, CreatedBy: d.CreatedBy,
			CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt, IndexedAt: d.IndexedAt,
		}, d.BookmarkCount, a))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
	return nil
}

// Limits of the form fields sent with an upload; longer values fail
// validation anyway.
const (
	maxLibraryTitleField = 4 << 10
	maxLibraryNoteField  = 16 << 10
)

func (s *Server) libraryTooLarge() error {
	return &apperr.Error{Status: http.StatusRequestEntityTooLarge, Code: "library.too_large",
		Params: map[string]any{"max_mb": s.Config.LibraryMaxUploadMB}}
}

// uploadLibraryDocument streams the multipart "file" part to the library.
// The fields title, note and vehicle_id must come before the file; later
// parts are ignored.
func (s *Server) uploadLibraryDocument(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, int64(s.Config.LibraryMaxUploadMB)<<20+1<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		return apperr.BadRequest("request.malformed")
	}
	in := library.NewDocument{Source: library.SourceUpload, CreatedBy: currentUser(r).ID}
	field := func(p *multipart.Part, limit int64) (string, error) {
		b, err := io.ReadAll(io.LimitReader(p, limit))
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				return "", s.libraryTooLarge()
			}
			return "", apperr.BadRequest("request.malformed")
		}
		return string(b), nil
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			var v apperr.Validation
			v.Add("file", "validation.required")
			return v.Err()
		}
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				return s.libraryTooLarge()
			}
			return apperr.BadRequest("request.malformed")
		}
		switch part.FormName() {
		case "title":
			if in.Title, err = field(part, maxLibraryTitleField); err != nil {
				return err
			}
		case "note":
			if in.Note, err = field(part, maxLibraryNoteField); err != nil {
				return err
			}
		case "vehicle_id":
			raw, err := field(part, 64)
			if err != nil {
				return err
			}
			in.VehicleID = nil
			if raw = strings.TrimSpace(raw); raw != "" {
				id, err := strconv.ParseInt(raw, 10, 64)
				if err != nil || id <= 0 {
					var v apperr.Validation
					v.Add("vehicle_id", "validation.positive")
					return v.Err()
				}
				in.VehicleID = &id
			}
		case "file":
			vehicle := sql.NullInt64{}
			if in.VehicleID != nil {
				vehicle = nid(*in.VehicleID)
			}
			if err := s.libraryGuard(r, vehicle, auth.PermLibraryWrite); err != nil {
				return err
			}
			in.FileName = part.FileName()
			doc, err := s.library.Store(r.Context(), part, in)
			if err != nil {
				return err
			}
			return s.writeLibraryDocument(w, r, http.StatusCreated, doc)
		}
	}
}

func (s *Server) getLibraryDocument(w http.ResponseWriter, r *http.Request) error {
	doc, err := s.libraryDocument(r)
	if err != nil {
		return err
	}
	return s.writeLibraryDocument(w, r, http.StatusOK, doc)
}

func (s *Server) updateLibraryDocument(w http.ResponseWriter, r *http.Request) error {
	doc, err := s.libraryDocument(r)
	if err != nil {
		return err
	}
	var in struct {
		Title     *string         `json:"title"`
		Note      *string         `json:"note"`
		VehicleID optional[int64] `json:"vehicle_id"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	p := library.Patch{Title: in.Title, Note: in.Note}
	if in.VehicleID.Set {
		target := sql.NullInt64{}
		if in.VehicleID.Value != nil {
			if *in.VehicleID.Value <= 0 {
				var v apperr.Validation
				v.Add("vehicle_id", "validation.positive")
				return v.Err()
			}
			target = nid(*in.VehicleID.Value)
		}
		// Moving needs the right to change documents on both sides.
		if target != doc.VehicleID {
			if err := s.libraryGuard(r, target, auth.PermLibraryWrite); err != nil {
				return err
			}
		}
		p.SetVehicle, p.VehicleID = true, in.VehicleID.Value
	}
	doc, err = s.library.Update(r.Context(), doc.ID, p)
	if err != nil {
		return err
	}
	return s.writeLibraryDocument(w, r, http.StatusOK, doc)
}

func (s *Server) deleteLibraryDocument(w http.ResponseWriter, r *http.Request) error {
	doc, err := s.libraryDocument(r)
	if err != nil {
		return err
	}
	if err := s.library.Delete(r.Context(), doc.ID); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) reindexLibraryDocument(w http.ResponseWriter, r *http.Request) error {
	doc, err := s.libraryDocument(r)
	if err != nil {
		return err
	}
	doc, err = s.library.Reindex(r.Context(), doc.ID)
	if err != nil {
		return err
	}
	return s.writeLibraryDocument(w, r, http.StatusAccepted, doc)
}

// getLibraryFile serves the PDF like an attachment (R18), with Range support
// so viewers can load large manuals page by page.
func (s *Server) getLibraryFile(w http.ResponseWriter, r *http.Request) error {
	doc, err := s.libraryDocument(r)
	if err != nil {
		return err
	}
	f, err := os.Open(s.library.Path(doc)) //nolint:gosec // a storage key the server generated, under the data dir
	if errors.Is(err, fs.ErrNotExist) {
		return apperr.NotFound()
	}
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	disposition := "inline"
	if r.URL.Query().Get("download") == "1" {
		disposition = "attachment"
	}
	h := w.Header()
	h.Set("Content-Type", "application/pdf")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "sandbox")
	h.Set("Cache-Control", "private, no-store")
	h.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": doc.FileName}))
	modified, _ := time.Parse(time.RFC3339, doc.CreatedAt)
	http.ServeContent(w, r, "", modified, f)
	return nil
}

func (s *Server) listLibraryPages(w http.ResponseWriter, r *http.Request) error {
	doc, err := s.libraryDocument(r)
	if err != nil {
		return err
	}
	rows, err := store.New(s.DB.Reader).ListLibraryPages(r.Context(), doc.ID)
	if err != nil {
		return err
	}
	items := make([]libraryPageJSON, 0, len(rows))
	for _, p := range rows {
		items = append(items, libraryPageJSON{Page: p.Page, HasText: p.HasText != 0, TextSource: p.TextSource, Caption: p.Caption})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
	return nil
}

func (s *Server) getLibraryPage(w http.ResponseWriter, r *http.Request) error {
	doc, err := s.libraryDocument(r)
	if err != nil {
		return err
	}
	n, err := pathID(r, "page")
	if err != nil {
		return err
	}
	p, err := store.New(s.DB.Reader).GetLibraryPage(r.Context(), store.GetLibraryPageParams{DocumentID: doc.ID, Page: n})
	if errors.Is(err, sql.ErrNoRows) {
		return apperr.NotFound()
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"page": libraryPageJSON{Page: p.Page, HasText: p.Text != "", TextSource: p.TextSource, Caption: p.Caption, Text: &p.Text}})
	return nil
}

// putLibraryCaption sets or, with an empty caption, clears a page's caption.
func (s *Server) putLibraryCaption(w http.ResponseWriter, r *http.Request) error {
	doc, err := s.libraryDocument(r)
	if err != nil {
		return err
	}
	n, err := pathID(r, "page")
	if err != nil {
		return err
	}
	var in struct {
		Caption *string `json:"caption"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Caption == nil {
		var v apperr.Validation
		v.Add("caption", "validation.required")
		return v.Err()
	}
	p, err := s.library.SetCaption(r.Context(), doc, n, *in.Caption)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"page": libraryPageJSON{Page: p.Page, HasText: p.Text != "", TextSource: p.TextSource, Caption: p.Caption}})
	return nil
}

func (s *Server) listLibraryBookmarks(w http.ResponseWriter, r *http.Request) error {
	doc, err := s.libraryDocument(r)
	if err != nil {
		return err
	}
	rows, err := s.library.Bookmarks(r.Context(), doc.ID)
	if err != nil {
		return err
	}
	items := make([]libraryBookmarkJSON, 0, len(rows))
	for _, b := range rows {
		items = append(items, toLibraryBookmarkJSON(b))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
	return nil
}

func (s *Server) createLibraryBookmark(w http.ResponseWriter, r *http.Request) error {
	doc, err := s.libraryDocument(r)
	if err != nil {
		return err
	}
	var in struct {
		Page  *int64 `json:"page"`
		Label string `json:"label"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Page == nil {
		var v apperr.Validation
		v.Add("page", "validation.required")
		return v.Err()
	}
	b, err := s.library.CreateBookmark(r.Context(), doc, *in.Page, in.Label, currentUser(r).ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, map[string]any{"bookmark": toLibraryBookmarkJSON(b)})
	return nil
}

// libraryBookmark loads the {id} bookmark with its document and checks the
// document for the route's permission.
func (s *Server) libraryBookmark(r *http.Request) (store.LibraryBookmark, store.LibraryDocument, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return store.LibraryBookmark{}, store.LibraryDocument{}, err
	}
	b, err := s.library.Bookmark(r.Context(), id)
	if err != nil {
		return b, store.LibraryDocument{}, err
	}
	doc, err := s.library.Get(r.Context(), b.DocumentID)
	if err != nil {
		return b, doc, err
	}
	return b, doc, s.libraryGuard(r, doc.VehicleID, routePerm(r))
}

func (s *Server) updateLibraryBookmark(w http.ResponseWriter, r *http.Request) error {
	b, doc, err := s.libraryBookmark(r)
	if err != nil {
		return err
	}
	var in struct {
		Page  *int64  `json:"page"`
		Label *string `json:"label"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	b, err = s.library.UpdateBookmark(r.Context(), doc, b, in.Page, in.Label)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"bookmark": toLibraryBookmarkJSON(b)})
	return nil
}

func (s *Server) deleteLibraryBookmark(w http.ResponseWriter, r *http.Request) error {
	b, _, err := s.libraryBookmark(r)
	if err != nil {
		return err
	}
	if err := s.library.DeleteBookmark(r.Context(), b.ID); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// maxSearchDocuments caps the document_id values of a library search.
const maxSearchDocuments = 50

// searchLibrary finds pages in the documents the caller sees, with the
// garage search's query rules.
func (s *Server) searchLibrary(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	var v apperr.Validation
	var vehicleID int64
	if raw := q.Get("vehicle_id"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			v.Add("vehicle_id", "validation.positive")
		} else {
			vehicleID = id
		}
	}
	var documentIDs []int64
	if raws := q["document_id"]; len(raws) > maxSearchDocuments {
		v.Add("document_id", "validation.range")
	} else {
		for _, raw := range raws {
			id, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || id <= 0 {
				v.Add("document_id", "validation.positive")
				break
			}
			documentIDs = append(documentIDs, id)
		}
	}
	var generalOnly bool
	switch q.Get("general") {
	case "", "false", "0":
	case "true", "1":
		generalOnly = true
	default:
		v.Add("general", "validation.invalid_choice")
	}
	limit := library.DefaultSearchLimit
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > library.MaxSearchLimit {
			v.Add("limit", "validation.range")
		} else {
			limit = n
		}
	}
	parsed, err := search.ParseQuery(q.Get("q"))
	if err != nil {
		e, ok := apperr.As(err)
		if !ok {
			return err
		}
		for field, code := range e.Fields {
			v.Add(field, code)
		}
	}
	if err := v.Err(); err != nil {
		return err
	}
	terms := make([]string, 0, len(parsed.Terms))
	for _, t := range parsed.Terms {
		terms = append(terms, t.Raw)
	}
	hits, truncated, err := s.library.Search(r.Context(), library.Query{
		Terms: terms, VehicleID: vehicleID, Visible: visibleVehicles(r), Limit: limit,
		DocumentIDs: documentIDs, GeneralOnly: generalOnly,
	})
	if err != nil {
		return err
	}
	items := make([]librarySearchHitJSON, 0, len(hits))
	for _, h := range hits {
		items = append(items, librarySearchHitJSON{
			DocumentID: h.DocumentID, DocumentTitle: h.DocumentTitle, VehicleID: h.VehicleID,
			Page: h.Page, Excerpt: h.Excerpt, Match: h.Match,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "truncated": truncated})
	return nil
}

// searchLibraryForGarage is the garage search's library kind.
func (s *Server) searchLibraryForGarage(ctx context.Context, q search.LibraryQuery) ([]search.LibraryHit, bool, error) {
	hits, more, err := s.library.Search(ctx, library.Query{Terms: q.Terms, VehicleID: q.VehicleID, Visible: q.Visible, Limit: q.Limit})
	if err != nil {
		return nil, false, err
	}
	out := make([]search.LibraryHit, 0, len(hits))
	for _, h := range hits {
		out = append(out, search.LibraryHit{
			DocumentID: h.DocumentID, DocumentTitle: h.DocumentTitle, VehicleID: h.VehicleID,
			Page: h.Page, Excerpt: h.Excerpt, Match: h.Match,
		})
	}
	return out, more, nil
}

// libraryKeyPrefix marks library storage keys among the files a vehicle
// delete collects; they live in another directory than attachments.
const libraryKeyPrefix = "library:"

// vehicleFiles collects, inside the vehicle delete, the files of the
// vehicle's attachments and library documents.
func (s *Server) vehicleFiles(ctx context.Context, tx *sql.Tx, vehicleID int64) ([]string, error) {
	keys, err := s.files.KeysForVehicle(ctx, tx, vehicleID)
	if err != nil {
		return nil, err
	}
	lib, err := s.library.FilesForVehicle(ctx, tx, vehicleID)
	if err != nil {
		return nil, err
	}
	for _, k := range lib {
		keys = append(keys, libraryKeyPrefix+k)
	}
	return keys, nil
}

// removeVehicleFiles removes the files vehicleFiles collected, after the
// delete committed.
func (s *Server) removeVehicleFiles(keys []string) {
	var files, lib []string
	for _, k := range keys {
		if rest, ok := strings.CutPrefix(k, libraryKeyPrefix); ok {
			lib = append(lib, rest)
		} else {
			files = append(files, k)
		}
	}
	s.files.RemoveFiles(files)
	s.library.RemoveFiles(lib)
}
