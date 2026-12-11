// Package config loads torq's runtime configuration from environment variables.
package config

import (
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"maps"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/mail"
)

// CookieSecure controls the Secure flag on the session cookie.
type CookieSecure string

const (
	CookieSecureAuto  CookieSecure = "auto"
	CookieSecureTrue  CookieSecure = "true"
	CookieSecureFalse CookieSecure = "false"
)

// Config is the typed runtime configuration (research R20).
type Config struct {
	DataDir        string
	ListenAddr     string
	BaseURL        string // empty or absolute http(s) URL without trailing slash
	CookieSecure   CookieSecure
	TrustedProxies []netip.Prefix
	MaxUploadMB    int
	LogLevel       string
	LogFormat      string // "json" or "text"
	// CatalogOnlineUpdates lets admins refresh the vehicle catalog from its
	// upstream sources (Constitution VII); lookups always stay offline.
	CatalogOnlineUpdates bool
	// Markdown tells clients to render notes and long text fields as basic
	// Markdown (#147); the API always stores and returns the raw text.
	Markdown bool
	// GeminiAPIKey and TavilyAPIKey enable the optional spec-sheet auto-fill
	// (Tavily web search, Gemini extraction); the feature is off unless both
	// are set.
	GeminiAPIKey string
	TavilyAPIKey string
	// GeminiModel overrides the Gemini model of the auto-fill; empty uses
	// specfill.DefaultModel.
	GeminiModel string
	// DemoMode locks accounts (password changes, user management) and
	// webhooks so a public demo login stays usable and cannot send requests
	// to arbitrary URLs. It also sets MaxUploadMB to 0: the demo stores no
	// uploads.
	DemoMode bool
	// SMTP is the mail server set by TORQ_SMTP_*, nil when TORQ_SMTP_HOST is
	// unset (then administrators configure it in the app).
	SMTP *mail.Config
	// OIDC is the single sign-on provider set by TORQ_OIDC_*, nil when unset
	// and in demo mode (#46).
	OIDC *OIDC
	// LocalSignInAdminsOnly is set when only administrators may sign in with
	// a password or passkey (TORQ_LOCAL_SIGNIN=false, needs OIDC).
	LocalSignInAdminsOnly bool
	// BackupInterval is how often the server writes a backup archive to
	// <DataDir>/backups; 0 turns scheduled backups off.
	BackupInterval time.Duration
	// BackupKeep is how many archives in <DataDir>/backups are kept.
	BackupKeep int
	// AndroidAPKFingerprints are the SHA-256 signing certificate fingerprints
	// of the Android app builds that may use this server's passkeys: the
	// release build's first, then TORQ_ANDROID_APK_FINGERPRINTS.
	AndroidAPKFingerprints [][32]byte
	// LibraryMaxUploadMB is the per-file upload limit of the reference
	// library (#170), separate from MaxUploadMB because manuals are large.
	LibraryMaxUploadMB int
	// OCR asks for text recognition of library pages without text; it only
	// runs where the image provides pdftoppm and tesseract.
	OCR bool
	// OCRLanguages are tesseract language codes joined by "+".
	OCRLanguages string
	// WebDAVEnabled is set when TORQ_WEBDAV_INTEGRATION=true and
	// TORQ_WEBDAV_ENDPOINT is a valid URL; never in demo mode.
	WebDAVEnabled bool
	// WebDAVEndpoint is the absolute http(s) URL imports read from; it may
	// contain the placeholder {user} for the stored user name.
	WebDAVEndpoint string
	// WebDAVLabel names the WebDAV service in the web app.
	WebDAVLabel string
	// WebDAVCAs holds PEM certificates from TORQ_WEBDAV_CA_FILE that the
	// WebDAV client trusts in addition to the system's, for servers with a
	// private CA or a self-signed certificate.
	WebDAVCAs []byte
}

// releaseAPKFingerprint is the SHA-256 fingerprint of the signing certificate
// (V3 signer) of the torq-mobile APK published on GitHub releases.
var releaseAPKFingerprint = [32]byte{
	0x8C, 0x9C, 0xA6, 0xBE, 0x37, 0xA3, 0xCD, 0x1D, 0xD6, 0x56, 0xF7, 0xAD, 0x79, 0x29, 0xCB, 0x60,
	0xD1, 0xB1, 0xA2, 0x95, 0x53, 0xED, 0x69, 0xAD, 0x46, 0x07, 0x94, 0xB8, 0xD6, 0x51, 0xD5, 0xC4,
}

// MaxUploadBytes returns the per-file upload limit in bytes.
func (c Config) MaxUploadBytes() int64 { return int64(c.MaxUploadMB) << 20 }

// SecureCookies reports whether the session cookie must carry the Secure flag.
func (c Config) SecureCookies() bool {
	switch c.CookieSecure {
	case CookieSecureTrue:
		return true
	case CookieSecureFalse:
		return false
	default:
		return strings.HasPrefix(c.BaseURL, "https://")
	}
}

