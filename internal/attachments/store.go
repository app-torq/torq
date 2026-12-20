// Package attachments stores uploaded images and PDFs, and ZIP archives on
// spec entries, on the data volume (research R18). ZIP archives are stored
// byte for byte and never opened or extracted (#112). Metadata lives in the
// attachments table; files live under <data>/attachments/<yyyy>/<mm>/<random hex>.
package attachments

import (
	"bytes"
	"context"
	"crypto/rand"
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
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/db"
	"github.com/app-torq/torq/internal/store"
)

// Purposes.
const (
	PurposeFile   = "file"
	PurposeAvatar = "avatar"
)

// Store saves, serves and deletes attachment files.
type Store struct {
	DB       *db.DB
	Clock    clock.Clock
	Dir      string // <data>/attachments
	MaxBytes int64
	MaxMB    int
	Log      *slog.Logger
}

// Owner identifies the single record an attachment belongs to.
type Owner struct {
	VehicleID      int64 // avatar only
	ServiceLogID   int64
	RepairLogID    int64
	SpecEntryID    int64
	AccessoryID    int64
	TyreSetID      int64
	WorkLogEntryID int64 // optional, only with RepairLogID
	// Condition reports and inspections (#186). Area and finding photos
	// must be images; inspections take images and PDFs.
	ConditionAreaID    int64
	ConditionFindingID int64
	InspectionID       int64
	// DamageMarkID owns the photos of a damage map mark (#187), images only.
	DamageMarkID int64
	// Phase is "before" or "after" on finding photos, empty otherwise.
	Phase string
}

// Photo phases of condition report findings.
const (
	PhaseBefore = "before"
	PhaseAfter  = "after"
)

// ValidPhase reports whether p is a finding photo phase.
func ValidPhase(p string) bool { return p == PhaseBefore || p == PhaseAfter }

// imagesOnly reports whether the owner takes images only.
func (o Owner) imagesOnly() bool {
	return o.ConditionAreaID > 0 || o.ConditionFindingID > 0 || o.DamageMarkID > 0
}

// validate checks the phase: required on finding photos, absent elsewhere.
func (o Owner) validate() error {
	if (o.ConditionFindingID > 0 && !ValidPhase(o.Phase)) || (o.ConditionFindingID == 0 && o.Phase != "") {
		var v apperr.Validation
		v.Add("phase", "validation.invalid")
		return v.Err()
	}
	return nil
}

// checkType refuses content the owner doesn't take.
func checkType(mt string, owner Owner, purpose string) error {
	// Only vehicle photos, condition report and damage mark photos must be images; PDFs
	// are fine elsewhere (#27), ZIP archives only on spec entries (#112).
	zipOK := mt == MimeZIP && owner.SpecEntryID > 0 && purpose != PurposeAvatar
	if (!allowed[mt] && !zipOK) || (purpose == PurposeAvatar && !IsImage(mt)) {
		return apperr.Unsupported("attachment.type_not_allowed")
	}
	if owner.imagesOnly() && !IsImage(mt) {
		return apperr.Unsupported("attachment.not_image")
	}
	return nil
}

func nullPhase(p string) sql.NullString { return sql.NullString{String: p, Valid: p != ""} }

func nullID(id int64) sql.NullInt64 { return sql.NullInt64{Int64: id, Valid: id > 0} }

// heifBrands are ISO-BMFF major brands used by HEIC/HEIF photos.
var heifBrands = map[string]string{
	"heic": "image/heic", "heix": "image/heic", "hevc": "image/heic", "heim": "image/heic", "heis": "image/heic",
	"mif1": "image/heif", "msf1": "image/heif", "heif": "image/heif",
}

var allowed = map[string]bool{
	"image/jpeg": true, "image/png": true, "image/webp": true,
	"image/heic": true, "image/heif": true, "application/pdf": true,
}

// MimeZIP is accepted only on spec entries. Office files (.docx, .xlsx)
// sniff as ZIP too, which is fine: the archive is never opened.
const MimeZIP = "application/zip"

