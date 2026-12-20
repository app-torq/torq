package httpapi

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/store"
)

// handoverSections are the sections of the handover package (#188) in the
// order they are listed.
var handoverSections = []string{"service_logs", "repairs", "inspections", "specs", "accessories", "tyres", "library"}

// handoverDocumentJSON is a file that can go into the handover package.
type handoverDocumentJSON struct {
	Kind       string  `json:"kind"`
	ID         int64   `json:"id"`
	Section    string  `json:"section"`
	EntryTitle string  `json:"entry_title"`
	EntryDate  *string `json:"entry_date"`
	FileName   string  `json:"file_name"`
	MimeType   string  `json:"mime_type"`
	SizeBytes  int64   `json:"size_bytes"`
}

// handoverDocument is a listed file with what the package needs to add it.
type handoverDocument struct {
	handoverDocumentJSON
	createdAt string
	library   store.LibraryDocument // kind library only
}

// handoverDocuments lists the vehicle's files the caller may download in the
// app: a file is as hidden as the record it belongs to (see guardAttachment),
// library documents need library.view (see libraryGuard).
func (s *Server) handoverDocuments(r *http.Request, vehicleID int64) ([]handoverDocument, error) {
	ctx := r.Context()
	u := currentUser(r)
	q := store.New(s.DB.Reader)
	var out []handoverDocument

	if u.Access.Can(auth.PermAttachmentsView) {
		rows, err := q.ListHandoverAttachments(ctx, vehicleID)
		if err != nil {
			return nil, err
		}
		var serviceTitles map[int64]string
		if u.Access.Can(auth.PermServiceLogsView) {
			if serviceTitles, err = s.handoverServiceTitles(r, vehicleID); err != nil {
				return nil, err
			}
		}
		for _, a := range rows {
			var section string
			var area auth.Permission
			switch {
			case a.ServiceLogID.Valid:
				section, area = "service_logs", auth.PermServiceLogsView
			case a.RepairLogID.Valid:
				section, area = "repairs", auth.PermRepairsView
			case a.InspectionID.Valid:
				section, area = "inspections", auth.PermInspectionsView
			case a.SpecEntryID.Valid:
				section = "specs"
			case a.AccessoryID.Valid:
				section, area = "accessories", auth.PermAccessoriesView
			case a.TyreSetID.Valid:
				section, area = "tyres", auth.PermTyresView
			default:
				continue
			}
			if area != "" && !u.Access.Can(area) {
				continue
			}
			title := a.EntryTitle
			if a.ServiceLogID.Valid {
				title = serviceTitles[a.ServiceLogID.Int64]
			}
			d := handoverDocument{handoverDocumentJSON: handoverDocumentJSON{
				Kind: "attachment", ID: a.ID, Section: section, EntryTitle: title,
				FileName: a.OriginalName, MimeType: a.MimeType, SizeBytes: a.SizeBytes,
			}, createdAt: a.CreatedAt}
			if a.EntryDate != "" {
				date := a.EntryDate
				d.EntryDate = &date
			}
			out = append(out, d)
		}
	}

	if u.Access.Can(auth.PermLibraryView) {
		docs, err := q.ListHandoverLibraryDocuments(ctx, nid(vehicleID))
		if err != nil {
			return nil, err
		}
		for _, doc := range docs {
			out = append(out, handoverDocument{handoverDocumentJSON: handoverDocumentJSON{
				Kind: "library", ID: doc.ID, Section: "library", EntryTitle: doc.Title,
				FileName: doc.FileName, MimeType: "application/pdf", SizeBytes: doc.SizeBytes,
			}, createdAt: doc.CreatedAt, library: doc})
		}
	}

	// By section, then the newest entry first (entries without a date last),
	// then by title and file.
	slices.SortStableFunc(out, func(a, b handoverDocument) int {
		if c := slices.Index(handoverSections, a.Section) - slices.Index(handoverSections, b.Section); c != 0 {
			return c
		}
		ad, bd := "", ""
		if a.EntryDate != nil {
			ad = *a.EntryDate
		}
		if b.EntryDate != nil {
			bd = *b.EntryDate
		}
		if c := strings.Compare(bd, ad); c != 0 {
			return c
		}
		if c := strings.Compare(a.EntryTitle, b.EntryTitle); c != 0 {
			return c
		}
		return int(a.ID - b.ID)
	})
	return out, nil
}