// Load reads the configuration using getenv (os.Getenv when nil).
func Load(getenv func(string) string) (Config, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	get := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}

	cfg := Config{
		DataDir:    get("TORQ_DATA_DIR", "/data"),
		ListenAddr: get("TORQ_LISTEN_ADDR", ":8080"),
		LogLevel:   strings.ToLower(get("TORQ_LOG_LEVEL", "info")),
		LogFormat:  strings.ToLower(get("TORQ_LOG_FORMAT", "json")),
	}

	if raw := get("TORQ_BASE_URL", ""); raw != "" {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return Config{}, fmt.Errorf("TORQ_BASE_URL must be an absolute http(s) URL, got %q", raw)
		}
		cfg.BaseURL = strings.TrimRight(raw, "/")
	}

	switch cs := CookieSecure(strings.ToLower(get("TORQ_COOKIE_SECURE", "auto"))); cs {
	case CookieSecureAuto, CookieSecureTrue, CookieSecureFalse:
		cfg.CookieSecure = cs
	default:
		return Config{}, fmt.Errorf("TORQ_COOKIE_SECURE must be auto, true or false, got %q", cs)
	}

	if raw := get("TORQ_TRUSTED_PROXIES", ""); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			p, err := netip.ParsePrefix(part)
			if err != nil {
				return Config{}, fmt.Errorf("TORQ_TRUSTED_PROXIES: invalid CIDR %q: %w", part, err)
			}
			cfg.TrustedProxies = append(cfg.TrustedProxies, p.Masked())
		}
	}

	cfg.AndroidAPKFingerprints = [][32]byte{releaseAPKFingerprint}
	for _, part := range strings.Split(get("TORQ_ANDROID_APK_FINGERPRINTS", ""), ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		b, err := hex.DecodeString(strings.ReplaceAll(part, ":", ""))
		if err != nil || len(b) != 32 {
			return Config{}, fmt.Errorf("TORQ_ANDROID_APK_FINGERPRINTS: %q is not a SHA-256 certificate fingerprint", part)
		}
		if fp := [32]byte(b); !slices.Contains(cfg.AndroidAPKFingerprints, fp) {
			cfg.AndroidAPKFingerprints = append(cfg.AndroidAPKFingerprints, fp)
		}
	}

	mb, err := strconv.Atoi(get("TORQ_MAX_UPLOAD_MB", "25"))
	if err != nil || mb <= 0 {
		return Config{}, fmt.Errorf("TORQ_MAX_UPLOAD_MB must be a positive integer")
	}
	cfg.MaxUploadMB = mb

	if err := loadLibrary(&cfg, get); err != nil {
		return Config{}, err
	}

	if raw := get("TORQ_BACKUP_INTERVAL", "0"); raw != "0" {
		d, err := time.ParseDuration(raw)
		if err != nil || (d != 0 && d < time.Hour) {
			return Config{}, fmt.Errorf("TORQ_BACKUP_INTERVAL must be a duration of at least 1h (e.g. 24h) or 0, got %q", raw)
		}
		cfg.BackupInterval = d
	}
	keep, err := strconv.Atoi(get("TORQ_BACKUP_KEEP", "7"))
	if err != nil || keep <= 0 {
		return Config{}, fmt.Errorf("TORQ_BACKUP_KEEP must be a positive integer")
	}
	cfg.BackupKeep = keep

	cfg.GeminiAPIKey = get("GEMINI_API_KEY", "")
	cfg.GeminiModel = get("GEMINI_MODEL", "")
	cfg.TavilyAPIKey = get("TAVILY_API_KEY", "")

	switch v := strings.ToLower(get("TORQ_CATALOG_ONLINE_UPDATES", "true")); v {
	case "true", "false":
		cfg.CatalogOnlineUpdates = v == "true"
	default:
		return Config{}, fmt.Errorf("TORQ_CATALOG_ONLINE_UPDATES must be true or false, got %q", v)
	}

	switch v := strings.ToLower(get("TORQ_MARKDOWN", "false")); v {
	case "true", "false":
		cfg.Markdown = v == "true"
	default:
		return Config{}, fmt.Errorf("TORQ_MARKDOWN must be true or false, got %q", v)
	}

	switch v := strings.ToLower(get("TORQ_DEMO_MODE", "false")); v {
	case "true", "false":
		cfg.DemoMode = v == "true"
		if cfg.DemoMode {
			// Visitors share the demo: no uploads, and nothing that reaches
			// other servers on their behalf (catalog download, spec look-up).
			cfg.MaxUploadMB = 0
			cfg.CatalogOnlineUpdates = false
			cfg.GeminiAPIKey, cfg.TavilyAPIKey = "", ""
			cfg.WebDAVEnabled = false
		}
	default:
		return Config{}, fmt.Errorf("TORQ_DEMO_MODE must be true or false, got %q", v)
	}

	smtp, err := loadSMTP(getenv, get)
	if err != nil {
		return Config{}, err
	}
	cfg.SMTP = smtp

	if err := loadOIDC(&cfg, getenv, get); err != nil {
		return Config{}, err
	}

	switch cfg.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return Config{}, fmt.Errorf("TORQ_LOG_LEVEL must be debug, info, warn or error, got %q", cfg.LogLevel)
	}
	switch cfg.LogFormat {
	case "json", "text":
	default:
		return Config{}, fmt.Errorf("TORQ_LOG_FORMAT must be json or text, got %q", cfg.LogFormat)
	}
	return cfg, nil
}