// Sniff detects the content type from the first bytes. It never trusts the
// client-supplied type, so disguised HTML/SVG uploads are rejected.
func Sniff(head []byte) string {
	if len(head) >= 12 && string(head[4:8]) == "ftyp" {
		if mt, ok := heifBrands[string(head[8:12])]; ok {
			return mt
		}
	}
	mt := http.DetectContentType(head)
	if i := strings.IndexByte(mt, ';'); i >= 0 {
		mt = mt[:i]
	}
	return mt
}

// IsImage reports whether mt is an allowed image type.
func IsImage(mt string) bool { return strings.HasPrefix(mt, "image/") && allowed[mt] }

// SanitizeName strips path components and control characters (max 255 runes).
func SanitizeName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	for utf8.RuneCountInString(name) > 255 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	if name == "" {
		name = "file"
	}
	return name
}

func (s *Store) path(key string) string { return filepath.Join(s.Dir, filepath.FromSlash(key)) }

// Save streams r to disk, validates type and size, and inserts the metadata
// row. For avatars, the previous avatar of the vehicle is replaced.
func (s *Store) Save(ctx context.Context, r io.Reader, originalName string, owner Owner, purpose, caption string, uploadedBy int64) (store.Attachment, error) {
	if err := owner.validate(); err != nil {
		return store.Attachment{}, err
	}
	if err := os.MkdirAll(filepath.Join(s.Dir, "tmp"), 0o700); err != nil {
		return store.Attachment{}, err
	}
	tmp, err := os.CreateTemp(filepath.Join(s.Dir, "tmp"), "upload-*")
	if err != nil {
		return store.Attachment{}, err
	}
	tmpName := tmp.Name()
	keep := false
	defer func() {
		_ = tmp.Close()
		if !keep {
			_ = os.Remove(tmpName)
		}
	}()

	head := make([]byte, 512)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return store.Attachment{}, s.readErr(err)
	}
	head = head[:n]
	if n == 0 {
		return store.Attachment{}, apperr.Unprocessable("attachment.empty", nil)
	}
	mt := Sniff(head)
	if err := checkType(mt, owner, purpose); err != nil {
		return store.Attachment{}, err
	}
	written, err := io.Copy(tmp, io.MultiReader(bytes.NewReader(head), io.LimitReader(r, s.MaxBytes+1-int64(n))))
	if err != nil {
		return store.Attachment{}, s.readErr(err)
	}
	if written > s.MaxBytes {
		return store.Attachment{}, apperr.TooLarge(s.MaxMB)
	}
	if err := tmp.Close(); err != nil {
		return store.Attachment{}, err
	}

	now := s.Clock.Now()
	key, final, err := s.newKey(now)
	if err != nil {
		return store.Attachment{}, err
	}
	if err := os.Rename(tmpName, final); err != nil {
		return store.Attachment{}, err
	}
	keep = true

	var out store.Attachment
	var replaced []string
	err = s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if purpose == PurposeAvatar {
			prev, err := q.GetVehicleAvatar(ctx, nullID(owner.VehicleID))
			if err == nil {
				replaced = append(replaced, prev.StorageKey)
				if err := q.DeleteAttachment(ctx, prev.ID); err != nil {
					return err
				}
			} else if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		var err error
		out, err = q.CreateAttachment(ctx, createParams(key, SanitizeName(originalName), mt, written, owner, purpose,
			strings.TrimSpace(caption), uploadedBy, now))
		return err
	})
	if err != nil {
		_ = os.Remove(final)
		return store.Attachment{}, insertErr(err)
	}
	s.RemoveFiles(replaced)
	return out, nil
}

func createParams(key, name, mt string, size int64, owner Owner, purpose, caption string, uploadedBy int64, now time.Time) store.CreateAttachmentParams {
	return store.CreateAttachmentParams{
		StorageKey: key, OriginalName: name, MimeType: mt, SizeBytes: size,
		Purpose: purpose, VehicleID: nullID(owner.VehicleID), ServiceLogID: nullID(owner.ServiceLogID),
		RepairLogID: nullID(owner.RepairLogID), SpecEntryID: nullID(owner.SpecEntryID), AccessoryID: nullID(owner.AccessoryID),
		TyreSetID: nullID(owner.TyreSetID), WorkLogEntryID: nullID(owner.WorkLogEntryID),
		ConditionAreaID: nullID(owner.ConditionAreaID), ConditionFindingID: nullID(owner.ConditionFindingID),
		InspectionID: nullID(owner.InspectionID), PhotoPhase: nullPhase(owner.Phase), DamageMarkID: nullID(owner.DamageMarkID),
		Caption: caption, UploadedBy: nullID(uploadedBy), CreatedAt: clock.Timestamp(now),
	}
}