// handoverServiceTitles names the vehicle's service entries after their
// items: the item's name, else its category, in the caller's language.
func (s *Server) handoverServiceTitles(r *http.Request, vehicleID int64) (map[int64]string, error) {
	rows, err := store.New(s.DB.Reader).ListHandoverServiceItems(r.Context(), vehicleID)
	if err != nil {
		return nil, err
	}
	loc := userLocale(currentUser(r))
	labels := map[int64][]string{}
	for _, it := range rows {
		label := it.Name
		switch {
		case label != "":
		case it.BuiltinKey.Valid:
			label = loc.T("categories."+it.BuiltinKey.String, nil)
		default:
			label = it.CustomName.String
		}
		if label != "" && !slices.Contains(labels[it.ServiceLogID], label) {
			labels[it.ServiceLogID] = append(labels[it.ServiceLogID], label)
		}
	}
	out := make(map[int64]string, len(labels))
	for id, l := range labels {
		out[id] = strings.Join(l, ", ")
	}
	return out, nil
}

func (s *Server) listHandoverDocuments(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	docs, err := s.handoverDocuments(r, id)
	if err != nil {
		return err
	}
	out := make([]handoverDocumentJSON, 0, len(docs))
	for _, d := range docs {
		out = append(out, d.handoverDocumentJSON)
	}
	writeJSON(w, http.StatusOK, map[string]any{"documents": out})
	return nil
}

// idList parses a comma-separated list of positive ids; "" is none.
func idList(r *http.Request, key string) ([]int64, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return nil, nil
	}
	var out []int64
	for part := range strings.SplitSeq(raw, ",") {
		n, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err != nil || n <= 0 {
			return nil, apperr.BadRequest("request.malformed")
		}
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out, nil
}

// downloadHandover streams the handover package (#188): the history PDF and
// JSON with the history export's options and the chosen files, each in a
// folder of its section. Files missing on disk are listed in
// missing-files.txt instead.
func (s *Server) downloadHandover(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	costs, err := boolQuery(r, "include_costs", true)
	if err != nil {
		return err
	}
	notes, err := boolQuery(r, "include_notes", true)
	if err != nil {
		return err
	}
	photo, err := boolQuery(r, "include_photo", false)
	if err != nil {
		return err
	}
	attachmentIDs, err := idList(r, "attachment_ids")
	if err != nil {
		return err
	}
	libraryIDs, err := idList(r, "library_document_ids")
	if err != nil {
		return err
	}

	// Only files the caller sees listed can be asked for.
	docs, err := s.handoverDocuments(r, id)
	if err != nil {
		return err
	}
	chosen := map[string]bool{}
	for _, want := range []struct {
		kind string
		ids  []int64
	}{{"attachment", attachmentIDs}, {"library", libraryIDs}} {
		for _, wantID := range want.ids {
			if !slices.ContainsFunc(docs, func(d handoverDocument) bool { return d.Kind == want.kind && d.ID == wantID }) {
				return apperr.NotFound()
			}
			chosen[want.kind+strconv.FormatInt(wantID, 10)] = true
		}
	}

	// Everything that can fail with an error response comes before the
	// first byte of the archive.
	h, err := s.userHistory(r, id, costs, notes)
	if err != nil {
		return err
	}
	pdf, err := s.renderUserHistory(r, id, h, photo)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(h, "", "  ")
	if err != nil {
		return err
	}
	base := historyFileName(h, s.Clock.Today())
	loc := userLocale(currentUser(r))
	now := s.Clock.Now()

	hd := w.Header()
	hd.Set("Content-Type", "application/zip")
	hd.Set("Content-Disposition", `attachment; filename="`+base+`-handover.zip"`)
	hd.Set("Cache-Control", "private, no-store")
	hd.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)

	zw := zip.NewWriter(w)
	fail := func(err error) error {
		s.Log.WarnContext(r.Context(), "handover package aborted", "vehicle", id, "err", err)
		return nil
	}
	if err := writeZipEntry(zw, base+".pdf", zip.Deflate, now, bytes.NewReader(pdf)); err != nil {
		return fail(err)
	}
	// The import looks for the history file at the root (stored, so it is
	// easy to read without inflating).
	if err := writeZipEntry(zw, base+".json", zip.Store, now, bytes.NewReader(append(data, '\n'))); err != nil {
		return fail(err)
	}

	names := handoverNames{}
	var missing []string
	for _, d := range docs {
		if !chosen[d.Kind+strconv.FormatInt(d.ID, 10)] {
			continue
		}
		name := names.add(cleanComponent(loc.T("handover.folder."+d.Section, nil)), handoverFileName(d.handoverDocumentJSON))
		f, err := s.openHandoverFile(r, d)
		if err != nil {
			missing = append(missing, name)
			continue
		}
		modified, perr := time.Parse(time.RFC3339, d.createdAt)
		if perr != nil {
			modified = now
		}
		err = writeZipEntry(zw, name, zipMethod(d.MimeType), modified, f)
		_ = f.Close()
		if err != nil {
			return fail(err)
		}
	}
	if len(missing) > 0 {
		text := loc.T("handover.missing_files", nil) + "\n\n" + strings.Join(missing, "\n") + "\n"
		if err := writeZipEntry(zw, "missing-files.txt", zip.Deflate, now, strings.NewReader(text)); err != nil {
			return fail(err)
		}
	}
	if err := zw.Close(); err != nil {
		return fail(err)
	}
	return nil
}