// ocrLanguages matches tesseract language codes joined by "+" (eng+deu).
var ocrLanguages = regexp.MustCompile(`^[a-z_]+(\+[a-z_]+)*$`)

// loadLibrary reads the reference library settings (#170): upload limit, OCR
// and the WebDAV import.
func loadLibrary(cfg *Config, get func(key, def string) string) error {
	mb, err := strconv.Atoi(get("TORQ_LIBRARY_MAX_UPLOAD_MB", "200"))
	if err != nil || mb < 1 || mb > 2048 {
		return fmt.Errorf("TORQ_LIBRARY_MAX_UPLOAD_MB must be an integer from 1 to 2048")
	}
	cfg.LibraryMaxUploadMB = mb

	if cfg.OCR, err = boolEnv(get, "TORQ_OCR", "false"); err != nil {
		return err
	}
	cfg.OCRLanguages = get("TORQ_OCR_LANGUAGES", "eng+deu")
	if !ocrLanguages.MatchString(cfg.OCRLanguages) {
		return fmt.Errorf("TORQ_OCR_LANGUAGES must be tesseract language codes joined by + (e.g. eng+deu), got %q", cfg.OCRLanguages)
	}

	webdav, err := boolEnv(get, "TORQ_WEBDAV_INTEGRATION", "false")
	if err != nil {
		return err
	}
	cfg.WebDAVLabel = get("TORQ_WEBDAV_LABEL", "Nextcloud / WebDAV")
	endpoint := get("TORQ_WEBDAV_ENDPOINT", "")
	if !webdav {
		return nil
	}
	if endpoint == "" {
		return fmt.Errorf("TORQ_WEBDAV_INTEGRATION=true needs TORQ_WEBDAV_ENDPOINT")
	}
	u, err := url.Parse(strings.ReplaceAll(endpoint, "{user}", "x"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("TORQ_WEBDAV_ENDPOINT must be an absolute http(s) URL, got %q", endpoint)
	}
	if path := get("TORQ_WEBDAV_CA_FILE", ""); path != "" {
		pem, err := os.ReadFile(path) //nolint:gosec // the administrator names the file
		if err != nil {
			return fmt.Errorf("TORQ_WEBDAV_CA_FILE: %w", err)
		}
		if !x509.NewCertPool().AppendCertsFromPEM(pem) {
			return fmt.Errorf("TORQ_WEBDAV_CA_FILE %s holds no PEM certificate", path)
		}
		cfg.WebDAVCAs = pem
	}
	cfg.WebDAVEnabled, cfg.WebDAVEndpoint = true, endpoint
	return nil
}

// envNames maps mail.Config validation fields to their variables.
var envNames = map[string]string{ //nolint:gosec // variable names, not credentials
	"host": "TORQ_SMTP_HOST", "port": "TORQ_SMTP_PORT", "security": "TORQ_SMTP_SECURITY",
	"username": "TORQ_SMTP_USERNAME", "password": "TORQ_SMTP_PASSWORD",
	"from_address": "TORQ_SMTP_FROM", "from_name": "TORQ_SMTP_FROM_NAME",
}

func loadSMTP(getenv func(string) string, get func(key, def string) string) (*mail.Config, error) {
	host := get("TORQ_SMTP_HOST", "")
	if host == "" {
		return nil, nil
	}
	c := &mail.Config{
		Host: host, Security: strings.ToLower(get("TORQ_SMTP_SECURITY", mail.SecurityStartTLS)),
		Username: get("TORQ_SMTP_USERNAME", ""), Password: getenv("TORQ_SMTP_PASSWORD"),
		FromAddress: get("TORQ_SMTP_FROM", ""), FromName: get("TORQ_SMTP_FROM_NAME", ""),
	}
	if file := get("TORQ_SMTP_PASSWORD_FILE", ""); file != "" {
		if c.Password != "" {
			return nil, fmt.Errorf("set TORQ_SMTP_PASSWORD or TORQ_SMTP_PASSWORD_FILE, not both")
		}
		b, err := os.ReadFile(file) //nolint:gosec // path chosen by the operator
		if err != nil {
			return nil, fmt.Errorf("TORQ_SMTP_PASSWORD_FILE: %w", err)
		}
		c.Password = strings.TrimRight(string(b), "\r\n")
	}
	c.Port = mail.DefaultPort(c.Security)
	if raw := get("TORQ_SMTP_PORT", ""); raw != "" {
		p, err := strconv.Atoi(raw)
		if err != nil {
			return nil, fmt.Errorf("TORQ_SMTP_PORT must be a number, got %q", raw)
		}
		c.Port = p
	}
	var v apperr.Validation
	c.Validate(&v)
	if e, ok := apperr.As(v.Err()); ok {
		for _, f := range slices.Sorted(maps.Keys(e.Fields)) {
			return nil, fmt.Errorf("%s is invalid (%s)", envNames[f], e.Fields[f])
		}
	}
	return c, nil
}
