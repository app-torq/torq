// Package httpapi is the only package that knows about HTTP. Handlers decode
// requests, call domain packages, and render JSON per contracts/rest-api.md.
package httpapi

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/app-torq/torq/internal/accessories"
	"github.com/app-torq/torq/internal/attachments"
	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/auth/local"
	"github.com/app-torq/torq/internal/auth/mfa"
	"github.com/app-torq/torq/internal/auth/oidc"
	"github.com/app-torq/torq/internal/catalog"
	"github.com/app-torq/torq/internal/catalog/catalogsync"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/condition"
	"github.com/app-torq/torq/internal/config"
	"github.com/app-torq/torq/internal/db"
	"github.com/app-torq/torq/internal/fuel"
	"github.com/app-torq/torq/internal/importer"
	"github.com/app-torq/torq/internal/inspections"
	"github.com/app-torq/torq/internal/library"
	"github.com/app-torq/torq/internal/library/webdav"
	"github.com/app-torq/torq/internal/notify"
	"github.com/app-torq/torq/internal/reminders"
	"github.com/app-torq/torq/internal/repairs"
	"github.com/app-torq/torq/internal/reports"
	"github.com/app-torq/torq/internal/search"
	"github.com/app-torq/torq/internal/servicelog"
	"github.com/app-torq/torq/internal/specfill"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/tools"
	"github.com/app-torq/torq/internal/tyres"
	"github.com/app-torq/torq/internal/vehicles"
)

// Deps are the dependencies shared by all handlers.
type Deps struct {
	Config  config.Config
	DB      *db.DB
	Clock   clock.Clock
	Log     *slog.Logger
	Version string
	Dist    fs.FS
	// Box encrypts authenticator secrets; when nil, NewServer opens the key
	// in the data directory (main opens it first to report errors).
	Box *mfa.Box
	// OIDCClient talks to the single sign-on provider; nil uses a default
	// client with a timeout.
	OIDCClient *http.Client
}

// level is who may call a route at all.
type level int

const (
	levelPublic level = iota
	levelMember       // any signed-in user
	levelAdmin
)

// access is what a route requires: a level and optionally a permission.
// Garage-wide permissions are checked before the handler runs; per-vehicle
// routes (vehicle true) call vehicleGuard once they know the vehicle, with
// perm "" for reads. Routes with setup true stay open to users who must set
// up a second factor first.
type access struct {
	level   level
	perm    auth.Permission
	vehicle bool
	setup   bool
	// see is the "see" permission of the area the route belongs to (#49).
	see        auth.Permission
	tokenScope auth.TokenScope
}

// seeing marks a route as part of an area a role may hide.
func (a access) seeing(p auth.Permission) access {
	a.see = p
	return a
}

// withTokenScope marks a route as callable with a scoped API token that
// holds scope s.
func (a access) withTokenScope(s auth.TokenScope) access {
	a.tokenScope = s
	return a
}

var (
	public = access{level: levelPublic}
	member = access{level: levelMember}
	admin  = access{level: levelAdmin}
	// self is the caller's own account; usable while a second factor must be
	// set up.
	self = access{level: levelMember, setup: true}
)

// garage requires a garage-wide permission.
func garage(p auth.Permission) access { return access{level: levelMember, perm: p} }

// onVehicle marks a route about one vehicle's data; p is the permission a
// change needs, "" for reads. Its handler must call vehicleGuard.
func onVehicle(p auth.Permission) access { return access{level: levelMember, perm: p, vehicle: true} }

// APIVersion is the API level reported by GET /instance and stated as
// info.version in openapi.yaml. Within /api/v1 changes are additive only, and
// every release that adds operations, fields or capabilities raises it by one
// so clients can detect features (research M7).
const APIVersion = 39

