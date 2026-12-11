package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/app-torq/torq/internal/db"
)

// setup returns a migrated data directory with one marker row. The database
// stays open until the test ends, as it would in a running server.
func setup(t *testing.T) (string, *db.DB) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	d, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if err := db.Migrate(ctx, d, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Writer.ExecContext(ctx, "CREATE TABLE backup_marker (v TEXT); INSERT INTO backup_marker VALUES ('before')"); err != nil {
		t.Fatal(err)
	}
	return dir, d
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// extract unpacks the archive into a new directory and returns it with the
// entry names.
func extract(t *testing.T, r io.Reader) (string, []string) {
	t.Helper()
	gz, err := gzip.NewReader(r)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	out := t.TempDir()
	var names []string
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, hdr.Name)
		target := filepath.Join(out, filepath.FromSlash(hdr.Name))
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o700); err != nil {
				t.Fatal(err)
			}
		case tar.TypeReg:
			b, err := io.ReadAll(tr)
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, target, string(b))
		default:
			t.Fatalf("unexpected entry type %c for %s", hdr.Typeflag, hdr.Name)
		}
	}
	return out, names
}

func TestWriteArchive(t *testing.T) {
	ctx := context.Background()
	dir, _ := setup(t)
	writeFile(t, filepath.Join(dir, "attachments", "ab", "photo.jpg"), "jpeg")
	writeFile(t, filepath.Join(dir, "library", "2026", "12", "manual.pdf"), "%PDF-1.4")
	writeFile(t, filepath.Join(dir, "tmp", "library-upload"), "partial")
	writeFile(t, filepath.Join(dir, "secret.key"), "key")
	writeFile(t, filepath.Join(dir, "backups", "torq-00012-20260101T000000Z.db"), "old")
	writeFile(t, filepath.Join(dir, "unrelated.txt"), "no")

	var buf bytes.Buffer
	if err := Write(ctx, dir, &buf); err != nil {
		t.Fatal(err)
	}
	out, names := extract(t, &buf)
	slices.Sort(names)
	want := []string{"attachments/", "attachments/ab/", "attachments/ab/photo.jpg",
		"library/", "library/2026/", "library/2026/12/", "library/2026/12/manual.pdf", "secret.key", "torq.db"}
	if !slices.Equal(names, want) {
		t.Fatalf("entries = %v, want %v", names, want)
	}
	if b, _ := os.ReadFile(filepath.Join(out, "attachments", "ab", "photo.jpg")); string(b) != "jpeg" {
		t.Fatalf("photo = %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(out, "library", "2026", "12", "manual.pdf")); string(b) != "%PDF-1.4" {
		t.Fatalf("library file = %q", b)
	}

	snap, err := sql.Open("sqlite", "file:"+filepath.Join(out, "torq.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer snap.Close()
	var v string
	if err := snap.QueryRowContext(ctx, "SELECT v FROM backup_marker").Scan(&v); err != nil {
		t.Fatal(err)
	}
	if v != "before" {
		t.Fatalf("marker = %q", v)
	}

	// The snapshot's temporary file is gone.
	entries, err := os.ReadDir(Dir(dir))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			t.Fatalf("temporary file left: %s", e.Name())
		}
	}
}

func TestWriteArchiveWithoutOptionalFiles(t *testing.T) {
	dir, _ := setup(t)
	var buf bytes.Buffer
	if err := Write(context.Background(), dir, &buf); err != nil {
		t.Fatal(err)
	}
	if _, names := extract(t, &buf); !slices.Equal(names, []string{"torq.db"}) {
		t.Fatalf("entries = %v", names)
	}
}

func TestWriteDirPrunes(t *testing.T) {
	ctx := context.Background()
	dir, _ := setup(t)
	bdir := Dir(dir)
	premigration := filepath.Join(bdir, "torq-00012-20200101T000000Z.db")
	writeFile(t, premigration, "old")
	writeFile(t, filepath.Join(bdir, "torq-backup-notastamp.tar.gz"), "keep")
	base := time.Date(2026, 1, 1, 3, 0, 0, 0, time.UTC)
	for i := range 3 {
		writeFile(t, filepath.Join(bdir, "torq-backup-"+base.AddDate(0, 0, i).Format(stampLayout)+".tar.gz"), "x")
	}

	now := base.AddDate(0, 0, 5)
	path, size, err := WriteDir(ctx, dir, 2, now)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(path) != "torq-backup-20260106T030000Z.tar.gz" || size == 0 {
		t.Fatalf("path = %s, size = %d", path, size)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", info.Mode())
	}

	entries, err := os.ReadDir(bdir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	want := []string{
		"torq-00012-20200101T000000Z.db",
		"torq-backup-20260103T030000Z.tar.gz",
		"torq-backup-20260106T030000Z.tar.gz",
		"torq-backup-notastamp.tar.gz",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("backups = %v, want %v", got, want)
	}

	at, ok, err := Newest(dir)
	if err != nil || !ok || !at.Equal(now) {
		t.Fatalf("Newest = %v %v %v", at, ok, err)
	}
}

func TestDue(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	if due, err := Due(dir, 24*time.Hour, now); err != nil || !due {
		t.Fatalf("no backups dir: due = %v, err = %v", due, err)
	}
	writeFile(t, filepath.Join(Dir(dir), "torq-backup-20260101T040000Z.tar.gz"), "x")
	if due, err := Due(dir, 24*time.Hour, now); err != nil || due {
		t.Fatalf("23h old: due = %v, err = %v", due, err)
	}
	if due, err := Due(dir, 23*time.Hour, now); err != nil || !due {
		t.Fatalf("exactly 23h old: due = %v, err = %v", due, err)
	}
}

// The server's reader pool is query_only, which VACUUM INTO refuses; this is
// why snapshotDB opens a connection of its own.
func TestReaderRefusesVacuumInto(t *testing.T) {
	dir, d := setup(t)
	target := filepath.Join(dir, "copy.db")
	if _, err := d.Reader.ExecContext(context.Background(), "VACUUM INTO '"+target+"'"); err == nil {
		t.Fatal("VACUUM INTO on the query_only reader succeeded; snapshotDB could use it")
	}
}

func TestWriteWithoutDatabase(t *testing.T) {
	dir := t.TempDir()
	if err := Write(context.Background(), dir, io.Discard); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v, want not exist", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "torq.db")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("torq.db was created: %v", err)
	}
}
