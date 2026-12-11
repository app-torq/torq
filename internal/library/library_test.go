package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/testutil"
)

// newService returns a service on a fresh database with one vehicle.
func newService(t *testing.T, maxBytes int64) (*Service, int64) {
	t.Helper()
	d := testutil.NewDB(t)
	data := t.TempDir()
	clk := testutil.FixedClock(t, "2026-12-11")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	v, err := store.New(d.Writer).CreateVehicle(context.Background(), store.CreateVehicleParams{
		Make: "BMW", Model: "330d", OdometerUnit: "km", VehicleType: "car", CurrentOdometerKm: 1, CreatedAt: "x", UpdatedAt: "x",
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(data, "library")
	s := &Service{
		DB: d, Clock: clk, Dir: dir, TmpDir: filepath.Join(data, "tmp"), MaxBytes: maxBytes, Log: log,
		Indexer: NewIndexer(d, clk, dir, nil, log),
	}
	return s, v.ID
}

func code(err error) string {
	if e, ok := apperr.As(err); ok {
		return e.Code
	}
	return ""
}

func TestStore(t *testing.T) {
	s, vid := newService(t, 1<<20)
	ctx := context.Background()
	content := makePDF(manual, false)
	doc, err := s.Store(ctx, bytes.NewReader(content), NewDocument{
		VehicleID: &vid, FileName: "../E90 Workshop Manual.PDF", Source: SourceUpload, CreatedBy: 0,
	})
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(content)
	if doc.Title != "E90 Workshop Manual" || doc.FileName != "E90 Workshop Manual.PDF" || doc.Status != StatusQueued ||
		doc.SizeBytes != int64(len(content)) || doc.Sha256 != hex.EncodeToString(sum[:]) || doc.VehicleID.Int64 != vid {
		t.Fatalf("doc = %+v", doc)
	}
	if !regexp.MustCompile(`^2026/12/[0-9a-f]{32}\.pdf$`).MatchString(doc.StorageKey) {
		t.Fatalf("storage key = %q", doc.StorageKey)
	}
	info, err := os.Stat(s.Path(doc))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", info.Mode().Perm())
	}
	select {
	case <-s.Indexer.wake:
	default:
		t.Fatal("indexer not woken")
	}
	if left, _ := os.ReadDir(s.TmpDir); len(left) != 0 {
		t.Fatalf("temp files left: %v", left)
	}

	// A BOM and whitespace before the header are fine; a title is kept.
	general, err := s.Store(ctx, bytes.NewReader(append([]byte("\xef\xbb\xbf\r\n"), content...)), NewDocument{
		Title: "  Torque table ", FileName: "t.pdf", Source: SourceUpload,
	})
	if err != nil {
		t.Fatal(err)
	}
	if general.Title != "Torque table" || general.VehicleID.Valid {
		t.Fatalf("general = %+v", general)
	}

	all, err := s.List(ctx, Filter{})
	if err != nil || len(all) != 2 {
		t.Fatalf("list all = %d, %v", len(all), err)
	}
	onlyGeneral, _ := s.List(ctx, Filter{GeneralOnly: true})
	hidden, _ := s.List(ctx, Filter{Visible: []int64{}})
	if len(onlyGeneral) != 1 || len(hidden) != 1 || hidden[0].ID != general.ID {
		t.Fatalf("general only = %d, without visible vehicles = %v", len(onlyGeneral), hidden)
	}
}

func TestStoreRejects(t *testing.T) {
	s, _ := newService(t, 2048)
	ctx := context.Background()
	big := append([]byte("%PDF-1.4\n"), bytes.Repeat([]byte("x"), 4096)...)
	missing := int64(999)
	cases := []struct {
		name string
		body []byte
		in   NewDocument
		want string
	}{
		{"too large", big, NewDocument{FileName: "a.pdf"}, "library.too_large"},
		{"not a pdf", []byte("<html></html>"), NewDocument{FileName: "a.pdf"}, "library.not_pdf"},
		{"empty", nil, NewDocument{FileName: "a.pdf"}, "library.not_pdf"},
		{"long title", []byte("%PDF-1.4\n"), NewDocument{FileName: "a.pdf", Title: strings.Repeat("t", 201)}, "validation.failed"},
		{"long note", []byte("%PDF-1.4\n"), NewDocument{FileName: "a.pdf", Note: strings.Repeat("n", 2001)}, "validation.failed"},
		{"no vehicle", []byte("%PDF-1.4\n"), NewDocument{FileName: "a.pdf", VehicleID: &missing}, "not_found"},
	}
	for _, c := range cases {
		c.in.Source = SourceUpload
		_, err := s.Store(ctx, bytes.NewReader(c.body), c.in)
		if code(err) != c.want {
			t.Errorf("%s: err = %v, want %s", c.name, err, c.want)
		}
	}
	// Nothing stays behind.
	var files []string
	_ = filepath.WalkDir(filepath.Dir(s.Dir), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && filepath.Ext(p) != ".db" && !strings.Contains(p, "torq.db") {
			files = append(files, p)
		}
		return nil
	})
	if len(files) != 0 {
		t.Fatalf("files left: %v", files)
	}
}

