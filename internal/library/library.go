// Package library is the technical reference library (#170): PDFs per
// vehicle or for all vehicles, stored under <data>/library/<yyyy>/<mm>/<random
// hex>.pdf, with their page texts indexed in the background. It never sees the
// signed-in user; callers pass the visible vehicle IDs (Constitution IV).
package library

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/attachments"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/db"
	"github.com/app-torq/torq/internal/store"
)

// Sources of a document.
const (
	SourceUpload = "upload"
	SourceWebDAV = "webdav"
)

// Field limits (data-model.md).
const (
	maxTitle = 200
	maxNote  = 2000
)

// Service stores, lists, changes and deletes library documents.
type Service struct {
	DB       *db.DB
	Clock    clock.Clock
	Dir      string // <data>/library
	TmpDir   string // <data>/tmp, for uploads in progress
	MaxBytes int64
	Log      *slog.Logger
	// Indexer is woken after uploads and reindex requests; nil leaves the
	// documents queued.
	Indexer *Indexer
}

// NewDocument describes a PDF to store.
type NewDocument struct {
	VehicleID  *int64 // nil = general document
	Title      string // defaults to FileName without ".pdf"
	Note       string
	FileName   string
	Source     string // SourceUpload or SourceWebDAV
	SourcePath string
	CreatedBy  int64
}

// Filter selects documents for List.
type Filter struct {
	VehicleID   int64 // 0 = every vehicle; general documents are always included
	GeneralOnly bool
	Visible     []int64 // visible vehicle IDs; nil = every vehicle
}

// Patch changes a document; nil fields stay as they are.
type Patch struct {
	Title *string
	Note  *string
	// SetVehicle moves the document to VehicleID (nil = general).
	SetVehicle bool
	VehicleID  *int64
}

func nullID(id *int64) sql.NullInt64 {
	if id == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *id, Valid: true}
}

// Path returns the file of doc on disk.
func (s *Service) Path(doc store.LibraryDocument) string { return s.path(doc.StorageKey) }

func (s *Service) path(key string) string { return filepath.Join(s.Dir, filepath.FromSlash(key)) }

func (s *Service) tooLarge() error {
	return &apperr.Error{Status: http.StatusRequestEntityTooLarge, Code: "library.too_large",
		Params: map[string]any{"max_mb": s.MaxBytes >> 20}}
}

// defaultTitle is the file name without ".pdf", cut to the title limit.
func defaultTitle(fileName string) string {
	t := fileName
	if strings.HasSuffix(strings.ToLower(t), ".pdf") {
		t = t[:len(t)-len(".pdf")]
	}
	t = strings.TrimSpace(t)
	for utf8.RuneCountInString(t) > maxTitle {
		_, size := utf8.DecodeLastRuneInString(t)
		t = t[:len(t)-size]
	}
	return strings.TrimSpace(t)
}

func validate(title, note string) error {
	var v apperr.Validation
	v.Check(title == "", "title", "validation.required")
	v.Check(utf8.RuneCountInString(title) > maxTitle, "title", "validation.length")
	v.Check(utf8.RuneCountInString(note) > maxNote, "note", "validation.length")
	return v.Err()
}

// isPDF reports whether head starts with the PDF header, after an optional
// UTF-8 byte order mark and whitespace.
func isPDF(head []byte) bool {
	head = bytes.TrimPrefix(head, []byte("\xef\xbb\xbf"))
	head = bytes.TrimLeft(head, " \t\r\n\f")
	return bytes.HasPrefix(head, []byte("%PDF-"))
}

// Store streams src to disk, checks size and the PDF header, and inserts the
// document (status queued). It never holds the file in memory.
func (s *Service) Store(ctx context.Context, src io.Reader, in NewDocument) (store.LibraryDocument, error) {
	fileName := attachments.SanitizeName(in.FileName)
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = defaultTitle(fileName)
	}
	note := strings.TrimSpace(in.Note)
	if err := validate(title, note); err != nil {
		return store.LibraryDocument{}, err
	}

	if err := os.MkdirAll(s.TmpDir, 0o700); err != nil {
		return store.LibraryDocument{}, err
	}
	tmp, err := os.CreateTemp(s.TmpDir, "library-*")
	if err != nil {
		return store.LibraryDocument{}, err
	}
	tmpName := tmp.Name()
	keep := false
	defer func() {
		_ = tmp.Close()
		if !keep {
			_ = os.Remove(tmpName)
		}
	}()

	head := make([]byte, 1024)
	n, err := io.ReadFull(src, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return store.LibraryDocument{}, s.readErr(err)
	}
	head = head[:n]
	if !isPDF(head) {
		return store.LibraryDocument{}, apperr.Unsupported("library.not_pdf")
	}
	h := sha256.New()
	written, err := io.Copy(io.MultiWriter(tmp, h), io.MultiReader(bytes.NewReader(head), io.LimitReader(src, s.MaxBytes+1-int64(n))))
	if err != nil {
		return store.LibraryDocument{}, s.readErr(err)
	}
	if written > s.MaxBytes {
		return store.LibraryDocument{}, s.tooLarge()
	}
	if err := tmp.Close(); err != nil {
		return store.LibraryDocument{}, err
	}

	var rnd [16]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return store.LibraryDocument{}, err
	}
	now := s.Clock.Now()
	key := fmt.Sprintf("%04d/%02d/%s.pdf", now.Year(), int(now.Month()), hex.EncodeToString(rnd[:]))
	final := s.path(key)
	if err := os.MkdirAll(filepath.Dir(final), 0o700); err != nil {
		return store.LibraryDocument{}, err
	}
	if err := os.Rename(tmpName, final); err != nil {
		return store.LibraryDocument{}, err
	}
	keep = true

	ts := clock.Timestamp(now)
	doc, err := store.New(s.DB.Writer).CreateLibraryDocument(ctx, store.CreateLibraryDocumentParams{
		VehicleID: nullID(in.VehicleID), Title: title, Note: note, FileName: fileName, StorageKey: key,
		SizeBytes: written, Sha256: hex.EncodeToString(h.Sum(nil)), Source: in.Source, SourcePath: in.SourcePath,
		CreatedBy: sql.NullInt64{Int64: in.CreatedBy, Valid: in.CreatedBy > 0}, CreatedAt: ts, UpdatedAt: ts,
	})
	if err != nil {
		s.RemoveFiles([]string{key})
		if isForeignKey(err) {
			return store.LibraryDocument{}, apperr.NotFound()
		}
		return store.LibraryDocument{}, err
	}
	s.wake()
	return doc, nil
}

