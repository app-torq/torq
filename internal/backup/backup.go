// Package backup writes consistent archives of torq's data directory while
// torq runs: a snapshot of the database, the attachments, the reference
// library and the secret key. Restoring is extracting the archive into an
// empty data directory.
package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/app-torq/torq/internal/auth/mfa"
	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

const (
	archivePrefix = "torq-backup-"
	archiveSuffix = ".tar.gz"
	stampLayout   = "20060102T150405Z"
)

// Dir returns the directory that holds backups inside dataDir.
func Dir(dataDir string) string { return filepath.Join(dataDir, "backups") }

// Write writes a gzip-compressed tar archive of dataDir to w: a snapshot of
// torq.db, the attachments and library trees and secret.key. The database is
// snapshotted before the files are added, so every file the snapshot
// references is in the archive.
func Write(ctx context.Context, dataDir string, w io.Writer) error {
	snapshot, err := snapshotDB(ctx, dataDir)
	if err != nil {
		return fmt.Errorf("snapshot database: %w", err)
	}
	defer func() { _ = os.Remove(snapshot) }()

	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	if err := addFile(tw, snapshot, "torq.db"); err != nil {
		return err
	}
	for _, tree := range []string{"attachments", "library"} {
		if err := addTree(tw, dataDir, tree); err != nil {
			return err
		}
	}
	if err := addFile(tw, filepath.Join(dataDir, mfa.KeyFile), mfa.KeyFile); err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

// snapshotDB copies the database with VACUUM INTO into a hidden temporary
// file in the backups directory and returns its path. It uses its own
// connection: the server's readers are query_only, which VACUUM INTO refuses,
// and the single writer stays free for requests. In WAL mode the snapshot's
// read transaction doesn't block writers.
func snapshotDB(ctx context.Context, dataDir string) (string, error) {
	path := filepath.Join(dataDir, "torq.db")
	if _, err := os.Stat(path); err != nil {
		return "", err
	}
	// mode=rw never creates an empty database.
	q := url.Values{"mode": {"rw"}, "_pragma": {"busy_timeout(5000)"}}
	conn, err := sql.Open("sqlite", "file:"+path+"?"+q.Encode())
	if err != nil {
		return "", err
	}
	defer func() { _ = conn.Close() }()
	conn.SetMaxOpenConns(1)

	dir := Dir(dataDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	// VACUUM INTO accepts an existing empty file; CreateTemp gives it mode 0600.
	f, err := os.CreateTemp(dir, ".snapshot-*.db")
	if err != nil {
		return "", err
	}
	target := f.Name()
	if err := f.Close(); err != nil {
		_ = os.Remove(target)
		return "", err
	}
	// VACUUM INTO does not accept bound parameters; the path is generated above,
	// escape quotes defensively anyway.
	stmt := "VACUUM INTO '" + strings.ReplaceAll(target, "'", "''") + "'" //nolint:gosec // target is generated above, quotes escaped
	if _, err := conn.ExecContext(ctx, stmt); err != nil {
		_ = os.Remove(target)
		return "", err
	}
	return target, nil
}

// addFile adds the regular file at path as name; a missing file is skipped.
func addFile(tw *tar.Writer, path, name string) error {
	f, err := os.Open(path) //nolint:gosec // paths inside the data directory
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	hdr := &tar.Header{
		Typeflag: tar.TypeReg,
		Name:     name,
		Mode:     int64(info.Mode().Perm()),
		Size:     info.Size(),
		ModTime:  info.ModTime(),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	if _, err := io.CopyN(tw, f, info.Size()); err != nil {
		return fmt.Errorf("archive %s: %w", name, err)
	}
	return nil
}

// addTree adds the directory dataDir/rel with its regular files and
// subdirectories. A missing directory, or a file removed during the walk, is
// skipped.
func addTree(tw *tar.Writer, dataDir, rel string) error {
	root := filepath.Join(dataDir, rel)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		r, err := filepath.Rel(dataDir, path)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(r)
		switch {
		case d.IsDir():
			info, err := d.Info()
			if errors.Is(err, fs.ErrNotExist) {
				return fs.SkipDir
			}
			if err != nil {
				return err
			}
			return tw.WriteHeader(&tar.Header{
				Typeflag: tar.TypeDir,
				Name:     name + "/",
				Mode:     int64(info.Mode().Perm()),
				ModTime:  info.ModTime(),
			})
		case d.Type().IsRegular():
			return addFile(tw, path, name)
		default:
			return nil
		}
	})
	return err
}

// WriteFile writes the archive to path (mode 0600). It writes a temporary
// file next to path and renames it when complete.
func WriteFile(ctx context.Context, dataDir, path string) (int64, error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".torq-backup-*.tmp")
	if err != nil {
		return 0, err
	}
	tmp := f.Name()
	done := false
	defer func() {
		if !done {
			_ = f.Close()
			_ = os.Remove(tmp)
		}
	}()
	if err := Write(ctx, dataDir, f); err != nil {
		return 0, err
	}
	if err := f.Sync(); err != nil {
		return 0, err
	}
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	if err := f.Close(); err != nil {
		return 0, err
	}
	if err := os.Rename(tmp, path); err != nil {
		return 0, err
	}
	done = true
	return info.Size(), nil
}

