package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/app-torq/torq/internal/backup"
	"github.com/app-torq/torq/internal/config"
	"github.com/app-torq/torq/internal/db"
)

func migratedDataDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	d, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if err := db.Migrate(context.Background(), d, dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestBackupTaskRunsWhenDue(t *testing.T) {
	dir := migratedDataDir(t)
	cfg := config.Config{DataDir: dir, BackupInterval: 24 * time.Hour, BackupKeep: 7}
	tick := 15 * time.Minute
	written := 0
	run := backupTask(cfg, tick, func(string, int64) { written++ })

	// No archive yet: runs.
	if err := run(context.Background()); err != nil || written != 1 {
		t.Fatalf("first run: written = %d, err = %v", written, err)
	}
	// Just written: not due.
	if err := run(context.Background()); err != nil || written != 1 {
		t.Fatalf("second run: written = %d, err = %v", written, err)
	}

	// An archive a few seconds short of the interval is due within half a
	// tick, so scheduled backups don't drift a tick later each time.
	if err := os.RemoveAll(backup.Dir(dir)); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-24*time.Hour + 5*time.Second).UTC().Format("20060102T150405Z")
	if err := os.MkdirAll(backup.Dir(dir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backup.Dir(dir), "torq-backup-"+old+".tar.gz"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(context.Background()); err != nil || written != 2 {
		t.Fatalf("due run: written = %d, err = %v", written, err)
	}
}

func TestRunBackupCommand(t *testing.T) {
	dir := migratedDataDir(t)
	env := func(k string) string {
		if k == "TORQ_DATA_DIR" {
			return dir
		}
		return ""
	}

	var out bytes.Buffer
	if err := runBackup(nil, env, &out); err != nil {
		t.Fatal(err)
	}
	path := strings.TrimSpace(out.String())
	if filepath.Dir(path) != backup.Dir(dir) || !strings.HasPrefix(filepath.Base(path), "torq-backup-") {
		t.Fatalf("printed %q", path)
	}

	out.Reset()
	if err := runBackup([]string{"-o", "-"}, env, &out); err != nil {
		t.Fatal(err)
	}
	if b := out.Bytes(); len(b) < 2 || b[0] != 0x1f || b[1] != 0x8b {
		t.Fatal("stdout is not a gzip archive")
	}

	file := filepath.Join(t.TempDir(), "copy.tar.gz")
	out.Reset()
	if err := runBackup([]string{"-o", file}, env, &out); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 || out.Len() != 0 {
		t.Fatalf("file: %v %v, stdout %q", info, err, out.String())
	}
}

func TestRunBackupWithoutDatabase(t *testing.T) {
	dir := t.TempDir()
	env := func(k string) string {
		if k == "TORQ_DATA_DIR" {
			return dir
		}
		return ""
	}
	if err := runBackup(nil, env, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "no database") {
		t.Fatalf("err = %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("data dir not left empty: %v", entries)
	}
}