func isForeignKey(err error) bool {
	return err != nil && strings.Contains(err.Error(), "FOREIGN KEY constraint failed")
}

func (s *Service) readErr(err error) error {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		return s.tooLarge()
	}
	return err
}

func (s *Service) wake() {
	if s.Indexer != nil {
		s.Indexer.Wake()
	}
}

// Get returns a document.
func (s *Service) Get(ctx context.Context, id int64) (store.LibraryDocument, error) {
	doc, err := store.New(s.DB.Reader).GetLibraryDocument(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.LibraryDocument{}, apperr.NotFound()
	}
	return doc, err
}

// List returns the documents f selects, by title.
func (s *Service) List(ctx context.Context, f Filter) ([]store.ListLibraryDocumentsRow, error) {
	general := int64(0)
	if f.GeneralOnly {
		general = 1
	}
	return store.New(s.DB.Reader).ListLibraryDocuments(ctx, store.ListLibraryDocumentsParams{
		GeneralOnly: general, VehicleID: f.VehicleID, Scope: db.Scope(f.Visible),
	})
}

// Update changes title, note and vehicle of a document.
func (s *Service) Update(ctx context.Context, id int64, p Patch) (store.LibraryDocument, error) {
	doc, err := s.Get(ctx, id)
	if err != nil {
		return doc, err
	}
	title, note, vehicle := doc.Title, doc.Note, doc.VehicleID
	if p.Title != nil {
		title = strings.TrimSpace(*p.Title)
	}
	if p.Note != nil {
		note = strings.TrimSpace(*p.Note)
	}
	if p.SetVehicle {
		vehicle = nullID(p.VehicleID)
	}
	if err := validate(title, note); err != nil {
		return store.LibraryDocument{}, err
	}
	out, err := store.New(s.DB.Writer).UpdateLibraryDocument(ctx, store.UpdateLibraryDocumentParams{
		Title: title, Note: note, VehicleID: vehicle, UpdatedAt: clock.Timestamp(s.Clock.Now()), ID: id,
	})
	if errors.Is(err, sql.ErrNoRows) || isForeignKey(err) {
		return store.LibraryDocument{}, apperr.NotFound()
	}
	return out, err
}

// Delete removes the document with its pages and bookmarks, then its file.
func (s *Service) Delete(ctx context.Context, id int64) error {
	doc, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := store.New(s.DB.Writer).DeleteLibraryDocument(ctx, id); err != nil {
		return err
	}
	s.RemoveFiles([]string{doc.StorageKey})
	return nil
}

// Reindex puts a ready or failed document back into the queue. A document
// that is queued or being indexed is returned unchanged.
func (s *Service) Reindex(ctx context.Context, id int64) (store.LibraryDocument, error) {
	doc, err := s.Get(ctx, id)
	if err != nil {
		return doc, err
	}
	if doc.Status != StatusReady && doc.Status != StatusFailed {
		return doc, nil
	}
	doc, err = store.New(s.DB.Writer).QueueLibraryDocument(ctx, store.QueueLibraryDocumentParams{
		UpdatedAt: clock.Timestamp(s.Clock.Now()), ID: id,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.LibraryDocument{}, apperr.NotFound()
	}
	if err != nil {
		return doc, err
	}
	s.wake()
	return doc, nil
}

// FilesForVehicle returns the storage keys of a vehicle's documents, for the
// vehicle delete: the rows go with the vehicle (ON DELETE CASCADE), the files
// are removed with RemoveFiles after the commit.
func (s *Service) FilesForVehicle(ctx context.Context, tx *sql.Tx, vehicleID int64) ([]string, error) {
	return store.New(tx).LibraryStorageKeysForVehicle(ctx, sql.NullInt64{Int64: vehicleID, Valid: true})
}

// RemoveFiles deletes files by storage key; failures are logged.
func (s *Service) RemoveFiles(keys []string) {
	for _, k := range keys {
		if err := os.Remove(s.path(k)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			s.Log.Warn("remove library file", "key", k, "err", err)
		}
	}
}