// insertErr maps a missing owner to not found.
func insertErr(err error) error {
	if strings.Contains(err.Error(), "FOREIGN KEY constraint failed") {
		return apperr.NotFound()
	}
	return err
}

// newKey returns a fresh random storage key and its path, with the
// directory created.
func (s *Store) newKey(now time.Time) (key, path string, err error) {
	var rnd [16]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return "", "", err
	}
	key = fmt.Sprintf("%04d/%02d/%s", now.Year(), int(now.Month()), hex.EncodeToString(rnd[:]))
	path = s.path(key)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", "", err
	}
	return key, path, nil
}

// Copy stores a copy of attachment id's file under a new key and adds it to
// owner, with the same name, type, size and caption. A finding photo copied
// to a repair project, for example, stays when the finding goes.
func (s *Store) Copy(ctx context.Context, id int64, owner Owner, uploadedBy int64) (store.Attachment, error) {
	if err := owner.validate(); err != nil {
		return store.Attachment{}, err
	}
	src, f, err := s.Open(ctx, id)
	if err != nil {
		return store.Attachment{}, err
	}
	defer func() { _ = f.Close() }()
	if err := checkType(src.MimeType, owner, PurposeFile); err != nil {
		return store.Attachment{}, err
	}
	now := s.Clock.Now()
	key, final, err := s.newKey(now)
	if err != nil {
		return store.Attachment{}, err
	}
	if err := copyFile(f, final); err != nil {
		_ = os.Remove(final)
		return store.Attachment{}, err
	}
	out, err := store.New(s.DB.Writer).CreateAttachment(ctx, createParams(key, src.OriginalName, src.MimeType, src.SizeBytes,
		owner, PurposeFile, src.Caption, uploadedBy, now))
	if err != nil {
		_ = os.Remove(final)
		return store.Attachment{}, insertErr(err)
	}
	return out, nil
}

func copyFile(src io.Reader, path string) error {
	dst, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // path is s.path() of a server-generated key
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		return err
	}
	return dst.Close()
}

func (s *Store) readErr(err error) error {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		return apperr.TooLarge(s.MaxMB)
	}
	return err
}

// Get returns attachment metadata.
func (s *Store) Get(ctx context.Context, id int64) (store.Attachment, error) {
	a, err := store.New(s.DB.Reader).GetAttachment(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.Attachment{}, apperr.NotFound()
	}
	return a, err
}

// Open returns the metadata and an open file for streaming.
func (s *Store) Open(ctx context.Context, id int64) (store.Attachment, *os.File, error) {
	a, err := s.Get(ctx, id)
	if err != nil {
		return a, nil, err
	}
	f, err := os.Open(s.path(a.StorageKey))
	if errors.Is(err, fs.ErrNotExist) {
		return a, nil, apperr.NotFound()
	}
	return a, f, err
}

// Delete removes the row and then the file.
func (s *Store) Delete(ctx context.Context, id int64) error {
	a, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := store.New(s.DB.Writer).DeleteAttachment(ctx, id); err != nil {
		return err
	}
	s.RemoveFiles([]string{a.StorageKey})
	return nil
}

// UpdateCaption changes the caption.
func (s *Store) UpdateCaption(ctx context.Context, id int64, caption string) (store.Attachment, error) {
	caption = strings.TrimSpace(caption)
	if utf8.RuneCountInString(caption) > 120 {
		var v apperr.Validation
		v.Add("caption", "validation.length")
		return store.Attachment{}, v.Err()
	}
	a, err := store.New(s.DB.Writer).UpdateAttachmentCaption(ctx, store.UpdateAttachmentCaptionParams{Caption: caption, ID: id})
	if errors.Is(err, sql.ErrNoRows) {
		return store.Attachment{}, apperr.NotFound()
	}
	return a, err
}