// openHandoverFile opens a listed file; any error means it can't be added.
func (s *Server) openHandoverFile(r *http.Request, d handoverDocument) (*os.File, error) {
	if d.Kind == "library" {
		return os.Open(s.library.Path(d.library)) //nolint:gosec // a storage key the server generated, under the data dir
	}
	_, f, err := s.files.Open(r.Context(), d.ID)
	return f, err
}

func writeZipEntry(zw *zip.Writer, name string, method uint16, modified time.Time, src io.Reader) error {
	fw, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: method, Modified: modified})
	if err != nil {
		return err
	}
	_, err = io.Copy(fw, src)
	return err
}

// zipMethod stores files that are compressed already and deflates the rest.
func zipMethod(mimeType string) uint16 {
	switch mimeType {
	case "application/pdf", "image/jpeg", "image/png", "image/webp", "image/heic", "image/heif", "application/zip":
		return zip.Store
	}
	if strings.HasPrefix(mimeType, "video/") {
		return zip.Store
	}
	return zip.Deflate
}

// handoverFileName names a file after its entry: "<date> <title> - <file>",
// leaving out what the entry doesn't have. A library document whose title is
// its file name keeps just the file name.
func handoverFileName(d handoverDocumentJSON) string {
	prefix := d.EntryTitle
	if d.Kind == "library" {
		stem, _ := splitExt(d.FileName)
		if strings.EqualFold(prefix, d.FileName) || strings.EqualFold(prefix, stem) {
			prefix = ""
		}
	} else if d.EntryDate != nil {
		prefix = strings.TrimSpace(*d.EntryDate + " " + prefix)
	}
	if strings.TrimSpace(prefix) == "" {
		return d.FileName
	}
	return prefix + " - " + d.FileName
}

// maxNameBytes caps a file name in the package; most file systems allow 255.
const maxNameBytes = 150

// cleanComponent makes s safe as a file or folder name on common file
// systems: no path separators, reserved characters or control characters,
// no leading or trailing spaces and dots.
func cleanComponent(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, s)
	return strings.Trim(s, " .")
}

// splitExt splits a file name into stem and extension; long or odd
// extensions count as part of the stem.
func splitExt(name string) (stem, ext string) {
	ext = path.Ext(name)
	if ext == name || len(ext) > 16 || strings.ContainsRune(ext, ' ') {
		return name, ""
	}
	return strings.TrimSuffix(name, ext), ext
}

// fitName joins stem, suffix and ext, shortening the stem on a rune boundary
// so the name stays within maxNameBytes.
func fitName(stem, suffix, ext string) string {
	if room := maxNameBytes - len(suffix) - len(ext); len(stem) > room {
		cut := max(room, 0)
		for cut > 0 && !utf8.RuneStart(stem[cut]) {
			cut--
		}
		stem = strings.TrimRight(stem[:cut], " .")
	}
	if stem == "" {
		stem = "file"
	}
	return stem + suffix + ext
}

// handoverNames hands out unique paths in the package; names differing only
// in case count as the same, as on case-insensitive file systems.
type handoverNames map[string]bool

func (n handoverNames) add(folder, name string) string {
	stem, ext := splitExt(cleanComponent(name))
	for i := 1; ; i++ {
		suffix := ""
		if i > 1 {
			suffix = " (" + strconv.Itoa(i) + ")"
		}
		p := folder + "/" + fitName(stem, suffix, ext)
		if key := strings.ToLower(p); !n[key] {
			n[key] = true
			return p
		}
	}
}
