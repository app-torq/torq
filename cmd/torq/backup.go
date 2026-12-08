package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/app-torq/torq/internal/backup"
	"github.com/app-torq/torq/internal/config"
)

// runBackup writes a backup archive of the data directory (#106). It works
// while the server runs: the database snapshot is consistent in WAL mode.
//
//	torq backup          into <data>/backups, keeping TORQ_BACKUP_KEEP archives
//	torq backup -o -     to stdout
//	torq backup -o FILE  to FILE
func runBackup(args []string, getenv func(string) string, stdout io.Writer) error {
	fs := flag.NewFlagSet("backup", flag.ContinueOnError)
	out := fs.String("o", "", "write the archive to this file, or - for stdout (default: <data>/backups)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(cfg.DataDir, "torq.db")); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("no database in %s (check TORQ_DATA_DIR)", cfg.DataDir)
		}
		return err
	}
	ctx := context.Background()
	switch *out {
	case "":
		path, _, err := backup.WriteDir(ctx, cfg.DataDir, cfg.BackupKeep, time.Now())
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(stdout, path)
		return err
	case "-":
		return backup.Write(ctx, cfg.DataDir, stdout)
	default:
		_, err := backup.WriteFile(ctx, cfg.DataDir, *out)
		return err
	}
}

// backupTask is the scheduled backup: it writes an archive when there is
// none yet or the newest is about interval old. tick is the scheduler's
// interval; allowing half a tick keeps the backups on the same tick instead
// of drifting a tick later each time.
func backupTask(cfg config.Config, tick time.Duration, logf func(path string, size int64)) func(context.Context) error {
	return func(ctx context.Context) error {
		now := time.Now()
		due, err := backup.Due(cfg.DataDir, cfg.BackupInterval-tick/2, now)
		if err != nil || !due {
			return err
		}
		path, size, err := backup.WriteDir(ctx, cfg.DataDir, cfg.BackupKeep, now)
		if path != "" {
			logf(path, size)
		}
		return err
	}
}