// UpdatePhase sets a finding photo's phase (before or after); other
// attachments have none.
func (s *Store) UpdatePhase(ctx context.Context, id int64, phase string) (store.Attachment, error) {
	if !ValidPhase(phase) {
		var v apperr.Validation
		v.Add("phase", "validation.invalid")
		return store.Attachment{}, v.Err()
	}
	a, err := store.New(s.DB.Writer).UpdateAttachmentPhase(ctx, store.UpdateAttachmentPhaseParams{PhotoPhase: nullPhase(phase), ID: id})
	if errors.Is(err, sql.ErrNoRows) {
		if _, getErr := s.Get(ctx, id); getErr != nil {
			return store.Attachment{}, getErr
		}
		var v apperr.Validation
		v.Add("phase", "validation.invalid")
		return store.Attachment{}, v.Err()
	}
	return a, err
}

// RemoveFiles deletes files by storage key; failures are logged and left for the sweep.
func (s *Store) RemoveFiles(keys []string) {
	for _, k := range keys {
		if err := os.Remove(s.path(k)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			s.Log.Warn("remove attachment file", "key", k, "err", err)
		}
	}
}

// Collectors return storage keys to delete after the owner row is removed.

func (s *Store) KeysForVehicle(ctx context.Context, tx *sql.Tx, id int64) ([]string, error) {
	return store.New(tx).StorageKeysForVehicle(ctx, nullID(id))
}

func (s *Store) KeysForServiceLog(ctx context.Context, tx *sql.Tx, id int64) ([]string, error) {
	return store.New(tx).StorageKeysForServiceLog(ctx, nullID(id))
}

func (s *Store) KeysForRepair(ctx context.Context, tx *sql.Tx, id int64) ([]string, error) {
	return store.New(tx).StorageKeysForRepair(ctx, nullID(id))
}

func (s *Store) KeysForAccessory(ctx context.Context, tx *sql.Tx, id int64) ([]string, error) {
	return store.New(tx).StorageKeysForAccessory(ctx, nullID(id))
}

func (s *Store) KeysForTyreSet(ctx context.Context, tx *sql.Tx, id int64) ([]string, error) {
	return store.New(tx).StorageKeysForTyreSet(ctx, nullID(id))
}

func (s *Store) KeysForConditionReport(ctx context.Context, tx *sql.Tx, id int64) ([]string, error) {
	return store.New(tx).StorageKeysForConditionReport(ctx, id)
}

func (s *Store) KeysForConditionFinding(ctx context.Context, tx *sql.Tx, id int64) ([]string, error) {
	return store.New(tx).StorageKeysForConditionFinding(ctx, nullID(id))
}

func (s *Store) KeysForDamageMark(ctx context.Context, tx *sql.Tx, id int64) ([]string, error) {
	return store.New(tx).StorageKeysForDamageMark(ctx, nullID(id))
}

func (s *Store) KeysForInspection(ctx context.Context, tx *sql.Tx, id int64) ([]string, error) {
	return store.New(tx).StorageKeysForInspection(ctx, nullID(id))
}

func (s *Store) KeysForInspectionType(ctx context.Context, tx *sql.Tx, id int64) ([]string, error) {
	return store.New(tx).StorageKeysForInspectionType(ctx, id)
}

func (s *Store) KeysForSpecEntry(ctx context.Context, tx *sql.Tx, id int64) ([]string, error) {
	return store.New(tx).StorageKeysForSpecEntry(ctx, nullID(id))
}

// SweepOrphans removes files older than olderThan that no row references,
// including abandoned temp uploads.
func (s *Store) SweepOrphans(ctx context.Context, olderThan time.Duration) (int, error) {
	keys, err := store.New(s.DB.Reader).ListStorageKeys(ctx)
	if err != nil {
		return 0, err
	}
	known := make(map[string]bool, len(keys))
	for _, k := range keys {
		known[k] = true
	}
	// File mtimes are wall-clock time, so compare against the real clock.
	cutoff := time.Now().Add(-olderThan)
	removed := 0
	root, err := os.OpenRoot(s.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer func() { _ = root.Close() }()
	err = filepath.WalkDir(s.Dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(s.Dir, p)
		if err != nil {
			return err
		}
		if known[filepath.ToSlash(rel)] {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.ModTime().Before(cutoff) {
			// Remove through the root so a symlink cannot redirect the delete outside the data dir.
			if err := root.Remove(rel); err == nil {
				removed++
			}
		}
		return nil
	})
	return removed, err
}