// Server holds the handler dependencies, domain services and the route table.
type Server struct {
	Deps
	mux       *http.ServeMux
	sessions  *auth.Sessions
	apiTokens *auth.APITokens
	users     *auth.Users
	roles     *auth.Roles
	mfa       *mfa.Service
	password  auth.PasswordAuthenticator
	// throttle blocks an IP, or a username from one IP, after a few failed
	// logins; userThrottle blocks a username everywhere only after many, so
	// a stranger can't easily lock someone out.
	throttle     *auth.Throttle
	userThrottle *auth.Throttle
	// loginGate bounds the password checks one IP runs at once.
	loginGate *auth.Gate
	// shareThrottle slows down an IP that keeps opening invalid share links.
	shareThrottle *auth.Throttle
	// sharingThrottle slows down a user whose attempts to share a vehicle
	// keep being refused, so usernames can't be guessed in bulk (#50).
	sharingThrottle *auth.Throttle
	// sharingGate lets each user run one sharing attempt at a time.
	sharingGate *auth.Gate
	// tokens issues reset and confirmation links; reset holds their limits
	// and resetJobs tracks reset requests still being processed (#60).
	tokens *auth.AccountTokens
	reset  resetLimits
	// invites limits the mails each invitation can send (#61).
	invites *auth.RateLimit
	// oidc is the single sign-on provider, nil unless configured (#46);
	// flows are its started sign-ins and oidcStarts limits them per IP.
	oidc       *oidc.Provider
	flows      *oidc.Flows
	oidcStarts *auth.RateLimit
	identities *auth.Identities
	// historyMails limits the history PDFs a user mails themselves (#62).
	historyMails *auth.RateLimit
	// testMails limits the test mails a user sends to their own address,
	// which may not be confirmed yet.
	testMails *auth.RateLimit
	// passkeyStarts limits the passkey sign-ins one IP may start.
	passkeyStarts *auth.RateLimit
	// autofills limits the paid spec and service-plan lookups per user and
	// endpoint; autofillGate limits how many run on the instance at once.
	autofills    *auth.RateLimit
	autofillGate *auth.Gate
	// pdfLogo is the logo prepared for history PDFs.
	pdfLogo     pdfLogo
	photos      photoCache // vehicle photos cleaned for share links and PDFs (#153)
	resetJobs   sync.WaitGroup
	vehicles    *vehicles.Service
	servicelog  *servicelog.Service
	reminders   *reminders.Service
	repairs     *repairs.Service
	accessories *accessories.Service
	tyres       *tyres.Service
	fuel        *fuel.Service
	condition   *condition.Service
	inspections *inspections.Service
	tools       *tools.Service
	files       *attachments.Store
	library     *library.Service
	// webdav imports library PDFs from the configured WebDAV server; nil
	// unless TORQ_WEBDAV_INTEGRATION is on. webdavThrottle slows down a user
	// whose credential checks keep failing; webdavGate runs one check per
	// user at a time.
	webdav         *webdav.Client
	webdavThrottle *auth.Throttle
	webdavGate     *auth.Gate
	// box seals authenticator secrets and stored WebDAV passwords.
	box      *mfa.Box
	notify   *notify.Service
	reports  *reports.Service
	importer *importer.Service
	search   *search.Service
	// catalogUpdate runs admin-triggered online catalog updates.
	catalogUpdate *catalogUpdater
	// specfill looks up spec sheets on the web; nil unless GEMINI_API_KEY and
	// TAVILY_API_KEY are set.
	specfill specLookup
	// patterns records every registered API route and routeAccess its access
	// level (used by the CSRF route-walk and the contract tests).
	patterns    []string
	routeAccess map[string]access
}

// NewRouter builds the full HTTP handler including middleware.
func NewRouter(d Deps) http.Handler { return NewServer(d).Handler() }

