package attachments

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/testutil"
)

var (
	pngBytes  = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 64)...)
	jpegBytes = append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{0}, 64)...)
	pdfBytes  = []byte("%PDF-1.7\n%âãÏÓ\n1 0 obj\n<<>>\nendobj\n")
	heicBytes = append([]byte{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'h', 'e', 'i', 'c'}, bytes.Repeat([]byte{0}, 64)...)
	webpBytes = append([]byte("RIFF\x00\x00\x00\x00WEBPVP8 "), bytes.Repeat([]byte{0}, 64)...)
	htmlBytes = []byte("<!DOCTYPE html><script>alert(1)</script>")
	svgBytes  = []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	zipBytes  = append([]byte("PK\x03\x04"), bytes.Repeat([]byte{0}, 64)...)
)

func TestSniff(t *testing.T) {
	cases := map[string][]byte{
		"image/png": pngBytes, "image/jpeg": jpegBytes, "application/pdf": pdfBytes,
		"image/heic": heicBytes, "image/webp": webpBytes,
	}
	for want, b := range cases {
		if got := Sniff(b); got != want {
			t.Errorf("Sniff = %q, want %q", got, want)
		}
	}
	for _, b := range [][]byte{htmlBytes, svgBytes, zipBytes} {
		if allowed[Sniff(b)] {
			t.Errorf("disallowed content sniffed as %q", Sniff(b))
		}
	}
}

