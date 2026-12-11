// Command torq is the self-hosted vehicle maintenance and DIY repair tracker.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // lets TZ work on distroless images without zoneinfo

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/auth/mfa"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/config"
	"github.com/app-torq/torq/internal/db"
	"github.com/app-torq/torq/internal/httpapi"
	"github.com/app-torq/torq/internal/library"
	"github.com/app-torq/torq/internal/scheduler"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/web"
)

// version is set at build time via -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "healthcheck":
			os.Exit(healthcheck())
		case "version":
			fmt.Println(version)
			return
		case "seed-demo":
			if err := seedDemo(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, "torq seed-demo:", err)
				os.Exit(1)
			}
			return
		case library.ExtractCommand:
			// Internal: the library indexer runs this in a child process.
			if len(os.Args) != 3 || library.RunExtract(os.Args[2], os.Stdout) != nil {
				os.Exit(1)
			}
			return
		case "backup":
			if err := runBackup(os.Args[2:], os.Getenv, os.Stdout); err != nil {
				fmt.Fprintln(os.Stderr, "torq backup:", err)
				os.Exit(1)
			}
			return
		}
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "torq:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load(nil)
	if err != nil {
		return err
	}
	log := newLogger(cfg)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	database, err := db.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer func() { _ = database.Close() }()
	if err := db.Migrate(ctx, database, cfg.DataDir); err != nil {
		return err
	}
	importCatalog(ctx, log, database)
	if err := checkOIDCRoles(ctx, database, cfg.OIDC); err != nil {
		return err
	}
	if cfg.OIDC != nil {
		log.Info("single sign-on enabled", "issuer", cfg.OIDC.Issuer, "local_sign_in", !cfg.LocalSignInAdminsOnly)
	}

	box, err := mfa.OpenBox(cfg.DataDir)
	if err != nil {
		return err
	}
	server := httpapi.NewServer(httpapi.Deps{
		Box:     box,
		Config:  cfg,
		DB:      database,
		Clock:   clock.System{},
		Log:     log,
		Version: version,
		Dist:    web.Dist,
	})
	handler := server.Handler()

	const tick = 15 * time.Minute
	sched := &scheduler.Scheduler{
		Interval: tick,
		Log:      log,
		Tasks: []scheduler.Task{
			{Name: "evaluate-reminders", Run: server.Reminders().EvaluateAll},
			{Name: "enqueue-digests", Run: server.Notify().EnqueueDigests},
			{Name: "prune-deliveries", Run: server.Notify().Prune},
			{Name: "sweep-orphan-files", Run: func(ctx context.Context) error {
				n, err := server.Files().SweepOrphans(ctx, time.Hour)
				if n > 0 {
					log.Info("removed orphaned attachment files", "count", n)
				}
				return err
			}},
			{Name: "prune-sessions", Run: func(ctx context.Context) error {
				n, err := server.Sessions().PruneExpired(ctx)
				if n > 0 {
					log.Info("pruned expired sessions", "count", n)
				}
				return err
			}},
			{Name: "prune-account-tokens", Run: func(ctx context.Context) error {
				_, err := server.AccountTokens().PruneExpired(ctx)
				return err
			}},
		},
	}
	if cfg.BackupInterval > 0 {
		sched.Tasks = append(sched.Tasks, scheduler.Task{Name: "backup", Run: backupTask(cfg, tick, func(path string, size int64) {
			log.Info("backup written", "path", path, "size", size)
		})})
	}
	go sched.Run(ctx)
	go server.Notify().Run(ctx)
	go server.Library().Indexer.Run(ctx)

	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	errc := make(chan error, 1)
	go func() {
		log.Info("torq listening", "addr", cfg.ListenAddr, "version", version, "data_dir", cfg.DataDir)
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return err
		}
	}
	return nil
}

func newLogger(cfg config.Config) *slog.Logger {
	var level slog.Level
	_ = level.UnmarshalText([]byte(cfg.LogLevel))
	opts := &slog.HandlerOptions{Level: level}
	if cfg.LogFormat == "text" {
		return slog.New(slog.NewTextHandler(os.Stderr, opts))
	}
	return slog.New(slog.NewJSONHandler(os.Stderr, opts))
}

// healthcheck GETs /healthz on the local listener; used by the container HEALTHCHECK.
func healthcheck() int {
	cfg, err := config.Load(nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	_, port, err := net.SplitHostPort(cfg.ListenAddr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	client := http.Client{Timeout: 3 * time.Second}
	res, err := client.Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "unhealthy:", res.Status)
		return 1
	}
	return 0
}

// checkOIDCRoles makes sure every role the single sign-on settings name
// exists, so a typo stops startup instead of failing sign-ins (#46).
func checkOIDCRoles(ctx context.Context, database *db.DB, o *config.OIDC) error {
	if o == nil {
		return nil
	}
	q := store.New(database.Reader)
	check := func(variable, role string) error {
		if _, err := auth.FindRoleByName(ctx, q, role); err != nil {
			if e, ok := apperr.As(err); ok && e.Code == "not_found" {
				return fmt.Errorf("%s: no role named %q", variable, role)
			}
			return err
		}
		return nil
	}
	if !o.GroupsRequired() {
		if err := check("TORQ_OIDC_DEFAULT_ROLE", o.DefaultRole); err != nil {
			return err
		}
	}
	for _, m := range o.RoleMapping {
		if err := check("TORQ_OIDC_ROLE_MAPPING", m.Role); err != nil {
			return err
		}
	}
	return nil
}