// WriteDir writes torq-backup-<UTC timestamp>.tar.gz into the backups
// directory of dataDir and keeps the newest keep archives there. It returns
// the archive's path and size.
func WriteDir(ctx context.Context, dataDir string, keep int, now time.Time) (string, int64, error) {
	dir := Dir(dataDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", 0, err
	}
	path := filepath.Join(dir, archivePrefix+now.UTC().Format(stampLayout)+archiveSuffix)
	size, err := WriteFile(ctx, dataDir, path)
	if err != nil {
		return "", 0, err
	}
	if err := Prune(dir, keep); err != nil {
		return path, size, fmt.Errorf("prune backups: %w", err)
	}
	return path, size, nil
}

// archives lists the backup archives in dir with their timestamps, oldest
// first. Files whose name has no valid timestamp are left out.
func archives(dir string) ([]string, []time.Time, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	type archive struct {
		name string
		at   time.Time
	}
	var list []archive
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasPrefix(n, archivePrefix) || !strings.HasSuffix(n, archiveSuffix) {
			continue
		}
		at, err := time.Parse(stampLayout, strings.TrimSuffix(strings.TrimPrefix(n, archivePrefix), archiveSuffix))
		if err != nil {
			continue
		}
		list = append(list, archive{n, at})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].at.Before(list[j].at) })
	names := make([]string, len(list))
	times := make([]time.Time, len(list))
	for i, a := range list {
		names[i], times[i] = a.name, a.at
	}
	return names, times, nil
}

// Prune removes all but the newest keep archives from dir. Other files, such
// as the pre-migration database copies, are left alone.
func Prune(dir string, keep int) error {
	names, _, err := archives(dir)
	if err != nil {
		return err
	}
	for len(names) > keep {
		if err := os.Remove(filepath.Join(dir, names[0])); err != nil {
			return err
		}
		names = names[1:]
	}
	return nil
}

// Newest returns the time of the newest archive in the backups directory of
// dataDir, from its name; ok is false when there is none.
func Newest(dataDir string) (at time.Time, ok bool, err error) {
	_, times, err := archives(Dir(dataDir))
	if err != nil || len(times) == 0 {
		return time.Time{}, false, err
	}
	return times[len(times)-1], true, nil
}

// Due reports whether a scheduled backup should run at now: when there is no
// archive yet or the newest is at least interval old.
func Due(dataDir string, interval time.Duration, now time.Time) (bool, error) {
	at, ok, err := Newest(dataDir)
	if err != nil {
		return false, err
	}
	return !ok || now.Sub(at) >= interval, nil
}