func TestUpdateDeleteReindex(t *testing.T) {
	s, vid := newService(t, 1<<20)
	ctx := context.Background()
	doc, err := s.Store(ctx, bytes.NewReader(makePDF(manual, false)), NewDocument{VehicleID: &vid, FileName: "m.pdf", Source: SourceUpload})
	if err != nil {
		t.Fatal(err)
	}

	title, note := "Manual", "  from the dealer "
	doc, err = s.Update(ctx, doc.ID, Patch{Title: &title, Note: &note, SetVehicle: true})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Title != "Manual" || doc.Note != "from the dealer" || doc.VehicleID.Valid {
		t.Fatalf("updated = %+v", doc)
	}
	empty := " "
	if _, err := s.Update(ctx, doc.ID, Patch{Title: &empty}); code(err) != "validation.failed" {
		t.Fatalf("empty title: %v", err)
	}
	missing := int64(999)
	if _, err := s.Update(ctx, doc.ID, Patch{SetVehicle: true, VehicleID: &missing}); code(err) != "not_found" {
		t.Fatalf("unknown vehicle: %v", err)
	}

	// Queued documents stay as they are; ready ones go back into the queue.
	<-s.Indexer.wake
	if got, err := s.Reindex(ctx, doc.ID); err != nil || got.Status != StatusQueued {
		t.Fatalf("reindex queued: %+v, %v", got, err)
	}
	if err := s.Indexer.setStatus(ctx, store.New(s.DB.Writer), doc, StatusReady, 3, 1); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Reindex(ctx, doc.ID); err != nil || got.Status != StatusQueued {
		t.Fatalf("reindex ready: %+v, %v", got, err)
	}
	select {
	case <-s.Indexer.wake:
	default:
		t.Fatal("indexer not woken by reindex")
	}

	// Vehicle delete hook: keys of the vehicle's documents.
	vdoc, err := s.Store(ctx, bytes.NewReader(makePDF(manual, false)), NewDocument{VehicleID: &vid, FileName: "v.pdf", Source: SourceUpload})
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	err = s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		keys, err = s.FilesForVehicle(ctx, tx, vid)
		return err
	})
	if err != nil || len(keys) != 1 || keys[0] != vdoc.StorageKey {
		t.Fatalf("files for vehicle = %v, %v", keys, err)
	}

	path := s.Path(doc)
	if err := s.Delete(ctx, doc.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("file still there: %v", err)
	}
	if _, err := s.Get(ctx, doc.ID); code(err) != "not_found" {
		t.Fatalf("get deleted: %v", err)
	}
	if err := s.Delete(ctx, doc.ID); code(err) != "not_found" {
		t.Fatalf("delete twice: %v", err)
	}
}