func newStore(t *testing.T, maxBytes int64) (*Store, int64) {
	t.Helper()
	d := testutil.NewDB(t)
	clk := testutil.FixedClock(t, "2026-10-30")
	ctx := context.Background()
	w := store.New(d.Writer)
	v, err := w.CreateVehicle(ctx, store.CreateVehicleParams{Make: "BMW", Model: "330d", OdometerUnit: "km", VehicleType: "car", CurrentOdometerKm: 1, CreatedAt: "x", UpdatedAt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	l, err := w.CreateServiceLog(ctx, store.CreateServiceLogParams{VehicleID: v.ID, ServiceDate: "2026-10-01", OdometerKm: 1, CreatedAt: "x", UpdatedAt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	return &Store{DB: d, Clock: clk, Dir: filepath.Join(t.TempDir(), "attachments"), MaxBytes: maxBytes, MaxMB: 1, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}, l.ID
}

func TestSaveRejectsDisguisedAndOversize(t *testing.T) {
	s, logID := newStore(t, 1<<20)
	ctx := context.Background()
	for _, b := range [][]byte{htmlBytes, svgBytes, zipBytes} {
		_, err := s.Save(ctx, bytes.NewReader(b), "photo.png", Owner{ServiceLogID: logID}, PurposeFile, "", 0)
		if e, ok := apperr.As(err); !ok || e.Code != "attachment.type_not_allowed" || e.Status != 415 {
			t.Fatalf("got %v", err)
		}
	}
	big := append(append([]byte{}, pdfBytes...), bytes.Repeat([]byte("x"), 1<<20)...)
	_, err := s.Save(ctx, bytes.NewReader(big), "manual.pdf", Owner{ServiceLogID: logID}, PurposeFile, "", 0)
	if e, ok := apperr.As(err); !ok || e.Code != "attachment.too_large" || e.Params["max_mb"] != 1 {
		t.Fatalf("got %v", err)
	}
	// Spec-entry and avatar uploads must be images.
	if _, err := s.Save(ctx, bytes.NewReader(pdfBytes), "x.pdf", Owner{VehicleID: 1}, PurposeAvatar, "", 0); err == nil {
		t.Fatal("pdf avatar accepted")
	}
	// Nothing left behind in tmp.
	entries, _ := os.ReadDir(filepath.Join(s.Dir, "tmp"))
	if len(entries) != 0 {
		t.Fatalf("temp files left: %d", len(entries))
	}
}

// ZIP archives are kept as uploaded, but only on spec entries (#112).
func TestSaveZIPOnlyOnSpecEntries(t *testing.T) {
	s, logID := newStore(t, 1<<20)
	ctx := context.Background()
	e, err := store.New(s.DB.Writer).CreateSpecEntry(ctx, store.CreateSpecEntryParams{VehicleID: 1, Label: "Wiring", Value: "", CreatedAt: "x", UpdatedAt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.Save(ctx, bytes.NewReader(zipBytes), "diagrams.zip", Owner{SpecEntryID: e.ID}, PurposeFile, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if a.MimeType != MimeZIP || a.OriginalName != "diagrams.zip" || a.SizeBytes != int64(len(zipBytes)) {
		t.Fatalf("saved %+v", a)
	}
	if got, err := os.ReadFile(s.path(a.StorageKey)); err != nil || !bytes.Equal(got, zipBytes) {
		t.Fatalf("stored bytes differ: %v", err)
	}
	for _, o := range []struct {
		owner   Owner
		purpose string
	}{{Owner{ServiceLogID: logID}, PurposeFile}, {Owner{VehicleID: 1}, PurposeAvatar}} {
		_, err := s.Save(ctx, bytes.NewReader(zipBytes), "a.zip", o.owner, o.purpose, "", 0)
		if e, ok := apperr.As(err); !ok || e.Code != "attachment.type_not_allowed" || e.Status != 415 {
			t.Fatalf("%+v: got %v", o.owner, err)
		}
	}
}

func TestSaveDeleteCascadeAndSweep(t *testing.T) {
	s, logID := newStore(t, 1<<20)
	ctx := context.Background()
	a, err := s.Save(ctx, bytes.NewReader(pdfBytes), "../../etc/receipt.pdf", Owner{ServiceLogID: logID}, PurposeFile, "receipt", 0)
	if err != nil {
		t.Fatal(err)
	}
	if a.OriginalName != "receipt.pdf" || a.MimeType != "application/pdf" || a.SizeBytes != int64(len(pdfBytes)) {
		t.Fatalf("saved %+v", a)
	}
	if _, err := os.Stat(s.path(a.StorageKey)); err != nil {
		t.Fatal(err)
	}

	// Owner deletion: collect keys in the tx, remove files after commit.
	var keys []string
	err = s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		if keys, err = s.KeysForServiceLog(ctx, tx, logID); err != nil {
			return err
		}
		return store.New(tx).DeleteServiceLog(ctx, logID)
	})
	if err != nil {
		t.Fatal(err)
	}
	s.RemoveFiles(keys)
	if _, err := os.Stat(s.path(a.StorageKey)); !os.IsNotExist(err) {
		t.Fatal("file not removed with its owner")
	}

	// Orphan sweep removes unreferenced old files only.
	orphan := filepath.Join(s.Dir, "2026", "10", "deadbeef")
	if err := os.WriteFile(orphan, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.SweepOrphans(ctx, time.Hour); n != 0 {
		t.Fatal("fresh orphan swept")
	}
	old := time.Now().Add(-2 * time.Hour)
	_ = os.Chtimes(orphan, old, old)
	if n, err := s.SweepOrphans(ctx, time.Hour); err != nil || n != 1 {
		t.Fatalf("sweep %d %v", n, err)
	}
}

func TestSaveWithWorkLogEntry(t *testing.T) {
	s, _ := newStore(t, 1<<20)
	ctx := context.Background()
	w := store.New(s.DB.Writer)
	rep, err := w.CreateRepair(ctx, store.CreateRepairParams{
		VehicleID: 1, Title: "Brake job", Status: "in_progress", CreatedAt: "x", UpdatedAt: "x",
	})
	if err != nil {
		t.Fatal(err)
	}
	entry, err := w.CreateWorkLogEntry(ctx, store.CreateWorkLogEntryParams{
		RepairLogID: rep.ID, LoggedOn: "2026-10-30", Note: "Removed caliper", CreatedAt: "x", UpdatedAt: "x",
	})
	if err != nil {
		t.Fatal(err)
	}

	linked, err := s.Save(ctx, bytes.NewReader(pngBytes), "caliper.png", Owner{RepairLogID: rep.ID, WorkLogEntryID: entry.ID}, PurposeFile, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !linked.WorkLogEntryID.Valid || linked.WorkLogEntryID.Int64 != entry.ID {
		t.Fatalf("linked WorkLogEntryID = %+v, want %d", linked.WorkLogEntryID, entry.ID)
	}

	unlinked, err := s.Save(ctx, bytes.NewReader(pngBytes), "project.png", Owner{RepairLogID: rep.ID}, PurposeFile, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if unlinked.WorkLogEntryID.Valid {
		t.Fatalf("unlinked WorkLogEntryID = %+v, want NULL", unlinked.WorkLogEntryID)
	}
}

// Tyre sets hold files (#146): they belong to the set's vehicle, are listed
// and collected per set and with the vehicle, and take no ZIP archives.
func TestSaveOnTyreSet(t *testing.T) {
	s, _ := newStore(t, 1<<20)
	ctx := context.Background()
	w := store.New(s.DB.Writer)
	set, err := w.CreateTyreSet(ctx, store.CreateTyreSetParams{VehicleID: 1, Name: "Winter", Season: "winter", CreatedAt: "x", UpdatedAt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.Save(ctx, bytes.NewReader(pdfBytes), "invoice.pdf", Owner{TyreSetID: set.ID}, PurposeFile, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !a.TyreSetID.Valid || a.TyreSetID.Int64 != set.ID {
		t.Fatalf("TyreSetID = %+v, want %d", a.TyreSetID, set.ID)
	}
	if _, err := s.Save(ctx, bytes.NewReader(zipBytes), "a.zip", Owner{TyreSetID: set.ID}, PurposeFile, "", 0); err == nil {
		t.Fatal("zip accepted on a tyre set")
	}
	owner, err := store.New(s.DB.Reader).GetAttachmentVehicle(ctx, a.ID)
	if err != nil || owner.OwnerVehicleID != 1 || owner.TyreSetID.Int64 != set.ID {
		t.Fatalf("owner %+v %v", owner, err)
	}
	if list, err := store.New(s.DB.Reader).ListAttachmentsForTyreSet(ctx, sql.NullInt64{Int64: set.ID, Valid: true}); err != nil || len(list) != 1 {
		t.Fatalf("list %d %v", len(list), err)
	}
	err = s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		bySet, err := s.KeysForTyreSet(ctx, tx, set.ID)
		if err != nil {
			return err
		}
		byVehicle, err := s.KeysForVehicle(ctx, tx, 1)
		if err != nil {
			return err
		}
		if len(bySet) != 1 || bySet[0] != a.StorageKey || !slices.Contains(byVehicle, a.StorageKey) {
			t.Errorf("keys by set %v, by vehicle %v", bySet, byVehicle)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// conditionFixture adds a condition report with one area and finding, and an
// inspection, to vehicle 1 (#186).
func conditionFixture(t *testing.T, s *Store) (area, finding, inspection, inspType int64) {
	t.Helper()
	ctx := context.Background()
	w := store.New(s.DB.Writer)
	rep, err := w.CreateConditionReport(ctx, store.CreateConditionReportParams{VehicleID: 1, ReportDate: "2026-10-01", CreatedAt: "x", UpdatedAt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	a, err := w.CreateConditionReportArea(ctx, store.CreateConditionReportAreaParams{ReportID: rep.ID, Area: "body_paint", Rating: "fair"})
	if err != nil {
		t.Fatal(err)
	}
	f, err := w.CreateConditionFinding(ctx, store.CreateConditionFindingParams{AreaID: a.ID, Description: "Stone chip", SortOrder: 1, CreatedAt: "x", UpdatedAt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	it, err := w.CreateInspectionType(ctx, store.CreateInspectionTypeParams{VehicleID: 1, Name: "MOT", IntervalMonths: 12, LeadDays: 30, CreatedAt: "x", UpdatedAt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	in, err := w.CreateInspection(ctx, store.CreateInspectionParams{InspectionTypeID: it.ID, VehicleID: 1, InspectionDate: "2026-10-01", Result: "passed", CreatedAt: "x", UpdatedAt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	return a.ID, f.ID, in.ID, it.ID
}

// Condition report photos must be images and finding photos carry a phase;
// inspections take PDFs and images but no ZIP archives (#186).
func TestSaveOnConditionAndInspection(t *testing.T) {
	s, logID := newStore(t, 1<<20)
	ctx := context.Background()
	area, finding, inspection, inspType := conditionFixture(t, s)

	for _, o := range []Owner{{ConditionAreaID: area}, {ConditionFindingID: finding, Phase: PhaseBefore}} {
		_, err := s.Save(ctx, bytes.NewReader(pdfBytes), "report.pdf", o, PurposeFile, "", 0)
		if e, ok := apperr.As(err); !ok || e.Code != "attachment.not_image" || e.Status != 415 {
			t.Fatalf("pdf on %+v: %v", o, err)
		}
	}
	for _, o := range []Owner{
		{ConditionFindingID: finding}, {ConditionFindingID: finding, Phase: "during"},
		{ConditionAreaID: area, Phase: PhaseAfter}, {ServiceLogID: logID, Phase: PhaseBefore},
	} {
		_, err := s.Save(ctx, bytes.NewReader(pngBytes), "p.png", o, PurposeFile, "", 0)
		if e, ok := apperr.As(err); !ok || e.Code != "validation.failed" || e.Fields["phase"] != "validation.invalid" {
			t.Fatalf("phase on %+v: %v", o, err)
		}
	}
	areaPhoto, err := s.Save(ctx, bytes.NewReader(pngBytes), "door.png", Owner{ConditionAreaID: area}, PurposeFile, "", 0)
	if err != nil || areaPhoto.ConditionAreaID.Int64 != area || areaPhoto.PhotoPhase.Valid {
		t.Fatalf("area photo %+v %v", areaPhoto, err)
	}
	before, err := s.Save(ctx, bytes.NewReader(jpegBytes), "chip.jpg", Owner{ConditionFindingID: finding, Phase: PhaseBefore}, PurposeFile, "Chip", 0)
	if err != nil || before.ConditionFindingID.Int64 != finding || before.PhotoPhase.String != PhaseBefore {
		t.Fatalf("finding photo %+v %v", before, err)
	}
	if _, err := s.Save(ctx, bytes.NewReader(zipBytes), "a.zip", Owner{InspectionID: inspection}, PurposeFile, "", 0); err == nil {
		t.Fatal("zip accepted on an inspection")
	}
	report, err := s.Save(ctx, bytes.NewReader(pdfBytes), "report.pdf", Owner{InspectionID: inspection}, PurposeFile, "", 0)
	if err != nil || report.InspectionID.Int64 != inspection {
		t.Fatalf("inspection report %+v %v", report, err)
	}
	for _, a := range []store.Attachment{areaPhoto, before, report} {
		owner, err := store.New(s.DB.Reader).GetAttachmentVehicle(ctx, a.ID)
		if err != nil || owner.OwnerVehicleID != 1 {
			t.Fatalf("owner of %d: %+v %v", a.ID, owner, err)
		}
	}

	// The phase changes on finding photos only.
	after, err := s.UpdatePhase(ctx, before.ID, PhaseAfter)
	if err != nil || after.PhotoPhase.String != PhaseAfter {
		t.Fatalf("update phase %+v %v", after, err)
	}
	for id, phase := range map[int64]string{before.ID: "later", areaPhoto.ID: PhaseBefore, report.ID: PhaseAfter} {
		_, err := s.UpdatePhase(ctx, id, phase)
		if e, ok := apperr.As(err); !ok || e.Fields["phase"] != "validation.invalid" {
			t.Fatalf("phase %q on %d: %v", phase, id, err)
		}
	}
	if _, err := s.UpdatePhase(ctx, 9999, PhaseAfter); err == nil {
		t.Fatal("updated a missing attachment")
	} else if e, ok := apperr.As(err); !ok || e.Code != "not_found" {
		t.Fatalf("missing: %v", err)
	}

	err = s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		byFinding, err := s.KeysForConditionFinding(ctx, tx, finding)
		if err != nil {
			return err
		}
		var reportID int64
		if err := tx.QueryRowContext(ctx, `SELECT report_id FROM condition_report_areas WHERE id = ?`, area).Scan(&reportID); err != nil {
			return err
		}
		byReport, err := s.KeysForConditionReport(ctx, tx, reportID)
		if err != nil {
			return err
		}
		byInspection, err := s.KeysForInspection(ctx, tx, inspection)
		if err != nil {
			return err
		}
		byType, err := s.KeysForInspectionType(ctx, tx, inspType)
		if err != nil {
			return err
		}
		byVehicle, err := s.KeysForVehicle(ctx, tx, 1)
		if err != nil {
			return err
		}
		if len(byFinding) != 1 || byFinding[0] != before.StorageKey {
			t.Errorf("keys by finding %v", byFinding)
		}
		if len(byReport) != 2 || !slices.Contains(byReport, areaPhoto.StorageKey) || !slices.Contains(byReport, before.StorageKey) {
			t.Errorf("keys by report %v", byReport)
		}
		if len(byInspection) != 1 || byInspection[0] != report.StorageKey || len(byType) != 1 || byType[0] != report.StorageKey {
			t.Errorf("keys by inspection %v, by type %v", byInspection, byType)
		}
		for _, k := range []string{areaPhoto.StorageKey, before.StorageKey, report.StorageKey} {
			if !slices.Contains(byVehicle, k) {
				t.Errorf("vehicle keys %v miss %s", byVehicle, k)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Damage mark photos must be images and have no phase; they belong to the
// mark's vehicle and go with the mark (#187).
func TestSaveOnDamageMark(t *testing.T) {
	s, _ := newStore(t, 1<<20)
	ctx := context.Background()
	w := store.New(s.DB.Writer)
	m, err := w.CreateDamageMark(ctx, store.CreateDamageMarkParams{VehicleID: 1, View: "left", PosX: 0.5, PosY: 0.5, Kind: "rust", CreatedAt: "x", UpdatedAt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	owner := Owner{DamageMarkID: m.ID}
	_, err = s.Save(ctx, bytes.NewReader(pdfBytes), "report.pdf", owner, PurposeFile, "", 0)
	if e, ok := apperr.As(err); !ok || e.Code != "attachment.not_image" || e.Status != 415 {
		t.Fatalf("pdf on a mark: %v", err)
	}
	_, err = s.Save(ctx, bytes.NewReader(pngBytes), "p.png", Owner{DamageMarkID: m.ID, Phase: PhaseBefore}, PurposeFile, "", 0)
	if e, ok := apperr.As(err); !ok || e.Fields["phase"] != "validation.invalid" {
		t.Fatalf("phase on a mark: %v", err)
	}
	if _, err := s.Save(ctx, bytes.NewReader(pngBytes), "p.png", Owner{DamageMarkID: m.ID + 100}, PurposeFile, "", 0); err == nil {
		t.Fatal("saved on a missing mark")
	}
	photo, err := s.Save(ctx, bytes.NewReader(jpegBytes), "sill.jpg", owner, PurposeFile, "Sill", 0)
	if err != nil || photo.DamageMarkID.Int64 != m.ID || photo.PhotoPhase.Valid {
		t.Fatalf("mark photo %+v %v", photo, err)
	}
	r := store.New(s.DB.Reader)
	if o, err := r.GetAttachmentVehicle(ctx, photo.ID); err != nil || o.OwnerVehicleID != 1 || o.DamageMarkID.Int64 != m.ID {
		t.Fatalf("owner %+v %v", o, err)
	}
	if l, err := r.ListAttachmentsForDamageMark(ctx, photo.DamageMarkID); err != nil || len(l) != 1 || l[0].ID != photo.ID {
		t.Fatalf("list by mark %+v %v", l, err)
	}
	if l, err := r.ListDamageMarkAttachmentsForVehicle(ctx, 1); err != nil || len(l) != 1 || l[0].ID != photo.ID {
		t.Fatalf("list by vehicle %+v %v", l, err)
	}
	err = s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		byMark, err := s.KeysForDamageMark(ctx, tx, m.ID)
		if err != nil {
			return err
		}
		byVehicle, err := s.KeysForVehicle(ctx, tx, 1)
		if err != nil {
			return err
		}
		if len(byMark) != 1 || byMark[0] != photo.StorageKey || !slices.Contains(byVehicle, photo.StorageKey) {
			t.Errorf("keys by mark %v, by vehicle %v", byMark, byVehicle)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.DeleteDamageMark(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, photo.ID); err == nil {
		t.Fatal("photo survived its mark")
	}
}

// Copy duplicates the file under a new key for another owner; the copy
// outlives the original (#186).
func TestCopy(t *testing.T) {
	s, logID := newStore(t, 1<<20)
	ctx := context.Background()
	area, finding, _, _ := conditionFixture(t, s)
	w := store.New(s.DB.Writer)
	rep, err := w.CreateRepair(ctx, store.CreateRepairParams{VehicleID: 1, Title: "Paint", Status: "planned", CreatedAt: "x", UpdatedAt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	src, err := s.Save(ctx, bytes.NewReader(jpegBytes), "chip.jpg", Owner{ConditionFindingID: finding, Phase: PhaseBefore}, PurposeFile, "Chip", 0)
	if err != nil {
		t.Fatal(err)
	}
	cp, err := s.Copy(ctx, src.ID, Owner{RepairLogID: rep.ID}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if cp.ID == src.ID || cp.StorageKey == src.StorageKey || cp.RepairLogID.Int64 != rep.ID || cp.ConditionFindingID.Valid || cp.PhotoPhase.Valid ||
		cp.OriginalName != src.OriginalName || cp.MimeType != src.MimeType || cp.SizeBytes != src.SizeBytes || cp.Caption != "Chip" {
		t.Fatalf("copy %+v of %+v", cp, src)
	}
	got, err := os.ReadFile(s.path(cp.StorageKey))
	if err != nil || !bytes.Equal(got, jpegBytes) {
		t.Fatalf("copied file %v", err)
	}
	if err := s.Delete(ctx, src.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.path(cp.StorageKey)); err != nil {
		t.Fatalf("copy removed with the original: %v", err)
	}

	pdf, err := s.Save(ctx, bytes.NewReader(pdfBytes), "manual.pdf", Owner{ServiceLogID: logID}, PurposeFile, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Copy(ctx, pdf.ID, Owner{ConditionAreaID: area}, 0); err == nil {
		t.Fatal("copied a PDF to a condition area")
	}
	if _, err := s.Copy(ctx, cp.ID, Owner{ConditionFindingID: finding}, 0); err == nil {
		t.Fatal("copied to a finding without a phase")
	}
	if _, err := s.Copy(ctx, 9999, Owner{RepairLogID: rep.ID}, 0); err == nil {
		t.Fatal("copied a missing attachment")
	}
	// A failed insert leaves no file behind.
	before := countFiles(t, s.Dir)
	if _, err := s.Copy(ctx, cp.ID, Owner{RepairLogID: 9999}, 0); err == nil {
		t.Fatal("copied to a missing project")
	} else if e, ok := apperr.As(err); !ok || e.Code != "not_found" {
		t.Fatalf("missing owner: %v", err)
	}
	if after := countFiles(t, s.Dir); after != before {
		t.Fatalf("files %d, want %d", after, before)
	}
}

func countFiles(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	err := filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}