// NewServer wires the domain services and routes.
func NewServer(d Deps) *Server {
	s := &Server{Deps: d, mux: http.NewServeMux()}
	s.sessions = &auth.Sessions{DB: d.DB, Clock: d.Clock}
	s.apiTokens = &auth.APITokens{DB: d.DB, Clock: d.Clock}
	s.users = &auth.Users{DB: d.DB, Clock: d.Clock, Sessions: s.sessions}
	s.roles = &auth.Roles{DB: d.DB, Clock: d.Clock}
	box := d.Box
	if box == nil {
		var err error
		if box, err = mfa.OpenBox(d.Config.DataDir); err != nil {
			panic(err)
		}
	}
	passkeys, err := mfa.NewPasskeys(d.Config.BaseURL, "torq", d.Config.AndroidAPKFingerprints, d.Clock)
	if err != nil {
		d.Log.Error("passkeys unavailable", "err", err)
	}
	s.box = box
	s.mfa = mfa.New(d.DB, d.Clock, box, passkeys)
	s.password = &local.Provider{DB: d.DB, Clock: d.Clock}
	s.throttle = auth.NewThrottle(d.Clock.Now, 5)
	s.userThrottle = auth.NewThrottle(d.Clock.Now, 50)
	s.loginGate = auth.NewGate(loginsPerIP)
	s.shareThrottle = auth.NewThrottle(d.Clock.Now, 10)
	s.sharingThrottle = auth.NewThrottle(d.Clock.Now, 10)
	s.sharingGate = auth.NewGate(1)
	s.tokens = &auth.AccountTokens{DB: d.DB, Clock: d.Clock}
	s.reset = newResetLimits(d.Clock.Now)
	s.invites = auth.NewRateLimit(d.Clock.Now, invitesPerHour, inviteWindow)
	s.historyMails = auth.NewRateLimit(d.Clock.Now, historyMailsPerHour, historyMailWindow)
	s.identities = &auth.Identities{DB: d.DB, Clock: d.Clock}
	s.flows = oidc.NewFlows(d.Clock.Now)
	s.oidcStarts = auth.NewRateLimit(d.Clock.Now, oidcStartsPerIP, oidcStartWindow)
	s.testMails = auth.NewRateLimit(d.Clock.Now, testMailsPerHour, time.Hour)
	s.passkeyStarts = auth.NewRateLimit(d.Clock.Now, passkeyStartsPerIP, passkeyStartWindow)
	s.autofills = auth.NewRateLimit(d.Clock.Now, autofillsPerHour, time.Hour)
	s.autofillGate = auth.NewGate(autofillsAtOnce)
	if d.Config.OIDC != nil {
		// Token expiry is checked against the real time: the provider signs
		// with its own clock, not torq's (which tests may fake).
		s.oidc = oidc.New(*d.Config.OIDC, d.Config.BaseURL, d.OIDCClient, time.Now)
	}
	s.vehicles = &vehicles.Service{DB: d.DB, Clock: d.Clock}
	s.notify = notify.New(d.DB, d.Clock, d.Config.BaseURL, d.Version, d.Log)
	s.notify.Box, s.notify.SMTPEnv, s.notify.Demo = box, d.Config.SMTP, d.Config.DemoMode
	s.reminders = &reminders.Service{DB: d.DB, Clock: d.Clock, Vehicles: s.vehicles, OnTransitions: s.notify.EnqueueTransitions}
	s.vehicles.AfterOdometerChange = s.reminders.EvaluateVehicle
	s.files = &attachments.Store{
		DB: d.DB, Clock: d.Clock, Dir: filepath.Join(d.Config.DataDir, "attachments"),
		MaxBytes: d.Config.MaxUploadBytes(), MaxMB: d.Config.MaxUploadMB, Log: d.Log,
	}
	libraryDir := filepath.Join(d.Config.DataDir, "library")
	s.library = &library.Service{
		DB: d.DB, Clock: d.Clock, Dir: libraryDir, TmpDir: filepath.Join(d.Config.DataDir, "tmp"),
		MaxBytes: int64(d.Config.LibraryMaxUploadMB) << 20, Log: d.Log,
		Indexer: library.NewIndexer(d.DB, d.Clock, libraryDir, library.ExtractPages, d.Log),
	}
	if d.Config.WebDAVEnabled {
		s.webdav = webdav.New(d.Config.WebDAVEndpoint, int64(d.Config.LibraryMaxUploadMB)<<20)
		s.webdav.UserAgent = "torq/" + d.Version
		if len(d.Config.WebDAVCAs) > 0 {
			// Config already checked that the file holds a certificate.
			if err := s.webdav.TrustPEM(d.Config.WebDAVCAs); err != nil {
				d.Log.Error("TORQ_WEBDAV_CA_FILE not used", "err", err)
			}
		}
	}
	s.webdavThrottle = auth.NewThrottle(d.Clock.Now, webdavFreeFailures)
	s.webdavGate = auth.NewGate(1)
	if library.OCRAvailable(d.Config.OCR, d.Log) {
		s.library.Indexer.OCR = library.NewOCR(s.library.TmpDir, d.Config.OCRLanguages)
	}
	s.vehicles.BeforeDelete = s.vehicleFiles
	s.vehicles.AfterCommitDelete = s.removeVehicleFiles
	s.servicelog = &servicelog.Service{
		DB: d.DB, Clock: d.Clock, Vehicles: s.vehicles,
		CollectFiles: s.files.KeysForServiceLog, RemoveFiles: s.files.RemoveFiles,
	}
	s.repairs = &repairs.Service{
		DB: d.DB, Clock: d.Clock, Vehicles: s.vehicles,
		CollectFiles: s.files.KeysForRepair, RemoveFiles: s.files.RemoveFiles,
	}
	s.accessories = &accessories.Service{
		DB: d.DB, Clock: d.Clock, Vehicles: s.vehicles,
		CollectFiles: s.files.KeysForAccessory, RemoveFiles: s.files.RemoveFiles,
	}
	s.tyres = &tyres.Service{
		DB: d.DB, Clock: d.Clock, Vehicles: s.vehicles,
		CollectFiles: s.files.KeysForTyreSet, RemoveFiles: s.files.RemoveFiles,
	}
	s.fuel = &fuel.Service{DB: d.DB, Clock: d.Clock, Vehicles: s.vehicles}
	s.condition = &condition.Service{
		DB: d.DB, Clock: d.Clock, Vehicles: s.vehicles,
		CollectReportFiles: s.files.KeysForConditionReport, CollectFindingFiles: s.files.KeysForConditionFinding,
		CollectMarkFiles: s.files.KeysForDamageMark,
		RemoveFiles:      s.files.RemoveFiles,
	}
	s.inspections = &inspections.Service{
		DB: d.DB, Clock: d.Clock, Vehicles: s.vehicles,
		CollectInspectionFiles: s.files.KeysForInspection, CollectTypeFiles: s.files.KeysForInspectionType,
		RemoveFiles: s.files.RemoveFiles,
	}
	s.tools = &tools.Service{DB: d.DB, Clock: d.Clock}
	s.reports = &reports.Service{DB: d.DB, Vehicles: s.vehicles, ServiceLog: s.servicelog, Repairs: s.repairs, Accessories: s.accessories, Tyres: s.tyres}
	s.importer = &importer.Service{DB: d.DB, Clock: d.Clock}
	s.search = search.New(store.New(d.DB.Reader))
	s.search.Library = s.searchLibraryForGarage
	fetcher := catalogsync.NewFetcher("torq/" + d.Version + " (+https://github.com/app-torq/torq)")
	if d.Config.GeminiAPIKey != "" && d.Config.TavilyAPIKey != "" {
		s.specfill = specfill.New(d.Config.GeminiAPIKey, d.Config.TavilyAPIKey, d.Config.GeminiModel)
	}
	s.catalogUpdate = &catalogUpdater{log: d.Log, now: d.Clock.Now, run: func(ctx context.Context) (catalog.Result, error) {
		return fetcher.Update(ctx, d.DB, d.Clock.Now())
	}}

	s.mux.HandleFunc("GET /healthz", s.healthz)
	s.mux.HandleFunc("GET /.well-known/assetlinks.json", assetLinks(d.Config.AndroidAPKFingerprints))
	s.mux.Handle("/api/v1/", s.wrap(public, func(http.ResponseWriter, *http.Request) error { return errNotFound }))
	s.routes()
	s.mux.Handle("/", spaHandler(d.Dist))
	return s
}

// Handler returns the HTTP handler with middleware applied.
func (s *Server) Handler() http.Handler {
	d := s.Deps
	var h http.Handler = s.mux
	h = CSRF(d.Config.BaseURL, h)
	h = SecurityHeaders(h)
	h = RequestLog(d.Log, h)
	h = Recover(d.Log, h)
	return h
}

// Sessions exposes session maintenance for the scheduler.
func (s *Server) Sessions() *auth.Sessions { return s.sessions }

// AccountTokens returns the reset and confirmation links (#60).
func (s *Server) AccountTokens() *auth.AccountTokens { return s.tokens }

// Notify exposes the webhook worker and digests for main and the scheduler.
func (s *Server) Notify() *notify.Service { return s.notify }

// Files exposes the attachment store for the orphan sweep.
func (s *Server) Files() *attachments.Store { return s.files }

// Library exposes the reference library; main runs its indexer.
func (s *Server) Library() *library.Service { return s.library }

// Reminders exposes reminder evaluation for the scheduler.
func (s *Server) Reminders() *reminders.Service { return s.reminders }

// route registers an API handler under /api/v1 with the given access level.
// pattern is "METHOD /path".
func (s *Server) route(pattern string, level access, fn handlerFunc) {
	method, p, ok := strings.Cut(pattern, " ")
	if !ok {
		panic("route pattern must be \"METHOD /path\": " + pattern)
	}
	s.patterns = append(s.patterns, method+" /api/v1"+p)
	if s.routeAccess == nil {
		s.routeAccess = map[string]access{}
	}
	s.routeAccess[method+" /api/v1"+p] = level
	s.mux.Handle(method+" /api/v1"+p, s.wrap(level, fn))
}

func (s *Server) wrap(a access, fn handlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.level != levelPublic {
			var err error
			if r, err = s.authorize(r, a); err != nil {
				writeError(w, r, s.Log, err)
				return
			}
		}
		var g *guardState
		if a.vehicle {
			g = &guardState{perm: a.perm}
			r = r.WithContext(context.WithValue(r.Context(), guardKey{}, g))
		}
		err := fn(w, r)
		if err != nil {
			writeError(w, r, s.Log, err)
		}
		if g != nil && !g.checked && err == nil {
			// Every per-vehicle handler must check the vehicle; the HTTP
			// tests fail on this message.
			s.Log.Error(skippedGuard, "route", r.Pattern)
		}
	})
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2e9)
	defer cancel()
	var one int
	if err := s.DB.Reader.QueryRowContext(ctx, "SELECT 1").Scan(&one); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable", "version": s.Version})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": s.Version})
}

// specLookup is the web spec lookup (specfill.Client); tests replace it.
type specLookup interface {
	Lookup(ctx context.Context, v specfill.Vehicle) (map[string]specfill.Value, error)
	LookupIntervals(ctx context.Context, v specfill.Vehicle, cats []specfill.Category) (map[int64]specfill.Interval, error)
}
